package automount

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// A private bus with fake UDisks: these tests cannot touch real drives.
type fakeDisks struct {
	mu      sync.Mutex
	objects Objects
	scanned chan struct{}
	options chan map[string]dbus.Variant
}

func (f *fakeDisks) GetManagedObjects() (Objects, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	copy := Objects{}
	for path, ifaces := range f.objects {
		copy[path] = map[string]map[string]dbus.Variant{}
		for iface, props := range ifaces {
			copy[path][iface] = map[string]dbus.Variant{}
			for key, v := range props {
				copy[path][iface][key] = v
			}
		}
	}
	f.scanned <- struct{}{}
	return copy, nil
}

func (f *fakeDisks) Mount(options map[string]dbus.Variant) (string, *dbus.Error) {
	f.options <- options
	return "/media/test/USB", nil
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("drive event timed out")
		var zero T
		return zero
	}
}

func TestRunMountsOnInsertionWithoutFilesAndDoesNotRemountAfterManualUnmount(t *testing.T) {
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed")
	}
	cmd := exec.Command(bin, "--session", "--nofork", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	scanner := bufio.NewScanner(out)
	if !scanner.Scan() {
		t.Fatal("private bus did not start")
	}
	address := scanner.Text()
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", address)
	server, err := dbus.Connect(address)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	const volume = dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/test")
	const disk = dbus.ObjectPath("/org/freedesktop/UDisks2/drives/test")
	fake := &fakeDisks{objects: Objects{}, scanned: make(chan struct{}, 16), options: make(chan map[string]dbus.Variant, 16)}
	if err := server.Export(fake, root, manager); err != nil {
		t.Fatal(err)
	}
	if err := server.Export(fake, volume, filesystem); err != nil {
		t.Fatal(err)
	}
	if _, err := server.RequestName(service, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	reports := make(chan error, 16)
	go func() {
		finished <- Run(ctx, func() (func(), bool) { return func() {}, true },
			func(_ dbus.ObjectPath, at string, err error) {
				if err == nil && at != "/media/test/USB" {
					reports <- fmt.Errorf("unexpected mount point: %q", at)
				} else {
					reports <- err
				}
			})
	}()
	receive(t, fake.scanned) // subscribed and initial snapshot taken
	o := fixture()
	o["/volume"][block]["Drive"] = dbus.MakeVariant(disk)
	fake.mu.Lock()
	fake.objects = Objects{volume: o["/volume"], disk: o["/disk"]}
	fake.mu.Unlock()
	if err := server.Emit(root, manager+".InterfacesAdded", volume, o["/volume"]); err != nil {
		t.Fatal(err)
	}
	receive(t, fake.scanned)
	options := receive(t, fake.options)
	if !value[bool](options, "auth.no_user_interaction") {
		t.Fatal("auto-mount may not trigger authorization prompts")
	}
	if err := receive(t, reports); err != nil {
		t.Fatal(err)
	}
	// A manual unmount and any unrelated drive property changes must only
	// refresh discovery, not mount again.
	if err := server.Emit(volume, properties+".PropertiesChanged", filesystem,
		map[string]dbus.Variant{"MountPoints": dbus.MakeVariant([][]byte{})}, []string{}); err != nil {
		t.Fatal(err)
	}
	receive(t, fake.scanned)
	cancel()
	if err := receive(t, finished); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fake.options:
		t.Fatal("explicitly unmounted volume was auto-mounted again")
	default:
	}
}
