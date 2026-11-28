package imager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Identity is tied to the kernel's disk sequence, not a reusable /dev/sdX name.
// Missing metadata fails closed (older kernels cannot authorize writes).
func Identity(sysfs, device string) (string, uint64, error) {
	name := strings.TrimPrefix(device, "/dev/")
	if device != "/dev/"+name || !nameRE.MatchString(name) {
		return "", 0, errors.New("not a whole disk")
	}
	dir := filepath.Join(sysfs, "block", name)
	read := func(key string) (string, error) {
		b, e := os.ReadFile(filepath.Join(dir, key))
		return strings.TrimSpace(string(b)), e
	}
	dev, e := read("dev")
	if e != nil {
		return "", 0, e
	}
	seq, e := read("diskseq")
	if e != nil {
		return "", 0, errors.New("kernel disk identity unavailable")
	}
	if n, e := strconv.ParseUint(seq, 10, 64); e != nil || n == 0 {
		return "", 0, errors.New("invalid disk identity")
	}
	sectors, e := read("size")
	if e != nil {
		return "", 0, e
	}
	n, e := strconv.ParseUint(sectors, 10, 64)
	if e != nil || n == 0 || n > ^uint64(0)/512 {
		return "", 0, errors.New("invalid drive size")
	}
	return dev + ":" + seq + ":" + sectors, n * 512, nil
}

// SystemDevice also catches physical parents of mapped system filesystems.
// Active holders are hidden altogether: this app does not dismantle storage
// pools or encrypted devices to make them eligible for destruction.
func SystemDevice(sysfs, mountinfo, device string) bool {
	dir := filepath.Join(sysfs, "block", filepath.Base(device))
	dirs := []string{dir}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(p, "partition")); err == nil {
			dirs = append(dirs, p)
		}
	}
	for _, d := range dirs {
		if holders, err := os.ReadDir(filepath.Join(d, "holders")); err == nil && len(holders) > 0 {
			return true
		}
		dev, err := os.ReadFile(filepath.Join(d, "dev"))
		if err != nil {
			continue
		}
		for _, l := range strings.Split(mountinfo, "\n") {
			f := strings.Fields(l)
			if len(f) < 5 || f[2] != strings.TrimSpace(string(dev)) {
				continue
			}
			for _, system := range systemMounts {
				if f[4] == system {
					return true
				}
			}
		}
	}
	return false
}

// Available additionally checks kernel device numbers (aliases and UUID
// mounts), holders such as LVM/crypt/RAID, and swap. Reads must succeed.
func Available(sysfs, mountinfo, swaps, device string) error {
	if strings.TrimSpace(mountinfo) == "" || !strings.HasPrefix(swaps, "Filename") {
		return errors.New("cannot establish drive usage")
	}
	if err := SafeTarget(sysfs, mountinfo, device); err != nil {
		return err
	}
	dir := filepath.Join(sysfs, "block", filepath.Base(device))
	devs := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	dirs := []string{dir}
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "partition")); err == nil {
			dirs = append(dirs, filepath.Join(dir, e.Name()))
		}
	}
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "dev"))
		if err != nil {
			return err
		}
		devs[strings.TrimSpace(string(b))] = true
		holders, err := os.ReadDir(filepath.Join(d, "holders"))
		if err != nil {
			return err
		}
		if len(holders) > 0 {
			return errors.New("drive belongs to an active encrypted, LVM or RAID device")
		}
	}
	for _, l := range strings.Split(mountinfo, "\n") {
		f := strings.Fields(l)
		if len(f) > 4 && devs[f[2]] {
			return errors.New("drive is mounted; unmount it in Files before writing")
		}
	}
	for _, l := range strings.Split(swaps, "\n")[1:] {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		var st unix.Stat_t
		if err := unix.Stat(f[0], &st); err != nil {
			return errors.New("cannot establish swap device")
		}
		dev := uint64(st.Dev)
		if st.Mode&unix.S_IFMT == unix.S_IFBLK {
			dev = uint64(st.Rdev)
		}
		if devs[fmt.Sprintf("%d:%d", unix.Major(dev), unix.Minor(dev))] {
			return errors.New("drive contains active swap")
		}
	}
	return nil
}

// OpenTarget exclusively claims a real block device, checks its device number,
// capacity and kernel disk sequence against the confirmed identity. Symlinks,
// regular files and device replacements cannot become write targets.
func OpenTarget(device, token string, bytes uint64) (*os.File, error) {
	mi, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	swaps, err := os.ReadFile("/proc/swaps")
	if err != nil {
		return nil, err
	}
	if err := Available("/sys", string(mi), string(swaps), device); err != nil {
		return nil, err
	}
	id, size, err := Identity("/sys", device)
	if err != nil || id != token || bytes > size || token == "" {
		return nil, errors.New("drive changed or image is too large; select the drive again")
	}
	fd, err := unix.Open(device, unix.O_RDWR|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot exclusively claim the drive (unmount it first): %w", err)
	}
	f := os.NewFile(uintptr(fd), device)
	fail := func() (*os.File, error) {
		f.Close()
		return nil, errors.New("drive identity changed; refusing to write")
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFBLK {
		return fail()
	}
	expected := strings.Split(token, ":")
	if len(expected) != 4 || expected[0] != strconv.FormatUint(uint64(unix.Major(uint64(st.Rdev))), 10) || expected[1] != strconv.FormatUint(uint64(unix.Minor(uint64(st.Rdev))), 10) {
		return fail()
	}
	seq, err := ioctl64(fd, unix.BLKGETDISKSEQ)
	if err != nil || strconv.FormatUint(seq, 10) != expected[2] {
		return fail()
	}
	actual, err := ioctl64(fd, unix.BLKGETSIZE64)
	if err != nil || actual != size || actual < bytes {
		return fail()
	}
	return f, nil
}

func ioctl64(fd int, request uintptr) (uint64, error) {
	var value uint64
	// Both ioctls write a uint64 to this live, correctly sized pointer.
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(&value)))
	if errno != 0 {
		return 0, errno
	}
	return value, nil
}
