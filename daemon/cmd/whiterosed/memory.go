package main

// The memory watcher (docs/plans/memory-protection.md; the judging is in
// internal/memwatch). It reads each app scope's memory every 30 s (a few
// small files) to see what grows, and every 3 s while memory is tight. A
// PSI trigger on /proc/pressure/memory wakes it as soon as things start
// waiting on memory, so it doesn't have to look often while it's calm.
//
//   - An app growing steadily for 10 minutes while not focused, or holding
//     more than half of memory, is a suspect. This is informational: observing
//     growth must never silently change the kernel's kill order.
//   - Tight: the island names the worst app ("Firefox is using 6.2 GB and
//     still growing") with Close and Not now (memory_warning events).
//   - Critical (everything stalling, or under 3% left) and memory.autoClose
//     on: the worst unprotected app is closed by itself (asked, then made
//     after 3 s), a crash record is written (so it can be reported like a
//     crash), and the island says what was closed and why (memory_closed).
//     Then 15 s to let the memory come back before closing another.
//     Only an app big enough for that to help (memwatch.WorthClosing): if
//     the worst one is small, the pressure is coming from elsewhere and it
//     is named instead, like when memory is tight.
//   - Protected apps (memory.protected, $TERMINAL and every known terminal
//     with its tabs, memwatch.Terminals) are never named, raised or closed.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"whiterose/daemon/internal/crash"
	"whiterose/daemon/internal/memwatch"
	"whiterose/daemon/internal/server"
	"whiterose/daemon/internal/store"
	"whiterose/daemon/internal/tasks"
)

type memWatch struct {
	slice     string // the user's app.slice in the cgroup tree
	proc      string // /proc
	st        *store.Store
	broadcast func(any)
	terminal  string
	now       func() time.Time

	mu            sync.Mutex
	tr            memwatch.Tracker
	level         memwatch.Level
	apps          []memwatch.App
	suspects      map[string]bool      // informational only, never changes oom_score_adj
	snoozed       map[string]time.Time // Not now: not named again until
	warned        map[string]time.Time // last named
	lastRead      time.Time
	avail         int64
	total         int64
	criticalSince time.Time
	wake          chan struct{}
	// The warning showing (nil: none): a shell that connects, or restarts,
	// asks for it (memory_warning).
	current map[string]any
	// Where crash records go ($XDG_STATE_HOME), and the last forced close.
	state         string
	version       string
	lastClosed    time.Time
	swapTracker   memwatch.SwapTracker
	swapStatus    memwatch.SwapStatus
	relief        string
	lastRelief    time.Time
	reliefRunning bool
	// Test seam; production writes only delegated memory.reclaim controls.
	reclaimCache func(string, []byte) error
	// Test seam; production shares Task manager's pidfd/identity safety gate.
	endApp func(unit, token string, force bool) error
}

func newMemWatch(st *store.Store, broadcast func(any)) *memWatch {
	uid := strconv.Itoa(os.Getuid())
	slice := filepath.Join("/sys/fs/cgroup/user.slice", "user-"+uid+".slice", "user@"+uid+".service", "app.slice")
	if appSliceOverride != "" {
		slice = appSliceOverride
	}
	return &memWatch{
		slice: slice,
		proc:  "/proc", st: st, broadcast: broadcast, terminal: defaultTerminal(), now: time.Now,
		suspects: map[string]bool{}, snoozed: map[string]time.Time{}, warned: map[string]time.Time{},
		wake:  make(chan struct{}, 1),
		state: stateHome(), version: runningVersion(),
	}
}

// defaultTerminal: $TERMINAL, else what the compositor opens when it's
// unset (compositor/src/main.rs). The daemon isn't always started with the
// session's environment, so it can't rely on $TERMINAL alone.
func defaultTerminal() string {
	if t := os.Getenv("TERMINAL"); t != "" {
		return t
	}
	return "ptyxis --standalone"
}

func stateHome() string {
	if s := os.Getenv("XDG_STATE_HOME"); s != "" {
		return s
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state")
}

// autoClose is opt-in. Warnings and safe swap relief do not require it.
func (m *memWatch) autoClose() bool {
	on := false
	if m.st != nil {
		_ = m.st.GetInto("memory.autoClose", &on)
	}
	return on
}

// (Trying it out: WHITEROSE_APP_SLICE points the watcher at a made-up
// app.slice, so nothing real is named or closed.)
func init() {
	if d := os.Getenv("WHITEROSE_APP_SLICE"); d != "" {
		appSliceOverride = d
	}
}

var appSliceOverride string

// kept: why app id is kept running: "terminal", "list" or "".
func (m *memWatch) kept(id string) string {
	switch {
	case memwatch.Protected(id, nil, m.terminal) || memwatch.IsTerminal(id):
		return "terminal"
	case m.protected(id):
		return "list"
	}
	return ""
}

func (m *memWatch) protected(id string) bool {
	var list []string
	if m.st != nil {
		_ = m.st.GetInto("memory.protected", &list)
	}
	return memwatch.Protected(id, list, m.terminal) || memwatch.IsTerminal(id)
}

// readApps: every app scope and its own memory now.
func (m *memWatch) readApps() []memwatch.App {
	entries, _ := os.ReadDir(m.slice)
	var out []memwatch.App
	for _, e := range entries {
		id, ok := memwatch.ParseUnit(e.Name())
		if !ok || !e.IsDir() {
			continue
		}
		dir := filepath.Join(m.slice, e.Name())
		token, err := tasks.ScopeIdentity(dir)
		if err != nil {
			continue
		}
		// Its own memory (memwatch.OwnBytes), else everything charged to it.
		var n int64
		if b, err := os.ReadFile(filepath.Join(m.slice, e.Name(), "memory.stat")); err == nil {
			n, ok = memwatch.OwnBytes(string(b))
		} else {
			ok = false
		}
		if !ok {
			b, err := os.ReadFile(filepath.Join(m.slice, e.Name(), "memory.current"))
			if err != nil {
				continue
			}
			n, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		}
		// Don't attach a replacement scope's memory to the old identity.
		if current, err := tasks.ScopeIdentity(dir); err != nil || current != token {
			continue
		}
		out = append(out, memwatch.App{Unit: e.Name(), ID: id, Bytes: n, Token: token})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	return out
}

// readMemory: available and total (bytes), and the pressure.
func (m *memWatch) readMemory() (avail, total int64, p memwatch.PSI) {
	if b, err := os.ReadFile(filepath.Join(m.proc, "meminfo")); err == nil {
		for l := range strings.SplitSeq(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			n, _ := strconv.ParseInt(f[1], 10, 64)
			switch f[0] {
			case "MemAvailable:":
				avail = n << 10
			case "MemTotal:":
				total = n << 10
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(m.proc, "pressure/memory")); err == nil {
		p = memwatch.ParsePSI(string(b))
	}
	return avail, total, p
}

// focusedApp: the app id with the keyboard (from the compositor), "" if
// unknown. Asked only when something looks like it's growing.
func focusedApp() string {
	w, _ := compositorState()
	if w == nil {
		return ""
	}
	var ev struct {
		Windows []struct {
			AppID   *string `json:"app_id"`
			Focused bool    `json:"focused"`
		} `json:"windows"`
	}
	if json.Unmarshal(w, &ev) != nil {
		return ""
	}
	for _, x := range ev.Windows {
		if x.Focused && x.AppID != nil {
			return *x.AppID
		}
	}
	return ""
}

// check reads everything once and acts on it.
func (m *memWatch) check() {
	apps := m.readApps()
	avail, total, psi := m.readMemory()
	swap, io, swapOK := m.readSwap()
	now := m.now()

	m.mu.Lock()
	m.tr.Add(now, apps)
	m.apps, m.lastRead, m.avail, m.total = apps, now, avail, total
	m.level = memwatch.Judge(psi, avail, total)
	if swapOK {
		m.swapStatus = m.swapTracker.Observe(now, swap, os.Getpagesize(), psi, io)
	} else {
		m.swapStatus, m.swapTracker = memwatch.SwapStatus{}, memwatch.SwapTracker{}
	}
	if m.swapStatus.Stalling {
		// Active swap plus memory/disk stalls merits a warning, not a kill
		// merely because cold pages occupy most of the swap device.
		m.level = max(m.level, memwatch.Tight)
	}
	// (Trying it out: WHITEROSE_MEMORY_LEVEL=tight acts as if memory were
	// tight, with the real apps and their real sizes.)
	switch os.Getenv("WHITEROSE_MEMORY_LEVEL") {
	case "tight":
		m.level = max(m.level, memwatch.Tight)
	case "critical":
		m.level = memwatch.Critical
	}
	growing := false
	for _, a := range apps {
		growing = growing || m.tr.Growing(a.Unit)
	}
	level := m.level
	if level != memwatch.Critical {
		m.criticalSince = time.Time{}
	} else if m.criticalSince.IsZero() {
		m.criticalSince = now
	}
	swapStatus := m.swapStatus
	m.mu.Unlock()
	m.relieveSwap(now, swapStatus, io)

	focused := ""
	if growing || level >= memwatch.Tight {
		focused = focusedApp()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	// Recompute suspicion on every reading. Growth is not proof of a leak,
	// and warning-only mode must not alter the kernel's OOM decisions.
	m.suspects = map[string]bool{}
	for _, s := range m.tr.Suspects(apps, total, focused, m.protected) {
		m.suspects[s.Unit] = true
	}
	if level < memwatch.Tight {
		m.current = nil
		return
	}
	// A warning about an app that has since closed is moot (a notice that
	// one was closed stays until it's answered).
	if m.current != nil && m.current["event"] == "memory_warning" {
		unit := m.current["app"].(memwatch.Suspect).Unit
		if unit != "" && !hasApp(apps, unit) {
			m.current = nil
		}
	}
	w, ok := m.tr.Worst(apps, total, focused, m.protected)
	if !ok || !memwatch.WorthClosing(w.Bytes, total) {
		// A build/container outside app.slice is not an excuse to blame a
		// small foreground app or offer a destructive "Close" action.
		reason := "pressure"
		if swapStatus.Stalling {
			reason = "swap"
		}
		w = memwatch.Suspect{Reason: reason}
	}
	// Critical: closed by itself (not snoozable: the session is at stake).
	// Right after one, nothing more: the memory needs a moment to come back.
	if level == memwatch.Critical && m.autoClose() && memwatch.WorthClosing(w.Bytes, total) {
		if now.Sub(m.criticalSince) >= 6*time.Second && now.Sub(m.lastClosed) >= 15*time.Second {
			m.forceClose(w, now, avail, total)
			return
		}
	}
	if now.Before(m.snoozed[w.Unit]) || now.Sub(m.warned[w.Unit]) < 2*time.Minute {
		return
	}
	m.warned[w.Unit] = now
	m.current = map[string]any{"event": "memory_warning", "level": level.String(), "app": w,
		"available": avail, "total": total, "swap": swapStatus}
	if m.broadcast != nil {
		m.broadcast(m.current)
	}
}

func hasApp(apps []memwatch.App, unit string) bool {
	for _, a := range apps {
		if a.Unit == unit {
			return true
		}
	}
	return false
}

// forceClose closes app w as memory runs out (called with m.mu held): a
// crash record for the report flow, then close, then the island told.
func (m *memWatch) forceClose(w memwatch.Suspect, now time.Time, avail, total int64) {
	if err := m.closeLocked(w.App, 3*time.Second); err != nil {
		return
	}
	m.lastClosed = now
	id, err := crash.Write(m.state, crash.Record{What: crash.Memory, App: w.ID, Version: m.version, Time: now.UnixMilli()}, nil)
	if err != nil {
		id = ""
	}
	m.current = map[string]any{"event": "memory_closed", "app": w, "record": id, "available": avail, "total": total}
	if m.broadcast != nil {
		m.broadcast(m.current)
	}
}

// close is the warning's explicit Close action: graceful, without a hidden
// force-end timeout. Force end remains a separate Task manager action.
func (m *memWatch) close(unit string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.apps {
		if a.Unit == unit {
			return m.closeLocked(a, 0)
		}
	}
	return errors.New("that app has already closed")
}

// closeLocked shares the exact same safety gate as Task manager. Only an
// opted-in automatic recovery may escalate, and only while still critical.
func (m *memWatch) closeLocked(a memwatch.App, wait time.Duration) error {
	if m.protected(a.ID) {
		return errors.New("that app is protected")
	}
	end := m.endApp
	if end == nil {
		s := &tasks.Sampler{Proc: m.proc, Slice: m.slice, UID: os.Getuid()}
		end = s.End
	}
	if err := end(a.Unit, a.Token, false); err != nil {
		return err
	}
	if wait == 0 {
		m.poke()
		return nil
	}
	go func() {
		time.Sleep(wait)
		// Cached status can be three seconds old: don't force end after a
		// transient spike has already passed.
		avail, total, psi := m.readMemory()
		if memwatch.Judge(psi, avail, total) != memwatch.Critical {
			m.poke()
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.level == memwatch.Critical && m.autoClose() && !m.protected(a.ID) {
			_ = end(a.Unit, a.Token, true)
		}
		m.poke()
	}()
	return nil
}

// answered: the island's warning was answered (Close or Not now).
func (m *memWatch) answered() {
	m.mu.Lock()
	m.current = nil
	m.mu.Unlock()
}

func (m *memWatch) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// psiTrigger wakes the watcher when tasks stall on memory for 150 ms in a
// 2 s window (the shortest window an unprivileged trigger may use). Without
// triggers (an old kernel), the 30 s reading catches it, later.
func (m *memWatch) psiTrigger() {
	m.watchPSI("memory", "some 150000 2000000\x00")
	m.watchPSI("io", "some 400000 2000000\x00")
}

func (m *memWatch) watchPSI(resource, trigger string) {
	fd, err := unix.Open(filepath.Join(m.proc, "pressure", resource), unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	if _, err := unix.Write(fd, []byte(trigger)); err != nil {
		unix.Close(fd)
		return
	}
	go func() {
		defer unix.Close(fd)
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLPRI}}
		for {
			n, err := unix.Poll(fds, -1)
			if err != nil && err != unix.EINTR {
				return
			}
			if n > 0 {
				if fds[0].Revents&unix.POLLERR != 0 {
					return
				}
				m.poke()
			}
		}
	}()
}

func (m *memWatch) run() {
	m.psiTrigger()
	for {
		m.check()
		m.mu.Lock()
		every := 30 * time.Second
		if m.level >= memwatch.Tight {
			every = 3 * time.Second
		}
		m.mu.Unlock()
		select {
		case <-m.wake:
		case <-time.After(every):
		}
	}
}

func (m *memWatch) ops() map[string]func(server.Request) (any, error) {
	return map[string]func(server.Request) (any, error){
		// The island's Close: graceful; never implicitly force end.
		"memory_close": func(r server.Request) (any, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.current == nil || m.current["event"] != "memory_warning" {
				return nil, errors.New("that memory warning is no longer current")
			}
			a := m.current["app"].(memwatch.Suspect).App
			if a.Unit == "" || a.Unit != r.Name {
				return nil, errors.New("that app is not the current memory warning")
			}
			err := m.closeLocked(a, 0)
			if err == nil {
				m.current = nil
			}
			return nil, err
		},
		// Not now: not named again for 10 minutes.
		"memory_snooze": func(r server.Request) (any, error) {
			m.answered()
			m.mu.Lock()
			defer m.mu.Unlock()
			m.snoozed[r.Name] = m.now().Add(10 * time.Minute)
			return nil, nil
		},
		// The notice that an app was closed: seen (OK, or Report).
		"memory_seen": func(server.Request) (any, error) {
			m.answered()
			return nil, nil
		},
		// The warning showing, if any (a shell that just connected).
		"memory_warning": func(server.Request) (any, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.current == nil {
				return nil, nil
			}
			return m.current, nil
		},
		// The Settings page: how it stands, and each app's memory.
		"memory_status": func(server.Request) (any, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			type row struct {
				memwatch.App
				Growing bool `json:"growing"`
				Suspect bool `json:"suspect"`
				// Why it's kept running: "terminal", "list" (memory.protected) or "".
				Kept string `json:"kept"`
			}
			rows := []row{}
			for _, a := range m.apps {
				rows = append(rows, row{App: a, Growing: m.tr.Growing(a.Unit), Suspect: m.suspects[a.Unit], Kept: m.kept(a.ID)})
			}
			// What the watcher closed by itself, newest first.
			closed := []map[string]any{}
			for _, r := range crash.List(m.state) {
				if r.What == crash.Memory {
					closed = append(closed, map[string]any{"id": r.ID, "app": r.App, "time": r.Time})
				}
			}
			relief := m.relief
			if !m.swapReliefEnabled() {
				relief = "disabled"
			} else if relief == "disabled" {
				relief = ""
			}
			return map[string]any{"level": m.level.String(), "apps": rows, "read": m.lastRead.UnixMilli(),
				"available": m.avail, "total": m.total, "closed": closed, "terminal": m.terminal,
				"swap": m.swapStatus, "swap_relief": relief}, nil
		},
	}
}
