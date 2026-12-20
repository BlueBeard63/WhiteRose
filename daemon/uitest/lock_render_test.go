//go:build uitest

package uitest_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"whiterose/daemon/internal/uitest"
)

// A private Qt window exercises the layout with an enrolled key (including
// the PIN and error states) and captures rendered pixels, without authenticating
// or relaxing the compositor's lock-screen capture restrictions.
func TestLockRenderingKeepsWallpaperAndAuthenticationRows(t *testing.T) {
	repo, err := uitest.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	config := filepath.Join(tmp, "shell")
	if err := os.CopyFS(config, os.DirFS(filepath.Join(repo, "shell"))); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(config, "LockRendering.qml")
	if err := os.Rename(filepath.Join(config, "tests", "LockRendering.qml"), fixture); err != nil {
		t.Fatal(err)
	}
	input, output := filepath.Join(tmp, "wallpaper.png"), filepath.Join(tmp, "render.png")
	img := image.NewRGBA(image.Rect(0, 0, 200, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 16, G: 48, B: 240, A: 255})
		}
	}
	var wallpaper bytes.Buffer
	if err := png.Encode(&wallpaper, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, wallpaper.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	// Keep the QuickShell instance's Unix socket path below 108 bytes.
	runtime, err := os.MkdirTemp("", "wr-lock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(runtime) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "qs", "-p", fixture)
	cmd.Env = append(os.Environ(),
		"HOME="+tmp, "XDG_CONFIG_HOME="+tmp, "XDG_DATA_HOME="+tmp, "XDG_CACHE_HOME="+tmp,
		"XDG_STATE_HOME="+tmp, "XDG_RUNTIME_DIR="+runtime, "DBUS_SESSION_BUS_ADDRESS=unix:path="+filepath.Join(tmp, "no-bus"),
		"WAYLAND_DISPLAY=", "WHITEROSE_SOCKET=", "QT_QPA_PLATFORM=offscreen", "QT_QUICK_BACKEND=software", "QT_SCALE_FACTOR=1",
		"WR_TEST_WALLPAPER="+input, "WR_TEST_RENDER="+output)
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("Lock rendering fixture passed")) {
		t.Fatalf("lock rendering fixture: %v\n%s", err, out)
	}
	f, err := os.Open(output)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	frame, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// The wallpaper is blue, unlike the default gradient or plain lock
	// background. Its dimmed corner must still show the selected image.
	r, _, b, _ := frame.At(16, 16).RGBA()
	if b>>8 < 60 || b <= 2*r {
		t.Fatalf("lock wallpaper did not render: corner is %v", frame.At(16, 16))
	}
}
