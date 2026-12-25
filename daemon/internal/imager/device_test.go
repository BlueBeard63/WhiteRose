package imager

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func deviceFixture(t *testing.T) string {
	t.Helper()
	root := fakeSysfs(t, map[string]string{"sdb": "1"})
	for p, body := range map[string]string{"dev": "8:16", "diskseq": "42", "size": "65536", "sdb1/partition": "1", "sdb1/dev": "8:17"} {
		path := filepath.Join(root, "block/sdb", p)
		os.MkdirAll(filepath.Dir(path), 0755)
		os.WriteFile(path, []byte(body), 0644)
	}
	os.MkdirAll(filepath.Join(root, "block/sdb/holders"), 0755)
	os.MkdirAll(filepath.Join(root, "block/sdb/sdb1/holders"), 0755)
	return root
}
func TestKernelIdentityAndUsage(t *testing.T) {
	root := deviceFixture(t)
	id, size, err := Identity(root, "/dev/sdb")
	if err != nil || id != "8:16:42:65536" || size != 32<<20 {
		t.Fatal(id, size, err)
	}
	if _, _, err := Identity(root, "/dev/sdb1"); err == nil {
		t.Fatal("partition identity accepted")
	}
	unmounted := strings.Split(mountinfo, "\n90")[0]
	swap := "Filename\tType\tSize\tUsed\tPriority\n"
	if err := Available(root, unmounted, swap, "/dev/sdb"); err != nil {
		t.Fatal(err)
	}
	alias := "55 1 8:17 / /media/user/USB rw - exfat /dev/disk/by-uuid/ANY rw"
	if Available(root, alias, swap, "/dev/sdb") == nil {
		t.Fatal("mount alias bypassed gate")
	}
	if Available(root, "", swap, "/dev/sdb") == nil {
		t.Fatal("unknown usage accepted")
	}
	os.Mkdir(filepath.Join(root, "block/sdb/sdb1/holders/dm-1"), 0755)
	if Available(root, unmounted, swap, "/dev/sdb") == nil {
		t.Fatal("active encrypted/LVM holder accepted")
	}
	if f, err := OpenTarget(filepath.Join(t.TempDir(), "regular"), id, 1); err == nil {
		f.Close()
		t.Fatal("regular file accepted as production device")
	}
}

func TestSystemDeviceHidden(t *testing.T) {
	root := deviceFixture(t)
	if SystemDevice(root, "", "/dev/sdb") {
		t.Fatal("an idle stick was hidden")
	}
	// A partition backing /home (by device number, so any alias) hides it.
	if !SystemDevice(root, "29 1 8:17 / /home rw - ext4 /dev/mapper/x rw", "/dev/sdb") {
		t.Fatal("a disk holding /home was offered")
	}
	// An active holder (LVM/crypt/RAID) hides it too.
	os.Mkdir(filepath.Join(root, "block/sdb/sdb1/holders/dm-0"), 0o755)
	if !SystemDevice(root, "", "/dev/sdb") {
		t.Fatal("a disk with an active holder was offered")
	}
}

func TestSparseVentoyTransfer(t *testing.T) {
	dir := t.TempDir()
	image, err := os.Create(filepath.Join(dir, "staged"))
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	image.Truncate(16 << 20)
	image.WriteAt([]byte("primary GPT"), 0)
	image.WriteAt([]byte("Ventoy boot"), 8<<20)
	image.WriteAt([]byte("backup GPT"), (16<<20)-512)
	target, err := os.Create(filepath.Join(dir, "target"))
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	target.Truncate(16 << 20)
	count := 0
	if err := CopyExtents(context.Background(), target, image, func(Progress) { count++ }); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 11)
	target.ReadAt(buf, 0)
	if string(buf) != "primary GPT" || count == 0 {
		t.Fatal(string(buf), count)
	}
	target.ReadAt(buf, 8<<20)
	if string(buf) != "Ventoy boot" {
		t.Fatal(string(buf))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if CopyExtents(ctx, target, image, nil) == nil {
		t.Fatal("cancelled extent copy proceeded")
	}
}

func TestProgressDoesNotMeanComplete(t *testing.T) {
	// Regression: a nonzero byte count used to hide the progress overlay.
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	device := filepath.Join(dir, "device")
	os.WriteFile(source, []byte("image"), 0600)
	os.WriteFile(device, nil, 0600)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := Write(ctx, device, source, func(p Progress) {
		if p.Phase == "verify" && p.Done == 0 {
			cancel()
		}
	})
	if err == nil {
		t.Fatal("cancelled verification reported success")
	}
}
