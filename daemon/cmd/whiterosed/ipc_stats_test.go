package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"whiterose/daemon/internal/server"
)

func TestIPCOnlyFlagsDoNotEnableProfiling(t *testing.T) {
	config, err := parseServeConfig([]string{"--ipc-stats-output", "new-private-output"}, &bytes.Buffer{})
	if err != nil || config.Profile.Kind != "" || config.Profile.Duration != 0 ||
		config.IPCStatsOutput != "new-private-output" {
		t.Fatal(config, err)
	}
	if _, err := parseServeConfig([]string{"--ipc-stats-output", ""}, &bytes.Buffer{}); err == nil {
		t.Fatal("accepted an empty explicit diagnostic output")
	}
	if _, err := parseServeConfig([]string{"--ipc-stats-output", "new", "--profile-duration", "10s"},
		&bytes.Buffer{}); err == nil {
		t.Fatal("IPC flags accidentally made a partial profiling configuration valid")
	}
	config, err = parseServeConfig([]string{"--ipc-stats-output", "ipc", "--profile", "cpu", "--profile-output", "cpu"},
		&bytes.Buffer{})
	if err != nil || config.Profile.Kind != "cpu" || config.IPCStatsOutput != "ipc" {
		t.Fatal("independent diagnostics cannot be combined", config, err)
	}
}

func TestIPCStatsCLIReadsOnlyTheObserver(t *testing.T) {
	parent := t.TempDir()
	os.Chmod(parent, 0o700)
	path := filepath.Join(parent, "counters")
	output, err := server.ListenStats(path, server.NewStats())
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"ipc-stats", path}, &stdout, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	var result server.StatsSnapshot
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil || !result.Enabled ||
		result.Connections.Accepted != 0 {
		t.Fatal(result, err)
	}
	for _, args := range [][]string{{"ipc-stats"}, {"ipc-stats", path, "extra"}, {"ipc-stats", path + "-missing"}} {
		if code := run(args, &stdout, &stderr); code == 0 {
			t.Fatal("accepted invalid invocation", args)
		}
	}
}
