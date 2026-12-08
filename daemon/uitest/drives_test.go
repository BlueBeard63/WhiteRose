//go:build uitest

package uitest_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"whiterose/daemon/internal/uitest"
)

// Fake command-line tools only: this never mounts or unmounts a real drive.
func TestMountDriveOnlyOpensTheRequestingTab(t *testing.T) {
	fixture := t.TempDir()
	bin := filepath.Join(fixture, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	scripts := map[string]string{
		"lsblk": `#!/bin/sh
printf '%s\n' '{"blockdevices":[{"path":"/dev/whiterose-test","label":"Fixture USB","size":1000000000,"fstype":"vfat","mountpoint":null,"rm":true,"hotplug":true,"type":"part","pkname":"whiterose"}]}'
`,
		"udisksctl": `#!/bin/sh
[ "$1" = mount ] || exit 1
touch "$WR_DRIVE_FIXTURE/started"
while [ ! -f "$WR_DRIVE_FIXTURE/finish" ]; do sleep 0.05; done
printf 'Mounted /dev/whiterose-test at %s/USB\n' "$HOME"
`,
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := uitest.Start(t, uitest.Options{
		Settings: map[string]any{"windows.layout": "dwindle"},
		Env: map[string]string{
			"PATH":             bin + ":" + os.Getenv("PATH"),
			"WR_DRIVE_FIXTURE": fixture,
		},
	})
	for _, name := range []string{"Source", "Other", "NewTab", "USB"} {
		if err := os.Mkdir(filepath.Join(s.Home, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Restore two windows in ONE process, so they share Ops. Seed distinct
	// titles/tabs instead of racing keyboard input against window startup.
	tab := func(name string) map[string]any {
		return map[string]any{"path": filepath.Join(s.Home, name)}
	}
	session, err := json.Marshal(map[string]any{"windows": []map[string]any{
		{"tabs": []map[string]any{tab("Source"), tab("NewTab")}, "current": 0},
		{"tabs": []map[string]any{tab("Other")}, "current": 0},
	}})
	if err != nil {
		t.Fatal(err)
	}
	sessionDir := filepath.Join(s.Home, ".local/state/whiterose/files")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "session.json"), session, 0o600); err != nil {
		t.Fatal(err)
	}
	source := s.Open(filesBinary(s), "Source - Files")
	other := s.WaitWindow("Other - Files")
	// Windows can appear before the compositor connects to whiterosed and
	// applies windows.layout. Until then they float on top of one another:
	// a click aimed at Source can hit Other instead. Wait for the layout,
	// not just the two window titles (or a fixed startup delay).
	var a, b [4]int
	if !uitest.WaitUntil(func() bool {
		a, b = source.Geometry(), other.Geometry()
		apart := a[0]+a[2] <= b[0] || b[0]+b[2] <= a[0]
		return apart && a[2] > 0 && b[2] > 0 && a[1] == b[1] && a[3] == b[3]
	}) {
		t.Fatalf("restored windows did not tile side by side: Source %v, Other %v", a, b)
	}
	clicked := source.Click(uitest.Named("Fixture USB").Role("list item"))
	if !uitest.WaitUntil(func() bool { _, err := os.Stat(filepath.Join(fixture, "started")); return err == nil }) {
		t.Fatalf("mount was not requested: Source %v, Other %v, drive row %d,%d %dx%d",
			source.Geometry(), other.Geometry(), clicked.X, clicked.Y, clicked.W, clicked.H)
	}
	// Change active tabs while the original tab waits for the mount.
	source.Click(uitest.Named("NewTab").Role("page tab"))
	newTab := source.Retitled("NewTab - Files")
	if err := os.WriteFile(filepath.Join(fixture, "finish"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	newTab.WaitFor(uitest.Named("USB").Role("page tab"))
	if !s.HasWindow("Other - Files") || !s.HasWindow("NewTab - Files") {
		t.Fatal("mount completion redirected another window or the current tab")
	}
	other.WaitFor(uitest.Named("Other").Role("page tab"))
	newTab.Click(uitest.Named("USB").Role("page tab"))
	newTab.Retitled("USB - Files")
}
