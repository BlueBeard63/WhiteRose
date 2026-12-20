package main

import (
	"io"
	"os"
	"testing"
)

func TestSecurityKeysRequireMatchingModernTool(t *testing.T) {
	for _, s := range []string{"pamu2fcfg 1.1.0\n", "pamu2fcfg 1.3.2\n", "other 1.4.0", "pamu2fcfg 1.4.0garbage"} {
		if modernU2F([]byte(s)) {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"pamu2fcfg 1.4.0\n", "pamu2fcfg 1.10.0\n", "pamu2fcfg 2.0.0\n"} {
		if !modernU2F([]byte(s)) {
			t.Errorf("rejected %q", s)
		}
	}
}

func TestSecurityKeyMutationsRefuseAnUnprivilegedCaller(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("must run as an ordinary user")
	}
	for _, args := range [][]string{{"enroll", "alice", "primary"}, {"revoke", "alice", "primary", "password"}, {"disable", "alice", "lock"}} {
		if cmdSecurityKeysRoot(args, io.Discard, io.Discard) == 0 {
			t.Errorf("accepted %v without elevation", args)
		}
	}
}
