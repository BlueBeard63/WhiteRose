package securitykeys

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Inert parser fixtures, never passed to PAM or treated as authentication.
func fixture(id string) string {
	return base64.StdEncoding.EncodeToString([]byte(id)) + "," +
		base64.StdEncoding.EncodeToString(make([]byte, 64)) + ",es256,+presence+pin"
}

func TestRegistrationOnlyAcceptsTheExpectedUserAndPolicy(t *testing.T) {
	k := fixture("primary")
	if got, err := Registration("alice", "alice:"+k+"\n"); got != k || err != nil {
		t.Fatalf("valid fixture: %q, %v", got, err)
	}
	for _, line := range []string{
		"bob:" + k, " alice:" + k, "alice:*," + strings.SplitN(k, ",", 2)[1],
		"alice:" + strings.ReplaceAll(k, "+presence", ""),
		"alice:" + strings.ReplaceAll(k, "+pin", ""),
		"alice:" + k + "\nbob:" + k,
		"alice:" + k + ":" + fixture("spare"),
	} {
		if _, err := Registration("alice", line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	for _, name := range []string{"root", "a/b", "..", "user\nbob", "-u"} {
		if ValidAccount(name) {
			t.Errorf("accepted user %q", name)
		}
	}
}

func TestEnrollAndRecoveryMustVerifyBeforeChangingAnything(t *testing.T) {
	primary, spare := fixture("primary"), fixture("spare")
	register := func() (string, error) { return spare, nil }
	failed := errors.New("cancelled")
	no := func(string) error { return failed }
	yes := func(want string) error {
		if want != spare {
			t.Fatal("did not verify the spare in isolation")
		}
		return nil
	}
	password := func() error { return failed }
	r := Record{UID: 1000, Primary: primary}
	if _, err := ChangeRecord(r, Change{Operation: "enroll", Target: "spare"}, register, no, password); err == nil {
		t.Fatal("enrolled an unverified key")
	}
	r, err := ChangeRecord(r, Change{Operation: "enroll", Target: "spare"}, register, yes, password)
	if err != nil || r.Spare != spare {
		t.Fatalf("enroll spare: %v", err)
	}
	for _, recovery := range []string{"other-key", "password", "certificate"} {
		if _, err := ChangeRecord(r, Change{Operation: "revoke", Target: "primary", Recovery: recovery}, nil, no, password); err == nil {
			t.Fatalf("revoked primary without recovery by %q", recovery)
		}
	}
	next, err := ChangeRecord(r, Change{Operation: "revoke", Target: "primary", Recovery: "other-key"}, nil, yes, password)
	if err != nil || next.Primary != "" || next.Spare != spare || r.Primary != primary {
		t.Fatalf("revoke primary: %v", err)
	}
	next.Enabled = map[string]bool{"lock": true, "sudo": true}
	next, err = ChangeRecord(next, Change{Operation: "revoke", Target: "spare", Recovery: "password"}, nil, nil, func() error { return nil })
	if err != nil || next.Spare != "" || len(next.Enabled) != 0 {
		t.Fatalf("last key left a policy behind: %+v; %v", next, err)
	}
}

func TestSurfacesOptInIndependentlyAndOnlyWithRecovery(t *testing.T) {
	r := Record{UID: 1000, Primary: fixture("primary")}
	ok := func() error { return nil }
	if _, err := ChangeRecord(r, Change{Operation: "enable", Target: "lock"}, nil, nil, ok); err == nil {
		t.Fatal("opted in without a spare")
	}
	r.Spare = fixture("spare")
	for _, scope := range []string{"ssh", "disk", "keyring"} {
		if _, err := ChangeRecord(r, Change{Operation: "enable", Target: scope}, nil, nil, ok); err == nil {
			t.Fatalf("opted in to %s", scope)
		}
	}
	if _, err := ChangeRecord(r, Change{Operation: "enable", Target: "sudo"}, nil, nil, func() error { return errors.New("bad password") }); err == nil {
		t.Fatal("opted in without verifying password recovery")
	}
	for _, scope := range surfaces {
		next, err := ChangeRecord(r, Change{Operation: "enable", Target: scope}, nil, nil, ok)
		if err != nil || !next.Enabled[scope] || len(next.Enabled) != 1 || len(r.Enabled) != 0 {
			t.Fatalf("did not opt in to just %s: %v", scope, err)
		}
		off, err := ChangeRecord(next, Change{Operation: "disable", Target: scope}, nil, nil, nil)
		if err != nil || len(off.Enabled) != 0 || !next.Enabled[scope] {
			t.Fatalf("did not independently opt out of %s: %v", scope, err)
		}
	}
}

func newTestStore(t *testing.T) Store {
	return Store{dir: filepath.Join(t.TempDir(), "keys"), owner: uint32(os.Geteuid())}
}

func TestPublishedMappingsAreScopedAndRevokedTogether(t *testing.T) {
	s := newTestStore(t)
	k, backup := fixture("primary"), fixture("spare")
	err := s.Locked(func(all map[string]Record) error {
		all["alice"] = Record{UID: 1000, Primary: k, Spare: backup, Enabled: map[string]bool{"lock": true, "polkit": true}}
		all["bob"] = Record{UID: 1001, Primary: k, Enabled: map[string]bool{"sudo": true}}
		return s.Publish(all)
	})
	if err != nil {
		t.Fatal(err)
	}
	check := func(scope, want string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(s.dir, "current", scope)
		b, err := os.ReadFile(p)
		if err != nil || string(b) != want {
			t.Fatalf("%s mapping wrong: %q, %v", scope, b, err)
		}
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != mode {
			t.Fatalf("%s mapping mode wrong: %v, %v", scope, st, err)
		}
	}
	check("lock", "alice:"+k+":"+backup+"\n", 0644)
	check("polkit", "alice:"+k+":"+backup+"\n", 0600)
	check("signin", "", 0600)
	check("sudo", "bob:"+k+"\n", 0600)
	st, err := s.Status("alice", 1000)
	if err != nil || st.Revision == "" || !st.Primary || !st.Spare || !st.Enabled["polkit"] || st.Enabled["sudo"] {
		t.Fatalf("public status: %+v; %v", st, err)
	}
	if _, err := s.Status("alice", 1001); err == nil {
		t.Fatal("reported status for a recycled account")
	}
	if err := s.Locked(func(all map[string]Record) error {
		bad := all["alice"]
		bad.Primary = "unvalidated"
		all["alice"] = bad
		return s.Publish(all)
	}); err == nil {
		t.Fatal("published a corrupt mapping")
	}
	check("lock", "alice:"+k+":"+backup+"\n", 0644)
	if err := s.Locked(func(all map[string]Record) error {
		r := all["alice"]
		r.Primary = ""
		all["alice"] = r
		return s.Publish(all)
	}); err != nil {
		t.Fatal(err)
	}
	check("lock", "alice:"+backup+"\n", 0644)
	check("polkit", "alice:"+backup+"\n", 0600)
	check("sudo", "bob:"+k+"\n", 0600)
	if changed, err := s.Status("alice", 1000); err != nil || changed.Revision == st.Revision {
		t.Fatalf("revocation must invalidate in-flight unlocks: %+v, %v", changed, err)
	}
}

func TestVerificationDoesNotLeaveAMappingAndCannotRaceAWriter(t *testing.T) {
	s := newTestStore(t)
	p := filepath.Join(s.dir, "verify")
	failed := errors.New("verification failed")
	err := s.Locked(func(_ map[string]Record) error {
		if err := s.Locked(func(_ map[string]Record) error {
			t.Fatal("allowed a competing writer")
			return nil
		}); err == nil {
			t.Fatal("did not lock the store")
		}
		return s.Verify("alice", fixture("spare"), func() error {
			got, err := os.ReadFile(p)
			if err != nil || string(got) != "alice:"+fixture("spare")+"\n" {
				t.Fatalf("wrong verification mapping: %q; %v", got, err)
			}
			return failed
		})
	})
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("temporary mapping survived failed authentication")
	}
}

func TestRejectUnsafeStoreDirectoryAndCurrentTarget(t *testing.T) {
	s := newTestStore(t)
	if err := os.Symlink(t.TempDir(), s.dir); err != nil {
		t.Fatal(err)
	}
	never := func(map[string]Record) error { t.Fatal("opened an unsafe store"); return nil }
	if err := s.Locked(never); err == nil {
		t.Fatal("followed a state-directory symlink")
	}
	s = newTestStore(t)
	if err := os.Mkdir(s.dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/other/place", filepath.Join(s.dir, "current")); err != nil {
		t.Fatal(err)
	}
	if err := s.Locked(never); err == nil {
		t.Fatal("followed a malformed snapshot symlink")
	}
}
