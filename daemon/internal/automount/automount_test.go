package automount

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func fixture() Objects {
	return Objects{
		"/disk": {drive: {
			"ConnectionBus": dbus.MakeVariant("usb"),
			"TimeDetected":  dbus.MakeVariant(uint64(10)),
		}},
		"/volume": {
			block: {
				"Drive":    dbus.MakeVariant(dbus.ObjectPath("/disk")),
				"HintAuto": dbus.MakeVariant(true),
				"IdUsage":  dbus.MakeVariant("filesystem"),
			},
			filesystem: {"MountPoints": dbus.MakeVariant([][]byte{})},
		},
	}
}

func TestMountOncePerInsertionAndNeverRemountAfterEject(t *testing.T) {
	o := fixture()
	var k Keeper
	mounts := 0
	mount := func(p dbus.ObjectPath) {
		if p != "/volume" {
			t.Fatalf("wrong volume: %s", p)
		}
		mounts++
	}
	k.Update(o, mount)
	o["/volume"][filesystem]["MountPoints"] = dbus.MakeVariant([][]byte{[]byte("/media/USB\x00")})
	k.Update(o, mount)
	// Manual unmount/eject, Files closes, or another property changes.
	o["/volume"][filesystem]["MountPoints"] = dbus.MakeVariant([][]byte{})
	k.Update(o, mount)
	if mounts != 1 {
		t.Fatalf("mounted %d times, want once", mounts)
	}
	k.Update(Objects{}, mount)
	k.Update(o, mount)
	if mounts != 2 {
		t.Fatal("reinsertion wasn't mounted")
	}
	// The kernel/UDisks may reuse the same object path between snapshots.
	o["/disk"][drive]["TimeDetected"] = dbus.MakeVariant(uint64(20))
	k.Update(o, mount)
	if mounts != 3 {
		t.Fatal("new physical insertion at the same object path wasn't mounted")
	}
}

func TestAlreadyMountedVolumesAreLeftAlone(t *testing.T) {
	o := fixture()
	o["/volume"][filesystem]["MountPoints"] = dbus.MakeVariant([][]byte{[]byte("/media/USB\x00")})
	var k Keeper
	mount := func(dbus.ObjectPath) { t.Fatal("must not mount or remount") }
	k.Update(o, mount)
	o["/volume"][filesystem]["MountPoints"] = dbus.MakeVariant([][]byte{})
	k.Update(o, mount)
}

func TestUnsafeAndNonFilesystemDevicesAreNotMounted(t *testing.T) {
	for _, tc := range []struct {
		name, iface, key string
		value            any
	}{
		{"internal", drive, "ConnectionBus", "ata"},
		{"system", block, "HintSystem", true},
		{"ignored", block, "HintIgnore", true},
		{"no auto hint", block, "HintAuto", false},
		{"encrypted", block, "IdUsage", "crypto"},
		{"swap", block, "IdUsage", "other"},
		{"no drive", block, "Drive", dbus.ObjectPath("/")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := fixture()
			path := dbus.ObjectPath("/volume")
			if tc.iface == drive {
				path = "/disk"
			}
			o[path][tc.iface][tc.key] = dbus.MakeVariant(tc.value)
			var k Keeper
			k.Update(o, func(dbus.ObjectPath) { t.Fatal("unsafe automount") })
		})
	}
}

func TestFailedOrSkippedMountDoesNotLoopOnPropertyChanges(t *testing.T) {
	o := fixture()
	var k Keeper
	attempts := 0
	for range 10 {
		k.Update(o, func(dbus.ObjectPath) { attempts++ })
	}
	if attempts != 1 {
		t.Fatalf("attempts: %d", attempts)
	}
}
