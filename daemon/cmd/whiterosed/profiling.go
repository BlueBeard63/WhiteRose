package main

import (
	"errors"
	"flag"
	"io"
	"time"

	"whiterose/daemon/internal/profiling"
)

type serveConfig struct {
	Profile        profiling.Config
	IPCStatsOutput string
}

func parseServeConfig(args []string, stderr io.Writer) (serveConfig, error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("profile", "", "opt-in private startup capture: cpu, heap, or trace")
	output := fs.String("profile-output", "", "new private output directory (existing owned, non-shared-writable parent)")
	duration := fs.Duration("profile-duration", 10*time.Second, "diagnostic window, 1s..30s; daemon continues afterward")
	ipc := fs.String("ipc-stats-output", "", "opt-in payload-free IPC counters in a new private output directory")
	if err := fs.Parse(args); err != nil {
		return serveConfig{}, err
	}
	if fs.NArg() != 0 {
		return serveConfig{}, errors.New("serve accepts flags, not positional arguments")
	}
	requested := false
	ipcRequested := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "ipc-stats-output" {
			requested = true
		} else {
			ipcRequested = true
		}
	})
	if ipcRequested && *ipc == "" {
		return serveConfig{}, errors.New("IPC counters require a new output directory")
	}
	config := serveConfig{IPCStatsOutput: *ipc}
	if !requested {
		return config, nil
	}
	config.Profile = profiling.Config{Kind: *kind, Output: *output, Duration: *duration}
	return config, config.Profile.Validate()
}
