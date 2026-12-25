package main

// Disk imager (apps/imager): list removable drives, write an image to one and
// verify it, and manage Ventoy sticks. Writing and installing Ventoy need
// root, so they run as `whiterosed image-root` through pkexec (polkit action
// org.whiterose.image.write), in the pattern of apps-root. Everything the user
// can do unprivileged — listing drives, and reading/adding/removing ISOs on a
// Ventoy stick the user has mounted — stays in the daemon.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"whiterose/daemon/internal/imager"
	"whiterose/daemon/internal/server"
)

// ---- the user-side job (one drive operation at a time) ---------------------

type imageJob struct {
	gate      sync.Mutex // serialize writes, mounts, deletes and ejects
	mu        sync.Mutex
	broadcast func(any)
	cancel    context.CancelFunc
	busy      bool
	last      map[string]any // last progress event, replayed to a new UI
}

func (j *imageJob) ops() map[string]func(server.Request) (any, error) {
	return map[string]func(server.Request) (any, error){
		"image_drives":         j.drives,
		"image_write":          j.write,
		"image_cancel":         func(server.Request) (any, error) { j.stop(); return nil, nil },
		"image_eject":          j.eject,
		"image_ventoy_status":  j.ventoyStatus,
		"image_ventoy_install": j.ventoyInstall,
		"image_ventoy_add":     j.ventoyAdd,
		"image_ventoy_remove":  j.ventoyRemove,
	}
}

func (j *imageJob) emit(e map[string]any) {
	e["event"] = "image"
	j.mu.Lock()
	e["revision"] = time.Now().UnixNano()
	j.last = e
	b := j.broadcast
	j.mu.Unlock()
	if b != nil {
		b(e)
	}
}

func (j *imageJob) stop() {
	j.mu.Lock()
	c := j.cancel
	j.mu.Unlock()
	if c != nil {
		c()
	}
}

// lsblkJSON runs lsblk with the given -o columns. A fixture (uitests) can set
// WHITEROSE_IMAGE_LSBLK to a file of lsblk JSON, so nothing real is listed.
func lsblkJSON(flat bool, cols string) (string, error) {
	if f := os.Getenv("WHITEROSE_IMAGE_LSBLK"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	args := []string{"-J", "-b"}
	if flat {
		args = append(args, "-l")
	} else {
		args = append(args, "-d")
	}
	args = append(args, "-o", cols)
	out, err := exec.Command("lsblk", args...).Output()
	if err != nil {
		return "", errors.New("couldn't list drives (is lsblk installed?)")
	}
	return string(out), nil
}

func (j *imageJob) drives(server.Request) (any, error) {
	out, err := lsblkJSON(false, "PATH,NAME,MODEL,VENDOR,SIZE,RM,HOTPLUG,TYPE")
	if err != nil {
		return nil, err
	}
	mi, _ := os.ReadFile("/proc/self/mountinfo")
	drives := imager.Drives(out, imager.RootDisk(string(mi), "/"))
	discoverySys := "/sys"
	if os.Getenv("WHITEROSE_IMAGE_LSBLK") != "" {
		if root := os.Getenv("WHITEROSE_IMAGE_SYSFS"); root != "" {
			discoverySys = root
		}
	}
	for i := range drives {
		if token, size, err := imager.Identity(discoverySys, drives[i].Device); err == nil && size == drives[i].Size {
			drives[i].Token = token
		}
	}
	eligible := drives[:0]
	for _, drive := range drives {
		if !imager.SystemDevice(discoverySys, string(mi), drive.Device) {
			eligible = append(eligible, drive)
		}
	}
	drives = eligible
	j.mu.Lock()
	busy, last := j.busy, j.last
	j.mu.Unlock()
	return map[string]any{"drives": drives, "busy": busy, "last": last}, nil
}

func (j *imageJob) write(r server.Request) (any, error) {
	var a struct {
		Device string `json:"device"`
		Image  string `json:"image"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(r.Args, &a); err != nil {
		return nil, err
	}
	if a.Device == "" || a.Image == "" {
		return nil, errors.New("choose an image and a drive")
	}
	var err error
	a.Image, err = localImagePath(a.Image)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(a.Image); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return nil, errors.New("that image can't be read")
	}
	return j.runRoot("write", a.Device, a.Image, []string{"write", "--device", a.Device, "--token", a.Token, "--image", a.Image})
}

// runRoot spawns the pkexec root helper and re-broadcasts its progress as
// "image" events, blocking until it finishes (so this one request's reply is
// the result; the UI follows the events live).
func (j *imageJob) runRoot(kind, device, image string, helperArgs []string) (any, error) {
	if !j.gate.TryLock() {
		return nil, errors.New("a drive operation is already running")
	}
	defer j.gate.Unlock()
	// Fail before authorization for a stale selection or mounted/busy target.
	var expected string
	for i := range helperArgs {
		if helperArgs[i] == "--token" && i+1 < len(helperArgs) {
			expected = helperArgs[i+1]
		}
	}
	current, size, err := imager.Identity("/sys", device)
	if err != nil || expected == "" || current != expected {
		return nil, errors.New("drive identity changed or is unavailable; select it again")
	}
	if kind == "write" {
		fi, e := os.Stat(image)
		if e != nil || fi.Size() <= 0 || uint64(fi.Size()) > size {
			return nil, errors.New("image is empty, unavailable, or too large for the drive")
		}
	}
	self, err := rootSelf()
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	if j.busy {
		j.mu.Unlock()
		return nil, errors.New("a drive is already being written")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.busy, j.cancel = true, cancel
	j.mu.Unlock()
	defer func() {
		cancel()
		j.mu.Lock()
		j.busy, j.cancel = false, nil
		j.mu.Unlock()
	}()

	base := map[string]any{"kind": kind, "device": device, "image": filepath.Base(image)}
	terminal := false
	defer func() {
		if !terminal {
			e := map[string]any{"error": "The operation could not finish. The drive may be incomplete.", "running": false}
			for k, v := range base {
				e[k] = v
			}
			j.emit(e)
		}
	}()
	j.emit(map[string]any{"kind": kind, "device": device, "image": filepath.Base(image), "phase": "authorize", "running": true})
	cmd := exec.CommandContext(ctx, "pkexec", append([]string{self, "image-root"}, helperArgs...)...)
	control, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	defer control.Close()
	// The unprivileged daemon cannot signal a root process. The helper
	// watches stdin for cancellation or EOF (including a daemon crash).
	cmd.Cancel = func() error {
		// Before pkexec elevates, stop its authorization prompt directly.
		// After elevation EPERM is expected; stdin is the control channel.
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_, err := io.WriteString(control, "cancel\n")
		control.Close()
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var errTail bytesTail
	cmd.Stderr = &errTail
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var sha string
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var e map[string]any
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		for k, v := range base {
			e[k] = v
		}
		e["running"] = true
		if s, ok := e["sha256"].(string); ok {
			sha = s
		}
		j.emit(e)
	}
	scanErr := sc.Err()
	if scanErr != nil {
		cancel()
		control.Close()
	}
	if werr := cmd.Wait(); werr != nil || scanErr != nil {
		msg := friendlyRoot(werr, &errTail)
		if ctx.Err() != nil {
			msg = "Cancelled. The drive may be incomplete; rewrite it before use."
		}
		ev := map[string]any{"error": msg, "running": false}
		for k, v := range base {
			ev[k] = v
		}
		j.emit(ev)
		terminal = true
		return nil, errors.New(msg)
	}
	done := map[string]any{"complete": true, "sha256": sha, "running": false}
	for k, v := range base {
		done[k] = v
	}
	j.emit(done)
	terminal = true
	return map[string]any{"sha256": sha}, nil
}

func friendlyRoot(err error, tail *bytesTail) string {
	var ex *exec.ExitError
	if errors.As(err, &ex) && (ex.ExitCode() == 126 || ex.ExitCode() == 127) {
		return "not allowed (wrong password, or cancelled)"
	}
	return "it didn't finish" + tail.suffix()
}

// eject unmounts the drive's partitions and powers it off so it can be pulled.
func (j *imageJob) eject(r server.Request) (any, error) {
	if !j.gate.TryLock() {
		return nil, errors.New("a drive operation is already running")
	}
	defer j.gate.Unlock()
	var a struct {
		Device string `json:"device"`
	}
	json.Unmarshal(r.Args, &a)
	if _, _, err := imager.Identity("/sys", a.Device); err != nil {
		return nil, errors.New("not a drive")
	}
	out, _ := lsblkJSON(true, "PATH,NAME,TYPE,PKNAME,MOUNTPOINT")
	disk := imager.DiskOf(a.Device)
	var parts struct {
		Blockdevices []struct {
			Path       string  `json:"path"`
			Type       string  `json:"type"`
			Pkname     *string `json:"pkname"`
			Mountpoint *string `json:"mountpoint"`
		} `json:"blockdevices"`
	}
	json.Unmarshal([]byte(out), &parts)
	for _, p := range parts.Blockdevices {
		if p.Type == "part" && p.Pkname != nil && *p.Pkname == disk && p.Mountpoint != nil {
			if err := exec.Command("udisksctl", "unmount", "-b", p.Path).Run(); err != nil {
				return nil, errors.New("drive is busy; close its files and try ejecting again")
			}
		}
	}
	if err := exec.Command("udisksctl", "power-off", "-b", "/dev/"+disk).Run(); err != nil {
		return nil, errors.New("couldn't safely eject the drive; close its files and try again")
	}
	return nil, nil
}

// ---- Ventoy (user side: the stick is mounted by udisks, owned by the user) --

func (j *imageJob) ventoyDisk(device string) (string, error) {
	if _, _, err := imager.Identity("/sys", device); err != nil {
		return "", errors.New("not a drive")
	}
	return imager.DiskOf(device), nil
}

// ventoyMount finds the Ventoy data partition on a disk and mounts it (udisks),
// returning the mount point.
func (j *imageJob) ventoyMount(device string) (part, mount string, err error) {
	disk, err := j.ventoyDisk(device)
	if err != nil {
		return "", "", err
	}
	out, err := lsblkJSON(true, "PATH,NAME,LABEL,FSTYPE,TYPE,PKNAME,MOUNTPOINT")
	if err != nil {
		return "", "", err
	}
	part, ok := imager.VentoyData(out, disk)
	if !ok {
		return "", "", errors.New("this drive isn't a Ventoy stick yet")
	}
	// Already mounted?
	if m := mountpointOf(out, part); m != "" {
		return part, m, nil
	}
	o, err := exec.Command("udisksctl", "mount", "-b", part).Output()
	if err != nil {
		return "", "", errors.New("couldn't open the Ventoy stick")
	}
	// "Mounted /dev/sdb1 at /run/media/me/Ventoy"
	_ = o
	after, err := lsblkJSON(true, "PATH,NAME,LABEL,FSTYPE,TYPE,PKNAME,MOUNTPOINT")
	if err == nil {
		if mount := mountpointOf(after, part); mount != "" {
			return part, mount, nil
		}
	}
	return "", "", errors.New("couldn't open the Ventoy stick")
}

func mountpointOf(lsblkFlat, part string) string {
	var all struct {
		Blockdevices []struct {
			Path       string  `json:"path"`
			Mountpoint *string `json:"mountpoint"`
		} `json:"blockdevices"`
	}
	if json.Unmarshal([]byte(lsblkFlat), &all) != nil {
		return ""
	}
	for _, d := range all.Blockdevices {
		if d.Path == part && d.Mountpoint != nil {
			return *d.Mountpoint
		}
	}
	return ""
}

func (j *imageJob) ventoyStatus(r server.Request) (any, error) {
	if !j.gate.TryLock() {
		return nil, errors.New("a drive operation is running")
	}
	defer j.gate.Unlock()
	var a struct {
		Device string `json:"device"`
	}
	json.Unmarshal(r.Args, &a)
	if a.Device == "" {
		return map[string]any{"ventoy": false}, nil
	}
	_, mount, err := j.ventoyMount(a.Device)
	if err != nil {
		return map[string]any{"ventoy": false, "reason": err.Error()}, nil
	}
	dir, err := openVentoyDirectory(a.Device, mount)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	total, free := diskFree(mount)
	return map[string]any{"ventoy": true, "mount": mount, "isos": imager.ISOList(mount), "total": total, "free": free}, nil
}

func (j *imageJob) ventoyAdd(r server.Request) (any, error) {
	if !j.gate.TryLock() {
		return nil, errors.New("a drive operation is already running")
	}
	defer j.gate.Unlock()
	var a struct{ Device, Image string }
	json.Unmarshal(r.Args, &a)
	if a.Image == "" {
		return nil, errors.New("choose an ISO")
	}
	var err error
	a.Image, err = localImagePath(a.Image)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(a.Image)
	if err := imager.SafeISOName(name); err != nil {
		return nil, err
	}
	_, mount, err := j.ventoyMount(a.Device)
	if err != nil {
		return nil, err
	}
	dir, err := openVentoyDirectory(a.Device, mount)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	j.mu.Lock()
	if j.busy {
		j.mu.Unlock()
		return nil, errors.New("a drive is already busy")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.busy, j.cancel = true, cancel
	j.mu.Unlock()
	defer func() { cancel(); j.mu.Lock(); j.busy, j.cancel = false, nil; j.mu.Unlock() }()

	dst := fmt.Sprintf("/proc/self/fd/%d/%s", dir.Fd(), name)
	base := map[string]any{"kind": "ventoy-add", "device": a.Device, "image": name}
	if err := copyWithProgress(ctx, a.Image, dst, func(done, total uint64) {
		e := map[string]any{"phase": "copy", "done": done, "total": total, "running": true}
		for k, v := range base {
			e[k] = v
		}
		j.emit(e)
	}); err != nil {
		e := map[string]any{"kind": "ventoy-add", "error": err.Error(), "running": false}
		j.emit(e)
		return nil, err
	}
	done := map[string]any{"complete": true, "running": false}
	for k, v := range base {
		done[k] = v
	}
	j.emit(done)
	return nil, nil
}

func (j *imageJob) ventoyRemove(r server.Request) (any, error) {
	if !j.gate.TryLock() {
		return nil, errors.New("a drive operation is already running")
	}
	defer j.gate.Unlock()
	var a struct{ Device, Name string }
	json.Unmarshal(r.Args, &a)
	if err := imager.SafeISOName(a.Name); err != nil {
		return nil, err
	}
	_, mount, err := j.ventoyMount(a.Device)
	if err != nil {
		return nil, err
	}
	dir, err := openVentoyDirectory(a.Device, mount)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	var st unix.Stat_t
	if unix.Fstatat(int(dir.Fd()), a.Name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, errors.New("that ISO is no longer a regular file")
	}
	if err := unix.Unlinkat(int(dir.Fd()), a.Name, 0); err != nil {
		return nil, errors.New("couldn't remove that ISO")
	}
	return nil, nil
}

func openVentoyDirectory(device, mount string) (*os.File, error) {
	out, err := lsblkJSON(true, "PATH,NAME,LABEL,FSTYPE,TYPE,PKNAME,MOUNTPOINT")
	if err != nil {
		return nil, err
	}
	part, ok := imager.VentoyData(out, filepath.Base(device))
	if !ok {
		return nil, errors.New("Ventoy drive changed")
	}
	fd, err := unix.Open(mount, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), mount)
	var a, b unix.Stat_t
	if unix.Fstat(fd, &a) != nil || unix.Stat(part, &b) != nil || b.Mode&unix.S_IFMT != unix.S_IFBLK || uint64(a.Dev) != uint64(b.Rdev) {
		f.Close()
		return nil, errors.New("Ventoy mount changed or disconnected")
	}
	return f, nil
}

func (j *imageJob) ventoyInstall(r server.Request) (any, error) {
	var a struct {
		Device string `json:"device"`
		Token  string `json:"token"`
	}
	json.Unmarshal(r.Args, &a)
	if a.Device == "" {
		return nil, errors.New("choose a drive")
	}
	return j.runRoot("ventoy-install", a.Device, "", []string{"ventoy-install", "--device", a.Device, "--token", a.Token})
}

// copyWithProgress streams src to dst, flushing at the end, with cancellation.
func copyWithProgress(ctx context.Context, src, dst string, prog func(done, total uint64)) error {
	in, err := os.Open(src)
	if err != nil {
		return errors.New("that ISO can't be read")
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		if err == nil {
			err = errors.New("choose a nonempty regular ISO file")
		}
		return err
	}
	total := uint64(fi.Size())
	// O_EXCL refuses existing files AND symlinks. Never replace an ISO.
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
	if err != nil {
		return errors.New("couldn't write to the stick (is it full?)")
	}
	defer out.Close()
	success := false
	defer func() {
		if !success {
			os.Remove(dst)
		}
	}()
	buf := make([]byte, 1<<20)
	var done uint64
	last := time.Now()
	prog(0, total)
	for done < total {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := io.ReadFull(in, buf[:min(uint64(len(buf)), total-done)])
		if n > 0 {
			if written, werr := out.Write(buf[:n]); werr != nil || written != n {
				return errors.New("the stick ran out of room")
			}
			done += uint64(n)
			if time.Since(last) > 250*time.Millisecond {
				prog(done, total)
				last = time.Now()
			}
		}
		if rerr != nil {
			return rerr
		}
	}
	prog(total, total)
	if err := out.Sync(); err != nil {
		return err
	}
	success = true
	return nil
}

func diskFree(path string) (total, free uint64) {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil {
		return 0, 0
	}
	return s.Blocks * uint64(s.Bsize), s.Bavail * uint64(s.Bsize)
}

// ---- the root helper (pkexec whiterosed image-root ...) --------------------

func cmdImageRoot(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "whiterosed image-root: write|ventoy-install")
		return 2
	}
	if args[0] == "source" {
		if len(args) != 2 {
			return 2
		}
		if err := imageSource(args[1], stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(stderr, "whiterosed image-root: run through pkexec (it writes to a drive)")
		return 2
	}
	lock, err := unix.Open("/run/lock/whiterose-imager.lock", unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer unix.Close(lock)
	var lockStat unix.Stat_t
	if unix.Fstat(lock, &lockStat) != nil || lockStat.Uid != 0 || lockStat.Mode&unix.S_IFMT != unix.S_IFREG {
		fmt.Fprintln(stderr, "unsafe writer lock")
		return 1
	}
	if unix.Flock(lock, unix.LOCK_EX|unix.LOCK_NB) != nil {
		fmt.Fprintln(stderr, "another disk writer is running")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	// Cancellation channel survives pkexec's privilege change. EOF also stops
	// work if the daemon exits. Never accept production safety overrides.
	go func() { var b [1]byte; _, _ = os.Stdin.Read(b[:]); stop() }()
	sub := args[0]
	fs := flag.NewFlagSet("image-root", flag.ContinueOnError)
	device := fs.String("device", "", "target whole disk, e.g. /dev/sdb")
	image := fs.String("image", "", "image file to write")
	token := fs.String("token", "", "confirmed kernel disk identity")
	fs.SetOutput(stderr)
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		return 2
	}
	enc := json.NewEncoder(stdout)
	switch sub {
	case "write":
		// Read the source in a fresh child after dropping ALL root credentials.
		uid, err := strconv.ParseUint(os.Getenv("PKEXEC_UID"), 10, 32)
		if err != nil || uid == 0 {
			fmt.Fprintln(stderr, "missing invoking user")
			return 1
		}
		u, err := user.LookupId(strconv.FormatUint(uid, 10))
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		gid, err := strconv.ParseUint(u.Gid, 10, 32)
		if err != nil {
			return 1
		}
		groups, err := u.GroupIds()
		if err != nil {
			return 1
		}
		gids := []uint32{}
		for _, g := range groups {
			n, e := strconv.ParseUint(g, 10, 32)
			if e != nil {
				return 1
			}
			gids = append(gids, uint32(n))
		}
		self, err := os.Executable()
		if err != nil {
			return 1
		}
		source := exec.CommandContext(ctx, self, "image-root", "source", *image)
		source.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: gids}}
		source.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
		source.Stderr = stderr
		input, err := source.StdoutPipe()
		if err != nil {
			return 1
		}
		if err = source.Start(); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer func() {
			input.Close()
			if source.ProcessState == nil {
				source.Process.Kill()
				source.Wait()
			}
		}()
		var total uint64
		if err = binary.Read(input, binary.BigEndian, &total); err != nil || total == 0 {
			fmt.Fprintln(stderr, "could not read image")
			return 1
		}
		target, err := imager.OpenTarget(*device, *token, total)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer target.Close()
		sha, err := imager.WriteStream(ctx, target, input, total, func(p imager.Progress) {
			_ = enc.Encode(map[string]any{"phase": p.Phase, "done": p.Done, "total": p.Total})
		})
		if err == nil {
			err = source.Wait()
		}
		if err == nil {
			err = imager.RereadPartitions(target)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		_ = enc.Encode(map[string]any{"sha256": sha})
		return 0
	case "ventoy-install":
		if err := installVentoy(ctx, *device, *token, func(e map[string]any) { _ = enc.Encode(e) }); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	default:
		fmt.Fprintln(stderr, "whiterosed image-root: unknown command", sub)
		return 2
	}
}

// installVentoy downloads the pinned Ventoy release (checked against its
// SHA-256), unpacks it and runs Ventoy2Disk.sh to install it on device.
func installVentoy(ctx context.Context, device, token string, emit func(map[string]any)) error {
	dir, err := os.MkdirTemp("/var/tmp", "whiterose-ventoy")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	emit(map[string]any{"phase": "download", "done": 0, "total": 0})
	tarball, err := cachedVentoy(ctx)
	if err != nil {
		return err
	}
	// Revalidate AFTER downloading, not just before an authorization prompt.
	target, err := imager.OpenTarget(device, token, 0)
	if err != nil {
		return err
	}
	defer target.Close()
	_, size, err := imager.Identity("/sys", device)
	if err != nil {
		return err
	}
	emit(map[string]any{"phase": "install", "done": 0, "total": 0})
	if err := exec.CommandContext(ctx, "tar", "--no-same-owner", "-xzf", tarball, "-C", dir).Run(); err != nil {
		return errors.New("couldn't unpack Ventoy")
	}
	script, err := filepath.Glob(filepath.Join(dir, "ventoy-*", "Ventoy2Disk.sh"))
	if err != nil || len(script) == 0 {
		return errors.New("the Ventoy release looks wrong")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Never let the upstream shell repeatedly reopen a reusable USB name.
	// Install to a private sparse file/loop, then copy its allocated ranges
	// through our validated, exclusive descriptor.
	staged, err := os.OpenFile(filepath.Join(dir, "disk.img"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer staged.Close()
	if size > uint64(^uint64(0)>>1) {
		return errors.New("drive too large")
	}
	if err = staged.Truncate(int64(size)); err != nil {
		return err
	}
	loopOut, err := exec.CommandContext(ctx, "losetup", "--find", "--show", "--partscan", staged.Name()).Output()
	if err != nil {
		return errors.New("could not create a private Ventoy loop device")
	}
	loop := strings.TrimSpace(string(loopOut))
	if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(loop) {
		return errors.New("invalid loop device")
	}
	defer exec.Command("losetup", "--detach", loop).Run()
	cmd := exec.CommandContext(ctx, "sh", script[0], "-i", "-g", loop)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.Stdin = strings.NewReader("y\ny\n")
	cmd.Dir = filepath.Dir(script[0])
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Ventoy install failed: %s", lastLine(out))
	}
	if err = staged.Sync(); err != nil {
		return err
	}
	if err = imager.CopyExtents(ctx, target, staged, func(p imager.Progress) { emit(map[string]any{"phase": p.Phase, "done": p.Done, "total": p.Total}) }); err != nil {
		return err
	}
	return imager.RereadPartitions(target)
}

// Cache only a checksum-verified archive in a root-owned, private directory.
// Never execute an archive from the user's cache as root.
func cachedVentoy(ctx context.Context) (string, error) {
	rel := imager.Ventoy()
	const cache = "/var/cache/whiterose-imager"
	if err := os.Mkdir(cache, 0700); err != nil && !os.IsExist(err) {
		return "", err
	}
	var st unix.Stat_t
	if unix.Lstat(cache, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Uid != 0 || st.Mode&0077 != 0 {
		return "", errors.New("unsafe Ventoy cache directory")
	}
	path := filepath.Join(cache, "ventoy-"+rel.Version+"-linux.tar.gz")
	valid := func() bool {
		var st unix.Stat_t
		if unix.Lstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != 0 || st.Size > 64<<20 {
			return false
		}
		f, err := os.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		h := sha256.New()
		_, err = io.Copy(h, f)
		return err == nil && hex.EncodeToString(h.Sum(nil)) == rel.SHA256
	}
	if valid() {
		return path, nil
	}
	tmp, err := os.CreateTemp(cache, "download-")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	tmp.Close()
	defer os.Remove(name)
	if err := download(ctx, rel.URL, name, rel.SHA256); err != nil {
		return "", err
	}
	if err := os.Rename(name, path); err != nil {
		return "", err
	}
	return path, nil
}

func download(ctx context.Context, url, dst, wantSHA string) error {
	cmd := exec.CommandContext(ctx, "curl", "-fsSL", "--proto", "=https", "--proto-redir", "=https", "--connect-timeout", "20", "--max-time", "300", "--max-filesize", "67108864", "-o", dst, url)
	if err := cmd.Run(); err != nil {
		return errors.New("couldn't download Ventoy")
	}
	f, err := os.Open(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != wantSHA {
		return errors.New("the downloaded Ventoy didn't match its checksum; not installing")
	}
	return nil
}

func lastLine(b []byte) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return lines[len(lines)-1]
}
