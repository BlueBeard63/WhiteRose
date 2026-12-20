package securitykeys

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const PAMGuard = "/usr/lib/whiterose/security-key-pam"
const polkitVendorInclude = "@include /usr/lib/pam.d/polkit-1\n"

// PAMSetup manages only reviewed service-local Ubuntu configurations. The
// guard rechecks the active service and shared auth policy on every use.
type PAMSetup struct {
	root  string
	owner uint32
}

func SystemPAM() PAMSetup { return PAMSetup{root: "/"} }

func (p PAMSetup) path(s string) string { return filepath.Join(p.root, s) }

func (p PAMSetup) file(path string) ([]byte, os.FileMode, error) {
	return p.readFile(path, 65536)
}

func (p PAMSetup) readFile(path string, max int64) ([]byte, os.FileMode, error) {
	path = p.path(path)
	if err := (Store{owner: p.owner}).checkDir(filepath.Dir(path)); err != nil {
		return nil, 0, err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !fi.Mode().IsRegular() || !(Store{owner: p.owner}).owned(fi) || fi.Size() > max {
		return nil, 0, fmt.Errorf("%s is not an administrator-owned regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if int64(len(b)) > max {
		return nil, 0, fmt.Errorf("%s is too large", path)
	}
	return b, fi.Mode().Perm(), err
}

func (p PAMSetup) UbuntuSupported() bool {
	b, err := os.ReadFile(p.path("/etc/os-release"))
	if err != nil {
		return false
	}
	var id, version string
	for _, line := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "ID":
			id = strings.Trim(v, `"'`)
		case "VERSION_ID":
			version = strings.Trim(v, `"'`)
		}
	}
	return id == "ubuntu" && version == "26.04"
}

func serviceNames(scope string) []string {
	switch scope {
	case "signin":
		return []string{"gdm-password"}
	case "sudo":
		return []string{"sudo", "sudo-i"}
	case "polkit":
		return []string{"polkit-1"}
	}
	return nil
}

var serviceProfiles = map[string]string{
	"gdm-password": `auth requisite pam_nologin.so
auth required pam_succeed_if.so user != root quiet_success
@include common-auth
auth optional pam_gnome_keyring.so
@include common-account
session [success=ok ignore=ignore module_unknown=ignore default=bad] pam_selinux.so close
session required pam_loginuid.so
session [success=ok ignore=ignore module_unknown=ignore default=bad] pam_selinux.so open
session optional pam_keyinit.so force revoke
session required pam_limits.so
session required pam_env.so readenv=1
session required pam_env.so readenv=1 user_readenv=1 envfile=/etc/default/locale
@include common-session
session optional pam_gnome_keyring.so auto_start
@include common-password`,
	"sudo": `session required pam_limits.so
session required pam_env.so readenv=1 user_readenv=0
session required pam_env.so readenv=1 envfile=/etc/default/locale user_readenv=0
@include common-auth
@include common-account
@include common-session-noninteractive`,
	"sudo-i": `session required pam_limits.so
session required pam_env.so readenv=1 user_readenv=0
session required pam_env.so readenv=1 envfile=/etc/default/locale user_readenv=0
@include common-auth
@include common-account
@include common-session`,
	"polkit-1": `@include common-auth
@include common-account
@include common-password
session required pam_env.so readenv=1 user_readenv=0
@include common-session-noninteractive`,
}

func pamLine(line string) string {
	s, _, _ := strings.Cut(line, "#")
	return strings.Join(strings.Fields(s), " ")
}

func pamLines(b []byte) []string {
	var lines []string
	for _, line := range strings.Split(string(b), "\n") {
		if line = pamLine(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// Recognize only Ubuntu's generated alternatives, followed by deny and
// permit. Every positive jump must land at permit. A required second auth
// factor, lockout rule, unexpected include or ordering change blocks the key
// path, even if the administrator changed common-auth after enrollment.
func reviewedCommonAuth(b []byte) bool {
	ls := pamLines(b)
	if len(ls) != 0 && ls[len(ls)-1] == "auth optional pam_cap.so" {
		ls = ls[:len(ls)-1]
	}
	n := len(ls) - 2
	if n < 1 || n > 3 || ls[n] != "auth requisite pam_deny.so" || ls[n+1] != "auth required pam_permit.so" {
		return false
	}
	unix := false
	for i, l := range ls[:n] {
		prefix := fmt.Sprintf("auth [success=%d default=ignore] ", n-i)
		if !strings.HasPrefix(l, prefix) {
			return false
		}
		switch strings.TrimPrefix(l, prefix) {
		case "pam_unix.so", "pam_unix.so nullok", "pam_unix.so try_first_pass", "pam_unix.so nullok try_first_pass":
			if unix {
				return false
			}
			unix = true
		case "pam_fprintd.so max-tries=1 timeout=10":
			if i != 0 {
				return false
			}
		case "pam_sss.so use_first_pass":
			if !unix || i != n-1 {
				return false
			}
		default:
			return false
		}
	}
	return unix
}

type pamFile struct {
	name, scope, source string
	original            []byte
	active              []byte
	mode                os.FileMode
	vendor, managed     bool
}

func pamBlock(scope string, original []byte, vendor bool) []byte {
	source := "local"
	if vendor {
		source = "vendor"
	}
	return fmt.Appendf(nil, "# BEGIN WhiteRose Security Keys %s %s %x\n"+
		"auth [success=ignore default=1] pam_exec.so quiet quiet_log seteuid "+PAMGuard+" %s\n"+
		"auth sufficient pam_u2f.so conf=/usr/share/whiterose/pam-u2f.conf authfile="+Directory+"/current/%s cue authpending_file= max_devices=2\n"+
		"# END WhiteRose Security Keys\n", scope, source, sha256.Sum256(original), scope, scope)
}

func insertBlock(scope string, original []byte, vendor bool) []byte {
	var out []byte
	for _, line := range bytes.SplitAfter(original, []byte("\n")) {
		if pamLine(string(line)) == "@include common-auth" || vendor && string(line) == polkitVendorInclude {
			out = append(out, pamBlock(scope, original, vendor)...)
		}
		out = append(out, line...)
	}
	return out
}

func inspectBlock(scope string, raw []byte) (original []byte, vendor, managed bool, err error) {
	begin := bytes.Index(raw, []byte("# BEGIN WhiteRose Security Keys"))
	if begin < 0 {
		return raw, false, false, nil
	}
	endMarker := []byte("# END WhiteRose Security Keys\n")
	end := bytes.Index(raw[begin:], endMarker)
	if end < 0 {
		return nil, false, false, errors.New("the WhiteRose PAM block has been edited")
	}
	end += begin + len(endMarker)
	original = append(append([]byte{}, raw[:begin]...), raw[end:]...)
	for _, v := range []bool{false, true} {
		if bytes.Equal(raw, insertBlock(scope, original, v)) {
			return original, v, true, nil
		}
	}
	return nil, false, false, errors.New("the PAM file changed after WhiteRose set it up")
}

func (p PAMSetup) inspect(scope, name string) (pamFile, error) {
	f := pamFile{name: name, scope: scope, source: "/etc/pam.d/" + name}
	b, mode, err := p.file(f.source)
	if errors.Is(err, os.ErrNotExist) && name == "polkit-1" {
		f.vendor = true
		f.source = "/usr/lib/pam.d/" + name
		b, mode, err = p.file(f.source)
	}
	if err != nil {
		return f, err
	}
	original, vendorOverride, managed, err := inspectBlock(scope, b)
	if err != nil {
		return f, err
	}
	if (f.vendor && managed) || (vendorOverride && name != "polkit-1") {
		return f, fmt.Errorf("%s has an unexpected WhiteRose PAM block", name)
	}
	review := original
	if vendorOverride {
		if string(original) != polkitVendorInclude {
			return f, errors.New("the polkit override does not include the live vendor profile")
		}
		// Follow future vendor changes on the fallback path. Drift disables
		// the key path, without freezing the vendor's account/session rules.
		review, _, err = p.file("/usr/lib/pam.d/polkit-1")
		if err != nil {
			return f, err
		}
	}
	if strings.Join(pamLines(review), "\n") != serviceProfiles[name] {
		return f, fmt.Errorf("%s uses a PAM profile WhiteRose hasn't reviewed", name)
	}
	if f.vendor {
		original = []byte(polkitVendorInclude)
	}
	f.original, f.active, f.mode = original, b, mode
	f.managed, f.vendor = managed, f.vendor || vendorOverride
	return f, nil
}

func (p PAMSetup) checkSharedAuth() error {
	b, _, err := p.file("/etc/pam.d/common-auth")
	if err != nil {
		return err
	}
	if !reviewedCommonAuth(b) {
		return errors.New("common-auth contains rules WhiteRose hasn't reviewed")
	}
	// Debian's @include reads every management group. Even a file named
	// common-account could carry an auth rule or an indirect include.
	for _, leaf := range []struct{ name, group string }{
		{"common-account", "account"}, {"common-password", "password"},
		{"common-session", "session"}, {"common-session-noninteractive", "session"},
	} {
		b, _, err := p.file("/etc/pam.d/" + leaf.name)
		if err != nil {
			return err
		}
		for _, line := range pamLines(b) {
			group, _, _ := strings.Cut(line, " ")
			if strings.TrimPrefix(group, "-") != leaf.group || strings.ContainsAny(line, "\\\x00") {
				return fmt.Errorf("%s includes unexpected PAM rules", leaf.name)
			}
		}
	}
	return nil
}

func (p PAMSetup) plan(scope string) ([]pamFile, error) {
	if !p.UbuntuSupported() || len(serviceNames(scope)) == 0 {
		return nil, errors.New("automatic setup is available on Ubuntu 26.04 only")
	}
	if scope == "signin" {
		dm, _ := os.Readlink(p.path("/etc/systemd/system/display-manager.service"))
		if filepath.Base(dm) != "gdm.service" && filepath.Base(dm) != "gdm3.service" {
			return nil, errors.New("automatic sign-in setup requires GDM")
		}
	}
	if f, err := os.Lstat(p.path(PAMGuard)); err != nil || !f.Mode().IsRegular() ||
		!(Store{owner: p.owner}).owned(f) || f.Mode().Perm()&0111 == 0 {
		return nil, errors.New("the packaged Security Keys PAM guard is missing")
	}
	if err := p.checkSharedAuth(); err != nil {
		return nil, err
	}
	var files []pamFile
	for _, name := range serviceNames(scope) {
		f, err := p.inspect(scope, name)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// Availability distinguishes an already-managed service from one that can be
// set up on first enable. A partial setup remains inactive until completed.
func (p PAMSetup) Availability(scope string) (managed bool, err error) {
	files, err := p.plan(scope)
	if err != nil {
		return false, err
	}
	managed = true
	for _, f := range files {
		managed = managed && f.managed
	}
	return managed, nil
}

// Install must be called with the security key store locked, before enabling
// the account mapping. Missing guard or key library always falls through to
// the original password lane; a partially installed scope can't enable a key.
func (p PAMSetup) Install(scope string) error {
	files, err := p.plan(scope)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.managed {
			continue
		}
		still, _, err := p.file(f.source)
		if err != nil || !bytes.Equal(still, f.active) {
			return fmt.Errorf("%s changed during setup; try again", f.name)
		}
		if err := p.replace(f.name, f.active, insertBlock(scope, f.original, f.vendor), f.mode, f.vendor); err != nil {
			return err
		}
	}
	return nil
}

func (p PAMSetup) replace(name string, expected, b []byte, mode os.FileMode, newFile bool) error {
	dir := p.path("/etc/pam.d")
	if err := (Store{owner: p.owner}).checkDir(dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".whiterose-security-key-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(b); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	target := filepath.Join(dir, name)
	if newFile {
		// Don't replace an administrator override created during setup.
		err = os.Link(tmp.Name(), target)
	} else {
		still, m, err := p.file("/etc/pam.d/" + name)
		if err != nil || m != mode || !bytes.Equal(still, expected) {
			return fmt.Errorf("%s changed during setup; no file was replaced", name)
		}
		err = os.Rename(tmp.Name(), target)
		if err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	return syncDir(dir)
}

// Restore must be called after disabling the last account's mapping. Only
// files still matching the exact managed transformation are restored.
func (p PAMSetup) Restore(scope string) error {
	var refused []error
	for _, name := range serviceNames(scope) {
		path := "/etc/pam.d/" + name
		b, mode, err := p.file(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			refused = append(refused, err)
			continue
		}
		original, vendor, managed, err := inspectBlock(scope, b)
		if err != nil {
			refused = append(refused, fmt.Errorf("%s: %w", name, err))
		} else if managed {
			if vendor && name == "polkit-1" && string(original) == polkitVendorInclude {
				// Use the current packaged default, not our older copy.
				if _, _, err = p.file("/usr/lib/pam.d/" + name); err == nil {
					still, _, checkErr := p.file(path)
					if checkErr != nil || !bytes.Equal(still, b) {
						err = errors.New("polkit override changed while turning off Security Keys")
					} else {
						err = os.Remove(p.path(path))
					}
					if err == nil {
						err = syncDir(p.path("/etc/pam.d"))
					}
				}
			} else if !vendor {
				err = p.replace(name, b, original, mode, false)
			} else {
				err = errors.New("unexpected vendor override; not restoring it automatically")
			}
			if err != nil {
				refused = append(refused, err)
			}
		}
	}
	return errors.Join(refused...)
}

// LocalUID only accepts a single non-root local account.
func (p PAMSetup) LocalUID(name string) (uint32, error) {
	if !ValidAccount(name) {
		return 0, errors.New("choose a non-root local user")
	}
	fields := p.localRecord("/etc/passwd", name, 7)
	if fields != nil {
		n, err := strconv.ParseUint(fields[2], 10, 32)
		if err == nil && n != 0 {
			return uint32(n), nil
		}
	}
	return 0, errors.New("choose a non-root local user")
}

func (p PAMSetup) localRecord(path, name string, fields int) []string {
	// Account databases can be larger than a PAM stack.
	b, _, err := p.readFile(path, limit)
	if err != nil {
		return nil
	}
	var result []string
	for _, line := range strings.Split(string(b), "\n") {
		row := strings.Split(line, ":")
		if len(row) == fields && row[0] == name {
			if result != nil {
				return nil
			}
			result = row
		}
	}
	return result
}

// PermitKey enables only the next module's FIDO2 challenge. It never grants
// authentication. Any drift, nonlocal account or disabled password skips
// the challenge while the caller's original PAM path remains available.
func (p PAMSetup) PermitKey(scope, name, service string) bool {
	files, err := p.plan(scope)
	if err != nil {
		return false
	}
	match := false
	for _, f := range files {
		if !f.managed {
			return false
		}
		match = match || f.name == service
	}
	if !match {
		return false
	}
	uid, err := p.LocalUID(name)
	if err != nil {
		return false
	}
	shadow := p.localRecord("/etc/shadow", name, 9)
	if shadow == nil || shadow[1] == "" || strings.HasPrefix(shadow[1], "!") || strings.HasPrefix(shadow[1], "*") {
		return false
	}
	st, err := (Store{dir: p.path(Directory), owner: p.owner}).Status(name, uid)
	return err == nil && st.Enabled[scope] && (st.Primary || st.Spare)
}
