package imager

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// CopyExtents copies the allocated ranges of a freshly formatted sparse disk
// image to an exclusively held target, verifying every copied range. This lets
// upstream Ventoy work ONLY on a private loop device, never a hotplug name.
// Unallocated filesystem space is not a secure erase (nor is Ventoy's install).
func CopyExtents(ctx context.Context, target, image *os.File, emit func(Progress)) error {
	info, err := image.Stat()
	if err != nil {
		return err
	}
	type extent struct{ start, end int64 }
	ranges := []extent{}
	var total uint64
	for off := int64(0); off < info.Size(); {
		start, err := unix.Seek(int(image.Fd()), off, unix.SEEK_DATA)
		if err == unix.ENXIO {
			break
		}
		if err != nil {
			return fmt.Errorf("sparse extent discovery: %w", err)
		}
		end, err := unix.Seek(int(image.Fd()), start, unix.SEEK_HOLE)
		if err != nil {
			return err
		}
		end = min(end, info.Size())
		if end <= start {
			return errors.New("invalid image extent")
		}
		ranges = append(ranges, extent{start, end})
		total += uint64(end - start)
		off = end
	}
	if len(ranges) == 0 {
		return errors.New("Ventoy image has no data")
	}
	if emit == nil {
		emit = func(Progress) {}
	}
	buf := make([]byte, chunk)
	hashes := make([][32]byte, 0, len(ranges))
	var done uint64
	for _, r := range ranges {
		h := sha256.New()
		for off := r.start; off < r.end; {
			if err := ctx.Err(); err != nil {
				return err
			}
			n := int(min(int64(len(buf)), r.end-off))
			if _, err := image.ReadAt(buf[:n], off); err != nil {
				return err
			}
			h.Write(buf[:n])
			w, err := target.WriteAt(buf[:n], off)
			if err != nil {
				return err
			}
			if w != n {
				return io.ErrShortWrite
			}
			off += int64(n)
			done += uint64(n)
			emit(Progress{"write", done, total})
		}
		var hash [32]byte
		copy(hash[:], h.Sum(nil))
		hashes = append(hashes, hash)
	}
	if err := target.Sync(); err != nil {
		return err
	}
	dropCache(target)
	done = 0
	for i, r := range ranges {
		h := sha256.New()
		for off := r.start; off < r.end; {
			if err := ctx.Err(); err != nil {
				return err
			}
			n := int(min(int64(len(buf)), r.end-off))
			if _, err := target.ReadAt(buf[:n], off); err != nil {
				return err
			}
			h.Write(buf[:n])
			off += int64(n)
			done += uint64(n)
			emit(Progress{"verify", done, total})
		}
		var hash [32]byte
		copy(hash[:], h.Sum(nil))
		if hash != hashes[i] {
			return errors.New("Ventoy read-back verification failed")
		}
	}
	return nil
}

func RereadPartitions(target *os.File) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, target.Fd(), unix.BLKRRPART, 0)
	if errno != 0 {
		return fmt.Errorf("written, but partition refresh failed; reconnect the drive: %w", errno)
	}
	return nil
}
