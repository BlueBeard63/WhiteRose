// Package privateoutput creates new, owner-only diagnostic output directories.
package privateoutput

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func owned(info os.FileInfo, forbidden os.FileMode) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Getuid()) && info.Mode().Perm()&forbidden == 0
}

// Create never reuses, chmods or removes an existing output path. Holding the
// returned Root keeps later writes anchored even if an ancestor is renamed.
func Create(path string) (*os.Root, error) {
	path = filepath.Clean(path)
	name := filepath.Base(path)
	if path == "." || name == ".." || name == string(filepath.Separator) {
		return nil, errors.New("diagnostic output must name a new directory")
	}
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	info, err := parent.Stat(".")
	if err != nil {
		return nil, err
	}
	if !owned(info, 0o022) {
		return nil, errors.New("diagnostic parent must belong to this user and not be group/world writable")
	}
	if err := parent.Mkdir(name, 0o700); err != nil {
		return nil, err
	}
	return parent.OpenRoot(name)
}

// Open reads an existing owner-only diagnostic directory, never a shared one.
func Open(path string) (*os.Root, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !owned(info, 0o077) {
		root.Close()
		return nil, errors.New("diagnostic directory must belong to this user and be owner-only")
	}
	return root, nil
}
