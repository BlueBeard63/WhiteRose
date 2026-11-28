package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestISOCopyNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.iso")
	dst := filepath.Join(dir, "target.iso")
	os.WriteFile(src, []byte("new image"), 0600)
	os.WriteFile(dst, []byte("existing image"), 0600)
	progress := func(uint64, uint64) {}
	if copyWithProgress(context.Background(), src, dst, progress) == nil {
		t.Fatal("existing ISO overwritten")
	}
	b, _ := os.ReadFile(dst)
	if string(b) != "existing image" {
		t.Fatal("existing data changed")
	}
	os.Remove(dst)
	outside := filepath.Join(dir, "outside")
	os.WriteFile(outside, []byte("private"), 0600)
	os.Symlink(outside, dst)
	if copyWithProgress(context.Background(), src, dst, progress) == nil {
		t.Fatal("symlink followed")
	}
	b, _ = os.ReadFile(outside)
	if string(b) != "private" {
		t.Fatal("symlink target changed")
	}
	os.Remove(dst)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if copyWithProgress(ctx, src, dst, progress) == nil {
		t.Fatal("cancellation ignored")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("partial ISO retained")
	}
	if err := copyWithProgress(context.Background(), src, dst, progress); err != nil {
		t.Fatal(err)
	}
}

func TestImageLocalPaths(t *testing.T) {
	for _, raw := range []string{"https://host/image.iso", "file://remote/image.iso", "relative.iso", "file:///image.iso?x=y"} {
		if _, err := localImagePath(raw); err == nil {
			t.Fatal("nonlocal path accepted", raw)
		}
	}
	for raw, want := range map[string]string{"file:///home/me/USB%20image.iso": "/home/me/USB image.iso", "/home/me/image.iso": "/home/me/image.iso"} {
		if got, err := localImagePath(raw); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}
