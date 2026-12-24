package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServeProfilingIsOffUnlessExplicitlyRequested(t *testing.T) {
	cfg, err := serveProfileConfig(nil, &bytes.Buffer{})
	if err != nil || cfg.Kind != "" || cfg.Output != "" || cfg.Duration != 0 {
		t.Fatal(cfg, err)
	}
}

func TestServeProfileFlagsRequireCompleteBoundedConfiguration(t *testing.T) {
	for _, args := range [][]string{
		{"--profile", "cpu"}, {"--profile", "all", "--profile-output", "unused"},
		{"--profile-output", "unused"}, {"--profile-duration", "10s"},
		{"--profile", "trace", "--profile-output", "unused", "--profile-duration", "31s"},
		{"--profile", "cpu", "--profile-output", "unused", "--profile-duration", "0s"},
		{"unexpected"}, {"--unknown"},
	} {
		var out, errb bytes.Buffer
		if code := run(append([]string{"serve"}, args...), &out, &errb); code != 2 {
			t.Fatalf("%v: exit %d: %s", args, code, errb.String())
		}
	}
	cfg, err := serveProfileConfig([]string{"--profile", "heap", "--profile-output", "new"}, &bytes.Buffer{})
	if err != nil || cfg.Duration != 10*time.Second {
		t.Fatal(cfg, err)
	}
}

func TestServeHelpDoesNotStartServicesOrCreateProfiles(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"serve", "--help"}, &out, &errb); code != 0 {
		t.Fatal(code, errb.String())
	}
	if !strings.Contains(errb.String(), "profile-duration") {
		t.Fatal("missing diagnostic flag help")
	}
}

func TestServeProfileDoesNotAttachToOrRestartAnExistingDaemon(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "daemon.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv("WHITEROSE_DAEMON_SOCKET", socket)
	output := filepath.Join(dir, "must-not-exist")
	var out, errb bytes.Buffer
	if code := run([]string{"serve", "--profile", "cpu", "--profile-output", output}, &out, &errb); code != 1 {
		t.Fatal(code, errb.String())
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("existing daemon caused a capture to be created", err)
	}
	if !strings.Contains(errb.String(), "no capture started") {
		t.Fatal(errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := run([]string{"serve"}, &out, &errb); code != 0 {
		t.Fatal("changed already-running behavior without profiling", code)
	}
}
