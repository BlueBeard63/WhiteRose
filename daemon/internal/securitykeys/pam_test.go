package securitykeys

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const stockCommonAuth = `# managed by pam-auth-update
auth [success=3 default=ignore] pam_fprintd.so max-tries=1 timeout=10 # test
auth [success=2 default=ignore] pam_unix.so nullok try_first_pass
auth [success=1 default=ignore] pam_sss.so use_first_pass
auth requisite pam_deny.so
auth required pam_permit.so
auth optional pam_cap.so
`

func testPAM(t *testing.T) PAMSetup {
	t.Helper()
	p := PAMSetup{root: t.TempDir(), owner: uint32(os.Geteuid())}
	for n, data := range map[string]string{
		"/etc/os-release":                          "ID=ubuntu\nVERSION_ID=\"26.04\"\n",
		"/etc/pam.d/common-auth":                   stockCommonAuth,
		"/etc/pam.d/common-account":                "account required pam_unix.so\n",
		"/etc/pam.d/common-password":               "password required pam_unix.so\n",
		"/etc/pam.d/common-session":                "session required pam_unix.so\n",
		"/etc/pam.d/common-session-noninteractive": "session required pam_unix.so\n",
		"/etc/pam.d/gdm-password":                  "# GDM\n" + serviceProfiles["gdm-password"] + "\n",
		"/etc/pam.d/sudo":                          "# sudo\n" + serviceProfiles["sudo"] + "\n",
		"/etc/pam.d/sudo-i":                        "# sudo-i\n" + serviceProfiles["sudo-i"] + "\n",
		"/usr/lib/pam.d/polkit-1":                  "# vendor\n" + serviceProfiles["polkit-1"] + "\n",
		PAMGuard:                                   "guard fixture",
		"/etc/passwd":                              "alice:x:1000:1000::/home/alice:/bin/sh\n",
		"/etc/shadow":                              "alice:$fixture:1:0:99999:7:::\n",
	} {
		putPAM(t, p, n, data)
	}
	if err := os.Chmod(p.path(PAMGuard), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.path("/etc/systemd/system"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/lib/systemd/system/gdm.service", p.path("/etc/systemd/system/display-manager.service")); err != nil {
		t.Fatal(err)
	}
	return p
}

func putPAM(t *testing.T, p PAMSetup, name, data string) {
	t.Helper()
	path := p.path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func readPAM(t *testing.T, p PAMSetup, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(p.path(name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func optInPAM(t *testing.T, p PAMSetup, scope string) {
	t.Helper()
	store := Store{dir: p.path(Directory), owner: p.owner}
	if err := store.Locked(func(records map[string]Record) error {
		records["alice"] = Record{UID: 1000, Primary: fixture("primary"), Spare: fixture("spare"), Enabled: map[string]bool{scope: true}}
		return store.Publish(records)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestReviewedCommonAuthRejectsAdditionalChecksAndWrongJumps(t *testing.T) {
	for _, b := range []string{
		stockCommonAuth,
		`auth [success=1 default=ignore] pam_unix.so nullok
auth requisite pam_deny.so
auth required pam_permit.so`,
	} {
		if !reviewedCommonAuth([]byte(b)) {
			t.Fatalf("rejected reviewed default: %s", b)
		}
	}
	for _, b := range []string{
		"auth required pam_faillock.so preauth\n" + stockCommonAuth,
		stockCommonAuth + "auth required pam_duo.so\n",
		stockCommonAuth + "@include custom-mfa\n",
		strings.Replace(stockCommonAuth, "success=2", "success=1", 1),
		strings.Replace(stockCommonAuth, "pam_unix.so", "pam_exec.so", 1),
		strings.Replace(stockCommonAuth, "auth requisite pam_deny.so", "auth optional pam_deny.so", 1),
	} {
		if reviewedCommonAuth([]byte(b)) {
			t.Fatalf("accepted custom policy: %s", b)
		}
	}
}

func TestAutomaticSudoSetupIsScopedAndRestoresOriginalFiles(t *testing.T) {
	p := testPAM(t)
	gdm, shared := readPAM(t, p, "/etc/pam.d/gdm-password"), readPAM(t, p, "/etc/pam.d/common-auth")
	sudo, login := readPAM(t, p, "/etc/pam.d/sudo"), readPAM(t, p, "/etc/pam.d/sudo-i")
	if ready, err := p.Availability("sudo"); ready || err != nil {
		t.Fatalf("expected eligible but not installed: %v, %v", ready, err)
	}
	if err := p.Install("sudo"); err != nil {
		t.Fatal(err)
	}
	if ready, err := p.Availability("sudo"); !ready || err != nil {
		t.Fatalf("expected installed: %v, %v", ready, err)
	}
	want := readPAM(t, p, "/etc/pam.d/sudo")
	if err := p.Install("sudo"); err != nil || !bytes.Equal(want, readPAM(t, p, "/etc/pam.d/sudo")) {
		t.Fatalf("install not idempotent: %v", err)
	}
	if p.PermitKey("sudo", "alice", "sudo") {
		t.Fatal("setup activated an account that hadn't opted in")
	}
	optInPAM(t, p, "sudo")
	if !p.PermitKey("sudo", "alice", "sudo") || !p.PermitKey("sudo", "alice", "sudo-i") ||
		p.PermitKey("sudo", "alice", "sshd") || p.PermitKey("sudo", "bob", "sudo") {
		t.Fatal("incorrect service or account authorized")
	}
	if err := p.Restore("sudo"); err != nil {
		t.Fatal(err)
	}
	for n, expected := range map[string][]byte{
		"sudo": sudo, "sudo-i": login, "gdm-password": gdm, "common-auth": shared,
	} {
		if !bytes.Equal(expected, readPAM(t, p, "/etc/pam.d/"+n)) {
			t.Fatalf("%s changed after restore", n)
		}
	}
	if p.PermitKey("sudo", "alice", "sudo") {
		t.Fatal("restored service still permitted the key")
	}
}

func TestRuntimeGateRejectsSharedPolicyDriftReusedUsersAndLockedPasswords(t *testing.T) {
	p := testPAM(t)
	if err := p.Install("signin"); err != nil {
		t.Fatal(err)
	}
	optInPAM(t, p, "signin")
	if !p.PermitKey("signin", "alice", "gdm-password") {
		t.Fatal("reviewed sign-in did not allow a key challenge")
	}
	putPAM(t, p, "/etc/pam.d/common-auth", stockCommonAuth+"auth required pam_duo.so\n")
	if p.PermitKey("signin", "alice", "gdm-password") {
		t.Fatal("key path skipped a newly required factor")
	}
	putPAM(t, p, "/etc/pam.d/common-auth", stockCommonAuth)
	putPAM(t, p, "/etc/pam.d/common-account", "account required pam_unix.so\nauth required pam_duo.so\n")
	if p.PermitKey("signin", "alice", "gdm-password") {
		t.Fatal("key path skipped an auth rule in a non-auth include")
	}
	putPAM(t, p, "/etc/pam.d/common-account", "account required pam_unix.so\n")
	putPAM(t, p, "/etc/passwd", "alice:x:1001:1001::/home/alice:/bin/sh\n")
	if p.PermitKey("signin", "alice", "gdm-password") {
		t.Fatal("key may not sign in to a reused account")
	}
	putPAM(t, p, "/etc/passwd", "alice:x:1000:1000::/home/alice:/bin/sh\n")
	putPAM(t, p, "/etc/shadow", "alice:!$fixture:1:0:99999:7:::\n")
	if p.PermitKey("signin", "alice", "gdm-password") {
		t.Fatal("key path allowed a locked account")
	}
}

func TestCustomServiceAbortsBeforeWritingAndLaterEditsArePreserved(t *testing.T) {
	p := testPAM(t)
	original := readPAM(t, p, "/etc/pam.d/sudo")
	putPAM(t, p, "/etc/pam.d/sudo-i", "auth required pam_custom.so\n@include common-auth\n")
	if err := p.Install("sudo"); err == nil || !bytes.Equal(original, readPAM(t, p, "/etc/pam.d/sudo")) {
		t.Fatal("modified sudo despite a customized sudo-i")
	}
	putPAM(t, p, "/etc/pam.d/sudo-i", serviceProfiles["sudo-i"]+"\n")
	if err := p.Install("sudo"); err != nil {
		t.Fatal(err)
	}
	optInPAM(t, p, "sudo")
	edited := append(readPAM(t, p, "/etc/pam.d/sudo"), []byte("# local edit\n")...)
	putPAM(t, p, "/etc/pam.d/sudo", string(edited))
	if p.PermitKey("sudo", "alice", "sudo") {
		t.Fatal("accepted an edited service file")
	}
	if err := p.Restore("sudo"); err == nil || !bytes.Equal(edited, readPAM(t, p, "/etc/pam.d/sudo")) {
		t.Fatal("overwrote a subsequent local edit")
	}
}

func TestPolkitFollowsLiveVendorProfileAndRemovesOnlyItsOwnOverride(t *testing.T) {
	p := testPAM(t)
	vendor := readPAM(t, p, "/usr/lib/pam.d/polkit-1")
	if err := p.Install("polkit"); err != nil {
		t.Fatal(err)
	}
	b := readPAM(t, p, "/etc/pam.d/polkit-1")
	if !bytes.HasSuffix(b, []byte(polkitVendorInclude)) || bytes.Contains(b, []byte("@include common-auth")) {
		t.Fatal("froze a copy of the vendor profile")
	}
	optInPAM(t, p, "polkit")
	if !p.PermitKey("polkit", "alice", "polkit-1") {
		t.Fatal("reviewed polkit profile did not permit a key challenge")
	}
	changed := append(vendor, []byte("auth requisite pam_custom.so\n")...)
	putPAM(t, p, "/usr/lib/pam.d/polkit-1", string(changed))
	if p.PermitKey("polkit", "alice", "polkit-1") {
		t.Fatal("ignored new vendor auth requirements")
	}
	if err := p.Restore("polkit"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.path("/etc/pam.d/polkit-1")); !os.IsNotExist(err) ||
		!bytes.Equal(changed, readPAM(t, p, "/usr/lib/pam.d/polkit-1")) {
		t.Fatal("did not return polkit to the live vendor file")
	}
}
