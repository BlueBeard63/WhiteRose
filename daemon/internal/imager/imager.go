// Package imager writes disk images to removable USB drives and manages
// Ventoy sticks. The privileged half runs as `whiterosed image-root` through
// pkexec (cmd/whiterosed/image.go); this package holds the logic that can be
// tested without root: which drives may be offered, the hard safety gate that
// refuses anything but a removable whole disk, and the streaming write + read
// back SHA-256 verification.
package imager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Disk is a whole removable drive offered as a write target.
type Disk struct {
	Device    string `json:"device"` // /dev/sdb (a whole disk, never a partition)
	Name      string `json:"name"`   // human label: vendor + model, else a size
	Size      uint64 `json:"size"`
	Removable bool   `json:"removable"`
	Token     string `json:"token"` // device number + kernel disk sequence + capacity
}

type lsblkDev struct {
	Path    string  `json:"path"`
	Name    string  `json:"name"`
	Model   *string `json:"model"`
	Vendor  *string `json:"vendor"`
	Size    uint64  `json:"size"`
	RM      bool    `json:"rm"`
	Hotplug bool    `json:"hotplug"`
	Type    string  `json:"type"`
}

// Drives parses `lsblk -J -b -d -o PATH,NAME,MODEL,VENDOR,SIZE,RM,HOTPLUG,TYPE`
// into the removable whole disks worth offering. The disk backing the running
// system (rootDisk, e.g. "nvme0n1") is never offered, even if it looks
// removable.
func Drives(lsblkJSON, rootDisk string) []Disk {
	var all struct {
		Blockdevices []lsblkDev `json:"blockdevices"`
	}
	if json.Unmarshal([]byte(lsblkJSON), &all) != nil {
		return nil
	}
	out := []Disk{}
	for _, d := range all.Blockdevices {
		if d.Type != "disk" || !d.RM || d.Size == 0 {
			continue
		}
		if d.Name == rootDisk {
			continue
		}
		out = append(out, Disk{
			Device:    d.Path,
			Name:      driveName(d),
			Size:      d.Size,
			Removable: d.RM,
		})
	}
	return out
}

func driveName(d lsblkDev) string {
	clean := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	name := strings.TrimSpace(clean(d.Vendor) + " " + clean(d.Model))
	if name == "" {
		name = fmt.Sprintf("%.0f GB drive", float64(d.Size)/1e9)
	}
	return name
}

var nameRE = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

// DiskOf is the whole-disk name a partition path belongs to:
// "/dev/sda1"→"sda", "/dev/nvme0n1p2"→"nvme0n1", "/dev/mmcblk0p1"→"mmcblk0".
// A path that is already a whole disk is returned unchanged.
var (
	reDiskPart  = regexp.MustCompile(`^(.*\d)p\d+$`) // nvme0n1p2, mmcblk0p1
	reWholeNum  = regexp.MustCompile(`^(nvme\d+n\d+|mmcblk\d+|loop\d+|sr\d+|nbd\d+|dm-\d+|md\d+)$`)
	reLetterNum = regexp.MustCompile(`^([a-zA-Z]+)\d+$`) // sda1, vdb3
)

func DiskOf(devPath string) string {
	name := strings.TrimPrefix(devPath, "/dev/")
	// nvme/mmcblk/loop partitions are <disk>p<N>.
	if m := reDiskPart.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	// Whole disks whose own name ends in a digit are never partitions.
	if reWholeNum.MatchString(name) {
		return name
	}
	// sd/hd/vd style: trailing digits are the partition number.
	if m := reLetterNum.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

// RootDisk is the whole disk backing the given mount point ("/" for the
// system), from /proc/self/mountinfo. "" if it can't be told.
func RootDisk(mountinfo, mount string) string {
	for _, line := range strings.Split(mountinfo, "\n") {
		f := strings.Split(line, " ")
		if len(f) < 10 || f[4] != mount {
			continue
		}
		dash := -1
		for i, x := range f {
			if x == "-" {
				dash = i
				break
			}
		}
		if dash < 0 || dash+2 >= len(f) {
			continue
		}
		src := f[dash+2]
		if strings.HasPrefix(src, "/dev/") {
			return DiskOf(src)
		}
	}
	return ""
}

// systemMounts are mounts whose disk must never be written over.
var systemMounts = []string{"/", "/boot", "/boot/efi", "/usr", "/var", "/home"}

// SafeTarget is the hard gate the root helper runs before writing: device must
// be a removable whole disk that exists, is not the system disk, and has no
// partition mounted at a system path. sysfs is "/sys" (a fixture in tests).
func SafeTarget(sysfs, mountinfo, device string) error {
	name := strings.TrimPrefix(device, "/dev/")
	if device != "/dev/"+name || !nameRE.MatchString(name) {
		return errors.New("not a drive")
	}
	// A whole disk is a directory directly under /sys/block; a partition is
	// not, so this also refuses "/dev/sdb1".
	if fi, err := os.Stat(filepath.Join(sysfs, "block", name)); err != nil || !fi.IsDir() {
		return errors.New("not a whole disk")
	}
	rm, err := os.ReadFile(filepath.Join(sysfs, "block", name, "removable"))
	if err != nil || strings.TrimSpace(string(rm)) != "1" {
		return errors.New("not a removable drive")
	}
	if RootDisk(mountinfo, "/") == name {
		return errors.New("that's the system disk")
	}
	// No mounted target is writable, including ordinary USB filesystems.
	for _, line := range strings.Split(mountinfo, "\n") {
		f := strings.Split(line, " ")
		if len(f) < 10 {
			continue
		}
		dash := -1
		for i, x := range f {
			if x == "-" {
				dash = i
				break
			}
		}
		if dash < 0 || dash+2 >= len(f) {
			continue
		}
		src := f[dash+2]
		if strings.HasPrefix(src, "/dev/") && DiskOf(src) == name {
			return errors.New("that drive is mounted; unmount it in Files before writing")
		}
	}
	return nil
}

// Progress is one step of a write or verify, streamed to the UI.
type Progress struct {
	Phase string `json:"phase"` // "write" | "verify"
	Done  uint64 `json:"done"`
	Total uint64 `json:"total"`
}

const chunk = 1 << 20 // 1 MiB

// Write copies the image at src onto device, flushes it, then reads the device
// back and checks its SHA-256 against the source. device and src are plain
// paths (a block device in production, temp files in tests). It returns the
// verified SHA-256 as hex. progress may be nil.
func Write(ctx context.Context, device, src string, progress func(Progress)) (string, error) {
	emit := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return "", err
	}
	total := uint64(info.Size())
	if total == 0 {
		return "", errors.New("the image is empty")
	}
	out, err := os.OpenFile(device, os.O_RDWR, 0)
	if err != nil {
		return "", err
	}
	defer out.Close()

	return WriteStream(ctx, out, in, total, emit)
}

// WriteStream uses one already-validated, held target descriptor for both
// writing and read-back. No device path is reopened after destructive I/O.
func WriteStream(ctx context.Context, out *os.File, in io.Reader, total uint64, progress func(Progress)) (string, error) {
	if total == 0 {
		return "", errors.New("the image is empty")
	}
	emit := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	h := sha256.New()
	buf := make([]byte, chunk)
	var done uint64
	last := time.Now()
	emit(Progress{Phase: "write", Done: 0, Total: total})
	for done < total {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, rerr := io.ReadFull(in, buf[:min(uint64(len(buf)), total-done)])
		if n > 0 {
			if written, werr := out.Write(buf[:n]); werr != nil {
				return "", werr
			} else if written != n {
				return "", io.ErrShortWrite
			}
			h.Write(buf[:n])
			done += uint64(n)
			if time.Since(last) > 250*time.Millisecond {
				emit(Progress{Phase: "write", Done: done, Total: total})
				last = time.Now()
			}
		}
		if rerr != nil {
			return "", rerr
		}
	}
	emit(Progress{Phase: "write", Done: total, Total: total})
	if err := out.Sync(); err != nil {
		return "", err
	}
	want := hex.EncodeToString(h.Sum(nil))

	got, err := verify(ctx, out, total, emit)
	if err != nil {
		return "", err
	}
	if got != want {
		return "", errors.New("verification failed: the drive doesn't match the image")
	}
	return want, nil
}

// verify re-reads total bytes from device (dropping its cached pages first, so
// this reads the drive, not memory) and returns their SHA-256.
func verify(ctx context.Context, f *os.File, total uint64, emit func(Progress)) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	dropCache(f)
	h := sha256.New()
	buf := make([]byte, chunk)
	var done uint64
	last := time.Now()
	emit(Progress{Phase: "verify", Done: 0, Total: total})
	for done < total {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		want := total - done
		if want > uint64(len(buf)) {
			want = uint64(len(buf))
		}
		n, err := io.ReadFull(f, buf[:want])
		if n > 0 {
			h.Write(buf[:n])
			done += uint64(n)
			if time.Since(last) > 250*time.Millisecond {
				emit(Progress{Phase: "verify", Done: done, Total: total})
				last = time.Now()
			}
		}
		if err != nil {
			return "", errors.New("couldn't read the drive back to verify it")
		}
	}
	emit(Progress{Phase: "verify", Done: total, Total: total})
	return hex.EncodeToString(h.Sum(nil)), nil
}
