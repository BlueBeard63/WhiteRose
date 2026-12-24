package main

import (
	"errors"
	"flag"
	"io"
	"time"

	"whiterose/daemon/internal/profiling"
)

func serveProfileConfig(args []string, stderr io.Writer) (profiling.Config, error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	kind := fs.String("profile", "", "opt-in private startup capture: cpu, heap, or trace")
	output := fs.String("profile-output", "", "new private output directory (existing owned, non-shared-writable parent)")
	duration := fs.Duration("profile-duration", 10*time.Second, "diagnostic window, 1s..30s; daemon continues afterward")
	if err := fs.Parse(args); err != nil {
		return profiling.Config{}, err
	}
	if fs.NArg() != 0 {
		return profiling.Config{}, errors.New("serve accepts flags, not positional arguments")
	}
	requested := false
	fs.Visit(func(*flag.Flag) { requested = true })
	if !requested {
		return profiling.Config{}, nil
	}
	config := profiling.Config{Kind: *kind, Output: *output, Duration: *duration}
	return config, config.Validate()
}
