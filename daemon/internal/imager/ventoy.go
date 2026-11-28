package imager

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Ventoy is the pinned release WhiteRose installs. It's downloaded and its
// SHA-256 checked the first time Ventoy is used; moving to a newer release is a
// deliberate change here.
type Release struct {
	Version string
	URL     string
	SHA256  string
}

func Ventoy() Release {
	// Pinned release. SHA-256 verified against ventoy.net (both the English
	// and Chinese download pages); bumping it is a deliberate change.
	return Release{
		Version: "1.1.18",
		URL:     "https://github.com/ventoy/Ventoy/releases/download/v1.1.18/ventoy-1.1.18-linux.tar.gz",
		SHA256:  "d86ff9de63d94c8b8f1f6b14d23c55af4b88e8207bf2893890892a6a97b1ad54",
	}
}

// ISO is one image on a Ventoy stick.
type ISO struct {
	Name string `json:"name"`
	Size uint64 `json:"size"`
}

type partDev struct {
	Path   string  `json:"path"`
	Label  *string `json:"label"`
	Fstype *string `json:"fstype"`
	Type   string  `json:"type"`
	Pkname *string `json:"pkname"`
}

// VentoyData finds the exFAT data partition (label "Ventoy") on the whole disk
// `disk` (e.g. "sdb") in lsblk's flat JSON, where ISOs live. ok is false when
// the stick isn't a Ventoy stick.
func VentoyData(lsblkJSON, disk string) (path string, ok bool) {
	var all struct {
		Blockdevices []partDev `json:"blockdevices"`
	}
	if json.Unmarshal([]byte(lsblkJSON), &all) != nil {
		return "", false
	}
	for _, d := range all.Blockdevices {
		if d.Type != "part" || d.Pkname == nil || *d.Pkname != disk {
			continue
		}
		if d.Label != nil && *d.Label == "Ventoy" && d.Fstype != nil && strings.EqualFold(*d.Fstype, "exfat") {
			efi := false
			for _, other := range all.Blockdevices {
				if other.Pkname != nil && *other.Pkname == disk && other.Label != nil && *other.Label == "VTOYEFI" && other.Fstype != nil && strings.EqualFold(*other.Fstype, "vfat") {
					efi = true
				}
			}
			if !efi {
				continue
			}
			return d.Path, true
		}
	}
	return "", false
}

// ISOList is the .iso files directly in dir (a mounted Ventoy data partition),
// newest-looking first by natural name order, with their sizes.
func ISOList(dir string) []ISO {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []ISO{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".iso") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, ISO{Name: e.Name(), Size: uint64(info.Size())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// SafeISOName checks a file name is a plain ".iso" with no path, so add and
// remove can't escape the Ventoy partition.
func SafeISOName(name string) error {
	if name == "" || name != filepath.Base(name) || strings.Contains(name, "/") ||
		strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-") {
		return errors.New("not a valid file name")
	}
	if !strings.HasSuffix(strings.ToLower(name), ".iso") {
		return errors.New("only .iso files can be added")
	}
	return nil
}
