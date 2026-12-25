//go:build uitest

package uitest_test

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
	"whiterose/daemon/internal/uitest"
)

const trayInterface = "org.kde.StatusNotifierItem"
const trayMenuInterface = "com.canonical.dbusmenu"

type trayPixmap struct {
	Width, Height int32
	Pixels        []byte
}
type trayTooltip struct {
	Icon        string
	Pixmaps     []trayPixmap
	Title, Text string
}
type trayLayout struct {
	ID         int32
	Properties map[string]dbus.Variant
	Children   []dbus.Variant
}
type trayGroup struct {
	ID         int32
	Properties map[string]dbus.Variant
}
type trayEvent struct {
	ID    int32
	Event string
	Data  dbus.Variant
	Time  uint32
}
type trayFixture struct {
	activated chan struct{}
	shown     chan struct{}
	quit      chan struct{}
}

func (f *trayFixture) Activate(int32, int32) *dbus.Error {
	f.activated <- struct{}{}
	return nil
}
func (f *trayFixture) SecondaryActivate(int32, int32) *dbus.Error { return nil }
func (f *trayFixture) ContextMenu(int32, int32) *dbus.Error       { return nil }
func (f *trayFixture) Scroll(int32, string) *dbus.Error           { return nil }
func (f *trayFixture) GetLayout(int32, int32, []string) (uint32, trayLayout, *dbus.Error) {
	return 1, trayLayout{0, map[string]dbus.Variant{"children-display": dbus.MakeVariant("submenu")}, []dbus.Variant{
		dbus.MakeVariant(trayLayout{1, trayMenuProps(), []dbus.Variant{}}),
	}}, nil
}
func trayMenuProps() map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"label": dbus.MakeVariant("Quit fixture"), "enabled": dbus.MakeVariant(true), "visible": dbus.MakeVariant(true),
	}
}
func (f *trayFixture) GetGroupProperties([]int32, []string) ([]trayGroup, *dbus.Error) {
	return []trayGroup{{1, trayMenuProps()}}, nil
}
func (f *trayFixture) AboutToShow(int32) (bool, *dbus.Error) {
	f.shown <- struct{}{}
	return false, nil
}
func (f *trayFixture) Event(id int32, event string, _ dbus.Variant, _ uint32) *dbus.Error {
	if id == 1 && event == "clicked" {
		f.quit <- struct{}{}
	}
	return nil
}
func (f *trayFixture) EventGroup(events []trayEvent) ([]int32, *dbus.Error) {
	for _, e := range events {
		f.Event(e.ID, e.Event, e.Data, e.Time)
	}
	return []int32{}, nil
}

func trayWait(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}

func TestTrayActivatesShowsAppMenuAndQuits(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	bar := s.Bar()
	s.Launch("whiterose-calculator", calculatorBinary(s))
	app := s.WaitWindow("Calculator")
	expression := uitest.Named("Expression").Role("text")
	app.Click(expression)
	conn, err := dbus.Connect(s.Bus())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	f := &trayFixture{make(chan struct{}, 8), make(chan struct{}, 8), make(chan struct{}, 8)}
	const item = dbus.ObjectPath("/StatusNotifierItem")
	const menu = dbus.ObjectPath("/MenuBar")
	for path, iface := range map[dbus.ObjectPath]string{item: trayInterface, menu: trayMenuInterface} {
		if err := conn.Export(f, path, iface); err != nil {
			t.Fatal(err)
		}
	}
	_, err = prop.Export(conn, item, prop.Map{trayInterface: {
		"Id":            {Value: "whiterose-tray-fixture", Emit: prop.EmitTrue},
		"Title":         {Value: "Tray fixture", Emit: prop.EmitTrue},
		"Status":        {Value: "Active", Emit: prop.EmitTrue},
		"Category":      {Value: "ApplicationStatus", Emit: prop.EmitTrue},
		"ItemIsMenu":    {Value: false, Emit: prop.EmitTrue},
		"Menu":          {Value: menu, Emit: prop.EmitTrue},
		"IconName":      {Value: "application-x-executable", Emit: prop.EmitTrue},
		"IconPixmap":    {Value: []trayPixmap{}, Emit: prop.EmitTrue},
		"IconThemePath": {Value: "", Emit: prop.EmitTrue},
		"ToolTip":       {Value: trayTooltip{"", []trayPixmap{}, "Tray fixture", "A background test app"}, Emit: prop.EmitTrue},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prop.Export(conn, menu, prop.Map{trayMenuInterface: {
		"Version":       {Value: uint32(3), Emit: prop.EmitTrue},
		"TextDirection": {Value: "ltr", Emit: prop.EmitTrue},
		"Status":        {Value: "normal", Emit: prop.EmitTrue},
		"IconThemePath": {Value: []string{}, Emit: prop.EmitTrue},
	}}); err != nil {
		t.Fatal(err)
	}
	if !uitest.WaitUntil(func() bool {
		return conn.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher").
			Call("org.kde.StatusNotifierWatcher.RegisterStatusNotifierItem", 0, string(item)).Err == nil
	}) {
		t.Fatal("tray watcher did not start")
	}
	button := uitest.Named("Tray fixture tray").Role("push button")
	bar.WaitFor(button)
	bar.Click(button)
	trayWait(t, f.activated, "left-click did not activate the app")
	// Let the hover hint appear: it must not swallow the next click.
	time.Sleep(700 * time.Millisecond)
	bar.RightClick(button)
	trayWait(t, f.shown, "right-click did not open the app's menu")
	time.Sleep(350 * time.Millisecond)
	s.Press("Escape")
	app.Type("4")
	if got := app.Text(expression); got != "4" {
		t.Fatalf("typing did not return to the app after dismissing the tray menu: %q", got)
	}
	bar.RightClick(button)
	trayWait(t, f.shown, "tray menu did not reopen after Escape")
	time.Sleep(350 * time.Millisecond)
	// Native QWidget menus aren't exposed by QuickShell's QML AT-SPI
	// bridge. Select the fixture's only item with the real keyboard.
	s.Press("down")
	s.Press("Return")
	trayWait(t, f.quit, "Quit did not reach the app")
	// A tray menu must not leave keyboard focus stranded on the bar.
	app.Type("2")
	if got := app.Text(expression); got != "42" {
		t.Fatalf("typing did not return to the app after the tray menu: %q", got)
	}
	bar.Click(button)
	trayWait(t, f.activated, "left-click did not activate the app")
	settings := s.Settings("topbar")
	toggle := uitest.Named("Application tray").Role("check box")
	if !settings.ScrollTo(toggle).Checked() {
		t.Fatal("application tray should be on by default")
	}
	settings.Click(toggle)
	s.WaitSetting("bar.tray", false)
	bar.Gone(button)
	settings.Click(toggle)
	s.WaitSetting("bar.tray", true)
	bar.WaitFor(button)
	conn.Close()
	bar.Gone(button)
}
