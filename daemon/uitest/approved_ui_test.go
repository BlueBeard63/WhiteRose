//go:build uitest

package uitest_test

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whiterose/daemon/internal/uitest"
)

func reviewShot(t *testing.T, s *uitest.Session, w *uitest.Window, name string) {
	t.Helper()
	dir := os.Getenv("WHITEROSE_UI_REVIEW_SHOTS")
	if dir == "" {
		return
	}
	if uitest.Headless() {
		t.Log("screenshots require the nested renderer, not the input-only headless backend")
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	g := w.Geometry()
	img := s.Capture(g[0], g[1], g[2], g[3])
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestApprovedShortcutResetConfirmsAndPreservesAppKeys(t *testing.T) {
	keys := map[string]any{"close-window": []string{"ALT+F4"}}
	s := uitest.Start(t, uitest.Options{Settings: map[string]any{
		"shortcuts.keys":   keys,
		"shortcuts.custom": []any{map[string]any{"id": "custom-a", "name": "A", "command": "true", "keys": []string{"SUPER+F10"}}},
		"windows.scratchpads": []any{map[string]any{
			"id": "term", "name": "Terminal", "command": "foot", "keys": []string{"SUPER+GRAVE"},
		}},
		"files.keys": map[string]string{"new-tab": "Ctrl+Y"},
	}})
	w := s.Settings("keyboard")
	reset := uitest.Named("Reset to defaults…").Role("push button")
	confirm := uitest.Named("Reset shortcuts").Role("push button")
	cancel := uitest.Named("Cancel").Role("push button")
	w.WaitFor(uitest.Named("Change shortcut for Close window").Role("push button"))
	if _, ok := w.Find(uitest.Named("Change shortcut for Open terminal").Role("push button")); ok {
		t.Error("an unassigned action is listed")
	}
	reviewShot(t, s, w, "keyboard-custom")
	w.Click(reset)
	w.WaitFor(confirm)
	if !uitest.WaitUntil(func() bool { n, ok := w.Find(cancel); return ok && n.Focused() }) {
		t.Error("reset confirmation did not initially focus Cancel")
	}
	reviewShot(t, s, w, "shortcut-reset")
	w.Press("Escape")
	w.Gone(confirm)
	s.WaitSetting("shortcuts.keys", keys)
	if !uitest.WaitUntil(func() bool { n, ok := w.Find(reset); return ok && n.Focused() }) {
		t.Error("Escape did not return focus to the reset trigger")
	}
	w.Click(reset)
	w.Click(confirm)
	w.Gone(confirm)
	s.WaitSetting("shortcuts.keys", map[string]any{})
	s.WaitSetting("shortcuts.custom", []any{map[string]any{"id": "custom-a", "name": "A", "command": "true", "keys": []string{}}})
	s.WaitSetting("files.keys", map[string]string{"new-tab": "Ctrl+Y"})
	s.WaitSetting("windows.scratchpads", []any{map[string]any{
		"id": "term", "name": "Terminal", "command": "foot", "keys": []string{},
	}})
	w.Gone(uitest.Named("Change shortcut for Close window").Role("push button"))
	w.Gone(uitest.Named("Change shortcut for A").Role("push button"))
	w.Click(uitest.Named("Add shortcut").Role("push button"))
	w.Type("true")
	w.WaitFor(uitest.Named("Set shortcut for A").Role("push button"))
	w.Press("Escape")
}

func TestApprovedModulesExpandAndUnloadInPlace(t *testing.T) {
	s := uitest.Start(t, uitest.Options{})
	w := s.Settings("modules")
	w.Click(uitest.Named("Expand Displays").Role("push button"))
	w.WaitFor(uitest.Named("Resolution").Role("combo box"))
	w.WaitFor(uitest.Named("Refresh rate").Role("combo box"))
	if !w.WaitFor(uitest.Named("Modules").Role("page tab")).Selected() {
		t.Fatal("expanding navigated away from Modules")
	}
	reviewShot(t, s, w, "modules-inline")
	w.Click(uitest.Named("Collapse Displays").Role("push button"))
	w.Gone(uitest.Named("Refresh rate").Role("combo box"))
	w.Press("space")
	w.WaitFor(uitest.Named("Refresh rate").Role("combo box"))
	w.Press("space")
	w.Gone(uitest.Named("Refresh rate").Role("combo box"))
	for _, line := range strings.Split(s.Log(), "\n") {
		if strings.Contains(line, "page failed to load") || strings.Contains(line, "TypeError:") || strings.Contains(line, "ReferenceError:") {
			t.Error(line)
		}
	}
}

func TestApprovedUnassignedShortcutCanBeRecorded(t *testing.T) {
	s := uitest.Start(t, uitest.Options{})
	w := s.Settings("keyboard")
	w.WaitFor(uitest.Named("Change shortcut for App launcher").Role("push button"))
	if _, ok := w.Find(uitest.Named("Change shortcut for Open terminal").Role("push button")); ok {
		t.Error("unassigned terminal should only appear in the picker")
	}
	reviewShot(t, s, w, "keyboard")
	w.Click(uitest.Named("Add shortcut").Role("push button"))
	w.Click(uitest.Named("Search actions").Role("text"))
	w.Type("terminal")
	reviewShot(t, s, w, "shortcut-action-picker")
	w.Click(uitest.Named("Set shortcut for Open terminal").Role("push button"))
	w.WaitFor(uitest.Named("Set shortcut for Open terminal").Role("label"))
	w.Press("ctrl+alt+j")
	s.WaitSetting("shortcuts.keys", map[string]any{"terminal": []string{"CTRL+ALT+J"}})
	w.WaitFor(uitest.Named("Change shortcut for Open terminal").Role("push button"))
	w.Click(uitest.Named("Options for Open terminal").Role("push button"))
	w.Click(uitest.Named("Turn off").Role("menu item"))
	s.WaitSetting("shortcuts.keys", map[string]any{})
	w.Gone(uitest.Named("Change shortcut for Open terminal").Role("push button"))
	w.Click(uitest.Named("Add shortcut").Role("push button"))
	w.Type("terminal")
	w.WaitFor(uitest.Named("Set shortcut for Open terminal").Role("push button"))
	w.Press("Escape")
}

func TestApprovedShortcutCanRunACustomTerminalCommand(t *testing.T) {
	const command = `printf test > "$HOME/shortcut-command-test"`
	s := uitest.Start(t, uitest.Options{Settings: map[string]any{
		// The test input helper types US physical key positions.
		"keyboard.layouts": []any{map[string]any{"layout": "us"}},
	}})
	w := s.Settings("keyboard")
	w.Click(uitest.Named("Add shortcut").Role("push button"))
	w.Click(uitest.Named("Terminal command…").Role("push button"))
	w.Click(uitest.Named("Name").Role("text"))
	w.Type("Test command")
	w.Click(uitest.Named("Command").Role("text"))
	w.Type(command)
	if got := w.Text(uitest.Named("Command").Role("text")); got != command {
		t.Fatalf("command input changed %q into %q", command, got)
	}
	reviewShot(t, s, w, "shortcut-terminal-command")
	w.Click(uitest.Named("Add and set keys").Role("push button"))
	w.WaitFor(uitest.Named("Set shortcut for Test command").Role("label"))
	w.Press("ctrl+alt+y")
	s.WaitSetting("shortcuts.custom", []any{map[string]any{
		"id": "custom-test-command", "name": "Test command", "command": command, "keys": []string{"CTRL+ALT+Y"},
	}})
	w.WaitFor(uitest.Named("Change shortcut for Test command").Role("push button"))
	w.Press("ctrl+alt+y")
	if !uitest.WaitUntil(func() bool {
		b, err := os.ReadFile(filepath.Join(s.Home, "shortcut-command-test"))
		return err == nil && string(b) == "test"
	}) {
		t.Error("the custom shortcut did not run its command in the isolated session")
	}
}

func TestApprovedActionPickerKeyboardAndCancel(t *testing.T) {
	s := uitest.Start(t, uitest.Options{})
	w := s.Settings("keyboard")
	add := uitest.Named("Add shortcut").Role("push button")
	search := uitest.Named("Search actions").Role("text")
	terminal := uitest.Named("Set shortcut for Open terminal").Role("push button")
	w.Click(add)
	if !uitest.WaitUntil(func() bool { n, ok := w.Find(search); return ok && n.Focused() }) {
		t.Fatal("the picker did not focus its search field")
	}
	w.Press("Down")
	w.Press("End")
	if !uitest.WaitUntil(func() bool {
		for _, n := range w.Nodes() {
			if n.Focused() && strings.HasPrefix(n.Name, "Set shortcut for ") {
				g := w.Geometry()
				return n.Y >= 0 && n.Y+n.H <= g[3]
			}
		}
		return false
	}) {
		t.Error("keyboard navigation did not reveal a focused action")
	}
	w.Press("Home")
	w.Press("Up")
	w.Type("terminal")
	w.WaitFor(terminal)
	w.Press("Down")
	if !uitest.WaitUntil(func() bool { n, ok := w.Find(terminal); return ok && n.Focused() }) {
		t.Fatal("Down did not focus the matching action")
	}
	w.Press("Return")
	w.WaitFor(uitest.Named("Set shortcut for Open terminal").Role("label"))
	reviewShot(t, s, w, "shortcut-recording")
	w.Press("Escape")
	if !uitest.WaitUntil(func() bool { n, ok := w.Find(add); return ok && n.Focused() }) {
		t.Error("cancelling recording did not restore Add shortcut focus")
	}
	w.Press("space")
	w.WaitFor(search)
	w.Press("Escape")
	w.Gone(search)
	s.WaitSetting("shortcuts.keys", map[string]any{})
}

func TestApprovedTypingControlsWorkFromTheKeyboard(t *testing.T) {
	s := uitest.Start(t, uitest.Options{})
	w := s.Settings("keyboard")
	w.Click(uitest.Named("Repeat delay").Role("slider"))
	w.Press("Home")
	w.Press("Right")
	s.WaitSetting("keyboard.repeatDelay", 160)
	w.Click(uitest.Named("Repeat rate").Role("slider"))
	w.Press("Home")
	w.Press("Right")
	s.WaitSetting("keyboard.repeatRate", 6)
}

func TestApprovedNarrowResetKeepsItsActionsVisible(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, Settings: map[string]any{
		"windows.layout": "master", "windows.master.ratio": 0.3333,
		"shortcuts.keys":   map[string]any{"close-window": []string{"ALT+F4"}, "workspace": []string{"CTRL+1-9"}},
		"shortcuts.custom": []any{map[string]any{"id": "custom-a", "name": "A", "command": "true", "keys": []string{"CTRL+ALT+K"}}},
	}})
	w := s.Settings("keyboard")
	dir := filepath.Join(s.Home, "beside")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s.Open(filesBinary(s)+" "+dir, "beside - Files")
	if !uitest.WaitUntil(func() bool { return w.Geometry()[2] < 600 }) {
		t.Fatal("Settings did not become a narrow tile")
	}
	group := uitest.Named("Shortcut group").Role("combo box")
	w.Click(group)
	w.WaitFor(uitest.Named("Shell").Role("menu item"))
	w.Press("Down")
	w.Press("Return")
	w.WaitFor(group.Described("Shell"))
	w.Press("space")
	w.WaitFor(uitest.Named("All").Role("menu item"))
	w.Press("Up")
	w.Press("Return")
	w.WaitFor(group.Described("All"))
	w.Click(uitest.Named("Reset to defaults…").Role("push button"))
	for _, label := range []string{"Cancel", "Reset shortcuts"} {
		n := w.WaitFor(uitest.Named(label).Role("push button"))
		g := w.Geometry()
		if n.X < 0 || n.Y < 0 || n.X+n.W > g[2] || n.Y+n.H > g[3] {
			t.Errorf("%s is outside its narrow window: %+v in %v", label, n, g)
		}
	}
	reviewShot(t, s, w, "shortcut-reset-narrow")
	w.Press("Escape")
	w.Gone(uitest.Named("Reset shortcuts").Role("push button"))
	w.Click(uitest.Named("Add shortcut").Role("push button"))
	w.Type("terminal")
	reviewShot(t, s, w, "shortcut-action-picker-narrow")
	w.Press("Return")
	w.WaitFor(uitest.Named("Set shortcut for Open terminal").Role("label"))
	reviewShot(t, s, w, "shortcut-recording-narrow")
	w.Press("Escape")
}
