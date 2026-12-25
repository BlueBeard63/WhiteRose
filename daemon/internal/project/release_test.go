package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the read-only preflight against an isolated git repository and a fake
// GitHub CLI. No test can create tags or releases on the real repository.
func TestReleaseSourcePreflight(t *testing.T) {
	script, err := filepath.Abs("../../../packaging/release-check.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	git("init", "-q")
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "release source")
	sha := git("rev-parse", "HEAD")
	bin := t.TempDir()
	fake := `#!/bin/sh
set -eu
[ "$1" = api ] || exit 90
case "$2" in
 */commits/*) [ "${FAIL_API:-0}" = 0 ] || exit 1; printf '%s\n' "$REMOTE_SHA" ;;
 */git/matching-refs/*) printf '%s' "${EXISTING_TAG:-}" ;;
 *) exit 91 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	run := func(wantOK bool, extra ...string) {
		t.Helper()
		cmd := exec.Command("sh", script, "owner/repo", "0.4.0-alpha.6", sha)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), append([]string{"PATH=" + bin + ":" + os.Getenv("PATH"), "REMOTE_SHA=" + sha}, extra...)...)
		b, err := cmd.CombinedOutput()
		if (err == nil) != wantOK {
			t.Fatalf("preflight success=%v, want %v: %s", err == nil, wantOK, b)
		}
	}
	run(true)
	run(false, "REMOTE_SHA="+strings.Repeat("0", 40))
	run(false, "EXISTING_TAG="+sha)
	run(false, "FAIL_API=1")
	if err := os.WriteFile(filepath.Join(dir, "untracked"), []byte("not in the release commit"), 0644); err != nil {
		t.Fatal(err)
	}
	run(false)
	git("add", "untracked")
	run(false)
	git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "source changed")
	run(false) // the originally pinned commit must still be HEAD
}

func TestReleasePublishesTheVerifiedCommit(t *testing.T) {
	b, err := os.ReadFile("../../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	makefile := string(b)
	if !strings.Contains(makefile, `--target "$(RELEASE_COMMIT)"`) {
		t.Fatal("release creation must explicitly target the verified commit, not GitHub's default branch")
	}
	if strings.Count(makefile, `sh packaging/release-check.sh "$(RELEASE_REPO)" "$(VERSION)" "$(RELEASE_COMMIT)"`) != 2 {
		t.Fatal("verify release source both before building and immediately before publication")
	}
}
