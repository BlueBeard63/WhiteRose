package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"whiterose/daemon/internal/crash"
	"whiterose/daemon/internal/memwatch"
	"whiterose/daemon/internal/server"
	"whiterose/daemon/internal/store"
)

// A fake app.slice and /proc: `apps` unit → [MB, pid...].
func fakeMemory(t *testing.T, availMB int, psi string, apps map[string][]int) *memWatch {
	t.Helper()
	root := t.TempDir()
	slice, proc := filepath.Join(root, "app.slice"), filepath.Join(root, "proc")
	os.MkdirAll(filepath.Join(proc, "pressure"), 0o755)
	os.WriteFile(filepath.Join(proc, "meminfo"), []byte("MemTotal: "+strconv.Itoa(16*1024*1024)+" kB\nMemAvailable: "+strconv.Itoa(availMB*1024)+" kB\n"), 0o644)
	os.WriteFile(filepath.Join(proc, "pressure", "memory"), []byte(psi), 0o644)
	var events []any
	m := &memWatch{slice: slice, proc: proc, terminal: "ptyxis", now: time.Now,
		suspects: map[string]bool{}, wake: make(chan struct{}, 1),
		broadcast: func(e any) { events = append(events, e) }}
	for unit, v := range apps {
		d := filepath.Join(slice, unit)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "memory.current"), []byte(strconv.Itoa(v[0]<<20)), 0o644)
		os.WriteFile(filepath.Join(d, "cgroup.kill"), nil, 0o644) // (the kernel's file)
		var pids []string
		for _, p := range v[1:] {
			pids = append(pids, strconv.Itoa(p))
			os.MkdirAll(filepath.Join(proc, strconv.Itoa(p)), 0o755)
			os.WriteFile(filepath.Join(proc, strconv.Itoa(p), "oom_score_adj"), []byte("300"), 0o644)
		}
		os.WriteFile(filepath.Join(d, "cgroup.procs"), []byte(strings.Join(pids, "\n")+"\n"), 0o644)
	}
	t.Cleanup(func() { _ = events })
	return m
}

func reqName(n string) server.Request { return server.Request{Name: n} }

func optInAutoClose(t *testing.T, m *memWatch) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.SetValue("memory.autoClose", true); err != nil {
		t.Fatal(err)
	}
	m.st = st
}

func TestMemoryCriticalWarnsWithoutClosingByDefault(t *testing.T) {
	for _, withStore := range []bool{false, true} {
		m := fakeMemory(t, 300, "some avg10=80\nfull avg10=45\n",
			map[string][]int{"app-gnome-firefox-1.scope": {3000, 101}})
		m.state = t.TempDir()
		if withStore {
			st, err := store.Open(filepath.Join(t.TempDir(), "settings.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			m.st = st
		}
		now := time.Unix(1000, 0)
		m.now = func() time.Time { return now }
		m.check()
		if m.current != nil {
			t.Fatal("one critical sample should not open a warning")
		}
		now = now.Add(6 * time.Second)
		m.check()
		if m.autoClose() || m.current == nil || m.current["event"] != "memory_warning" {
			t.Fatalf("default critical pressure should only warn: %v", m.current)
		}
		if len(crash.List(m.state)) != 0 {
			t.Fatal("default policy wrote an automatic-closure record")
		}
		path := filepath.Join(m.slice, "app-gnome-firefox-1.scope", "cgroup.kill")
		if b, _ := os.ReadFile(path); len(b) != 0 {
			t.Fatal("default policy closed an app")
		}
	}
}

func TestMemoryWarnsOncePerCriticalEpisode(t *testing.T) {
	calm := "some avg10=0.00 avg60=0 avg300=0 total=0\nfull avg10=0.00 avg60=0 avg300=0 total=0\n"
	apps := map[string][]int{
		"app-gnome-firefox-1.scope":                    {9000, 101, 102}, // more than half of 16 GB
		"app-whiterose-org.gnome.Ptyxis-1-0.scope":     {12000, 103},     // bigger, but the terminal
		"app-whiterose-org.gnome.Calculator-1-1.scope": {80, 104},
		`app-gnome\x2dsession\x2dmanager.slice`:        {50},
	}
	var got []any
	m := fakeMemory(t, 8000, calm, apps)
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	m.broadcast = func(e any) { got = append(got, e) }
	m.check()
	if m.level.String() != "calm" || len(got) != 0 {
		t.Fatalf("calm: %v %v", m.level, got)
	}
	// Firefox holds over half: an informational suspect only. Even a large
	// legitimate workload must not silently become the kernel's next victim.
	for _, pid := range []string{"101", "102"} {
		if b, _ := os.ReadFile(filepath.Join(m.proc, pid, "oom_score_adj")); string(b) != "300" {
			t.Errorf("pid %s: %s", pid, b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(m.proc, "103", "oom_score_adj")); string(b) != "300" {
		t.Errorf("the terminal was raised: %s", b)
	}

	setAvailable := func(kb int) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(m.proc, "meminfo"),
			[]byte(fmt.Sprintf("MemTotal: 16777216 kB\nMemAvailable: %d kB\n", kb)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setAvailable(1048576)
	m.check()
	now = now.Add(6 * time.Second)
	m.check()
	if len(got) != 0 || m.level != memwatch.Tight {
		t.Fatalf("tight pressure should stay in diagnostics: %v", got)
	}
	ops := m.ops()
	st, _ := ops["memory_status"](reqName(""))
	s := st.(map[string]any)
	if s["level"] != "tight" || s["total"].(int64) != 16<<30 {
		t.Errorf("%v", s)
	}
	b, _ := json.Marshal(s["apps"])
	if !strings.Contains(string(b), `"id":"org.gnome.Ptyxis","bytes":12582912000,"growing":false,"suspect":false,"kept":"terminal"`) ||
		!strings.Contains(string(b), `"id":"firefox","bytes":9437184000,"growing":false,"suspect":true,"kept":""`) {
		t.Errorf("%s", b)
	}
	setAvailable(307200)
	m.check()
	now = now.Add(6 * time.Second)
	m.check()
	if len(got) != 1 || m.current["app"].(memwatch.Suspect).ID != "" {
		t.Fatalf("expected one system warning without an app: %v", got)
	}
	ops["memory_snooze"](reqName(""))
	if cur, _ := ops["memory_warning"](reqName("")); cur != nil {
		t.Errorf("dismissed, got %v", cur)
	}
	// A new largest app isn't a new pressure episode.
	os.WriteFile(filepath.Join(m.slice, "app-gnome-firefox-1.scope", "memory.current"), []byte("1048576"), 0o644)
	now = now.Add(20 * time.Minute)
	m.check()
	if len(got) != 2 || got[1].(map[string]any)["event"] != "memory_warning_cleared" {
		t.Fatalf("warned again after dismissal: %v", got)
	}
	setAvailable(8388608)
	m.check()
	now = now.Add(12 * time.Second)
	m.check()
	setAvailable(307200)
	m.check()
	now = now.Add(6 * time.Second)
	m.check()
	if len(got) != 3 || m.current == nil {
		t.Fatalf("did not warn on a new critical episode: %v", got)
	}
	setAvailable(1048576)
	m.check()
	if len(got) != 4 || m.current != nil {
		t.Fatalf("a recovered episode kept its warning: %v", got)
	}
}

func TestMemoryAlertsOffDoesNotTurnOffMonitoring(t *testing.T) {
	m := fakeMemory(t, 300, "", nil)
	st, err := store.Open(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m.st = st
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	m.check()
	now = now.Add(6 * time.Second)
	m.check()
	if m.current == nil {
		t.Fatal("missing the default warning")
	}
	if err := st.SetValue("memory.alerts", "off"); err != nil {
		t.Fatal(err)
	}
	m.check()
	if m.current != nil || m.level != memwatch.Critical {
		t.Fatalf("off should hide the warning, not discard the pressure reading: %v, %v", m.current, m.level)
	}
}

func TestMemoryClose(t *testing.T) {
	// A real process to close.
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	m := fakeMemory(t, 8000, "", map[string][]int{"app-gnome-sleep-1.scope": {10, cmd.Process.Pid}})
	m.apps = m.readApps()
	m.proc = "/proc" // the pidfd gate must validate the real process
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	if err := m.close("../../etc"); err == nil {
		t.Error("closed a path")
	}
	if err := m.close("app-gnome-gone-2.scope"); err == nil {
		t.Error("closed an app that isn't there")
	}
	if err := m.close("app-gnome-sleep-1.scope"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		cmd.Process.Kill()
		t.Fatal("not closed")
	}
	// A manual Close never schedules force end, even if a stale proc list
	// still claims the process is there.
	if b, _ := os.ReadFile(filepath.Join(m.slice, "app-gnome-sleep-1.scope", "cgroup.kill")); len(b) != 0 {
		t.Errorf("cgroup.kill %q", b)
	}
}

// Critical: the worst unprotected app is closed by itself, once, with a
// crash record; protected apps never; not with memory.autoClose off.
func TestMemoryCriticalCloses(t *testing.T) {
	stall := "some avg10=60.00 avg60=0 avg300=0 total=0\nfull avg10=35.00 avg60=0 avg300=0 total=0\n"
	apps := map[string][]int{
		"app-gnome-firefox-1.scope":                {3000},
		"app-whiterose-org.gnome.Ptyxis-1-0.scope": {6000}, // the terminal: bigger, never closed
	}
	m := fakeMemory(t, 1500, stall, apps) // stalling, and under a tenth left
	optInAutoClose(t, m)
	m.state = t.TempDir()
	m.version = "0.3.1"
	// Policy test only: real process identity/signal safety is tested above
	// and in internal/tasks. Never signal fixture PIDs.
	m.endApp = func(string, string, bool) error { return nil }
	now := time.Now()
	m.now = func() time.Time { return now }
	var got []map[string]any
	m.broadcast = func(e any) { got = append(got, e.(map[string]any)) }
	m.check()
	if len(got) != 0 || len(crash.List(m.state)) != 0 {
		t.Fatalf("a brief critical sample prompted or closed an app: %v", got)
	}
	got = nil
	now = now.Add(6 * time.Second)
	m.check()
	if len(got) != 1 || got[0]["event"] != "memory_closed" {
		t.Fatalf("%v", got)
	}
	if app := got[0]["app"].(memwatch.Suspect); app.ID != "firefox" {
		t.Errorf("closed %+v", app)
	}
	recs := crash.List(m.state)
	if len(recs) != 1 || recs[0].What != crash.Memory || recs[0].App != "firefox" || got[0]["record"] != recs[0].ID {
		t.Errorf("records %+v, event %v", recs, got[0]["record"])
	}
	if recs[0].Describe() != "Closed firefox to free memory" {
		t.Errorf("%q", recs[0].Describe())
	}
	// Right after: not another one (the memory needs time to come back).
	m.check()
	if len(got) != 1 {
		t.Errorf("closed again straight away: %v", got)
	}
	// A shell connecting now hears about it.
	if cur, _ := m.ops()["memory_warning"](reqName("")); cur.(map[string]any)["event"] != "memory_closed" {
		t.Errorf("%v", cur)
	}

	// Only the terminal left: nothing is closed.
	m2 := fakeMemory(t, 1500, stall, map[string][]int{"app-whiterose-org.gnome.Ptyxis-1-0.scope": {6000}})
	optInAutoClose(t, m2)
	m2.state = t.TempDir()
	var got2 []any
	m2.broadcast = func(e any) { got2 = append(got2, e) }
	m2.now = func() time.Time { return now }
	m2.check()
	now = now.Add(6 * time.Second)
	m2.check()
	if len(got2) != 1 || got2[0].(map[string]any)["app"].(memwatch.Suspect).Reason != "pressure" || len(crash.List(m2.state)) != 0 {
		t.Errorf("closed a protected app: %v", got2)
	}
}

func TestMemoryWarningNeverChangesKillOrderAndSuspicionClears(t *testing.T) {
	unit := "snap.firefox.firefox-fe876cd0-5b04-46ab-8fac-760ae1c36dc3.scope"
	m := fakeMemory(t, 300, "some avg10=80\nfull avg10=45\n", map[string][]int{unit: {9000, 101}})
	m.check()
	if !m.suspects[unit] || len(m.apps) != 1 || m.apps[0].ID != "firefox" {
		t.Fatal("Snap workload wasn't observed")
	}
	score := filepath.Join(m.proc, "101", "oom_score_adj")
	if b, _ := os.ReadFile(score); string(b) != "300" {
		t.Fatal("warning-only policy changed the OOM score")
	}
	os.WriteFile(filepath.Join(m.slice, unit, "memory.current"), []byte("1048576"), 0o644)
	m.check()
	if m.suspects[unit] {
		t.Fatal("suspicion stuck after memory shrank")
	}
}

func TestMemoryCloseRejectsProtectedReplacedAndUnsafeScopes(t *testing.T) {
	unit := "app-gnome-sleep-1.scope"
	m := fakeMemory(t, 8000, "", map[string][]int{unit: {10, 101}})
	m.apps = m.readApps()
	warning := memwatch.Suspect{App: m.apps[0], Reason: "biggest"}
	m.terminal = "sleep"
	if err := m.close(unit); err == nil {
		t.Fatal("manual memory action ended a protected app")
	}
	m.terminal = "ptyxis"
	// Even with a valid identity, incomplete/unowned process data fails closed.
	if err := m.close(unit); err == nil {
		t.Fatal("unsafe fixture process accepted")
	}
	dir := filepath.Join(m.slice, unit)
	if err := os.Rename(dir, dir+".old"); err != nil {
		t.Fatal(err)
	}
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "cgroup.procs"), nil, 0o644)
	if err := m.close(unit); err == nil {
		t.Fatal("replacement scope accepted a stale warning")
	}
	// A newer reading does not authorize an OLD warning to close its
	// replacement merely because the unit name has been reused.
	m.apps = m.readApps()
	m.current = map[string]any{"event": "memory_warning", "app": warning}
	if _, err := m.ops()["memory_close"](reqName(unit)); err == nil {
		t.Fatal("old warning closed a replacement from a newer reading")
	}
}

func TestMemoryCriticalMustRemainCriticalBeforeAutomaticClosure(t *testing.T) {
	unit := "app-gnome-firefox-1.scope"
	m := fakeMemory(t, 300, "", map[string][]int{unit: {3000}})
	optInAutoClose(t, m)
	m.state = t.TempDir()
	calls := 0
	m.endApp = func(string, string, bool) error { calls++; return nil }
	now := time.Now()
	m.now = func() time.Time { return now }
	m.check()
	now = now.Add(3 * time.Second)
	os.WriteFile(filepath.Join(m.proc, "meminfo"), []byte("MemTotal: 16777216 kB\nMemAvailable: 8388608 kB\n"), 0o644)
	m.check()
	now = now.Add(10 * time.Second)
	os.WriteFile(filepath.Join(m.proc, "meminfo"), []byte("MemTotal: 16777216 kB\nMemAvailable: 307200 kB\n"), 0o644)
	m.check()
	if calls != 0 || len(crash.List(m.state)) != 0 {
		t.Fatal("separate short spikes were treated as sustained critical pressure")
	}
}

// An app is judged by its own memory (memory.stat anon), not everything
// charged to its scope: 12 GB of files in a RAM /tmp brought back by a
// swapoff run in a terminal tab aren't that tab's, and closing it wouldn't
// free them (2026-11-14). Firefox, with 3 GB of its own, is named instead.
func TestMemoryCountsAnAppsOwnMemory(t *testing.T) {
	calm := "some avg10=0.00 avg60=0 avg300=0 total=0\nfull avg10=0.00 avg60=0 avg300=0 total=0\n"
	apps := map[string][]int{
		"app-gnome-firefox-1.scope":           {3000, 101},
		"app-gnome-org.example.Notes-1.scope": {12000, 102},
	}
	var got []any
	m := fakeMemory(t, 1000, calm, apps)
	m.broadcast = func(e any) { got = append(got, e) }
	stat := func(unit string, anonMB, shmemMB int) {
		s := fmt.Sprintf("anon %d\nfile %d\nshmem %d\n", anonMB<<20, shmemMB<<20, shmemMB<<20)
		os.WriteFile(filepath.Join(m.slice, unit, "memory.stat"), []byte(s), 0o644)
	}
	stat("app-gnome-firefox-1.scope", 2900, 0)
	stat("app-gnome-org.example.Notes-1.scope", 10, 11900)
	m.check()
	if largest, ok := m.tr.Worst(m.apps, m.total, "", m.protected); len(got) != 0 || !ok || largest.ID != "firefox" {
		t.Fatalf("expected quiet monitoring with Firefox, not Notes, the largest app: %v, %+v", got, largest)
	}
	for _, a := range m.readApps() {
		if a.ID == "org.example.Notes" && a.Bytes != 10<<20 {
			t.Errorf("Notes counted as %d MB", a.Bytes>>20)
		}
	}
}

// 2026-11-14: a test run in a Ptyxis tab started 16 linkers at 1 GB each.
// Everything stalled with two thirds of memory free, and the watcher closed
// Resources (195 MB), then 15 s later Ptyxis itself ($TERMINAL said
// Ghostty), freeing nothing. Now: stalling with memory free only warns; a
// small app isn't closed even when memory is short; and the terminal and
// its tab (with the build in it) are never touched.
func TestMemoryLeavesTheBuildAndBystandersAlone(t *testing.T) {
	stall := "some avg10=80.00 avg60=0 avg300=0 total=0\nfull avg10=45.00 avg60=0 avg300=0 total=0\n"
	apps := map[string][]int{
		"app-whiterose-net.nokyan.Resources-1-2.scope":            {195},
		"app-whiterose-org.gnome.Ptyxis-1-3.scope":                {155},
		"ptyxis-spawn-e002a034-f916-4085-9df7-1b0f13625b6d.scope": {10600},
	}
	for _, availMB := range []int{10000, 1500, 300} { // free, short, nearly none
		m := fakeMemory(t, availMB, stall, apps)
		now := time.Unix(1000, 0)
		m.now = func() time.Time { return now }
		optInAutoClose(t, m)
		m.terminal = "ghostty"
		m.state = t.TempDir()
		var got []map[string]any
		m.broadcast = func(e any) { got = append(got, e.(map[string]any)) }
		m.check()
		now = now.Add(6 * time.Second)
		m.check()
		if len(crash.List(m.state)) != 0 {
			t.Errorf("%d MB free: closed something: %v", availMB, got)
		}
		for _, e := range got {
			if e["event"] == "memory_closed" {
				t.Errorf("%d MB free: %v", availMB, e)
			}
			if app := e["app"].(memwatch.Suspect); app.ID != "" || app.Reason != "pressure" {
				t.Errorf("%d MB free: blamed a bystander: %+v", availMB, app)
			}
		}
		if availMB == 10000 && m.level != memwatch.Tight {
			t.Errorf("stalling with memory free: %v, want tight", m.level)
		}
		if (availMB == 10000 && len(got) != 0) || (availMB != 10000 && len(got) != 1) {
			t.Errorf("%d MB free: unexpected warnings: %v", availMB, got)
		}
	}
}
