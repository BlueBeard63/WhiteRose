package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"whiterose/daemon/internal/securitykeys"
	"whiterose/daemon/internal/server"
)

const (
	enroller  = "/usr/bin/pamu2fcfg"
	pamtester = "/usr/bin/pamtester"
	pamDir    = "/etc/pam.d"
)

func keyFilesExist(paths ...string) bool {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return true
}

func keyRecoveryAvailable() bool {
	return keyFilesExist(pamtester, pamDir+"/whiterose-security-key-recovery")
}

func keyToolsAvailable() bool {
	return keyRecoveryAvailable() && keyFilesExist(enroller, "/usr/share/whiterose/pam-u2f.conf", pamDir+"/whiterose-security-key-verify")
}

// Keep explicitly installed, site-managed includes separate from managed
// profiles. WhiteRose never edits a service with a manually added include.
func manualKeyIntegration() map[string]bool {
	services := map[string][]string{
		"signin": {"gdm-password", "sddm", "lightdm"},
		"sudo":   {"sudo"},
		"polkit": {"polkit-1"},
	}
	on := map[string]bool{}
	if _, err := os.Stat(pamDir + "/whiterose-security-key-lock"); err == nil {
		on["lock"] = true
	}
	for scope, names := range services {
		if !keyFilesExist(pamDir + "/whiterose-security-key-" + scope) {
			continue
		}
		for _, name := range names {
			b, err := os.ReadFile(filepath.Join(pamDir, name))
			if err != nil {
				continue
			}
			for _, line := range strings.Split(string(b), "\n") {
				words := strings.Fields(strings.SplitN(line, "#", 2)[0])
				if len(words) == 3 && words[0] == "auth" && words[1] == "include" &&
					words[2] == "whiterose-security-key-"+scope {
					on[scope] = true
				}
			}
		}
	}
	return on
}

func securityKeyStatus(_ server.Request) (any, error) {
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return nil, err
	}
	st, err := securitykeys.SystemStore().Status(u.Username, uint32(os.Getuid()))
	if err != nil {
		return nil, err
	}
	pam := securitykeys.SystemPAM()
	st.Recovery, st.Integrated = keyRecoveryAvailable(), manualKeyIntegration()
	st.CanSetup, st.SetupError = map[string]bool{}, map[string]string{}
	st.CanInstall = pam.UbuntuSupported() && keyFilesExist("/usr/bin/apt-get")
	for _, scope := range []string{"signin", "sudo", "polkit"} {
		if st.Integrated[scope] {
			continue
		}
		installed, err := pam.Availability(scope)
		if err != nil {
			st.SetupError[scope] = err.Error()
		} else {
			st.CanSetup[scope], st.Integrated[scope] = true, installed
		}
	}
	if keyToolsAvailable() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		st.Tools = checkU2F(ctx, nil)
	}
	return st, nil
}

var u2fVersion = regexp.MustCompile(`^pamu2fcfg ([0-9]+)\.([0-9]+)\.[0-9]+(?:\s|$)`)

func modernU2F(b []byte) bool {
	m := u2fVersion.FindSubmatch(b)
	if m == nil {
		return false
	}
	major, err := strconv.Atoi(string(m[1]))
	minor, minorErr := strconv.Atoi(string(m[2]))
	return err == nil && minorErr == nil && (major > 1 || major == 1 && minor >= 4)
}

func keyTool(ctx context.Context, tty *os.File, path string, argv ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, argv...)
	// Do not honor a caller's PATH, user config, PAM helper or locale.
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin", "HOME=/root", "LC_ALL=C"}
	cmd.Dir = "/"
	if tty != nil {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	}
	return cmd
}

func checkU2F(ctx context.Context, tty *os.File) bool {
	cmd := keyTool(ctx, tty, enroller, "--version")
	cmd.Stdout = nil
	v, err := cmd.Output()
	return err == nil && modernU2F(v)
}

func cmdSecurityKeysRoot(args []string, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(stderr, "whiterosed security-keys-root:", err)
		return 1
	}
	if os.Geteuid() != 0 {
		return fail(errors.New("administrator authorization is required"))
	}
	pam := securitykeys.SystemPAM()
	if len(args) == 1 && args[0] == "install-tools" {
		if !pam.UbuntuSupported() {
			return fail(errors.New("automatic tool installation is available on Ubuntu 26.04 only"))
		}
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return fail(errors.New("run tool installation in an interactive terminal"))
		}
		defer tty.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := keyTool(ctx, tty, "/usr/bin/apt-get", "--no-remove", "--no-install-recommends",
			"install", "libpam-u2f", "pamu2fcfg", "pamtester").Run(); err != nil {
			return fail(fmt.Errorf("couldn't install the Security Keys tools: %w", err))
		}
		return 0
	}
	if len(args) < 3 || len(args) > 4 || (args[0] == "revoke") != (len(args) == 4) {
		return fail(errors.New("use install-tools, enroll|verify USER primary|spare, revoke USER primary|spare other-key|password, or enable|disable USER lock|signin|sudo|polkit"))
	}
	op, name, target := args[0], args[1], args[2]
	uid, err := pam.LocalUID(name)
	if err != nil {
		return fail(err)
	}
	automatic := op == "enable" && target != "lock" && !manualKeyIntegration()[target]
	if op == "enable" {
		if target == "lock" && !keyFilesExist(pamDir+"/whiterose-security-key-lock") {
			return fail(errors.New("install the packaged WhiteRose screen unlock profile"))
		}
		if automatic {
			if _, err := pam.Availability(target); err != nil {
				return fail(err)
			}
		}
	}
	recoverPassword := op == "revoke" && args[3] == "password"
	if recoverPassword && !keyRecoveryAvailable() {
		return fail(errors.New("password recovery requires pamtester and the WhiteRose recovery PAM profile"))
	}
	if op != "disable" && !recoverPassword && !keyToolsAvailable() {
		return fail(errors.New("install pam-u2f 1.4 or later and pamtester, then install the WhiteRose PAM files"))
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return fail(errors.New("run this command in an interactive local terminal"))
	}
	defer tty.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if op != "disable" && !recoverPassword && !checkU2F(ctx, tty) {
		return fail(errors.New("install matching pam-u2f and pamu2fcfg version 1.4 or later"))
	}
	change := securitykeys.Change{Operation: op, Target: target}
	if len(args) == 4 {
		change.Recovery = args[3]
	}
	store := securitykeys.SystemStore()
	if err := store.Locked(func(all map[string]securitykeys.Record) error {
		r := all[name]
		if r.UID != 0 && r.UID != uid {
			return errors.New("the local account UID changed; an administrator must remove its stale mapping")
		}
		r.UID = uid
		next, err := securitykeys.ChangeRecord(r, change, func() (string, error) {
			fmt.Fprintln(tty, "Connect only the key for this slot. Use a different physical key for the other slot.")
			fmt.Fprintln(tty, "Enter that key's FIDO2 PIN, then touch the key.")
			cmd := keyTool(ctx, tty, enroller, "-u", name, "-o", securitykeys.Origin, "-i", securitykeys.Origin, "-t", "es256", "-N")
			cmd.Stdout = nil // capture the public credential; never echo it
			b, err := cmd.Output()
			if err != nil {
				return "", errors.New("registration did not finish; no mapping changed")
			}
			return securitykeys.Registration(name, string(b))
		}, func(key string) error {
			fmt.Fprintln(tty, "Verify the key: enter its PIN and touch it again.")
			return store.Verify(name, key, func() error {
				if err := keyTool(ctx, tty, pamtester, "whiterose-security-key-verify", name, "authenticate").Run(); err != nil {
					return errors.New("security key verification failed; no mapping changed")
				}
				return nil
			})
		}, func() error {
			fmt.Fprintln(tty, "Verify the existing account password for recovery (not the key's PIN).")
			if err := keyTool(ctx, tty, pamtester, "whiterose-security-key-recovery", name, "authenticate", "acct_mgmt").Run(); err != nil {
				return errors.New("password recovery verification failed; no mapping changed")
			}
			return nil
		})
		if err != nil || op == "verify" {
			return err
		}
		if automatic {
			// Install while all new paths still fall back to the password.
			// Only publish this account's mapping after setup completes.
			if err := pam.Install(target); err != nil {
				return err
			}
		}
		if next.Primary == "" && next.Spare == "" {
			delete(all, name)
		} else {
			all[name] = next
		}
		if err := store.Publish(all); err != nil {
			return err
		}
		for _, scope := range []string{"signin", "sudo", "polkit"} {
			if !(op == "disable" && target == scope) && !(r.Enabled[scope] && !next.Enabled[scope]) {
				continue
			}
			inUse := false
			for _, user := range all {
				inUse = inUse || user.Enabled[scope]
			}
			if !inUse {
				// The mapping is already removed. If a PAM file was edited,
				// refuse to alter it and report that separately.
				if err := pam.Restore(scope); err != nil {
					fmt.Fprintf(stderr, "Security key use is off for %s. PAM cleanup needs review: %v\n", scope, err)
				}
			}
		}
		return nil
	}); err != nil {
		return fail(err)
	}
	fmt.Fprintln(stdout, "Security Keys:", op, "completed for", name)
	return 0
}
