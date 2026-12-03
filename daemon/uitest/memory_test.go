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
}
