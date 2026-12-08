//go:build uitest

package uitest_test

import (
	"os"
	"path/filepath"
	"testing"

	"whiterose/daemon/internal/uitest"
)

// Local, removable and digital drives are primary destinations, even for
// profiles that previously folded Drives or Network. No real drive is mounted
// and no network service is contacted.
func TestFilesDrivesStayInTheSidebar(t *testing.T) {
	bin := t.TempDir()
	for name, script := range map[string]string{
		"lsblk": `#!/bin/sh
printf '%s\n' '{"blockdevices":[{"path":"/dev/whiterose-test","label":"Fixture USB","size":1000000000,"fstype":"vfat","mountpoint":null,"rm":true,"hotplug":true,"type":"part","pkname":"whiterose"}]}'
`,
		"gio": `#!/bin/sh
if [ "$1" = mount ] && [ "$2" = -l ]; then
    printf '%s\n' 'Mount(0): Fixture network -> smb://fixture/share/'
elif [ "$1" = info ] && [ "$4" = 'smb://fixture/share' ]; then
    printf 'local path: %s/Network\n' "$HOME"
else
    exit 1
fi
`,
		// This fixture supplies all digital drives itself.
		"gdbus": "#!/bin/sh\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	folded := []string{"Places", "Bookmarks", "Drives", "Network"}
	s := uitest.Start(t, uitest.Options{
		Settings: map[string]any{"files.sidebarFolded": folded},
		Env:      map[string]string{"PATH": bin + ":" + os.Getenv("PATH")},
	})
	network := filepath.Join(s.Home, "Network")
	if err := os.Mkdir(network, 0o755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(s.Home, ".config/whiterose/files")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "servers.json"),
		[]byte(`[{"name":"Fixture cloud","uri":"davs://cloud.invalid/files","user":""}]`), 0o600); err != nil {
		t.Fatal(err)
	}

	files := s.Open(filesBinary(s)+" "+s.Home, "Home - Files")
	destinations := []uitest.Query{
		uitest.Named("This computer").Described("/").Role("list item"),
		uitest.Named("Fixture USB").Role("list item"),
		uitest.Named("Fixture network").Described(network).Role("list item"),
		uitest.Named("Fixture cloud").Described("davs://cloud.invalid/files").Role("list item"),
	}
	for _, destination := range destinations {
		files.WaitFor(destination)
	}
	files.Gone(uitest.Named("Home").Role("list item"))
	// More places offers tools/actions, not the drives themselves.
	files.Click(uitest.Named("More places").Role("push button"))
	files.WaitFor(uitest.Named("Storage").Role("menu item"))
	files.WaitFor(uitest.Named("Connect to server…").Role("menu item"))
	files.Press("Escape")
	for _, destination := range destinations {
		files.WaitFor(destination)
	}
	// Do not rewrite saved preferences for the other, still-foldable sections.
	s.WaitSetting("files.sidebarFolded", folded)
}
