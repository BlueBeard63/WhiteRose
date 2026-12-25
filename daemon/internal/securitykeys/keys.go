// Package securitykeys manages public PAM mappings for the Security Keys
// preview. Registration and authentication are performed by pam-u2f tools.
package securitykeys

import (
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	Directory = "/etc/whiterose-security-keys"
	Origin    = "pam://whiterose"
)

var (
	surfaces = [...]string{"lock", "signin", "sudo", "polkit"}
	account  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,63}$`)
)

func ValidAccount(name string) bool { return account.MatchString(name) && name != "root" }

type Record struct {
	UID     uint32          `json:"uid"`
	Primary string          `json:"primary,omitempty"`
	Spare   string          `json:"spare,omitempty"`
	Enabled map[string]bool `json:"enabled,omitempty"`
}

type Status struct {
	User       string            `json:"user"`
	UID        uint32            `json:"uid"`
	Revision   string            `json:"revision"`
	Primary    bool              `json:"primary"`
	Spare      bool              `json:"spare"`
	Enabled    map[string]bool   `json:"enabled"`
	Integrated map[string]bool   `json:"integrated"`
	CanSetup   map[string]bool   `json:"can_setup"`
	SetupError map[string]string `json:"setup_error"`
	CanInstall bool              `json:"can_install"`
	Tools      bool              `json:"tools"`
	Recovery   bool              `json:"recovery"`
}

// Registration accepts exactly one native pamu2fcfg ES256 credential. The
// user name, algorithm and presence/PIN requirements are not caller options.
func Registration(name, output string) (string, error) {
	user, key, found := strings.Cut(strings.TrimSuffix(output, "\n"), ":")
	if !ValidAccount(name) || !found || user != name || !validKey(key) {
		return "", errors.New("unexpected FIDO2 registration output")
	}
	return key, nil
}

func validKey(key string) bool {
	parts := strings.Split(key, ",")
	if len(key) > 4096 || len(parts) != 4 || parts[2] != "es256" || parts[3] != "+presence+pin" {
		return false
	}
	id, err := base64.StdEncoding.Strict().DecodeString(parts[0])
	pub, pubErr := base64.StdEncoding.Strict().DecodeString(parts[1])
	return err == nil && pubErr == nil && len(id) > 0 && len(id) <= 1024 && len(pub) == 64 &&
		base64.StdEncoding.EncodeToString(id) == parts[0] && base64.StdEncoding.EncodeToString(pub) == parts[1]
}

type Change struct {
	Operation string
	Target    string
	Recovery  string
}

// ChangeRecord calls live registration/verification only when needed. It does
// not modify the input record on failure. The caller persists the result.
func ChangeRecord(r Record, c Change, register func() (string, error), verify func(string) error, password func() error) (Record, error) {
	keys := map[string]*string{"primary": &r.Primary, "spare": &r.Spare}
	slot := keys[c.Target]
	switch c.Operation {
	case "enroll":
		if slot == nil || *slot != "" {
			return Record{}, errors.New("choose an empty primary or spare slot; revoke the old key first")
		}
		key, err := register()
		if err != nil {
			return Record{}, err
		}
		if !validKey(key) || key == r.Primary || key == r.Spare {
			return Record{}, errors.New("invalid or already enrolled credential")
		}
		if err := verify(key); err != nil {
			return Record{}, err
		}
		*slot = key
	case "verify":
		if slot == nil || *slot == "" {
			return Record{}, errors.New("choose an enrolled primary or spare key")
		}
		return r, verify(*slot)
	case "revoke":
		if slot == nil || *slot == "" {
			return Record{}, errors.New("choose an enrolled primary or spare key")
		}
		switch c.Recovery {
		case "other-key":
			other := r.Primary
			if c.Target == "primary" {
				other = r.Spare
			}
			if other == "" {
				return Record{}, errors.New("no other key is enrolled; verify the account password instead")
			}
			if err := verify(other); err != nil {
				return Record{}, err
			}
		case "password":
			if err := password(); err != nil {
				return Record{}, err
			}
		default:
			return Record{}, errors.New("choose other-key or password recovery")
		}
		*slot = ""
		if r.Primary == "" && r.Spare == "" {
			r.Enabled = nil
		}
	case "enable", "disable":
		if !validSurface(c.Target) {
			return Record{}, errors.New("choose lock, signin, sudo or polkit")
		}
		if c.Operation == "enable" && !r.Enabled[c.Target] {
			if r.Primary == "" || r.Spare == "" {
				return Record{}, errors.New("enroll and verify both your primary and spare keys first")
			}
			// Check the existing password recovery path before opting in.
			if err := password(); err != nil {
				return Record{}, err
			}
		}
		enabled := make(map[string]bool, len(r.Enabled)+1)
		for k, v := range r.Enabled {
			enabled[k] = v
		}
		if c.Operation == "enable" {
			enabled[c.Target] = true
		} else {
			delete(enabled, c.Target)
		}
		r.Enabled = enabled
	default:
		return Record{}, fmt.Errorf("unknown security key operation %q", c.Operation)
	}
	return r, nil
}

func validSurface(want string) bool {
	for _, s := range surfaces {
		if s == want {
			return true
		}
	}
	return false
}
