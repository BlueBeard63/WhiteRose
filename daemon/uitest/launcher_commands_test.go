//go:build uitest

package uitest_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"whiterose/daemon/internal/uitest"
)

// The real scanner ingests generated command names; no search result is executed.
func TestLauncherCommandInventoryStillServesAllAndCommands(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{"wr-command-fixture-alpha", "wr-command-fixture-beta", ".wr-command-fixture-hidden"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	qs, err := exec.LookPath("qs")
	if err != nil {
		t.Fatal(err)
	}
	qs, err = filepath.Abs(qs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(qs, filepath.Join(bin, "qs")); err != nil {
		t.Fatal(err)
	}
	s := uitest.Start(t, uitest.Options{Shell: true, Env: map[string]string{
		"PATH": bin + ":/usr/bin:/bin", "WHITEROSE_SHELL_TRACE": "",
	}})
	bar := s.Bar()
	search := uitest.Named("Search").Role("text")
	for range 2 {
		bar.Press("super")
		bar.WaitFor(search)
		bar.Type("wr-command-fixture-alpha")
		bar.WaitFor(uitest.Named("wr-command-fixture-alpha").Role("list item").Described("Run"))
		bar.Press("ctrl+a")
		bar.Type("wr-command-fixture-")
		bar.Click(uitest.Named("Commands").Role("radio button"))
		bar.WaitFor(uitest.Named("wr-command-fixture-alpha").Role("list item").Described("Run"))
		bar.WaitFor(uitest.Named("wr-command-fixture-beta").Role("list item").Described("Run"))
		bar.Press("Escape")
		bar.Gone(search)
	}
}
