package privateoutput

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

type ownerInfo struct {
	os.FileInfo
	uid uint32
}

func (i ownerInfo) Sys() any { return &syscall.Stat_t{Uid: i.uid} }

func TestOwnershipAndPermissionsAreBothRequired(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if !owned(info, 0o077) || owned(ownerInfo{FileInfo: info, uid: uint32(os.Getuid()) + 1}, 0o077) {
		t.Fatal("ownership check accepted another user")
	}
	os.Chmod(path, 0o775)
	info, _ = os.Stat(path)
	if owned(info, 0o022) {
		t.Fatal("accepted a shared-writable parent")
	}
	if _, err := Open(path); err == nil {
		t.Fatal("opened a non-private diagnostic directory")
	}
}

func TestCreateRejectsSharedParentAndReusedPath(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "capture")
	os.Chmod(parent, 0o777)
	if _, err := Create(path); err == nil {
		t.Fatal("created output in a shared-writable parent")
	}
	os.Chmod(parent, 0o700)
	root, err := Create(path)
	if err != nil {
		t.Fatal(err)
	}
	root.Close()
	if _, err := Create(path); err == nil {
		t.Fatal("reused existing output")
	}
	for _, bad := range []string{"", ".", "..", "/"} {
		if _, err := Create(bad); err == nil {
			t.Fatal("accepted invalid output name", bad)
		}
	}
}
