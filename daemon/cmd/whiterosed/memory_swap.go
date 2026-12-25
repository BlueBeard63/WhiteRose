package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"whiterose/daemon/internal/memwatch"
)

func (m *memWatch) readSwap() (memwatch.SwapSample, memwatch.PSI, bool) {
	info, e1 := os.ReadFile(filepath.Join(m.proc, "meminfo"))
	vm, e2 := os.ReadFile(filepath.Join(m.proc, "vmstat"))
	io, _ := os.ReadFile(filepath.Join(m.proc, "pressure/io"))
	if e1 != nil || e2 != nil {
		return memwatch.SwapSample{}, memwatch.ParsePSI(string(io)), false
	}
	s, ok := memwatch.ParseSwap(string(info), string(vm))
	return s, memwatch.ParsePSI(string(io)), ok
}

func (m *memWatch) swapReliefEnabled() bool {
	on := true
	if m.st != nil {
		_ = m.st.GetInto("memory.swapRelief", &on)
	}
	return on
}

// relieveSwap only requests reclaim of disposable file cache from our own
// app scopes. It never disables swap, changes swappiness globally, kills an
// app, clears system-wide caches, or escalates privileges. Unsupported or
// non-delegated cgroups are reported, not worked around with sudo.
func (m *memWatch) relieveSwap(now time.Time, s memwatch.SwapStatus, io memwatch.PSI) {
	if !s.Stalling {
		return
	}
	m.mu.Lock()
	if !m.swapReliefEnabled() {
		m.relief = "disabled"
		m.mu.Unlock()
		return
	}
	if m.reliefRunning || (!m.lastRelief.IsZero() && now.Sub(m.lastRelief) < 2*time.Minute) {
		m.mu.Unlock()
		return
	}
	// Even clean-page reclaim can involve writeback in the kernel. Don't
	// ask it to scan while the disk is already badly backed up.
	if io.Some10 >= 20 {
		m.relief = "io_busy"
		m.mu.Unlock()
		return
	}
	m.lastRelief, m.reliefRunning, m.relief = now, true, "reclaiming"
	m.mu.Unlock()
	go func() {
		attempted := m.reclaimDisposable()
		m.mu.Lock()
		defer m.mu.Unlock()
		m.reliefRunning = false
		if attempted {
			m.relief = "attempted"
		} else {
			m.relief = "unavailable"
		}
	}()
}

func (m *memWatch) reclaimDisposable() bool {
	entries, _ := os.ReadDir(m.slice)
	budget := int64(128 << 20)
	attempted := false
	for _, entry := range entries {
		id, ok := memwatch.ParseUnit(entry.Name())
		if !ok || !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || m.protected(id) {
			continue
		}
		if !m.swapReliefEnabled() {
			break
		}
		dir := filepath.Join(m.slice, entry.Name())
		stat, err := os.ReadFile(filepath.Join(dir, "memory.stat"))
		if err != nil {
			continue
		}
		n := min(memwatch.DisposableCache(string(stat)), budget)
		if n == 0 {
			continue
		}
		path := filepath.Join(dir, "memory.reclaim")
		request := []byte(fmt.Sprintf("%d swappiness=0", n))
		budget -= n
		// Open only an existing kernel control. Never create arbitrary files,
		// follow a symlink, or fall back to reclaim without swappiness=0:
		// that could push anonymous app memory INTO swap.
		var reclaimErr error
		if m.reclaimCache != nil {
			reclaimErr = m.reclaimCache(path, request)
		} else {
			reclaimErr = writeReclaim(path, request)
		}
		if reclaimErr == nil || errors.Is(reclaimErr, syscall.EAGAIN) {
			attempted = true
		}
		if budget == 0 {
			break
		}
	}
	return attempted
}

func writeReclaim(path string, request []byte) error {
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	_, err = f.Write(request)
	return err
}
