package imager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const lsblkDisks = `{"blockdevices":[
 {"path":"/dev/nvme0n1","name":"nvme0n1","model":"Samsung SSD 990","vendor":null,"size":1000204886016,"rm":false,"hotplug":false,"type":"disk"},
 {"path":"/dev/sdb","name":"sdb","model":"Ultra USB 3.0","vendor":"SanDisk ","size":32010928128,"rm":true,"hotplug":true,"type":"disk"},
 {"path":"/dev/sdc","name":"sdc","model":null,"vendor":null,"size":16000000000,"rm":false,"hotplug":true,"type":"disk"},
 {"path":"/dev/sdd","name":"sdd","model":"Portable SSD","vendor":"Samsung","size":2000000000000,"rm":false,"hotplug":false,"type":"disk"}
]}`

func TestDrivesOffersRemovableWholeDisks(t *testing.T) {
	d := Drives(lsblkDisks, "nvme0n1")
	if len(d) != 1 {
		t.Fatalf("want 1 removable drive, got %d: %+v", len(d), d)
	}
	if d[0].Device != "/dev/sdb" || d[0].Name != "SanDisk Ultra USB 3.0" || d[0].Size != 32010928128 || !d[0].Removable {
		t.Fatalf("sdb parsed wrong: %+v", d[0])
	}
	// Hotplug alone isn't proof of removable media (e.g. a SATA bay).
	// The system disk is never offered, even if it looked removable.
	if got := Drives(lsblkDisks, "sdb"); len(got) != 0 {
		t.Fatalf("root disk not excluded: %+v", got)
	}
}

func TestDiskOf(t *testing.T) {
	cases := map[string]string{
		"/dev/sda1": "sda", "/dev/sdb": "sdb", "/dev/nvme0n1p2": "nvme0n1",
		"/dev/nvme0n1": "nvme0n1", "/dev/mmcblk0p1": "mmcblk0", "/dev/mmcblk0": "mmcblk0",
	}
	for in, want := range cases {
		if got := DiskOf(in); got != want {
			t.Errorf("DiskOf(%q)=%q, want %q", in, got, want)
		}
	}
}

const mountinfo = `29 1 259:2 / / rw,relatime shared:1 - ext4 /dev/nvme0n1p2 rw
30 29 259:1 / /boot/efi rw shared:2 - vfat /dev/nvme0n1p1 rw
90 29 8:1 / /media/me/USB rw shared:3 - vfat /dev/sdb1 rw`

func TestRootDisk(t *testing.T) {
	if got := RootDisk(mountinfo, "/"); got != "nvme0n1" {
		t.Fatalf("RootDisk=%q", got)
	}
}

func fakeSysfs(t *testing.T, disks map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, removable := range disks {
		dir := filepath.Join(root, "block", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "removable"), []byte(removable+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSafeTarget(t *testing.T) {
	sysfs := fakeSysfs(t, map[string]string{"sdb": "1", "sdc": "0", "nvme0n1": "0"})
	unmounted := strings.Split(mountinfo, "\n90")[0]
	if err := SafeTarget(sysfs, unmounted, "/dev/sdb"); err != nil {
		t.Fatalf("sdb should be writable: %v", err)
	}
	if err := SafeTarget(sysfs, mountinfo, "/dev/sdb"); err == nil {
		t.Fatal("mounted USB accepted")
	}
	bad := map[string]string{
		"/dev/sdb1":     "a partition, not a whole disk",
		"/dev/sdc":      "non-removable",
		"/dev/nvme0n1":  "the system disk",
		"/dev/sde":      "a disk that doesn't exist",
		"/dev/sdb; rm":  "a shell-looking name",
		"sdb":           "a bare name without /dev/",
		"/dev/../dev/x": "a traversal",
	}
	for dev, why := range bad {
		if err := SafeTarget(sysfs, mountinfo, dev); err == nil {
			t.Errorf("SafeTarget accepted %s (%s)", dev, why)
		}
	}
	// A removable disk whose partition is mounted at a system path is refused.
	inUse := "29 1 0:1 / /home rw shared:1 - ext4 /dev/sdb1 rw"
	if err := SafeTarget(sysfs, inUse, "/dev/sdb"); err == nil {
		t.Fatal("a drive in use by the system was accepted")
	}
}

func TestWriteAndVerify(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "image.iso")
	data := make([]byte, 5<<20+123) // 5 MiB and a bit, to exercise partial chunks
	rand.New(rand.NewSource(1)).Read(data)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	device := filepath.Join(dir, "device")
	if err := os.WriteFile(device, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var phases []string
	sum, err := Write(context.Background(), device, src, func(p Progress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
		if p.Done > p.Total {
			t.Fatalf("progress past total: %+v", p)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(data)
	if sum != hex.EncodeToString(want[:]) {
		t.Fatal("returned checksum doesn't match the source")
	}
	if got, _ := os.ReadFile(device); len(got) != len(data) {
		t.Fatalf("device holds %d bytes, want %d", len(got), len(data))
	}
	if len(phases) != 2 || phases[0] != "write" || phases[1] != "verify" {
		t.Fatalf("phases = %v", phases)
	}
}

func TestWriteCancelAndEmpty(t *testing.T) {
	dir := t.TempDir()
	device := filepath.Join(dir, "device")
	os.WriteFile(device, nil, 0o644)
	// An empty image is refused.
	empty := filepath.Join(dir, "empty.iso")
	os.WriteFile(empty, nil, 0o644)
	if _, err := Write(context.Background(), device, empty, nil); err == nil {
		t.Fatal("empty image accepted")
	}
	// A cancelled context stops the write.
	src := filepath.Join(dir, "img")
	os.WriteFile(src, make([]byte, 4<<20), 0o644)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Write(ctx, device, src, nil); err == nil {
		t.Fatal("cancel ignored")
	}
}

const lsblkVentoy = `{"blockdevices":[
 {"path":"/dev/sdb","label":null,"fstype":null,"type":"disk","pkname":null},
 {"path":"/dev/sdb1","label":"Ventoy","fstype":"exfat","type":"part","pkname":"sdb"},
 {"path":"/dev/sdb2","label":"VTOYEFI","fstype":"vfat","type":"part","pkname":"sdb"},
 {"path":"/dev/sdc1","label":"Ventoy","fstype":"exfat","type":"part","pkname":"sdc"}
]}`

func TestVentoyDataAndISOs(t *testing.T) {
	if p, ok := VentoyData(lsblkVentoy, "sdb"); !ok || p != "/dev/sdb1" {
		t.Fatalf("Ventoy data partition = %q %v", p, ok)
	}
	if _, ok := VentoyData(lsblkVentoy, "sdd"); ok {
		t.Fatal("a non-Ventoy disk reported Ventoy")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "arch.iso"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(dir, "Ubuntu.ISO"), make([]byte, 2048), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(dir, "sub.iso"), 0o755)
	isos := ISOList(dir)
	if len(isos) != 2 || isos[0].Name != "Ubuntu.ISO" || isos[0].Size != 2048 || isos[1].Name != "arch.iso" {
		t.Fatalf("ISOList = %+v", isos)
	}
	for _, bad := range []string{"", "..", "../x.iso", "a/b.iso", ".hidden.iso", "-rf.iso", "x.txt"} {
		if SafeISOName(bad) == nil {
			t.Errorf("SafeISOName accepted %q", bad)
		}
	}
	if SafeISOName("ubuntu-24.04.iso") != nil {
		t.Fatal("a normal iso name was refused")
	}
}
