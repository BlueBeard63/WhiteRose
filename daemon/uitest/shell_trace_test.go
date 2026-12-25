//go:build uitest

package uitest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"whiterose/daemon/internal/uitest"
)

func TestShellTraceControllerOffByDefault(t *testing.T) {
	s := uitest.Start(t, uitest.Options{Shell: true, Env: map[string]string{"WHITEROSE_SHELL_TRACE": ""}})
	s.Bar().WaitFor(uitest.Named("Quick settings").Role("push button"))
	// Started by the test compositor: its Wayland display selects only that
	// shell, even though the ordinary UI harness shares the runtime directory.
	s.Launch("trace-check", "sh", "-c",
		`qs --no-color -p "$1" ipc show > "$HOME/trace-targets" 2>&1; printf '%s' "$?" > "$HOME/trace-query-status"`,
		"sh", filepath.Join(s.Repo, "shell"))
	if !uitest.WaitUntil(func() bool {
		_, err := os.Stat(filepath.Join(s.Home, "trace-query-status"))
		return err == nil
	}) {
		t.Fatal("isolated shell IPC query did not finish")
	}
	status, _ := os.ReadFile(filepath.Join(s.Home, "trace-query-status"))
	targets, _ := os.ReadFile(filepath.Join(s.Home, "trace-targets"))
	if string(status) != "0" || !strings.Contains(string(targets), "launcher") {
		t.Fatalf("shell IPC query failed: %s: %s", status, targets)
	}
	if strings.Contains(string(targets), "wr_trace") || strings.Contains(s.Log(), "WR_SHELL_TRACE ") {
		t.Fatal("diagnostic controller was present without its startup opt-in")
	}
}
