//go:build uitest

// Click-and-check tests for the shell (bar, island, panels): run with
// `make ui-test`.
package uitest_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"whiterose/daemon/internal/uitest"
)

// Quick settings: the tile turns Do not disturb on (stored, and the bell
// says so), and again off.
func TestQuickSettingsDoNotDisturb(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	bar := s.Bar()
	bar.Click(uitest.Named("Quick settings").Role("push button"))
	dnd := uitest.Named("Do not disturb").Role("push button")
	if bar.WaitFor(dnd).Checked() {
		t.Fatal("Do not disturb starts on")
	}
	bar.Click(dnd)
	s.WaitSetting("quick.doNotDisturb", true)
	bar.WaitFor(uitest.Named("Notifications").Role("push button").Described("Do not disturb"))
	bar.WaitFor(dnd.Described("On"))
	bar.Click(dnd)
	s.WaitSetting("quick.doNotDisturb", false)
	bar.WaitFor(dnd.Described("Off"))
}

// Quick settings' "All settings" opens Settings.
func TestQuickSettingsOpensSettings(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	bar := s.Bar()
	bar.Click(uitest.Named("Quick settings").Role("push button"))
	bar.Click(uitest.Named("All settings").Role("link"))
	s.WaitWindow("Settings")
	// (Opening another window closes the panel.)
	bar.Gone(uitest.Named("Do not disturb").Role("push button"))
}

// SUPER opens the launcher; a sum shows its answer; Esc closes it.
func TestLauncherCalculates(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	bar := s.Bar()
	search := uitest.Named("Search").Role("text")
	for range 3 {
		bar.Press("super")
		bar.WaitFor(search)
		bar.Type("12*7")
		bar.WaitFor(uitest.Named("= 84").Role("list item").Described("12*7"))
		if got := bar.Text(search); got != "12*7" {
			t.Errorf("the search box holds %q", got)
		}
		bar.Press("Escape")
		bar.Gone(search)
	}
}

// The bar's layout button shows this workspace's window layout; clicking
// it moves to the next one (as SUPER+T) and saves it for the workspace;
// back at the default (Floating here), the workspace's own goes.
func TestBarLayoutButtonCyclesTheLayout(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	bar := s.Bar()
	button := uitest.Named("Layout").Role("push button")
	bar.WaitFor(button.Described("Floating"))
	bar.Click(button)
	s.WaitSetting("windows.layout.workspaces", map[string]any{"1": "dwindle"})
	bar.WaitFor(button.Described("Dwindle"))
	bar.Click(button)
	s.WaitSetting("windows.layout.workspaces", map[string]any{"1": "master"})
	bar.WaitFor(button.Described("Master"))
	bar.Click(button)
	s.WaitSetting("windows.layout.workspaces", map[string]any{})
	bar.WaitFor(button.Described("Floating"))
}

// SUPER+Z opens the snap layouts for the focused window (the left half
// chosen to start with); clicking the first third puts the window there.
func TestSnapPickerPutsTheWindowInACell(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true})
	dir := filepath.Join(s.Home, "snap")
	os.MkdirAll(dir, 0o755)
	files := s.Open(filesBinary(s)+" "+dir, "snap - Files")
	screen := s.Bar().Geometry()
	files.Press("super+z")
	picker := s.Layer("whiterose-snap-picker")
	picker.WaitFor(uitest.Named("Halves 1").Role("push button").Described("Chosen"))
	picker.Click(uitest.Named("Thirds 1").Role("push button"))
	var g [4]int
	inThird := uitest.WaitUntil(func() bool {
		g = files.Geometry()
		return g[0] < 20 && abs(3*g[2]-screen[2]) < 60
	})
	if !inThird {
		t.Fatalf("not in the left third of a %dpx screen: %v", screen[2], g)
	}
}

// Resting on a WhiteRose app's Maximise button shows the snap layouts
// just below it; the second half puts the window on the right.
func TestRestingOnMaximiseShowsTheSnapLayouts(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	dir := filepath.Join(s.Home, "snap")
	os.MkdirAll(dir, 0o755)
	files := s.Open(filesBinary(s)+" "+dir, "snap - Files")
	screen := s.Bar().Geometry()
	files.Hover(uitest.Named("Maximise").Role("push button"))
	picker := s.Layer("whiterose-snap-picker")
	picker.Click(uitest.Named("Halves 2").Role("push button"))
	var g [4]int
	onTheRight := uitest.WaitUntil(func() bool {
		g = files.Geometry()
		return g[0] > screen[2]/2-20 && abs(2*g[2]-screen[2]) < 60
	})
	if !onTheRight {
		t.Fatalf("not in the right half of a %dpx screen: %v", screen[2], g)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// PrtSc saves a screenshot and shows the toast; clicking its Delete button
// removes the file again (the toast's input region once stayed where its
// slide-in started, so clicks went through it).
func TestScreenshotToastDeletes(t *testing.T) {
	if uitest.Headless() {
		t.Skip("the headless backend draws nothing to capture")
	}
	s := uitest.Start(t, uitest.Options{Shell: true})
	s.Bar().Press("Print")
	toast := s.Layer("whiterose-toast")
	toast.WaitFor(uitest.Named("Open folder").Role("push button"))
	shots, _ := filepath.Glob(filepath.Join(s.Home, "Pictures/Screenshots/*.png"))
	if len(shots) != 1 {
		t.Fatalf("screenshots saved: %v", shots)
	}
	toast.Click(uitest.Named("Delete").Role("push button"))
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(shots[0]); os.IsNotExist(err) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s is still there after Delete", shots[0])
}

// SUPER+V shows the clipboard history in the island; again, it goes.
func TestSuperVShowsTheClipboard(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true})
	bar := s.Bar()
	tab := uitest.Named("Clipboard").Role("page tab")
	bar.Press("super+v")
	if !bar.WaitFor(tab).Selected() {
		t.Error("the island isn't on the clipboard")
	}
	bar.Press("super+v")
	bar.Gone(tab)
}

// SUPER+SHIFT+N opens the note: written into, saved as it goes; with
// tasks (written "[]" or "- [ ]" too), Tab shows the checklist, clicking one
// ticks it, and Tab writes again.
func TestNoteWritesAndTicksTasks(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true})
	bar := s.Bar()
	bar.Press("super+shift+n")
	field := uitest.Named("Note").Role("text")
	bar.WaitFor(field)
	bar.Type("Today\n[] Call mom\n- [ ] Gym")
	s.WaitSetting("note.text", "Today\n[] Call mom\n- [ ] Gym")
	bar.Press("Tab")
	task := uitest.Named("Call mom").Role("check box")
	bar.WaitFor(task)
	bar.WaitFor(uitest.Named("0 of 2 done"))
	bar.Click(task)
	s.WaitSetting("note.text", "Today\n[x] Call mom\n- [ ] Gym")
	bar.WaitFor(uitest.Named("1 of 2 done"))
	bar.Press("Tab")
	bar.WaitFor(field)
}

// The Note module turned off (Settings › Modules): its key opens nothing.
func TestNoteModuleOff(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: map[string]any{"settings.modules.disabled": []string{"note"}}})
	bar := s.Bar()
	bar.Press("super+shift+n")
	time.Sleep(time.Second)
	if _, ok := bar.Lookup(uitest.Named("Note").Role("text")); ok {
		t.Error("the note opened with its module off")
	}
}

// agenda seeds a calendar with an event on now (from ten minutes ago, for
// an hour), and returns what its subtitle says ("now · until 22:05").
func agenda(t *testing.T, more map[string]any) (*uitest.Session, string) {
	t.Helper()
	now := time.Now()
	if now.Hour() == 23 {
		t.Skip("the event would run past midnight")
	}
	start := now.Add(-10 * time.Minute).Truncate(time.Minute)
	end := start.Add(time.Hour)
	f := func(t time.Time) string { return t.Format("20060102T150405") }
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:review@test\r\nDTSTART:" + f(start) +
		"\r\nDTEND:" + f(end) + "\r\nSUMMARY:Design review\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	path := filepath.Join(t.TempDir(), "work.ics")
	os.WriteFile(path, []byte(ics), 0o644)
	settings := map[string]any{"calendar.sources": []map[string]string{{"name": "Work", "path": path}}}
	for k, v := range more {
		settings[k] = v
	}
	return uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: settings}), "now · until " + end.Format("15:04") + " · Work"
}

// The clock opens today's agenda (the event on now, until when);
// "Month" opens the month; SUPER+A opens the agenda too.
func TestClockOpensTheAgenda(t *testing.T) {
	s, when := agenda(t, nil)
	bar := s.Bar()
	bar.Click(uitest.Named("Clock").Role("push button"))
	bar.WaitFor(uitest.Named("Design review"))
	bar.WaitFor(uitest.Named(when))
	bar.Click(uitest.Named("Month").Role("push button"))
	bar.WaitFor(uitest.Named("Next month").Role("push button"))
	bar.Press("Escape")
	bar.Gone(uitest.Named("Next month").Role("push button"))
	bar.Press("super+a")
	bar.WaitFor(uitest.Named("Design review"))
}

// The Agenda module off: the clock opens the month, as before.
func TestClockOpensTheMonthWithTheAgendaOff(t *testing.T) {
	s, _ := agenda(t, map[string]any{"settings.modules.disabled": []string{"agenda"}})
	bar := s.Bar()
	bar.Click(uitest.Named("Clock").Role("push button"))
	bar.WaitFor(uitest.Named("Next month").Role("push button"))
	if _, ok := bar.Lookup(uitest.Named("Design review")); ok {
		t.Error("the agenda opened with its module off")
	}
}

// "Now playing" opens what's playing in the island: the track, its
// controls (which reach the player), shuffle and repeat as the player has
// them. (A playing player is sent Pause, or PlayPause.)
func TestNowPlayingOpensTheMusicIsland(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	p := fakePlayer(t, s)
	bar := s.Bar()
	bar.Click(uitest.Named("Now playing").Role("push button"))
	bar.WaitFor(uitest.Named("Midnight City").Role("label"))
	bar.Click(uitest.Named("Next").Role("push button"))
	bar.Click(uitest.Named("Pause").Role("push button"))
	if !uitest.WaitUntil(func() bool {
		c := p.Calls()
		return len(c) >= 2 && c[0] == "Next" && (c[1] == "Pause" || c[1] == "PlayPause")
	}) {
		t.Errorf("the player was sent %v", p.Calls())
	}
	bar.Click(uitest.Named("Shuffle").Role("push button"))
	if !uitest.WaitUntil(func() bool { v, _ := p.props.Get("org.mpris.MediaPlayer2.Player", "Shuffle"); return v.Value() == true }) {
		t.Error("shuffle didn't turn on")
	}
}

// With two players (Spotify paused, a browser playing a video), the island
// shows the one playing, and follows when they swap.
func TestTheMusicIslandFollowsThePlayerThatsPlaying(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	spotify := namedPlayer(t, s, "spotify", "Paused Song", "Paused")
	browser := namedPlayer(t, s, "firefox", "A Video", "Playing")
	bar := s.Bar()
	bar.Click(uitest.Named("Now playing").Role("push button"))
	bar.WaitFor(uitest.Named("A Video").Role("label"))
	browser.props.SetMust("org.mpris.MediaPlayer2.Player", "PlaybackStatus", "Paused")
	spotify.props.SetMust("org.mpris.MediaPlayer2.Player", "PlaybackStatus", "Playing")
	bar.WaitFor(uitest.Named("Paused Song").Role("label"))
	// Paused, it stays on the last one that played.
	spotify.props.SetMust("org.mpris.MediaPlayer2.Player", "PlaybackStatus", "Paused")
	time.Sleep(300 * time.Millisecond)
	bar.WaitFor(uitest.Named("Paused Song").Role("label"))
}

// The Music module off: "Now playing" plays and pauses, as before.
func TestNowPlayingPausesWithTheMusicModuleOff(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, Settings: map[string]any{"settings.modules.disabled": []string{"music"}}})
	p := fakePlayer(t, s)
	bar := s.Bar()
	bar.Click(uitest.Named("Now playing").Role("push button"))
	if !uitest.WaitUntil(func() bool { c := p.Calls(); return len(c) == 1 && (c[0] == "Pause" || c[0] == "PlayPause") }) {
		t.Errorf("the player was sent %v", p.Calls())
	}
	if _, ok := bar.Lookup(uitest.Named("Next").Role("push button")); ok {
		t.Error("the music island opened with its module off")
	}
}

// SUPER+L locks the session with the shell's lock screen, and its
// unlocking (Auth) loads and starts listening without errors.
func TestSuperLLocksWithTheLockScreen(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	s.Bar().Press("super+l")
	if !uitest.WaitUntil(func() bool { return strings.Contains(s.Log(), "session locked") }) {
		t.Fatal("the session didn't lock")
	}
	time.Sleep(time.Second)
	for _, line := range strings.Split(s.Log(), "\n") {
		// (Any warning: a missing picture used to be one, every lock.)
		if strings.Contains(line, "Auth.qml") || strings.Contains(line, "LockView.qml") || strings.Contains(line, "LockScreen.qml") || strings.Contains(line, "LockBackdrop.qml") || strings.Contains(line, "Avatar.qml") {
			t.Error(line)
		}
	}
}

// SUPER+K shows the shortcut sheet in the island, each shortcut on the
// keys it's on now and the bound touchpad gestures; Esc closes it.
func TestSuperKShowsTheShortcutSheet(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true})
	bar := s.Bar()
	bar.Press("super+k")
	bar.WaitFor(uitest.Named("Keyboard shortcuts"))
	bar.WaitFor(uitest.Named("Close").Described("SUPER + Q"))
	bar.WaitFor(uitest.Named("Go to workspace").Described("SUPER + 1–9"))
	bar.WaitFor(uitest.Named("Move").Described("SUPER + DRAG"))
	bar.WaitFor(uitest.Named("Switch workspace").Described("3 FINGERS + SWIPE ←→"))
	bar.Press("Escape")
	bar.Gone(uitest.Named("Keyboard shortcuts"))
}

// The keyring locked (as after a fingerprint login): the island asks for
// the password. A wrong one says so; the right one opens the keyring and
// the prompt goes.
func TestKeyringPromptOpensTheKeyring(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	s.LockedKeyring("right horse")
	bar := s.Bar()
	title := uitest.Named("Your keyring is locked")
	bar.WaitFor(title)
	field := uitest.Named("Password").Role("text")
	bar.WaitFor(field)
	bar.Type("wrong staple")
	uitest.WaitUntil(func() bool { return bar.Text(field) != "" })
	if got := bar.Text(field); got == "" || strings.Contains(got, "staple") {
		t.Fatalf("the password shows in the accessibility tree: %q", got)
	}
	bar.Press("Return")
	bar.WaitFor(uitest.Named("That's not your keyring's password. If you changed your login password, type the old one."))
	if !s.KeyringLocked() {
		t.Fatal("a wrong password opened the keyring")
	}
	bar.Type("right horse")
	bar.Click(uitest.Named("Open keyring").Role("push button"))
	bar.Gone(title)
	s.WaitKeyring(false)
	if strings.Contains(s.Log(), "right horse") || strings.Contains(s.Log(), "wrong staple") {
		t.Fatal("a password is in the log")
	}
}

// Not now closes the prompt, and it isn't asked again this login.
func TestKeyringPromptNotNowAsksNoMore(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true})
	s.LockedKeyring("right horse")
	bar := s.Bar()
	title := uitest.Named("Your keyring is locked")
	bar.WaitFor(title)
	bar.Click(uitest.Named("Not now").Role("push button"))
	bar.Gone(title)
	// The island free again (another view opened and closed): not offered.
	bar.Press("super+k")
	bar.WaitFor(uitest.Named("Keyboard shortcuts"))
	bar.Press("Escape")
	bar.Gone(uitest.Named("Keyboard shortcuts"))
	time.Sleep(time.Second)
	if _, shown := bar.Lookup(title); shown {
		t.Fatal("asked again after Not now")
	}
	if !s.KeyringLocked() {
		t.Fatal("the keyring opened without a password")
	}
}

// The profile picture: ~/.face when there is one, else the initials (and
// no warning in the log either way).
func TestProfilePictureShowsTheFace(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	bar := s.Bar()
	avatar := uitest.Named("Profile picture")
	bar.Click(uitest.Named("Quick settings").Role("push button"))
	bar.WaitFor(avatar.Described("Initials"))
	bar.Press("Escape")
	bar.Gone(avatar)

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	f, err := os.Create(filepath.Join(s.Home, ".face"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	bar.Click(uitest.Named("Quick settings").Role("push button"))
	bar.WaitFor(avatar.Described("Picture"))
	for _, line := range strings.Split(s.Log(), "\n") {
		if strings.Contains(line, "Avatar.qml") || strings.Contains(line, "QuickSettingsPanel.qml") && strings.Contains(line, "Cannot open") {
			t.Error(line)
		}
	}
}

// SUPER+T says which layout the workspace is on now and that it's kept for
// the workspace; cycling back to the default drops the workspace's own
// layout, so it follows Settings again.
func TestSuperTSaysTheLayoutAndBackToDefaultForgetsIt(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true})
	bar := s.Bar()
	bar.WaitFor(uitest.Named("Layout").Role("push button").Described("Floating"))
	bar.Press("super+t")
	bar.WaitFor(uitest.Named("Workspace 1: Dwindle"))
	bar.WaitFor(uitest.Named("Kept for this workspace. Your default is Floating."))
	s.WaitSetting("windows.layout.workspaces", map[string]any{"1": "dwindle"})
	bar.Press("super+t")
	bar.WaitFor(uitest.Named("Workspace 1: Master"))
	bar.Press("super+t")
	bar.WaitFor(uitest.Named("Workspace 1: Floating"))
	bar.WaitFor(uitest.Named("Your default layout"))
	s.WaitSetting("windows.layout.workspaces", map[string]any{})
	// It goes by itself.
	bar.Gone(uitest.Named("Workspace 1: Floating"))
	// Switching to a workspace on another layout isn't a change of it.
	bar.Press("super+t")
	bar.WaitFor(uitest.Named("Workspace 1: Dwindle"))
	bar.Gone(uitest.Named("Workspace 1: Dwindle"))
	bar.Press("super+2")
	bar.WaitFor(uitest.Named("Layout").Role("push button").Described("Floating"))
	time.Sleep(500 * time.Millisecond)
	if _, shown := bar.Lookup(uitest.Named("Workspace 2: Floating")); shown {
		t.Error("switching workspaces showed the layout note")
	}
}

// SUPER+W opens the overview: each window's title under it, and the
// search. Typing a window's name lists it under Windows; Enter goes to
// it and closes the overview.
func TestOverviewSearchGoesToAWindow(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true})
	for _, d := range []string{"alpha", "beta"} {
		os.MkdirAll(filepath.Join(s.Home, d), 0o755)
	}
	s.Open(filesBinary(s)+" "+filepath.Join(s.Home, "alpha"), "alpha - Files")
	beta := s.Open(filesBinary(s)+" "+filepath.Join(s.Home, "beta"), "beta - Files")
	beta.Press("super+w")
	ov := s.Layer("whiterose-overview")
	ov.WaitFor(uitest.Named("Search").Role("text"))
	ov.WaitFor(uitest.Named("alpha - Files"))
	ov.Type("alpha")
	ov.WaitFor(uitest.Named("alpha - Files").Role("list item"))
	ov.Press("Return")
	if !uitest.WaitUntil(func() bool { return !s.HasLayer("whiterose-overview") }) {
		t.Fatal("the overview stayed open")
	}
	if !uitest.WaitUntil(func() bool { _, focused, _ := s.Toplevel("alpha - Files"); return focused }) {
		t.Fatal("alpha - Files isn't focused")
	}
	// Esc closes it too.
	s.Press("super+w")
	s.Layer("whiterose-overview")
	s.Press("Escape")
	if !uitest.WaitUntil(func() bool { return !s.HasLayer("whiterose-overview") }) {
		t.Fatal("Esc didn't close it")
	}
}

// The niri-style overview has no search: Enter goes back to the
// workspace in the middle (the compositor's, as are the arrows).
func TestNiriOverviewEnterGoesBack(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: map[string]any{"overview.style": "niri"}})
	os.MkdirAll(filepath.Join(s.Home, "alpha"), 0o755)
	s.Open(filesBinary(s)+" "+filepath.Join(s.Home, "alpha"), "alpha - Files")
	s.Press("super+w")
	ov := s.Layer("whiterose-overview")
	// Until the setting reaches the compositor, GNOME's search takes Enter.
	// Wait for niri's workspace-only view instead of retrying open/close.
	ov.Gone(uitest.Named("Search").Role("text"))
	s.Press("Return")
	if !uitest.WaitUntil(func() bool { return !s.HasLayer("whiterose-overview") }) {
		t.Fatal("Enter didn't close the niri-style overview")
	}
	if !uitest.WaitUntil(func() bool { _, focused, _ := s.Toplevel("alpha - Files"); return focused }) {
		t.Fatal("alpha - Files isn't focused")
	}
}

// With "Open with SUPER" on, SUPER on its own opens the overview instead
// of the launcher.
func TestSuperOnItsOwnCanOpenTheOverview(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, Settings: map[string]any{"overview.superTap": true}})
	bar := s.Bar()
	// The setting reaches the compositor a moment after the session
	// starts: until then SUPER opens the launcher (closed again with Esc).
	opened := false
	for i := 0; i < 10 && !opened; i++ {
		bar.Press("super")
		opened = uitest.WaitUntil(func() bool { return s.HasLayer("whiterose-overview") })
		if !opened {
			bar.Press("Escape")
		}
	}
	if !opened {
		t.Fatal("SUPER on its own didn't open the overview")
	}
	s.Layer("whiterose-overview").WaitFor(uitest.Named("Search").Role("text"))
}

// The bar's workspace strip: an app's icon dragged onto another
// workspace's cell moves that window there (nothing switches), and back;
// with previews on, the pointer on a cell shows that workspace.
func TestWorkspaceStripMovesAWindow(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, Settings: map[string]any{
		"bar.workspaceStyle": "strip", "bar.workspacePreviews": true,
	}})
	os.MkdirAll(filepath.Join(s.Home, "alpha"), 0o755)
	s.Open(filesBinary(s)+" "+filepath.Join(s.Home, "alpha"), "alpha - Files")
	bar := s.Bar()
	at := func(q uitest.Query) (float64, float64) {
		n := bar.WaitFor(q)
		g := bar.Geometry()
		return float64(g[0] + n.X + n.W/2), float64(g[1] + n.Y + n.H/2)
	}
	icon := uitest.Named("alpha - Files").Role("push button")

	bar.Hover(uitest.Named("Workspace 3").Role("push button"))
	bar.WaitFor(uitest.Named("Preview of workspace 3"))

	x1, y1 := at(icon)
	x2, y2 := at(uitest.Named("Workspace 3").Role("push button"))
	s.Drag(x1, y1, x2, y2)
	if !uitest.WaitUntil(func() bool { return s.WindowWorkspace("alpha - Files") == 3 }) {
		t.Fatalf("the window is on workspace %d, not 3", s.WindowWorkspace("alpha - Files"))
	}
	if s.HasWindow("alpha - Files") {
		t.Fatal("the window is still on screen: workspace 1 is still the one shown")
	}

	// Its icon is in workspace 3's cell now: back to 1, and on screen.
	x1, y1 = at(icon)
	x2, y2 = at(uitest.Named("Workspace 1").Role("push button"))
	s.Drag(x1, y1, x2, y2)
	if !uitest.WaitUntil(func() bool { return s.HasWindow("alpha - Files") }) {
		t.Fatal("the window didn't come back")
	}
}

// Activities: the bar shows the current one's name, and SUPER+SHIFT+A
// (let go at once: the next one chosen) switches to the next.
func TestActivitiesSwitchWithTheKey(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: map[string]any{
		"activities.enabled": true,
		"activities.list":    []map[string]string{{"id": "default", "name": "Main"}, {"id": "home", "name": "Home"}},
	}})
	bar := s.Bar()
	bar.WaitFor(uitest.Named("Activity: Main"))
	// The settings reach the compositor a moment after the session
	// starts: until then the key does nothing.
	switched := false
	for i := 0; i < 10 && !switched; i++ {
		bar.Press("super+shift+a")
		switched = uitest.WaitUntil(func() bool { _, ok := bar.Find(uitest.Named("Activity: Home")); return ok })
	}
	if !switched {
		t.Fatal("SUPER+SHIFT+A didn't switch to Home")
	}
	s.WaitSetting("activities.current", "home")
	bar.Press("super+shift+a")
	bar.WaitFor(uitest.Named("Activity: Main"))
}

// The window menu (ALT+SPACE here; an app's title bar right-clicked
// asks for the same): move the window to a workspace, put it on every
// activity, close it.
func TestWindowMenu(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: map[string]any{
		"activities.enabled": true,
		"activities.list":    []map[string]string{{"id": "default", "name": "Main"}, {"id": "home", "name": "Home"}},
	}})
	os.MkdirAll(filepath.Join(s.Home, "alpha"), 0o755)
	alpha := s.Open(filesBinary(s)+" "+filepath.Join(s.Home, "alpha"), "alpha - Files")

	alpha.Press("alt+space")
	menu := s.Layer("whiterose-window-menu")
	menu.Click(uitest.Named("Workspace 3").Role("push button"))
	if !uitest.WaitUntil(func() bool { return s.WindowWorkspace("alpha - Files") == 3 }) {
		t.Fatalf("the window is on workspace %d, not 3", s.WindowWorkspace("alpha - Files"))
	}
	if !uitest.WaitUntil(func() bool { return !s.HasLayer("whiterose-window-menu") }) {
		t.Fatal("the menu stayed open")
	}

	// Back here, then on every activity: it comes along when the activity
	// changes (to the same workspace there).
	s.Bar().Press("super+3")
	if !uitest.WaitUntil(func() bool { return s.HasWindow("alpha - Files") }) {
		t.Fatal("the window isn't on workspace 3")
	}
	s.Press("alt+space")
	menu = s.Layer("whiterose-window-menu")
	menu.Click(uitest.Named("Every activity").Role("menu item"))
	uitest.WaitUntil(func() bool { return !s.HasLayer("whiterose-window-menu") })
	s.Bar().Press("super+shift+a")
	s.WaitSetting("activities.current", "home")
	if !uitest.WaitUntil(func() bool { return s.WindowWorkspace("alpha - Files") == 3 }) {
		t.Fatal("a window on every activity didn't come along to Home's workspace 3")
	}
	s.Bar().Press("super+3")
	if !uitest.WaitUntil(func() bool { return s.HasWindow("alpha - Files") }) {
		t.Fatal("it isn't on Home's workspace 3")
	}

	// Close.
	s.Press("alt+space")
	s.Layer("whiterose-window-menu").Click(uitest.Named("Close").Role("menu item"))
	if !uitest.WaitUntil(func() bool { return s.WindowWorkspace("alpha - Files") == 0 }) {
		t.Fatal("Close didn't close the window")
	}
}

// Recent files per activity: a file used in Home (as an app records it in
// recently-used.xbel) is tagged Home's by the daemon; the launcher lists
// it there, not in Main.
func TestRecentFilesPerActivity(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: map[string]any{
		"activities.enabled": true,
		"activities.list":    []map[string]string{{"id": "default", "name": "Main"}, {"id": "home", "name": "Home"}},
		"activities.current": "home",
	}})
	bar := s.Bar()
	bar.WaitFor(uitest.Named("Activity: Home"))
	doc := filepath.Join(s.Home, "budget.ods")
	os.WriteFile(doc, nil, 0o644)
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	xbel := `<?xml version="1.0" encoding="UTF-8"?>
<xbel version="1.0"><bookmark href="file://` + doc + `" added="` + now + `" modified="` + now + `" visited="` + now + `"/></xbel>`
	tmp := filepath.Join(s.Home, ".local/share/recently-used.xbel.tmp")
	os.MkdirAll(filepath.Dir(tmp), 0o700)
	os.WriteFile(tmp, []byte(xbel), 0o600)
	os.Rename(tmp, filepath.Join(s.Home, ".local/share/recently-used.xbel"))
	s.WaitSetting("activities.recentFiles", map[string]any{doc: "home"})

	search := uitest.Named("Search").Role("text")
	found := uitest.Named("budget.ods").Role("list item")
	bar.Press("super")
	bar.WaitFor(search)
	bar.Type("budget")
	bar.WaitFor(found)
	bar.Press("Escape")
	bar.Gone(search)

	bar.Press("super+shift+a")
	bar.WaitFor(uitest.Named("Activity: Main"))
	bar.Press("super")
	bar.WaitFor(search)
	bar.Type("budget")
	time.Sleep(500 * time.Millisecond)
	if _, ok := bar.Find(found); ok {
		t.Fatal("Home's file is listed in Main")
	}
}
