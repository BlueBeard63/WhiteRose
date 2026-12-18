//go:build uitest

package uitest_test

import (
	"strings"
	"testing"
	"time"

	"whiterose/daemon/internal/uitest"
)

func TestApprovedIdleDockKeyboardAndEscape(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true})
	bar := s.Bar()
	apps := uitest.Named("Apps").Role("push button")
	// System/keyring/memory notices may legitimately occupy the island
	// on startup. Dismiss only the notice in this isolated test session.
	if !uitest.WaitUntil(func() bool {
		if _, ok := bar.Find(apps); ok {
			return true
		}
		notNow := uitest.Named("Not now").Role("push button")
		if _, ok := bar.Find(notNow); ok {
			bar.Activate(notNow)
		}
		return false
	}) {
		t.Fatal("the idle Apps trigger did not appear")
	}
	reviewShot(t, s, bar, "dock-idle")
	bar.Click(apps)
	launcher := uitest.Named("Open launcher").Role("push button")
	bar.WaitFor(launcher)
	bar.Press("Home")
	if !uitest.WaitUntil(func() bool { n, ok := bar.Find(launcher); return ok && n.Focused() }) {
		t.Error("dock's Home key did not focus the launcher")
	}
	bar.Press("Right")
	reviewShot(t, s, bar, "dock-expanded")
	bar.Press("Left")
	bar.Press("Escape")
	bar.Gone(launcher)
	bar.WaitFor(apps)
	s.Settings("keyboard")
	bar.Click(apps)
	bar.WaitFor(launcher)
	var running string
	if !uitest.WaitUntil(func() bool {
		for _, n := range bar.Nodes() {
			if n.Role == "push button" && strings.HasPrefix(n.Name, "Switch to ") {
				running = n.Name
				return true
			}
		}
		return false
	}) {
		t.Fatal("Settings did not appear as a running dock app")
	}
	bar.Hover(uitest.Named(running).Role("push button"))
	time.Sleep(500 * time.Millisecond)
	if _, ok := bar.Find(uitest.Named("Activate Settings").Role("push button")); ok {
		t.Error("ordinary hover started a window preview")
	}
	bar.Press("End")
	bar.Press("Left")
	bar.Press("Left")
	bar.Press("Down")
	bar.WaitFor(uitest.Named("Activate Settings").Role("push button"))
	bar.Press("Escape")
	bar.Gone(uitest.Named("Activate Settings").Role("push button"))
}
