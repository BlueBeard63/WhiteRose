package securitykeys

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const limit = 1 << 20

// The system directory is read-only to users. A single atomic symlink
// exchange publishes state, status and all four PAM mappings together.
type Store struct {
	dir   string
	owner uint32
}

func SystemStore() Store { return Store{dir: Directory, owner: 0} }

var generation = regexp.MustCompile(`^state-[0-9]+$`)

func (s Store) owned(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == s.owner && fi.Mode().Perm()&0022 == 0
}

func (s Store) checkDir(p string) error {
	fi, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() || !s.owned(fi) {
		return fmt.Errorf("%s must be an administrator-owned directory", p)
	}
	return nil
}

func (s Store) current() (string, error) {
	if err := s.checkDir(s.dir); err != nil {
		return "", err
	}
	target, err := os.Readlink(filepath.Join(s.dir, "current"))
	if err != nil {
		return "", err
	}
	if !generation.MatchString(target) {
		return "", errors.New("invalid security key snapshot")
	}
	dir := filepath.Join(s.dir, target)
	return dir, s.checkDir(dir)
}

func (s Store) read(p string, dst any) error {
	fi, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || !s.owned(fi) || fi.Size() > limit {
		return errors.New("invalid security key state file")
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(io.LimitReader(f, limit)).Decode(dst)
}

func (s Store) Status(name string, uid uint32) (Status, error) {
	st := Status{User: name, UID: uid, Enabled: map[string]bool{}}
	if !ValidAccount(name) || uid == 0 {
		return st, errors.New("security keys require a non-root local account")
	}
	// A concurrent publish can remove the previous generation between reads.
	for range 2 {
		dir, err := s.current()
		if err == nil {
			err = s.read(filepath.Join(dir, "status-"+name), &st)
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Status{}, err
		}
		if st.User != name || st.UID != uid {
			return Status{}, errors.New("security key account identity changed; contact your administrator")
		}
		st.Revision = filepath.Base(dir)
		return st, nil
	}
	return st, nil
}

// Locked serializes root changes, including physical verification. Readers
// never need this lock. The check mapping exists only during PAM verification.
func (s Store) Locked(fn func(map[string]Record) error) error {
	if err := os.Mkdir(s.dir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if err := s.checkDir(s.dir); err != nil {
		return err
	}
	fd, err := unix.Open(filepath.Join(s.dir, ".lock"), unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("another security key change is running: %w", err)
	}
	records := map[string]Record{}
	dir, err := s.current()
	if err == nil {
		// An existing but incomplete snapshot is not an empty database.
		err = s.read(filepath.Join(dir, "records"), &records)
		if err != nil || records == nil {
			return errors.New("cannot read existing security key records")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if _, linkErr := os.Lstat(filepath.Join(s.dir, "current")); !errors.Is(linkErr, os.ErrNotExist) {
		return errors.New("security key snapshot is incomplete")
	}
	return fn(records)
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// Verify presents only the chosen key to a separate PAM service. The file is
// root-only and is never referenced by any sign-in or unlock service.
func (s Store) Verify(name, key string, authenticate func() error) error {
	if !ValidAccount(name) || !validKey(key) {
		return errors.New("invalid key verification request")
	}
	path := filepath.Join(s.dir, "verify")
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	defer os.Remove(path)
	if err := writeFile(path, []byte(name+":"+key+"\n"), 0600); err != nil {
		return err
	}
	return authenticate()
}

// Publish must be called inside Locked. Unconfigured surfaces have empty
// mappings, never an option that lets a non-enrolled user pass PAM.
func (s Store) Publish(records map[string]Record) error {
	dir, err := os.MkdirTemp(s.dir, "state-")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(dir)
		}
	}()
	mappings := make(map[string][]string)
	for name, r := range records {
		if !ValidAccount(name) || r.UID == 0 ||
			(r.Primary != "" && !validKey(r.Primary)) || (r.Spare != "" && !validKey(r.Spare)) {
			return errors.New("invalid stored security key record")
		}
		st := Status{User: name, UID: r.UID, Primary: r.Primary != "", Spare: r.Spare != "", Enabled: r.Enabled}
		b, err := json.Marshal(st)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, "status-"+name), b, 0644); err != nil {
			return err
		}
		var keys []string
		for _, key := range []string{r.Primary, r.Spare} {
			if key != "" {
				keys = append(keys, key)
			}
		}
		for surface, enabled := range r.Enabled {
			if !validSurface(surface) || (enabled && len(keys) == 0) {
				return errors.New("invalid stored security key surface")
			}
			if enabled {
				mappings[surface] = append(mappings[surface], name+":"+strings.Join(keys, ":")+"\n")
			}
		}
	}
	for _, surface := range surfaces {
		// Screen PAM runs as the logged-in user; the other services run as
		// root. The screen mapping only contains public FIDO2 credentials.
		mode := os.FileMode(0600)
		if surface == "lock" {
			mode = 0644
		}
		if err := writeFile(filepath.Join(dir, surface), []byte(strings.Join(mappings[surface], "")), mode); err != nil {
			return err
		}
	}
	b, err := json.Marshal(records)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "records"), b, 0600); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0755); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	link := filepath.Join(s.dir, ".next-"+filepath.Base(dir))
	if err := os.Symlink(filepath.Base(dir), link); err != nil {
		return err
	}
	defer os.Remove(link)
	old, _ := s.current()
	if err := os.Rename(link, filepath.Join(s.dir, "current")); err != nil {
		return err
	}
	published = true
	if err := syncDir(s.dir); err != nil {
		return err
	}
	if old != "" {
		_ = os.RemoveAll(old)
	}
	return nil
}
