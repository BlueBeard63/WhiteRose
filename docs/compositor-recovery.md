# Compositor crash recovery

Tracks [issue #84](https://github.com/BlueBeard63/WhiteRose/issues/84).
Status: investigation and recovery design, not implemented app persistence.

## What the resource-safety work fixes

App scopes isolate resource accounting and termination from the desktop and
from other apps. Identity checks prevent a stale warning targeting a replacement
scope. Neither feature preserves an application's display connection.

## Current failure boundaries

- The compositor supervises the shell and daemon. Their supervisor can restart
  those children while the compositor and clients' connections remain alive.
- The session launcher monitors the compositor. Startup health checks and
  update rollback are not a general crash-reconnect mechanism.
- The launcher already writes a compositor crash record with the exit code
  or signal, version and the tail of the session log
  (`daemon/internal/launch/run.go`, covered by `TestRunCrashRecord`).
- Native Wayland clients hold a socket connection and server-side objects in
  this compositor. When it dies, those objects and connections disappear.
  Starting a new compositor on the same socket name does not restore them.
  Ordinary applications typically exit on display connection loss; behaviour
  depends on the toolkit and app.
- X11 apps depend on this session's Xwayland server. Restarting Xwayland can
  accept new apps, but does not restore clients of the previous X server.
- Processes without a display connection may continue in independent scopes,
  but graphical terminal survival does not guarantee survival of its jobs.
  Applications need their own autosave/session restoration. WhiteRose cannot
  reconstruct unsaved document contents from window geometry.

## Next implementation work

1. Add isolated crash-injection tests for the compositor process, shell,
   daemon and Xwayland. Record process survival and display disconnection
   separately, using disposable documents and private HOME/D-Bus sessions.
2. Extend the existing launcher-owned crash diagnostics with restart-attempt
   and recovery outcomes. Keep document contents out of diagnostics.
3. Design bounded compositor restart with crash-loop backoff and a predictable
   return to the login screen. Never silently restore an unlocked desktop
   after a crash while locked.
4. Persist non-sensitive placement/workspace hints with stable app identities.
   Restore them only after an app has independently restored its session.
5. Test Firefox, Electron apps, Qt/GTK apps, terminals and X11 apps on Ubuntu
   and Fedora. Do not advertise application persistence based on process
   existence alone.
6. Investigate a stable display-server/proxy boundary separately if transparent
   reconnection is required. This is an architectural change, not a restart flag.

Automatic relaunch and transparent client reconnection are not enabled by the
0.4 resource-safety pass. Issue #84 remains open until recovery behaviour is
implemented and verified on both supported distributions.
