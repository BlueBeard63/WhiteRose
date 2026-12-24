// Package profiling records one explicitly requested, private diagnostic window.
// It has no listener, environment switch, or work on ordinary daemon startup.
package profiling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"runtime/trace"
	"sync"
	"syscall"
	"time"
)

const (
	MaxDuration   = 30 * time.Second
	MaxFileBytes  = 32 << 20
	metadataLimit = 16 << 10
)

var (
	ErrBusy      = errors.New("a diagnostic capture is already active")
	ErrSizeLimit = errors.New("profile reached its file size limit")
	errStopped   = errors.New("daemon stopped")
	captureMu    sync.Mutex
)

type Config struct {
	Kind     string
	Output   string // New directory; its existing parent must be owned and not shared-writable.
	Duration time.Duration
}

func (c Config) Validate() error {
	if c.Kind == "" {
		if c.Output != "" || c.Duration != 0 {
			return errors.New("profile output and duration require --profile")
		}
		return nil
	}
	if c.Kind != "cpu" && c.Kind != "heap" && c.Kind != "trace" {
		return errors.New("profile kind must be cpu, heap, or trace")
	}
	if c.Duration < time.Second || c.Duration > MaxDuration {
		return errors.New("profile duration must be between 1s and 30s")
	}
	if c.Output == "" {
		return errors.New("profiling requires --profile-output with a new directory")
	}
	name := filepath.Base(filepath.Clean(c.Output))
	if name == "." || name == ".." || name == string(filepath.Separator) {
		return errors.New("profile output must name a new directory")
	}
	return nil
}

type Artifact struct {
	Name      string `json:"name"`
	Bytes     int64  `json:"bytes"`
	ErrorCode string `json:"error_code,omitempty"`
}

// Report contains bounded metadata, never command lines, environment or settings.
// The profile/trace contents themselves must still be treated as private.
type Report struct {
	Schema          int        `json:"schema"`
	Kind            string     `json:"kind"`
	State           string     `json:"state"`
	Reason          string     `json:"reason"`
	Complete        bool       `json:"complete"`
	RequestedNS     int64      `json:"requested_ns"`
	ElapsedNS       int64      `json:"elapsed_ns"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      time.Time  `json:"finished_at,omitzero"`
	GoVersion       string     `json:"go_version"`
	GOOS            string     `json:"goos"`
	GOARCH          string     `json:"goarch"`
	GOMAXPROCS      int        `json:"gomaxprocs"`
	MemProfileRate  int        `json:"mem_profile_rate"`
	ForcedGC        bool       `json:"forced_gc"`
	FileLimitBytes  int64      `json:"file_limit_bytes"`
	IncludesStartup bool       `json:"includes_daemon_startup"`
	Artifacts       []Artifact `json:"artifacts"`
}

type Capture struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
	result Report // Published by closing done; no concurrent reads before that.
}

func (c *Capture) Wait() Report {
	<-c.done
	return c.result
}

// Stop is idempotent and waits for profiler buffers and private files to close.
func (c *Capture) Stop() Report {
	c.cancel(errStopped)
	return c.Wait()
}

type engine struct {
	cpuStart   func(io.Writer) error
	cpuStop    func()
	traceStart func(io.Writer) error
	traceStop  func()
	heap       func(io.Writer) error
}

func nativeEngine() engine {
	return engine{pprof.StartCPUProfile, pprof.StopCPUProfile, trace.Start, trace.Stop, pprof.WriteHeapProfile}
}

type timerFactory func(time.Duration) (<-chan time.Time, func())

func newTimer(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTimer(d)
	return t.C, func() { t.Stop() }
}

// Start is a no-op for a zero Config: no files, goroutines, timers or runtime
// profiling switches. Enabled captures never alter GC rates or force a GC.
func Start(ctx context.Context, config Config) (*Capture, error) {
	return start(ctx, config, nativeEngine(), newTimer, MaxFileBytes)
}

func start(parent context.Context, config Config, backend engine, timer timerFactory, fileLimit int64) (*Capture, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if config.Kind == "" {
		return nil, nil
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	// CPU and trace profilers are process-global. Also serialize heap captures
	// so a diagnostic never silently changes another diagnostic's conditions.
	if !captureMu.TryLock() {
		return nil, ErrBusy
	}
	handedOff := false
	defer func() {
		if !handedOff {
			captureMu.Unlock()
		}
	}()
	output, err := privateOutput(config.Output)
	if err != nil {
		return nil, err
	}
	files := []*limitedFile{}
	failure := make(chan struct{}, 1)
	open := func(name string) (*limitedFile, error) {
		f, err := output.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, err
		}
		value := &limitedFile{file: f, name: name, limit: fileLimit, failure: failure}
		files = append(files, value)
		return value, nil
	}
	report := Report{
		Schema: 1, Kind: config.Kind, State: "running", Reason: "recording",
		RequestedNS: int64(config.Duration), StartedAt: time.Now().UTC(), GoVersion: runtime.Version(),
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, GOMAXPROCS: runtime.GOMAXPROCS(0),
		MemProfileRate: runtime.MemProfileRate, FileLimitBytes: fileLimit, IncludesStartup: true,
	}
	began := time.Now() // Retain the monotonic clock for elapsed time and the timer.
	finish := func(state, reason string) Report {
		report.State, report.Reason = state, reason
		for _, f := range files {
			artifact := f.close()
			report.Artifacts = append(report.Artifacts, artifact)
			if artifact.ErrorCode != "" {
				report.State, report.Reason = "failed", artifact.ErrorCode
			}
		}
		report.FinishedAt, report.ElapsedNS = time.Now().UTC(), int64(time.Since(began))
		report.Complete = report.State == "complete"
		if err := writeReport(output, report); err != nil {
			// The initial manifest is already incomplete; do not claim success
			// when final metadata cannot be written.
			report.State, report.Reason, report.Complete = "failed", "metadata_failed", false
		}
		output.Close()
		return report
	}
	if err := writeReport(output, report); err != nil {
		output.Close()
		return nil, err
	}
	var stop func()
	var lastHeap *limitedFile
	begin := func() error {
		switch config.Kind {
		case "cpu":
			f, err := open("cpu.pprof")
			if err != nil {
				return err
			}
			if err := backend.cpuStart(f); err != nil {
				return err
			}
			stop = backend.cpuStop
		case "trace":
			f, err := open("runtime.trace")
			if err != nil {
				return err
			}
			if err := backend.traceStart(f); err != nil {
				return err
			}
			stop = backend.traceStop
		case "heap":
			first, err := open("heap-start.pprof")
			if err != nil {
				return err
			}
			lastHeap, err = open("heap-end.pprof")
			if err != nil {
				return err
			}
			return backend.heap(first)
		}
		return nil
	}
	if err := begin(); err != nil {
		finish("failed", "start_failed")
		return nil, fmt.Errorf("cannot start %s capture: %w", config.Kind, err)
	}
	ctx, cancel := context.WithCancelCause(parent)
	capture := &Capture{cancel: cancel, done: make(chan struct{})}
	deadline, stopTimer := timer(config.Duration - time.Since(began))
	go func() {
		defer func() {
			captureMu.Unlock()
			close(capture.done)
		}()
		defer cancel(nil)
		defer stopTimer()
		state, reason := "complete", "duration_elapsed"
		select {
		case <-ctx.Done():
			state, reason = "cancelled", "context_cancelled"
			if errors.Is(context.Cause(ctx), errStopped) {
				reason = "daemon_exit"
			}
		case <-failure:
			state, reason = "failed", "write_failed"
		case <-deadline:
		}
		if stop != nil {
			stop() // Stop only the profiler whose Start succeeded.
		}
		if lastHeap != nil {
			if err := backend.heap(lastHeap); err != nil {
				state, reason = "failed", "write_failed"
			}
		}
		capture.result = finish(state, reason)
	}()
	handedOff = true
	return capture, nil
}

func privateOutput(path string) (*os.Root, error) {
	path = filepath.Clean(path)
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	info, err := parent.Stat(".")
	if err != nil {
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) || info.Mode().Perm()&0o022 != 0 {
		return nil, errors.New("profile parent must belong to this user and not be group/world writable")
	}
	name := filepath.Base(path)
	if err := parent.Mkdir(name, 0o700); err != nil {
		return nil, err // Never reuse, truncate, chmod or remove an existing path.
	}
	return parent.OpenRoot(name)
}

func writeReport(root *os.Root, value Report) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > metadataLimit {
		return errors.New("profile metadata exceeds its size limit")
	}
	f, err := root.OpenFile("capture.next.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return root.Rename("capture.next.json", "capture.json")
}

// Runtime writers can call Write from their own goroutines. Signal failure but
// never stop a runtime profiler inside Write: Stop waits for that writer.
type limitedFile struct {
	mu      sync.Mutex
	file    *os.File
	name    string
	limit   int64
	bytes   int64
	err     error
	code    string
	failure chan<- struct{}
}

func (f *limitedFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	over := int64(len(p)) > f.limit-f.bytes
	if over {
		p = p[:f.limit-f.bytes]
	}
	n, err := f.file.Write(p)
	f.bytes += int64(n)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	if err == nil && over {
		err = ErrSizeLimit
	}
	if err != nil {
		f.err, f.code = err, "write_failed"
		if errors.Is(err, ErrSizeLimit) {
			f.code = "size_limit"
		}
		select {
		case f.failure <- struct{}{}:
		default:
		}
	}
	return n, err
}

func (f *limitedFile) close() Artifact {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.file.Close(); err != nil && f.code == "" {
		f.code = "close_failed"
	}
	return Artifact{Name: f.name, Bytes: f.bytes, ErrorCode: f.code}
}
