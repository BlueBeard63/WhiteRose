package server

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func statsPath(t *testing.T) string {
	t.Helper()
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(parent, "observation")
}

func observe(t *testing.T, stats *Stats) (*StatsOutput, string) {
	t.Helper()
	path := statsPath(t)
	output, err := ListenStats(path, stats)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { output.Close() })
	return output, path
}

func TestStatsObserverExcludesItsOwnConnections(t *testing.T) {
	stats := NewStats()
	_, socket, _ := setup(t, func(s *Server) { s.Stats = stats })
	c := dial(t, socket)
	c.next()
	c.do(map[string]any{"op": "get", "key": "bar.seconds"})
	before := awaitStats(t, stats, func(v StatsSnapshot) bool {
		return v.Messages[messageReply].CompleteWrites == 1
	})
	_, path := observe(t, stats)
	for range 5 {
		got, err := ReadStats(path)
		if err != nil {
			t.Fatal(err)
		}
		got.ElapsedNS = before.ElapsedNS
		if !reflect.DeepEqual(got, before) {
			t.Fatal("observer contaminated the measured traffic", before, got)
		}
	}
}

func TestStatsObserverPermissionsAndFinalFile(t *testing.T) {
	stats := NewStats()
	output, path := observe(t, stats)
	for name, mode := range map[string]os.FileMode{".": 0o700, statsFile: 0o600, statsSocket: 0o600} {
		info, err := os.Lstat(filepath.Join(path, name))
		if err != nil || info.Mode().Perm() != mode {
			t.Fatal(name, info, err)
		}
	}
	stats.published(messageEvent, 20)
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal("close must be idempotent", err)
	}
	value, err := ReadStats(path)
	if err != nil || !value.WindowClosed || value.Messages[messageEvent].Publications != 1 {
		t.Fatal(value, err)
	}
	if _, err := os.Lstat(filepath.Join(path, statsSocket)); !os.IsNotExist(err) {
		t.Fatal("observer socket remained after close", err)
	}
}

func TestStatsObserverIdleClientsDoNotHoldShutdown(t *testing.T) {
	output, path := observe(t, NewStats())
	c, err := net.Dial("unix", filepath.Join(path, statsSocket))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() // Deliberately do not read the snapshot.
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStats(path); err != nil {
		t.Fatal(err)
	}
}

func TestStatsObserverRejectsNonPrivateSocket(t *testing.T) {
	_, path := observe(t, NewStats())
	if err := os.Chmod(filepath.Join(path, statsSocket), 0o660); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStats(path); err == nil {
		t.Fatal("read a non-private observer")
	}
}

func TestStatsObserverDoesNotReuseExistingPaths(t *testing.T) {
	path := statsPath(t)
	os.Mkdir(path, 0o700)
	sentinel := filepath.Join(path, "keep")
	os.WriteFile(sentinel, []byte("keep"), 0o600)
	if _, err := ListenStats(path, NewStats()); err == nil {
		t.Fatal("reused existing directory")
	}
	data, _ := os.ReadFile(sentinel)
	if string(data) != "keep" {
		t.Fatal("modified existing output")
	}
	link := filepath.Join(filepath.Dir(path), "link")
	os.Symlink(path, link)
	if _, err := ListenStats(link, NewStats()); err == nil {
		t.Fatal("reused symlink output")
	}
	if _, err := ListenStats(filepath.Join(path, "disabled"), nil); err == nil {
		t.Fatal("created an observer without enabled counters")
	}
}

func TestStatsObserverStaysAnchoredAcrossRename(t *testing.T) {
	stats := NewStats()
	output, path := observe(t, stats)
	moved := path + "-moved"
	if err := os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	os.Mkdir(path, 0o700)
	os.WriteFile(filepath.Join(path, "keep"), []byte("keep"), 0o600)
	if _, err := ReadStats(moved); err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStats(moved); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(path, statsFile)); !os.IsNotExist(err) {
		t.Fatal("writes followed a replaced path", err)
	}
}

func TestStatsObserverNeverDeletesAReplacementSocket(t *testing.T) {
	stats := NewStats()
	output, path := observe(t, stats)
	socket := filepath.Join(path, statsSocket)
	if err := os.Remove(socket); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(socket, []byte("keep"), 0o600)
	if err := output.Close(); err == nil {
		t.Fatal("missing socket replacement error")
	}
	data, _ := os.ReadFile(socket)
	if string(data) != "keep" {
		t.Fatal("deleted an unrelated replacement")
	}
}

func TestStatsObserverRejectsStaleOrUnsupportedSnapshots(t *testing.T) {
	stats := NewStats()
	output, path := observe(t, stats)
	// Simulate an unavailable readout without finalizing its observation window.
	output.listener.Close()
	<-output.done
	if _, err := ReadStats(path); err == nil {
		t.Fatal("initial zero snapshot was substituted for a missing observer")
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	base := stats.Snapshot()
	for _, mutate := range []func(*StatsSnapshot){
		func(v *StatsSnapshot) { v.Requests[0].Category = "PRIVATE_REQUEST_NAME" },
		func(v *StatsSnapshot) { v.Messages[0].Category = "PRIVATE_EVENT_NAME" },
		func(v *StatsSnapshot) { v.Schema = 99 },
		func(v *StatsSnapshot) { v.Enabled = false },
		func(v *StatsSnapshot) { v.ElapsedNS = -1 },
	} {
		value := base
		mutate(&value)
		data, _ := json.Marshal(value)
		if _, err := decodeStats(bytes.NewReader(data)); err == nil || strings.Contains(err.Error(), "PRIVATE_") {
			t.Fatal("accepted an unsupported category or leaked it", err)
		}
	}
	for _, data := range []string{
		`{"PRIVATE_SETTING":"PRIVATE_VALUE"}`,
		strings.Repeat("x", statsLimit+1),
		string(mustJSON(t, base)) + "\n{}",
	} {
		if _, err := decodeStats(strings.NewReader(data)); err == nil {
			t.Fatal("accepted invalid or unbounded input")
		}
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestStatsFinalWriteFailureCannotLookFinal(t *testing.T) {
	output, path := observe(t, NewStats())
	os.WriteFile(filepath.Join(path, "ipc-stats.next.json"), []byte("keep"), 0o600)
	if err := output.Close(); err == nil {
		t.Fatal("conflicting output was overwritten")
	}
	if _, err := ReadStats(path); err == nil {
		t.Fatal("failed final output was reported as current")
	}
	data, _ := os.ReadFile(filepath.Join(path, "ipc-stats.next.json"))
	if string(data) != "keep" {
		t.Fatal("existing file was overwritten")
	}
}
