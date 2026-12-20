//go:build uitest

package uitest_test

import (
	"testing"

	"whiterose/daemon/internal/uitest"
)

func TestOverviewTucksTheIdleIslandOnAnEmptyWorkspace(t *testing.T) {
	for _, style := range []string{"gnome", "niri"} {
		t.Run(style, func(t *testing.T) {
			s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: map[string]any{
				"overview.style": style, "memory.alerts": "off",
			}})
			bar := s.Bar()
			apps := uitest.Named("Apps").Role("push button")
			bar.Hover(apps)
			s.Press("super+w")
			s.Layer("whiterose-overview")
			bar.Gone(apps)
			bar.WaitFor(uitest.Named("Quick settings"))
			s.Press("Escape")
			bar.WaitFor(apps)
		})
	}
}

func TestSuperInOverviewFocusesItsSearchNotTheIsland(t *testing.T) {
	for _, style := range []string{"gnome", "niri"} {
		t.Run(style, func(t *testing.T) {
			for _, superTap := range []bool{false, true} {
				name := "launcher"
				if superTap {
					name = "overview"
				}
				t.Run(name, func(t *testing.T) {
					s := uitest.Start(t, uitest.Options{Shell: true, LegacyShortcuts: true, Settings: map[string]any{
						"overview.style": style, "overview.superTap": superTap,
					}})
					bar := s.Bar()
					s.Press("super+w")
					ov := s.Layer("whiterose-overview")
					search := uitest.Named("Search").Role("text")
					// Settings arrive asynchronously. In niri mode the
					// search is hidden until explicitly requested.
					if style == "niri" {
						ov.Gone(search)
					}
					s.Press("super")
					ov.WaitFor(search)
					bar.Gone(search)
					if !uitest.WaitUntil(func() bool { n, ok := ov.Find(search); return ok && n.Focused() }) {
						t.Fatal("SUPER did not focus the overview search")
					}
					ov.Type("12*7")
					ov.WaitFor(uitest.Named("= 84").Role("list item"))
					// Repeated taps retain the query and never open a second
					// launcher or toggle the overview closed.
					s.Press("super")
					ov.WaitFor(search)
					bar.Gone(search)
					if got := ov.Text(search); got != "12*7" {
						t.Fatalf("SUPER changed the overview query: %q", got)
					}
					ov.Type("+1")
					ov.WaitFor(uitest.Named("= 85").Role("list item"))
					s.Press("Escape")
					if !uitest.WaitUntil(func() bool { return !s.HasLayer("whiterose-overview") }) {
						t.Fatal("Escape did not close the overview")
					}
				})
			}
		})
	}
}
