package main

import (
	"encoding/json"
	"fmt"
	"io"

	"whiterose/daemon/internal/server"
)

func cmdIPCStats(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, "usage: whiterosed ipc-stats DIRECTORY")
		return 0
	}
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: whiterosed ipc-stats DIRECTORY")
		return 2
	}
	value, err := server.ReadStats(args[0])
	if err != nil {
		fmt.Fprintln(stderr, "whiterosed: IPC diagnostics:", err)
		return 1
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		fmt.Fprintln(stderr, "whiterosed:", err)
		return 1
	}
	return 0
}
