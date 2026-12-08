package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"whiterose/daemon/internal/memwatch"
	"whiterose/daemon/internal/server"
	"whiterose/daemon/internal/store"
)

func TestSwapStallsOutsideAppSliceWarnWithoutBlamingOrClosingSmallApps(t *testing.T) {
	m := fakeMemory(t, 8000, "", map[string][]int{"app-whiterose-calculator-1-0.scope": {80, 101}})
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(m.proc, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("meminfo", "MemTotal: 16777216 kB\nMemAvailable: 8192000 kB\nSwapTotal: 4194304 kB\nSwapFree: 1024 kB\n")
	write("vmstat", "pswpin 0\npswpout 0\n")
	write("pressure/io", "some avg10=40.00\nfull avg10=30.00\n")
	m.check()
	now = now.Add(10 * time.Second)
	m.check()
	if m.level != memwatch.Calm {
		t.Fatal("full inactive swap should be left alone")
	}
	write("vmstat", "pswpin 16384\npswpout 0\n")
	now = now.Add(10 * time.Second)
	m.check()
	if m.level != memwatch.Tight || m.current == nil || m.current["app"].(memwatch.Suspect).Reason != "swap" {
		t.Fatalf("no generic swap warning: %+v", m.current)
	}
	if m.relief != "io_busy" {
		t.Fatal("must not reclaim while disk is backed up")
	}
	if b, _ := os.ReadFile(filepath.Join(m.slice, "app-whiterose-calculator-1-0.scope", "cgroup.kill")); len(b) != 0 {
		t.Fatal("a small app was killed for external pressure")
	}
}

func TestSwapReliefDisabledIsReportedWithoutPressure(t *testing.T) {
	m := fakeMemory(t, 8000, "", nil)
	st, err := store.Open(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m.st = st
	if err := st.SetValue("memory.swapRelief", false); err != nil {
		t.Fatal(err)
	}
	m.relieveSwap(time.Now(), memwatch.SwapStatus{Stalling: true}, memwatch.PSI{})
	if m.reliefRunning || !m.lastRelief.IsZero() {
		t.Fatal("disabled relief started a background reclaim")
	}
	status, err := m.ops()["memory_status"](server.Request{})
	if err != nil || status.(map[string]any)["swap_relief"] != "disabled" {
		t.Fatalf("disabled relief status: %v %v", status, err)
	}
}

func TestWriteReclaimRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "target"), filepath.Join(dir, "memory.reclaim")
	if err := os.WriteFile(target, []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := writeReclaim(link, []byte("1 swappiness=0")); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("followed a symlink: %v", err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "unchanged" {
		t.Fatalf("symlink target changed: %q %v", b, err)
	}
}

func TestSwapCacheReliefIsBoundedUnprivilegedAndSkipsProtectedApps(t *testing.T) {
	apps := map[string][]int{"app-whiterose-ghostty-1-0.scope": {100}}
	for i := range 8 {
		apps[fmt.Sprintf("app-whiterose-app%d-1-0.scope", i)] = []int{100}
	}
	m := fakeMemory(t, 8000, "", apps)
	for unit := range apps {
		if err := os.WriteFile(filepath.Join(m.slice, unit, "memory.stat"),
			[]byte("anon 100000000\ninactive_file 1073741824\nfile_dirty 0\nfile_writeback 0\nshmem 0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var total int64
	m.reclaimCache = func(path string, request []byte) error {
		if filepath.Base(filepath.Dir(path)) == "app-whiterose-ghostty-1-0.scope" {
			t.Error("protected terminal reclaimed")
		}
		if string(request) != "33554432 swappiness=0" {
			t.Errorf("unsafe request: %q", request)
		}
		total += 32 << 20
		return syscall.EAGAIN // partial reclaim counts; don't keep retrying
	}
	if !m.reclaimDisposable() || total != 128<<20 {
		t.Fatalf("unbounded/no reclaim: %d", total)
	}
	m.reclaimCache = func(string, []byte) error { return os.ErrPermission }
	if m.reclaimDisposable() {
		t.Fatal("permission failure must not be reported as success")
	}
}

func TestSwapReliefCooldownAndNoFallbackToAnonymousReclaim(t *testing.T) {
	m := fakeMemory(t, 8000, "", map[string][]int{"app-whiterose-test-1-0.scope": {100}})
	dir := filepath.Join(m.slice, "app-whiterose-test-1-0.scope")
	os.WriteFile(filepath.Join(dir, "memory.stat"), []byte("inactive_file 1073741824\nfile_dirty 0\nfile_writeback 0\nshmem 0\n"), 0o600)
	var calls atomic.Int32
	finished := make(chan struct{}, 1)
	m.reclaimCache = func(_ string, request []byte) error {
		calls.Add(1)
		if string(request) != "33554432 swappiness=0" {
			t.Error("unsupported request was weakened")
		}
		finished <- struct{}{}
		return syscall.EINVAL // old kernel: MUST NOT retry without swappiness=0
	}
	now := time.Unix(1000, 0)
	m.relieveSwap(now, memwatch.SwapStatus{Stalling: true}, memwatch.PSI{})
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("no reclaim attempt")
	}
	m.relieveSwap(now.Add(time.Second), memwatch.SwapStatus{Stalling: true}, memwatch.PSI{})
	if calls.Load() != 1 {
		t.Fatal("cooldown missing")
	}
	if err := writeReclaim(filepath.Join(t.TempDir(), "missing"), []byte("1 swappiness=0")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("must only open an existing control")
	}
}

func TestSwapReclaimDoesNotBlockStatusOrOverlap(t *testing.T) {
	m := fakeMemory(t, 8000, "", map[string][]int{"app-whiterose-test-1-0.scope": {100}})
	dir := filepath.Join(m.slice, "app-whiterose-test-1-0.scope")
	if err := os.WriteFile(filepath.Join(dir, "memory.stat"),
		[]byte("inactive_file 1073741824\nfile_dirty 0\nfile_writeback 0\nshmem 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	m.reclaimCache = func(string, []byte) error {
		if calls.Add(1) == 1 {
			close(entered)
		}
		<-release
		return nil
	}
	defer close(release)
	now := time.Now()
	m.relieveSwap(now, memwatch.SwapStatus{Stalling: true}, memwatch.PSI{})
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("reclaim never started")
	}
	status := make(chan struct{})
	go func() {
		m.ops()["memory_status"](server.Request{})
		close(status)
	}()
	select {
	case <-status:
	case <-time.After(time.Second):
		t.Fatal("kernel reclaim blocked daemon status requests")
	}
	m.relieveSwap(now.Add(3*time.Minute), memwatch.SwapStatus{Stalling: true}, memwatch.PSI{})
	if calls.Load() != 1 {
		t.Fatal("started overlapping reclaim passes")
	}
}
