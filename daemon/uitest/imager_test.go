//go:build uitest

package uitest_test

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"whiterose/daemon/internal/uitest"
)

func imagerBinary(s *uitest.Session) string {
	if path := os.Getenv("WR_UITEST_IMAGER"); path != "" {
		return path
	}
	return filepath.Join(s.Repo, "apps/target/debug/whiterose-imager")
}

// imagerFixture is one lsblk JSON pointing the imager at made-up drives: an
// internal NVMe (never offered) and two removable USB sticks.
func imagerFixture(t *testing.T) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lsblk.json")
	json := `{"blockdevices":[
 {"path":"/dev/nvme0n1","name":"nvme0n1","model":"Samsung SSD 990","vendor":null,"size":1000204886016,"rm":false,"hotplug":false,"type":"disk"},
 {"path":"/dev/sdb","name":"sdb","model":"Ultra USB 3.0","vendor":"SanDisk ","size":32010928128,"rm":true,"hotplug":true,"type":"disk"},
 {"path":"/dev/sdc","name":"sdc","model":"DataTraveler","vendor":"Kingston","size":16000000000,"rm":true,"hotplug":true,"type":"disk"}
]}`
	if err := os.WriteFile(path, []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}
	sys := t.TempDir()
	for _, d := range []struct {
		name, dev string
		size      uint64
	}{{"sdb", "8:16", 32010928128}, {"sdc", "8:32", 16000000000}} {
		dir := filepath.Join(sys, "block", d.name)
		os.MkdirAll(dir, 0755)
		for key, value := range map[string]string{"dev": d.dev, "diskseq": "123", "size": fmt.Sprint(d.size / 512)} {
			os.WriteFile(filepath.Join(dir, key), []byte(value), 0644)
		}
	}
	return map[string]string{"WHITEROSE_IMAGE_LSBLK": path, "WHITEROSE_IMAGE_SYSFS": sys}
}

func imagerShot(t *testing.T, s *uitest.Session, app *uitest.Window, name string) {
	t.Helper()
	out := os.Getenv("WHITEROSE_IMAGER_SHOTS")
	if out == "" {
		return
	}
	time.Sleep(250 * time.Millisecond)
	os.MkdirAll(out, 0755)
	g := app.Geometry()
	img := s.Capture(g[0], g[1], g[2], g[3])
	f, err := os.Create(filepath.Join(out, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestImagerDrivesAndVentoy(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Env: imagerFixture(t)})
	source := filepath.Join(s.Home, "test image.iso")
	os.WriteFile(source, []byte("test image"), 0600)
	s.Launch("whiterose-imager", imagerBinary(s), source)
	app := s.WaitWindow("Disk imager")

	// The two removable drives are offered; the internal disk never is.
	app.WaitFor(uitest.Named("SanDisk Ultra USB 3.0 drive").Role("radio button"))
	app.WaitFor(uitest.Named("Kingston DataTraveler drive").Role("radio button"))
	if _, ok := app.Find(uitest.Named("Samsung SSD 990 drive").Role("radio button")); ok {
		t.Fatal("the internal system disk was offered as a write target")
	}

	// The initial local image (including a space in its name) opens a
	// confirmation, never a privileged write until the user confirms.
	app.Activate(uitest.Named("SanDisk Ultra USB 3.0 drive").Role("radio button"))
	imagerShot(t, s, app, "write")
	app.Click(uitest.Named("Write image…").Role("push button"))
	app.WaitFor(uitest.Named("Write this image to the drive?"))
	imagerShot(t, s, app, "confirm")
	app.Click(uitest.Named("Cancel").Role("push button"))

	// Ventoy tab: a selected non-Ventoy stick offers to install Ventoy.
	app.Click(uitest.Named("Ventoy").Role("radio button"))
	app.Activate(uitest.Named("SanDisk Ultra USB 3.0 drive").Role("radio button"))
	app.WaitFor(uitest.Named("Install Ventoy…").Role("push button"))
	app.Click(uitest.Named("Install Ventoy…").Role("push button"))
	app.WaitFor(uitest.Named("Install Ventoy on this drive?"))
	app.Click(uitest.Named("Cancel").Role("push button"))
	app.Gone(uitest.Named("Install Ventoy on this drive?"))
	g := app.Geometry()
	s.Drag(float64(g[0]+g[2]-2), float64(g[1]+g[3]-2), float64(g[0]+460), float64(g[1]+500))
	app.Click(uitest.Named("Write image").Role("radio button"))
	imagerShot(t, s, app, "narrow")
}
