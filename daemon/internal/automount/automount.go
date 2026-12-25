// Package automount keeps hot-plugged local filesystems mounted for the
// desktop session. It never navigates Files, unmounts a drive, or retries an
// explicitly unmounted/ejected volume until the next insertion.
package automount

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	service    = "org.freedesktop.UDisks2"
	root       = dbus.ObjectPath("/org/freedesktop/UDisks2")
	block      = service + ".Block"
	filesystem = service + ".Filesystem"
	drive      = service + ".Drive"
	manager    = "org.freedesktop.DBus.ObjectManager"
	properties = "org.freedesktop.DBus.Properties"
)

// Objects is UDisks' ObjectManager snapshot.
type Objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func value[T any](p map[string]dbus.Variant, key string) T {
	v, _ := p[key].Value().(T)
	return v
}

// Eligible deliberately fails closed for internal/system/ignored devices,
// encrypted containers, swap, and devices without UDisks' automount hint.
func Eligible(objects Objects, path dbus.ObjectPath) bool {
	o := objects[path]
	b, f := o[block], o[filesystem]
	if b == nil || f == nil || !value[bool](b, "HintAuto") ||
		value[bool](b, "HintIgnore") || value[bool](b, "HintSystem") ||
		value[string](b, "IdUsage") != "filesystem" {
		return false
	}
	d := objects[value[dbus.ObjectPath](b, "Drive")][drive]
	bus := value[string](d, "ConnectionBus")
	return d != nil && (value[bool](d, "Removable") || value[bool](d, "MediaRemovable") ||
		bus == "usb" || bus == "firewire" || bus == "sdio")
}

// Keeper tries each volume once per physical insertion. Seeing it already
// mounted counts too: a later manual unmount must not trigger remounting.
type Keeper struct {
	seen map[dbus.ObjectPath]uint64
}

func (k *Keeper) Update(objects Objects, mount func(dbus.ObjectPath)) {
	if k.seen == nil {
		k.seen = make(map[dbus.ObjectPath]uint64)
	}
	for path := range k.seen {
		if objects[path][block] == nil {
			delete(k.seen, path)
		}
	}
	var paths []string
	for path := range objects {
		paths = append(paths, string(path))
	}
	sort.Strings(paths)
	for _, name := range paths {
		path := dbus.ObjectPath(name)
		o := objects[path]
		if !Eligible(objects, path) {
			continue
		}
		d := objects[value[dbus.ObjectPath](o[block], "Drive")][drive]
		inserted := value[uint64](d, "TimeDetected")
		if old, ok := k.seen[path]; ok && old == inserted {
			continue
		}
		k.seen[path] = inserted
		if len(value[[][]byte](o[filesystem], "MountPoints")) == 0 {
			mount(path)
		}
	}
}

// Run subscribes before taking the initial snapshot, so insertion during
// startup isn't lost. All subsequent work is signal-driven, never polled.
// acquire serializes mounts with the disk imager; false skips the attempt
// rather than mounting partitions created during an image write.
func Run(ctx context.Context, acquire func() (release func(), ok bool), report func(dbus.ObjectPath, string, error)) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	signals := make(chan *dbus.Signal, 128)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)
	for _, iface := range []string{manager, properties} {
		if err := conn.AddMatchSignal(dbus.WithMatchSender(service), dbus.WithMatchInterface(iface),
			dbus.WithMatchPathNamespace(root)); err != nil {
			return err
		}
	}
	var keeper Keeper
	update := func() error {
		var objects Objects
		if err := conn.Object(service, root).CallWithContext(ctx, manager+".GetManagedObjects", 0).Store(&objects); err != nil {
			return err
		}
		keeper.Update(objects, func(path dbus.ObjectPath) {
			release, ok := acquire()
			if !ok {
				return
			}
			defer release()
			// Do not prompt for credentials or elevate automatically.
			options := map[string]dbus.Variant{"auth.no_user_interaction": dbus.MakeVariant(true)}
			var at string
			mountCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			err := conn.Object(service, path).CallWithContext(mountCtx, filesystem+".Mount", 0, options).Store(&at)
			report(path, at, err)
		})
		return nil
	}
	if err := update(); err != nil {
		return fmt.Errorf("initial drive scan: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case signal, ok := <-signals:
			if !ok {
				return fmt.Errorf("drive event connection closed")
			}
			if signal != nil {
				if err := update(); err != nil && ctx.Err() == nil {
					return err
				}
			}
		}
	}
}
