package profiling

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

type fakeEngine struct {
	calls  []string
	writer io.Writer
}

func (f *fakeEngine) backend() engine {
	return engine{
		cpuStart:   func(w io.Writer) error { f.calls = append(f.calls, "cpu_start"); f.writer = w; return nil },
		cpuStop:    func() { f.calls = append(f.calls, "cpu_stop"); _, _ = f.writer.Write([]byte("cpu end")) },
		traceStart: func(w io.Writer) error { f.calls = append(f.calls, "trace_start"); f.writer = w; return nil },
		traceStop:  func() { f.calls = append(f.calls, "trace_stop"); _, _ = f.writer.Write([]byte("trace end")) },
		heap: func(w io.Writer) error {
			f.calls = append(f.calls, "heap")
			_, err := w.Write([]byte("heap snapshot"))
			return err
		},
	}
}

func config(t *testing.T, kind string) Config {
	t.Helper()
	parent := t.TempDir()
	// testing.TempDir's numbered child uses 0777 subject to the host umask.
	// Build an explicitly private fixture rather than weakening the contract.
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	return Config{Kind: kind, Output: filepath.Join(parent, "capture"), Duration: time.Second}
}

func beginFake(t *testing.T, ctx context.Context, cfg Config, backend engine, limit int64) (*Capture, chan time.Time) {
	t.Helper()
	deadline := make(chan time.Time, 1)
	c, err := start(ctx, cfg, backend, func(time.Duration) (<-chan time.Time, func()) {
		return deadline, func() {}
	}, limit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Stop() })
	return c, deadline
}

func await(t *testing.T, c *Capture) Report {
	t.Helper()
	select {
	case <-c.done:
		return c.Wait()
	case <-time.After(5 * time.Second):
		t.Fatal("capture did not stop")
		return Report{}
	}
}

func manifest(t *testing.T, dir string) Report {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func TestDisabledConfigDoesNoRuntimeOrFilesystemWork(t *testing.T) {
	backend := engine{
		cpuStart:   func(io.Writer) error { t.Fatal("CPU profiling enabled by default"); return nil },
		traceStart: func(io.Writer) error { t.Fatal("trace enabled by default"); return nil },
		heap:       func(io.Writer) error { t.Fatal("heap snapshot enabled by default"); return nil },
	}
	capture, err := start(context.Background(), Config{}, backend,
		func(time.Duration) (<-chan time.Time, func()) { t.Fatal("disabled timer"); return nil, nil }, 1)
	if capture != nil || err != nil {
		t.Fatal(capture, err)
	}
}

func TestConfigRequiresExplicitOutputAndBoundedDuration(t *testing.T) {
	base := Config{Kind: "cpu", Output: "unused", Duration: time.Second}
	for _, mutate := range []func(*Config){
		func(c *Config) { c.Kind = "all" }, func(c *Config) { c.Kind = "" },
		func(c *Config) { c.Output = "" }, func(c *Config) { c.Output = "." },
		func(c *Config) { c.Output = "/" }, func(c *Config) { c.Duration = 0 },
		func(c *Config) { c.Duration = time.Second - 1 }, func(c *Config) { c.Duration = MaxDuration + 1 },
	} {
		value := base
		mutate(&value)
		if err := value.Validate(); err == nil {
			t.Fatalf("accepted invalid config: %+v", value)
		}
	}
	base.Duration = MaxDuration
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCancelledContextDoesNotCreateOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cfg := config(t, "cpu")
	if _, err := Start(ctx, cfg); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg.Output); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled request created output", err)
	}
}

func TestPrivateFilesCompletionAndHeapPairDoNotForceGCOrChangeSampling(t *testing.T) {
	for _, kind := range []string{"cpu", "heap", "trace"} {
		t.Run(kind, func(t *testing.T) {
			fake := &fakeEngine{}
			cfg := config(t, kind)
			rate := runtime.MemProfileRate
			c, deadline := beginFake(t, context.Background(), cfg, fake.backend(), 1024)
			if manifest(t, cfg.Output).Complete {
				t.Fatal("unfinished capture claimed completion")
			}
			deadline <- time.Now()
			result := await(t, c)
			if !result.Complete || result.State != "complete" || result.Reason != "duration_elapsed" {
				t.Fatalf("%+v", result)
			}
			if result.ForcedGC || runtime.MemProfileRate != rate || result.MemProfileRate != rate {
				t.Fatal("diagnostics changed GC sampling conditions")
			}
			if result.ElapsedNS < 0 || !result.IncludesStartup {
				t.Fatal(result)
			}
			for _, name := range []string{".", "capture.json"} {
				info, err := os.Stat(filepath.Join(cfg.Output, name))
				if err != nil {
					t.Fatal(err)
				}
				want := os.FileMode(0o600)
				if name == "." {
					want = 0o700
				}
				if info.Mode().Perm() != want {
					t.Fatalf("%s: mode %o", name, info.Mode().Perm())
				}
			}
			for _, artifact := range result.Artifacts {
				info, err := os.Stat(filepath.Join(cfg.Output, artifact.Name))
				if err != nil || info.Mode().Perm() != 0o600 || info.Size() != artifact.Bytes {
					t.Fatal(artifact, info, err)
				}
			}
			if kind == "heap" && !reflect.DeepEqual(fake.calls, []string{"heap", "heap"}) {
				t.Fatal("heap must have beginning and ending samples", fake.calls)
			}
			if got := manifest(t, cfg.Output); !got.Complete {
				t.Fatal(got)
			}
		})
	}
}

func TestCancellationAndStopAreIncompleteAndReleaseOwnership(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cfg := config(t, "cpu")
	fake := &fakeEngine{}
	c, _ := beginFake(t, ctx, cfg, fake.backend(), 1024)
	cancel()
	result := await(t, c)
	if result.Complete || result.State != "cancelled" || result.Reason != "context_cancelled" {
		t.Fatal(result)
	}
	c.Stop()
	c.Stop()
	if !reflect.DeepEqual(fake.calls, []string{"cpu_start", "cpu_stop"}) {
		t.Fatal("runtime profiler was stopped more than once", fake.calls)
	}
	// Wait publishes only after the gate is released, not just after file writes.
	second := config(t, "trace")
	next, _ := beginFake(t, context.Background(), second, (&fakeEngine{}).backend(), 1024)
	stopped := next.Stop()
	if stopped.Complete || stopped.Reason != "daemon_exit" {
		t.Fatal(stopped)
	}
	if _, err := fake.writer.Write([]byte("after close")); !errors.Is(err, os.ErrClosed) {
		t.Fatal("profile file remained open", err)
	}
}

func TestConcurrentCaptureIsRejectedBeforeCreatingOutput(t *testing.T) {
	first, _ := beginFake(t, context.Background(), config(t, "cpu"), (&fakeEngine{}).backend(), 1024)
	defer first.Stop()
	cfg := config(t, "heap")
	if _, err := Start(context.Background(), cfg); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg.Output); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("busy capture touched filesystem", err)
	}
}

func TestPublicStartStopsAtTheDeadlineWithoutAnExplicitStop(t *testing.T) {
	cfg := config(t, "cpu")
	c, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Stop() })
	result := await(t, c)
	if !result.Complete || result.ElapsedNS < result.RequestedNS {
		t.Fatal("automatic duration was not observed", result)
	}
}

func TestSizeLimitStopsRecordingAndPreservesPartialEvidence(t *testing.T) {
	cfg := config(t, "cpu")
	fake := &fakeEngine{}
	c, _ := beginFake(t, context.Background(), cfg, fake.backend(), 16)
	if n, err := fake.writer.Write(bytes.Repeat([]byte("x"), 32)); n != 16 || !errors.Is(err, ErrSizeLimit) {
		t.Fatal(n, err)
	}
	result := await(t, c)
	if result.Complete || result.Reason != "size_limit" || result.Artifacts[0].Bytes != 16 {
		t.Fatal(result)
	}
	if manifest(t, cfg.Output).Complete {
		t.Fatal("truncated data was reported as a valid complete window")
	}
}

func TestWriteFailureStopsRecordingAndDoesNotLeakErrorBodies(t *testing.T) {
	cfg := config(t, "trace")
	fake := &fakeEngine{}
	c, _ := beginFake(t, context.Background(), cfg, fake.backend(), 1024)
	writer := fake.writer.(*limitedFile)
	writer.file.Close() // Deterministic failed I/O; no host disk/permission changes.
	if _, err := writer.Write([]byte("failure")); err == nil {
		t.Fatal("missing write failure")
	}
	result := await(t, c)
	if result.Complete || result.Reason != "write_failed" {
		t.Fatal(result)
	}
	data, _ := os.ReadFile(filepath.Join(cfg.Output, "capture.json"))
	if bytes.Contains(data, []byte(cfg.Output)) || bytes.Contains(data, []byte("file already closed")) {
		t.Fatal("raw error/path leaked into metadata")
	}
}

func TestStartFailureNeverStopsAnotherProfilersResources(t *testing.T) {
	cfg := config(t, "cpu")
	fake := &fakeEngine{}
	backend := fake.backend()
	backend.cpuStart = func(io.Writer) error { return errors.New("already profiling") }
	if _, err := start(context.Background(), cfg, backend, newTimer, 1024); err == nil {
		t.Fatal("failed start was hidden")
	}
	if len(fake.calls) != 0 || manifest(t, cfg.Output).Complete {
		t.Fatal("failed start stopped another profiler or claimed success", fake.calls)
	}
	next, _ := beginFake(t, context.Background(), config(t, "heap"), fake.backend(), 1024)
	next.Stop()
}

func TestNativeBusyStartLeavesTheExistingProfilerRunning(t *testing.T) {
	for _, kind := range []string{"cpu", "trace"} {
		t.Run(kind, func(t *testing.T) {
			backend := nativeEngine()
			begin, stop := backend.cpuStart, backend.cpuStop
			if kind == "trace" {
				begin, stop = backend.traceStart, backend.traceStop
			}
			if err := begin(io.Discard); err != nil {
				t.Fatal(err)
			}
			defer stop()
			cfg := config(t, kind)
			if c, err := Start(context.Background(), cfg); err == nil {
				c.Stop()
				t.Fatal("replaced an already running runtime profiler")
			}
			if err := begin(io.Discard); err == nil {
				stop()
				t.Fatal("failed capture stopped a profiler it did not own")
			}
			if manifest(t, cfg.Output).Complete {
				t.Fatal("busy native profiler was reported as complete")
			}
		})
	}
}

func TestExistingPathsAndSymlinksAreNeverReusedOrModified(t *testing.T) {
	for _, kind := range []string{"file", "directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			cfg := config(t, "cpu")
			switch kind {
			case "file":
				os.WriteFile(cfg.Output, []byte("keep"), 0o640)
			case "directory":
				os.Mkdir(cfg.Output, 0o750)
				os.WriteFile(filepath.Join(cfg.Output, "keep"), []byte("keep"), 0o600)
			case "symlink":
				target := filepath.Join(filepath.Dir(cfg.Output), "target")
				os.Mkdir(target, 0o700)
				os.Symlink(target, cfg.Output)
			}
			before, err := os.Lstat(cfg.Output)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Start(context.Background(), cfg); err == nil {
				t.Fatal("reused an existing output path")
			}
			after, _ := os.Lstat(cfg.Output)
			if before.Mode() != after.Mode() {
				t.Fatal("changed existing path permissions")
			}
			if kind == "file" {
				data, _ := os.ReadFile(cfg.Output)
				if string(data) != "keep" {
					t.Fatal("overwrote existing file")
				}
			}
		})
	}
}

func TestSharedWritableParentIsRejected(t *testing.T) {
	cfg := config(t, "cpu")
	os.Chmod(filepath.Dir(cfg.Output), 0o777)
	if _, err := Start(context.Background(), cfg); err == nil {
		t.Fatal("accepted a shared-writable capture parent")
	}
}

func TestOpenRootKeepsFinalWritesInTheCreatedDirectory(t *testing.T) {
	cfg := config(t, "heap")
	c, deadline := beginFake(t, context.Background(), cfg, (&fakeEngine{}).backend(), 1024)
	moved := cfg.Output + "-moved"
	if err := os.Rename(cfg.Output, moved); err != nil {
		t.Fatal(err)
	}
	os.Mkdir(cfg.Output, 0o700)
	os.WriteFile(filepath.Join(cfg.Output, "keep"), []byte("keep"), 0o600)
	deadline <- time.Now()
	if !await(t, c).Complete || !manifest(t, moved).Complete {
		t.Fatal("capture lost its directory anchor")
	}
	if _, err := os.Stat(filepath.Join(cfg.Output, "capture.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("profile followed a replaced directory path", err)
	}
}

func TestFailedFinalMetadataCannotClaimSuccess(t *testing.T) {
	cfg := config(t, "cpu")
	c, deadline := beginFake(t, context.Background(), cfg, (&fakeEngine{}).backend(), 1024)
	// A conflicting file must not be overwritten, even inside our private folder.
	os.WriteFile(filepath.Join(cfg.Output, "capture.next.json"), []byte("keep"), 0o600)
	deadline <- time.Now()
	result := await(t, c)
	if result.Complete || result.Reason != "metadata_failed" || manifest(t, cfg.Output).Complete {
		t.Fatal(result)
	}
}

func TestMetadataHasItsOwnBoundAndNoPartialReplacement(t *testing.T) {
	cfg := config(t, "cpu")
	root, err := privateOutput(cfg.Output)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := writeReport(root, Report{State: "running"}); err != nil {
		t.Fatal(err)
	}
	if err := writeReport(root, Report{GoVersion: strings.Repeat("x", metadataLimit)}); err == nil {
		t.Fatal("unbounded metadata accepted")
	}
	if got := manifest(t, cfg.Output); got.State != "running" {
		t.Fatal("oversized metadata replaced prior evidence", got)
	}
}

func TestNativeCaptureArtifactsHaveTheirExpectedEncoding(t *testing.T) {
	for _, kind := range []string{"cpu", "heap", "trace"} {
		t.Run(kind, func(t *testing.T) {
			cfg := config(t, kind)
			c, deadline := beginFake(t, context.Background(), cfg, nativeEngine(), MaxFileBytes)
			deadline <- time.Now()
			result := await(t, c)
			if !result.Complete {
				t.Fatal(result)
			}
			for _, artifact := range result.Artifacts {
				data, err := os.ReadFile(filepath.Join(cfg.Output, artifact.Name))
				if err != nil {
					t.Fatal(err)
				}
				if strings.HasSuffix(artifact.Name, ".pprof") {
					reader, err := gzip.NewReader(bytes.NewReader(data))
					if err != nil {
						t.Fatal(err)
					}
					size, err := io.Copy(io.Discard, reader)
					reader.Close()
					if err != nil || size == 0 {
						t.Fatal("empty or invalid pprof stream", size, err)
					}
				} else if !bytes.HasPrefix(data, []byte("go 1.")) {
					t.Fatal("missing Go trace header")
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				args := []string{"tool", "pprof", "-top", "-symbolize=none", filepath.Join(cfg.Output, artifact.Name)}
				if kind == "trace" {
					args = []string{"tool", "trace", "-pprof=sched", filepath.Join(cfg.Output, artifact.Name)}
				}
				// File-only parsers: no pprof HTTP server, trace UI, or symbol download.
				cmd := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin/go"), args...)
				cmd.Stdout = io.Discard
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				err = cmd.Run()
				cancel()
				if err != nil {
					t.Fatal("Go tool rejected its capture", err, stderr.String())
				}
			}
		})
	}
}
