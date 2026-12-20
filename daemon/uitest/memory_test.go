//go:build uitest

package uitest_test

import (
	"testing"

	"whiterose/daemon/internal/uitest"
)

func TestMemorySwapReliefSetting(t *testing.T) {
	s := uitest.Start(t, uitest.Options{})
	settings := s.Settings("apps/memory")
	toggle := uitest.Named("Automatic swap-pressure relief").Role("check box")
	if !settings.ScrollTo(toggle).Checked() {
		t.Fatal("safe swap relief should be on by default")
	}
	settings.Click(toggle)
	s.WaitSetting("memory.swapRelief", false)
	if settings.ScrollTo(toggle).Checked() {
		t.Fatal("swap relief switch did not turn off")
	}
	settings.Click(toggle)
	s.WaitSetting("memory.swapRelief", true)
	if !settings.ScrollTo(toggle).Checked() {
		t.Fatal("swap relief switch did not turn back on")
	}
	settings.WaitFor(uitest.Named("Swap"))
	alerts := uitest.Named("Memory pop-ups").Role("combo box")
	settings.ScrollTo(alerts.Described("Critical only"))
	settings.Click(alerts)
	settings.Activate(uitest.Named("Off").Role("menu item"))
	s.WaitSetting("memory.alerts", "off")
	settings.WaitFor(alerts.Described("Off"))
	autoClose := uitest.Named("Close apps when memory runs out").Role("check box")
	if settings.ScrollTo(autoClose).Checked() {
		t.Fatal("automatic app closure must be an explicit opt-in")
	}
	settings.Click(autoClose)
	s.WaitSetting("memory.autoClose", true)
	settings.Click(autoClose)
	s.WaitSetting("memory.autoClose", false)
}
