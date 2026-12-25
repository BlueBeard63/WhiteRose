# Changelog

Every WhiteRose release, newest first. Written from `project.yaml` by `make changelog`; edit that, not this.

## 0.4.0 · Overview, gestures & apps

WhiteRose 0.4 gives you two ways to see your open windows, touchpad gestures to move between workspaces, and activities to keep things like work and personal projects apart. It adds Calculator, Clocks, Task manager and Disk imager, makes Files more responsive, and warns about memory pressure without closing apps by default.

### Added

- Overview: spread out your live windows in the GNOME style, or zoom out to side-by-side workspaces in the niri style. Switch windows, drag them to another workspace, or search windows, apps, files and settings. Pick a style or turn it off in Settings › Windows › Overview
- Touchpad gestures: swipe left or right with three fingers to switch workspaces, swipe up or pinch in to open Overview, and swipe down to close it. Reassign gestures in Settings › Mouse & touchpad or use a window rule to pass gestures to a particular app
- Activities (Settings › Activities): keep separate workspaces, dock pins, wallpaper and recent files for work, personal projects or anything else. Windows can belong to one activity or all of them. Rename or delete activities from the picker
- Dynamic workspaces (Settings › Windows › Workspaces): remove empty workspaces per activity and keep a blank one at the end when there's room. Occupied workspaces keep their windows, layouts and snap zones as the numbers change
- Calculator: standard and scientific modes, degrees or radians, editable expressions, live results and reusable history. The launcher shares the scientific calculation engine
- Clocks: alarms, named timers, a stopwatch with laps and searchable world clocks. Alarms and timers still go off when the app is closed. Choose an alarm's sound, volume and snooze, or see the next timer or alarm in the island
- Task manager: see apps grouped with their processes, sort or search by app, process or PID, and end an app with confirmation. The Performance view graphs CPU cores, memory, disks, network and graphics where available
- Disk imager: write ISO and IMG files to removable drives and read them back to check the result. Set up a Ventoy stick once, then add or remove ISOs without rewriting the drive each time
- Workspace strip (Settings › Top bar › Workspaces): show each workspace with its app icons, drag a window onto another workspace, and optionally see live previews on hover
- Window menu: right-click a window's title bar to move it to another workspace or activity. Window rules can also choose an activity and decide whether a window follows the layout or opens normally, maximised or fullscreen
- Application tray in the top bar for StatusNotifierItem and AppIndicator apps. Click to activate an app or right-click for the menu it provides
- Security Keys preview (Settings › Security Keys): enrol a primary and spare FIDO2 key and opt in separately to screen unlock, sign-in, sudo or graphical admin approvals. The key needs its PIN and a touch, and your password remains available
- Eligible removable drives mount for the desktop session, even with Files closed. An explicitly unmounted or ejected drive stays unmounted until you reconnect it
- Settings › Apps › Memory shows swap use and stalls, and can copy memory and swap measurements without app names or file paths. When swapping causes stalls, WhiteRose can try to reclaim disposable cache where the system permits it

### Changed

- Workspaces slide when you switch. Turn off Slide when switching in Settings › Windows › Workspaces if you prefer an instant change
- New profiles start with a small set of global shortcuts: Super for the launcher, Super+L to lock, hardware keys and emergency console switching. Existing bindings carry over. Use Add shortcut in Settings › Keyboard & shortcuts to assign optional actions or your own commands
- WhiteRose shows one island warning per sustained critical memory-pressure episode and opens Task manager from it. Suspected growth no longer changes the kernel's kill order. Automatic app closure is off by default and is separate from warnings
- Files loads local and network folders in separate background worker pools, so a slow share needn't hold up local browsing. Its sidebar keeps everyday folders, bookmarks, drives and Trash in view and puts less-used destinations under More places
- Clipboard history defaults to ten copies, adjustable from 10 to 200 in Settings › Privacy. Direct paste can keep the original formats, such as HTML and file-cut markers, when a copy fits the capture limits
- Tileable windows follow the workspace layout when they open, even if the app asks to start maximised or fullscreen. Floating windows still honour those requests by default, and app window rules can override startup behaviour
- The lock screen shows your wallpaper blurred and dimmed, never live desktop windows. Overview uses the wallpaper too, and the idle island tucks into the top bar while Overview is open
- Hidden windows are told when they can stop drawing, and the shell avoids updating hidden clocks and notifications. This doesn't put background downloads or music on hold
- Settings expands module controls in place and unloads collapsed sections. Keyboard & shortcuts shows assigned shortcuts and accepts shell syntax in custom commands

### Fixed

- Native dialogs and portal file choosers float above and centre on the window that opened them, including in fullscreen. Closing a dialog returns focus, and file choosers use the app's requested button label
- Windows dragged across monitors in Overview move to the destination monitor and workspace. A window straddling differently scaled monitors now keeps one preferred display for scaling
- Choosing a tiled layout brings maximised windows into the tiles without a manual restore. True fullscreen, such as a video or F11, stays fullscreen until you leave it
- Tapping Super no longer leaves apps acting as if the key is still held. In Overview, Super focuses search without clearing what you've typed
- Paste works after the app you copied from closes, provided WhiteRose could retain the copy. Clipboard history writes no longer block copying, and helpers such as wl-copy can use the clipboard without opening a window
- Task manager and memory protection now include Snap apps such as Firefox. Apps launched from Files get their own accounting and protection instead of inheriting Files' group. A stale warning can't close a replacement app, and Close no longer escalates to Force end
- Files keeps saved network and cloud drives expanded in the sidebar, opens a newly mounted drive only in the pane that requested it, and exposes column names, paths and selection to assistive technology
- Notepad opens files as tabs in the existing window without losing unsaved edits. Untouched documents and edits undone back to the saved text no longer show as modified
- Island views open on the active monitor instead of competing for keyboard focus across displays. Lock screen controls no longer overlap on short displays

**Upgrading from 0.3 or a 0.4 alpha:** Open Settings › Updates ›
Releases to install 0.4.0. Your saved settings and shortcuts carry
over. Fixed nine-workspace mode remains the default; Activities and
Dynamic workspaces are opt-in. If you use both, the workspace numbers
shown in the current activity are the ones used by shortcuts and window
rules. Activities don't restore open windows after a restart.

If you previously enabled automatic app closure, that choice carries
over too. Turn off **Close apps when memory runs out** in Settings ›
Apps › Memory for warning-only behaviour. The system can still run
out of memory, and a compositor crash still disconnects graphical apps.

**Security Keys is still a preview and is off by default.** Installation
doesn't change your existing authentication setup. Ubuntu 26.04 can set
up reviewed GDM, sudo and polkit configurations; other distributions and
customised setups need administrator review. Two-key recovery and live
sign-in haven't been verified end to end. Test on a recoverable machine
or VM, keep an administrator session open and check password fallback
with both keys unplugged. See the [Security Keys setup and recovery guide](https://github.com/BlueBeard63/WhiteRose/blob/v0.4-release/SECURITY-KEYS.md).

Task manager's network graphs show interfaces, not per-app traffic.
Disk imager verifies what was written, not whether an image will boot.
The first Ventoy setup needs an internet connection.

The [changelog](https://github.com/BlueBeard63/WhiteRose/blob/v0.4-release/CHANGELOG.md)
has the individual alpha notes, including the opt-in developer diagnostics.

Contributors: @BlueBeard63

## 0.4.0-alpha.9 · Quieter background work and safer performance diagnostics (alpha) (2026-12-24)

This alpha removes unnecessary shell and daemon work, makes local development jobs share a bounded resource budget, and adds opt-in tools for investigating responsiveness and retained memory.

### Added

- Developer diagnostics: opt-in bounded compositor frame timing, daemon profiling and private shell/QML traces. Profiling stays off in normal sessions
- Private daily-use, overnight and Office-retention benchmark tools with generated fixtures, memory breakdowns, explicit stop conditions and independent supervision
- An experimental startup-only Office allocator probe with PID-addressed Unix transport, verified process identity and four bounded snapshots

### Changed

- Hidden clock and notification presentation avoids unnecessary updates while visible clocks, alarms and notification behavior remain active
- The daemon avoids redundant state broadcasts while preserving initial state delivery and event ordering
- Launcher command filtering uses fewer intermediate allocations without changing the command inventory or matching behavior
- Unloaded island views no longer track animated centering geometry; selected and fading-out views keep their existing positioning and lifetime
- Routine local build, test and UI-test commands share a default two-worker CPU and I/O budget instead of competing without bounds

### Fixed

- Office benchmark failures retain protocol, action-stage and process-exit evidence; cleanup keeps owned process-group leaders reserved until signalling is complete
- The optional allocator probe connects once to the contained, ready Office server rather than accepting an obsolete startup connection
- Frame-stat snapshots avoid the lazy-evaluation pattern rejected by newer Rust Clippy while keeping unobserved deadline ratios unavailable, not zero
- Container CI jobs trust only their mounted checkout before running project commands, avoiding Git ownership errors

These are targeted work reductions and diagnostic tools, not a completed
performance overhaul. Diagnostics and benchmarks must be started
explicitly; installing this release does not start a study or change
application preferences, compositor scheduling, kernel, swap or power
policy.

Short headless/nested shell captures and a bounded Office allocator smoke
check passed. Retained LibreOffice anonymous memory and native-thread
growth remain under investigation; this release does not claim a
LibreOffice leak fix. A mixed-app overnight study stopped at its memory
pressure guard and remains incomplete, not an eight-hour stability pass.
Physical-display timing, sustained stability and comparative power
qualification remain separate work. Benchmark limits and stop conditions
are unchanged.

Contributors: @BlueBeard63

## 0.4.0-alpha.8 · Lock screen and Overview fixes (alpha) (2026-12-20)

This follow-up to alpha.7 fixes overlapping lock-screen controls, restores the frosted wallpaper, and tucks the idle island into the bar in Overview.

### Fixed

- On the lock screen, the clock, password field, security-key button, PIN prompt and status messages no longer overlap on short displays
- The lock screen blurs and dims your configured wallpaper. If blur is unavailable, the wallpaper stays visible and dimmed. Live desktop windows never show behind the lock screen
- The idle island tucks into the top bar in both GNOME-style and niri-style Overview, even on an empty workspace, and returns to its normal behavior when you leave

These fixes change presentation only. Password, fingerprint and
security-key authentication are unchanged. Security Keys remains an
opt-in preview.

Contributors: @BlueBeard63

## 0.4.0-alpha.7 · Dynamic workspaces, better window startup, and Security Keys preview (alpha) (2026-12-20)

The seventh 0.4 alpha adds optional dynamic workspaces and a Security Keys preview. New windows follow their tiled layout, dialogs stay above the apps that opened them, and memory warnings interrupt you only when pressure stays critical.

### Added

- Dynamic workspaces (Settings › Windows › Workspaces) remove empty workspaces separately in each activity. Occupied workspaces renumber without losing their tiles, layout or snap zones. Minimized windows and hidden tabs still count
- Security Keys preview (Settings › Security Keys): enroll a primary and spare FIDO2 key, then opt in separately to screen unlock, sign-in, sudo or graphical admin approvals. A key requires its PIN and a touch, and your password remains available
- Window rules now distinguish Follow layout, Open normally and As it asks from explicit Maximised and Full screen. These choices apply at startup; you can still maximize or go fullscreen afterwards
- Settings › Apps › Memory can turn memory pop-ups off and copy memory and swap measurements without app names or file paths

### Changed

- Routine memory and swap activity stays in Settings and Task manager. The island shows one warning per sustained critical episode and opens Task manager rather than suggesting an app to close. Automatic closure is a separate option and remains off by default
- Tileable windows follow the workspace layout at startup instead of taking over the screen when they ask to maximize or go fullscreen before drawing. Floating windows still honor those requests by default
- In dynamic mode, the bar labels the trailing empty workspace when there is room among the nine slots. Shortcuts, move targets and window rules use the displayed numbers; a rule for a number that is not shown opens on the current workspace
- Agenda still has its module toggle and shortcut. Settings search now opens Calendar & weather instead of an extra Agenda page

### Fixed

- Native dialogs and portal file choosers open floating and centered over their parent, including fullscreen parents. Closing a dialog returns focus to its parent
- The portal chooser uses the app's requested button label, such as Export, and is listed separately from normal Files windows
- If the current dynamic workspace disappears, the nearest occupied workspace takes focus. Workspace renumbering cancels stale strip previews and drops rather than targeting a different workspace
- Collapsed Settings modules no longer leave blank space behind. Expanded controls are inset, and Open full page no longer requires a menu

Fixed nine-workspace mode remains the default, including on upgrades.
Turning dynamic mode off restores the fixed numbering without rewriting your
saved layouts or snap zones.

**Security Keys is an opt-in preview.** Enroll two distinct physical keys
before enabling an authentication option. On Ubuntu 26.04, Settings can
set up reviewed GDM sign-in, sudo and polkit configurations; customized
setups and other distributions need administrator review. Installing this
release does not change your existing PAM stacks. SSH, disk unlock and the
login keyring are unchanged.

A physical YubiKey passed isolated enrollment and PAM verification with a
PIN and touch. Two-key recovery and live system sign-in have not been
tested end to end. Use a recoverable test machine or VM, keep an independent
administrator session open, and verify password fallback with both keys
unplugged. See the [Security Keys setup and recovery guide](https://github.com/BlueBeard63/WhiteRose/blob/v0.4-release/SECURITY-KEYS.md).

Transparent compositor crash recovery ([#84](https://github.com/BlueBeard63/WhiteRose/issues/84))
and the animation overhaul ([#66](https://github.com/BlueBeard63/WhiteRose/issues/66))
are not part of this alpha.

Contributors: @BlueBeard63

## 0.4.0-alpha.6 · Safer memory protection and responsive file browsing (alpha) (2026-12-17)

The sixth 0.4 alpha starts the resource-management and compatibility work: Snap workloads are included in memory protection, warnings no longer change the kernel's kill order, folder listings run off the window thread, and retained clipboard copies preserve their original formats.

### Changed

- Clipboard history defaults to the ten most recent copies. The saved cap is enforced on startup, and unused clipboard image files are removed; a larger history remains an explicit Privacy setting
- Memory warnings are observational: suspected growth no longer raises an app's OOM score, and suspicion clears when the workload changes
- Automatic app closure remains opt-in and waits for sustained critical pressure. A warning's Close action no longer silently escalates to Force end
- Files lists local folders, ancestor columns and recent files in the background. Separate bounded local and network worker pools prevent a slow share from creating a thread per refresh; superseded queued requests are skipped and stale results are ignored
- Memory pressure without a sufficiently large unprotected app produces a system-level warning instead of blaming a small app. Growth warnings explain that background growth is not necessarily a leak

### Fixed

- Snap apps such as Firefox and Teams were omitted from memory protection and Task manager's app grouping
- Memory-close actions now use the same scope-identity and pidfd safety checks as Task manager, recheck protection, and reject stale warnings targeting a replacement scope
- Programs opened from Files now launch through the compositor into their own app scopes instead of inheriting Files' group. Every known terminal receives launch-time protection, not just the default terminal
- Retaining clipboard copies no longer replaces HTML, application-specific formats or file-cut markers with a simplified history entry
- Clipboard capture has bounded concurrent readers, format count, retained bytes and a shared deadline. Incomplete or oversized offers stay with their original source rather than being replaced with a partial copy
- Release creation pins its tag to the exact checked commit instead of GitHub's default branch, rejects existing tags, and checks for dirty or changed source before building and publishing

This is the first resource-safety pass, not a completed performance overhaul.
It does not change zram, swap, swappiness, system-wide caches or installed apps.
Automatic app closure remains off by default; saved choices carry over.

Rich clipboard formats are retained for direct paste when they fit the capture
limits. Clipboard history remains a simplified text, image or file entry.
Opening a history entry does not restore application-specific formats.

Screen-sharing portals, broader session/autostart integration, incremental
file models and GPU-preview optimization remain follow-up work. No toolkit
replacement is included.

Compositor crash recovery and application persistence are tracked in issue #84.
Their current boundaries and remaining investigation are documented in
docs/compositor-recovery.md; transparent app reconnection is not implemented.

Contributors: @BlueBeard63

## 0.4.0-alpha.5 · Desktop fixes, the application tray and faster Files (alpha) (2026-12-08)

The fifth 0.4 alpha adds an application tray, makes automatic app closure opt-in, and brings faster file listings with a quieter sidebar. It also fixes SUPER handling, mixed-scale monitors, overview dragging, fullscreen and tiling transitions, clipboard helpers and removable-drive navigation.

### Added

- An application tray in the top bar for StatusNotifierItem and AppIndicator apps. Click an icon to activate the app, or right-click for its own menu. Settings › Top bar can hide the tray
- Eligible removable drives mount automatically for the desktop session, even when Files is closed. Closing Files leaves them mounted; use Eject when you're finished. A drive you explicitly unmount or eject is not mounted again until you reconnect it
- Swap-pressure monitoring and bounded disposable-cache reclaim when active swapping causes stalls and the system permits it. Settings › Apps › Memory shows swap use, whether it is causing stalls, and whether relief is available

### Changed

- Memory protection warns by default instead of closing apps. Automatic closure during critical memory pressure is now off by default, with clearer controls in Settings and Task manager
- Files keeps everyday folders, bookmarks, drives and Trash in the sidebar. Start, Storage, Clean up, Containers where available, connection actions and the tags switch are under More places; Shelf appears when it holds files. Column browsing stays
- This computer, plugged-in drives and saved or mounted network/cloud drives stay expanded in the sidebar, including when an older profile had the Drives or Network sections folded
- Files identifies filename types much faster by preparing MIME patterns once and avoiding repeated allocations while matching. Unchanged sidebar polls no longer replace the same rows, and hidden sidebars stop polling

### Fixed

- Opening the niri-style overview on a GPU-backed desktop could freeze the compositor while drawing workspace wallpapers. Its renderer no longer tries to lock the same layer map twice, and changing overview style refreshes the shell immediately
- Tapping SUPER could leave apps behaving as though the key was still held. Its release now reaches the app before the launcher takes focus
- Pressing SUPER while the overview is open focuses its search instead of opening the island launcher. Repeated taps keep the query, and the niri-style overview offers search on demand without taking its arrow keys or Enter
- Windows spanning monitors with different scales could receive conflicting scale updates. Each window now keeps one preferred output for its scale and transform
- Dragging windows between monitors in the overview now transfers their monitor ownership as well as their workspace, including maximized and fullscreen windows. Releasing a drag outside the outputs cancels it cleanly
- Choosing a tiled layout now brings maximized windows into the tiles without a manual restore. True fullscreen, such as F11 or video playback, stays fullscreen until you leave it
- Window previews and the bar keep receiving frame updates in the overview even when a fullscreen app normally covers the monitor
- Clipboard helpers without an application window, such as wl-copy, can now read and set the clipboard through the data-control protocol
- Mounting a drive from Files only opens it in the pane that requested it. Other windows and tabs stay where they are, and navigating elsewhere while it mounts cancels the automatic navigation
- Files' column rows now expose their names, paths and selection to assistive technology

This is still an alpha. The wider interaction and motion rework, a possible Files toolkit change, and the investigation into long-session slowdowns are not complete.

Your settings carry over, including any saved choice to close apps automatically. To use warning-only memory protection, turn off Close apps when memory runs out in Settings › Apps › Memory. With it off, WhiteRose will not close apps to relieve pressure, but the system can still run out of memory.

Swap relief does not reset or empty swap, clear system-wide caches, request administrator access, or close apps just because swap is full. If cache reclaim is unavailable, WhiteRose reports that rather than bypassing the restriction.

Tray menus come from the apps themselves. Quit or Exit is available only when the app supplies it; the tray does not force-kill apps.

Once published, this alpha can be installed from Settings › Updates › Releases with Pre-releases enabled, or with its release's `install.sh`.

Contributors: @BlueBeard63

## 0.4.0-alpha.4 · Calculator, Clocks, Task manager and Disk imager (alpha) (2026-11-28)

The fourth 0.4 alpha brings all four new apps: Calculator, Clocks, Task manager and Disk imager, plus activity, clipboard and Notepad fixes. With Pre-releases on (Settings › Updates), it comes through Settings › Updates.

### Added

- Calculator: standard and scientific modes, degrees or radians, editable expressions, live results and saved history with reuse and copy
- Clocks: named timers, alarms with repeat days and snooze, a stopwatch with laps, and world clocks with city or timezone search. Timers and alarms keep going with the app closed, with sound and critical notifications
- Task manager: your apps grouped with their processes, with CPU, memory and disk use for each. Search by app, process or PID, sort the columns, and pause updates to read them
- Disk imager: write an ISO or IMG to a USB drive, then read it back to check it matches. Only removable drives are offered, never your system disk, and writing asks for your password
- Task manager's Performance view: a minute of history for each CPU core, memory, disks, network interfaces and graphics (where the driver reports it)
- End an app, or force-end one that won't respond, each with its own confirmation. Task manager's Memory protection shows which apps are protected or at risk, and edits the same settings as Settings › Apps › Memory
- Ventoy in Disk imager: set a stick up once, then add and remove ISOs on it and pick one at boot, without erasing it again
- Choose each alarm's chime or your own audio, volume, snooze length, ring duration and gradual volume, with a preview. Set defaults for new alarms without changing existing ones
- The idle island shows the next timer, stopwatch or alarm on the active monitor. Click its readout to open Clocks on the right view
- Launcher calculations now understand more scientific functions, inverse trigonometry and factorial, using the same safe engine as Calculator
- Rename or delete an activity from the SUPER+SHIFT+A picker: hover a card for its pencil and trash. The first activity stays, and deleting one brings its windows to the current activity
- Settings › Privacy sets how many clipboard copies to keep (10 to 200)

### Fixed

- After copying from some apps, Ctrl+V pasted nothing until you opened the clipboard (SUPER+V) and picked the copy. The desktop now holds onto each copy, so Ctrl+V pastes the newest one straight away, even once the app that made it has closed
- Copying could briefly stutter the desktop once the clipboard held a lot: the history is now written in the background, off the path that handles your copy
- With more than one monitor, opening the note (SUPER+SHIFT+N), the agenda (SUPER+A) or the launcher could flash open and close at once, as each screen's island fought over the keyboard. Island views now open on the screen in use — the focused window's, else the one under the pointer — and only that island takes the keyboard
- Opening a file in Notepad now adds it to the existing window instead of opening another window with all the previous tabs. Reopening a file selects its tab without losing unsaved edits
- Notepad no longer marks untouched documents as modified. Undoing back to the saved text clears the unsaved marker, and a blank new tab says New document instead of Not saved yet

With 0.3.0 or an earlier 0.4 alpha and Pre-releases on (Settings › Updates), install it from Settings › Updates › Releases; otherwise install it with this release's `install.sh`. Your settings carry over.

Disk imager refuses a drive that's mounted, so unmount it in Files first (don't eject it, or it disappears from the list). Setting up Ventoy downloads it the first time (about 20 MB), so it needs an internet connection. A drive that matches its image after writing still only boots if the image itself is bootable.

Task manager can't yet tell how much network or graphics each app uses; it shows those as unavailable rather than guessing.

Contributors: @BlueBeard63

## 0.4.0-alpha.3 · Glass and quieter hidden apps (alpha) (2026-11-17)

The third 0.4 alpha: the overview and lock screen show your wallpaper through glass, apps out of sight are told to rest, and the cursor, the overview's close button and SSH from Ghostty work as they should. With Pre-releases on (Settings › Updates), it comes through Settings › Updates.

### Changed

- The overview shows your wallpaper dimmed behind it instead of plain black, in both the GNOME-style and niri-style overviews
- The lock screen shows your wallpaper blurred and dimmed instead of plain black
- Windows out of sight (on another workspace or activity, minimized, a background tab or a hidden scratchpad) are told they're suspended, so apps like Firefox, Chrome and GTK apps stop drawing and slow down until you come back. Music and downloads keep going

### Fixed

- The close button on a window in the overview couldn't be clicked: moving onto it lost the window, and the click closed the overview instead
- The cursor could stay a resize arrow or a hand after moving quickly off an app's edge or a link
- Over SSH from Ghostty, clear, htop and nano didn't work on the other machine. Installing Ghostty from Settings › Apps now turns on its SSH support, which copies Ghostty's terminal description to the machine you connect to

With 0.3.0 or an earlier 0.4 alpha and Pre-releases on (Settings › Updates), install it from Settings › Updates › Releases; otherwise install it with this release's `install.sh`. Your settings carry over.

On Ubuntu the lock screen's blur needs `qml6-module-qtquick-effects`, which this release's package installs.

Not in this alpha yet: the task manager, disk imager, clocks and calculator.

Contributors: @BlueBeard63

## 0.4.0-alpha.2 · Overview fix (alpha) (2026-11-16)

The second 0.4 alpha: windows in the overview are drawn at their spread size again. With Pre-releases on (Settings › Updates), it comes through Settings › Updates.

### Fixed

- The overview drew big windows full size, past their outline, with a second copy coming out of their workspace at the top; they now shrink to fit, in both the GNOME-style and niri-style overviews

With 0.3.0 or 0.4.0-alpha.1 and Pre-releases on (Settings › Updates), install it from Settings › Updates › Releases; otherwise install it with this release's `install.sh`. Your settings carry over.

Not in this alpha yet: the task manager, disk imager, clocks and calculator.

Contributors: @BlueBeard63

## 0.4.0-alpha.1 · Overview, gestures and activities (alpha) (2026-11-16)

A first look at 0.4: an overview of your windows (GNOME-style or niri-style), touchpad gestures that follow your fingers, a workspace strip in the bar, and activities. Expect rough edges. The four new apps come in later alphas. With Pre-releases on (Settings › Updates), it comes through Settings › Updates.

### Added

- The overview (SUPER+W, three fingers up, or a pinch in): the workspace's windows spread out live, with every workspace along the top. Click a window to go to it, drag one onto a workspace to move it there, or type to search windows, apps, files and settings
- A niri-style overview instead (Settings › Windows › Overview): the workspaces zoomed out side by side, live. Scroll, use the arrow keys or swipe to move along them
- SUPER on its own can open the overview instead of the launcher (Settings › Windows › Overview › Open with SUPER)
- Touchpad gestures: three fingers left or right switch workspace following your fingers, up opens the overview and down closes it. Any gesture can run any shortcut, and three fingers can move a window instead (Settings › Mouse & touchpad › Gestures)
- Switching workspace slides the old one out and the new one in (Settings › Windows › Workspaces turns it off)
- A workspace strip in the bar (Settings › Top bar › Workspaces › Strip): each workspace with its apps' icons. Drag an icon onto another workspace to move that window there; with Workspace previews on, resting the pointer on a workspace shows it live
- Activities (Settings › Activities, off until you turn them on): separate sets of workspaces, dock pins, wallpaper and recent files. SUPER+SHIFT+A switches, and a window can be on one activity or on all of them
- A window menu when an app's title bar is right-clicked, or with ALT+SPACE: move the window to a workspace or an activity, or close it
- Window rules can open a window on another activity, or on every one
- Bound gestures show on the SUPER+K sheet, under the keyboard shortcuts

### Changed

- Three-finger swipes and pinches now switch workspace and open the overview; two- and four-finger gestures still reach apps, and Settings › Mouse & touchpad › Gestures can give three fingers back to them
- ALT+SPACE opens the window menu instead of reaching the app (change it in Settings › Keyboard & shortcuts)

Everything new can be turned off, and most of it starts off: the overview has its own key (SUPER+W), activities and the workspace strip wait until you turn them on, and only three-finger gestures are taken. Your settings carry over.

With 0.3.0 and Pre-releases on (Settings › Updates), install it from Settings › Updates › Releases; otherwise install it with this release's `install.sh`. Moving to 0.4.0 when it's out is a normal update.

Not in this alpha yet: the task manager, disk imager, clocks and calculator.

Contributors: @BlueBeard63

## 0.3.0 · Layouts (2026-11-15)

Windows that arrange themselves: tiled, snapped to edges and your own zones, placed by per-app rules, or dropped down as scratchpads. 0.3 also brings what a daily desktop can't do without: X11 apps, a session that survives running out of memory, problem reports from the island, and every release in Settings › Updates.

### Added

- Tiling: dwindle and master-stack layouts with gaps, chosen for everything and overridden per workspace or monitor (Settings › Windows, SUPER+T, or the button on the bar)
- Snapping: drag a window to an edge or corner, or pick a layout from SUPER+Z, a drag to the top, or a WhiteRose app's maximise button. Snap zones are your own grid per monitor or workspace, used with SHIFT while dragging (Settings › Snapping)
- Window rules: by app and title, open a window on a workspace or monitor, floating or tiled, at a size, in a snap zone, see-through or always on top (Settings › Window rules)
- Scratchpads: apps shown and hidden with a key, sliding down from the island, like a drop-down terminal (Settings › Scratchpads)
- X11 apps (Spotify, Steam, older tools) open through XWayland and work like any other window, with copy and paste and drag and drop both ways. Xwayland only runs while an X11 app is open
- Running out of memory no longer ends the session: each app runs on its own, the island names the one at fault, and when memory is critical an app big enough to help is closed. Terminals and the apps you choose are never closed (Settings › Apps › Memory)
- Report a problem step by step in the island (SUPER+SHIFT+B, Settings › About, or after a crash): what WhiteRose recorded is filled in, and you see everything before it's sent
- Crashes are recorded with a snapshot of the moment (load, open windows, the session log), and the island offers to report them
- Settings › Updates › Releases: every release with its notes and a search, and installing any of them (older ones too). A Pre-releases switch offers alphas and betas as updates
- Tabbed groups: several windows in one tile with a strip of their icons (SUPER+G, SUPER+. and SUPER+,)
- Keyboard control of tiles: focus, move and resize with SUPER and the arrows, SUPER+R to resize, SUPER+J to flip a split, SUPER+M to make master
- SUPER+ALT+arrow moves a window to the previous or next workspace, and SUPER+CTRL+arrow to the monitor on that side
- In the island: a note with tasks (SUPER+SHIFT+N), the agenda (SUPER+A, or click the clock), music for whichever player is playing (SUPER+SHIFT+M) and clipboard history (SUPER+V)
- SUPER+K shows the keyboard shortcuts worth knowing, on the keys they're on now (your own included)
- Open and save dialogs in other apps use Files (through the desktop portal), and so does choosing your account picture
- Default apps (Settings › Apps › Default apps): what opens each kind of file, by category or by file type
- Nextcloud accounts in Files, signing in with Nextcloud's own browser sign-in
- Mouse & touchpad settings: scroll direction, speed, acceleration and tap to click; shake the pointer to find it; hold CTRL+SHIFT to move it faster
- Touchpad gestures reach apps: pinch to zoom in browsers (and Figma), swipe and hold
- After a fingerprint login, the island asks once for your password to open the keyring, so calendars and other accounts come back; unlocking with your password opens it too
- Monitors plugged in after logging in show up straight away, and screens can be scaled to 75%
- ALT+TAB can show apps from every workspace or only this one (Settings › Windows)

### Changed

- The window switcher is SUPER+TAB (was SUPER+ALT+TAB); ALT+TAB still switches apps
- Files is fast on network drives: folders load in the background, open at once when you've been there, and files open and preview without waiting on the server. Network drives show by name, not by their mount folder
- Files builds its search index in the background, and Settings › Files shows how far it's got
- Settings fits narrow windows: the sidebar folds away and pages reflow
- Sliders only take the scroll wheel once you've clicked them, so scrolling a page doesn't move them
- Do not disturb shows a bell with a line through it in the bar, and the bar's icons are sharper
- The lock screen and quick settings share one profile picture, and a new picture shows without restarting
- Plainer wording in sentence case across the shell, Settings and the apps
- pCloud is no longer offered in Add cloud account (accounts already added keep working)
- The packages depend on Xwayland

### Fixed

- Files froze ("not responding") opening folders and files on Nextcloud
- Files on a network drive, USB stick or NTFS disk asked to be run instead of opening
- Pictures in folders with % # or ? in their path didn't show
- Logging into GNOME after WhiteRose: apps took 25 s to start (WhiteRose's desktop portal and settings were left behind)
- Settings didn't open again after being closed with SUPER+Q, the dock or the switcher
- Apps that had exited were left behind as zombie processes
- Going back after a failed update deleted the settings changed meanwhile; they're now kept in snapshot-replaced
- A newly installed version is started at the next login even when an older one was still waiting to be tried
- Settings › About said "development" instead of the version
- The screenshot toast's buttons didn't take clicks
- The Security tab of a Wi-Fi network's settings was laid out badly
- A panel or overlay layer could be drawn under one in a lower layer that opened after it
- Leftover WhiteRose folders in /tmp are cleared after a day unused

From 0.2.1, this comes through Settings › Updates like any update. From a 0.3 alpha, it's offered in Settings › Updates (alpha.4 or later), or install it with this release's `install.sh`. Your settings carry over.

The window switcher moved from SUPER+ALT+TAB to SUPER+TAB, and windows float as they did in 0.2 until you pick a tiling layout (SUPER+T or Settings › Windows). X11 apps need Xwayland, which the packages bring with them.

Each 0.3 alpha's own notes are in [CHANGELOG.md](https://github.com/BlueBeard63/WhiteRose/blob/master/CHANGELOG.md).

Contributors: @BlueBeard63

## 0.3.0-alpha.7 · Memory protection that picks the right app (alpha) (2026-11-14)

The seventh 0.3 alpha: when memory runs short, WhiteRose no longer closes apps that aren't the cause, and never closes a terminal. If you're on alpha.4 or later with Pre-releases on, it comes through Settings › Updates.

### Fixed

- When memory got tight, apps that weren't the cause could be closed, even the terminal running the work; now only an app big enough to help is closed, and terminals never are
- A heavy but brief slowdown, like a big build, with most of memory still free no longer closes anything by itself; WhiteRose only names the biggest app
- Terminals other than the default one (Ptyxis, Console, Konsole, kitty, foot, Ghostty and more), and everything running in their tabs, are kept running like the default one
- Leftover WhiteRose folders in /tmp are cleared after a day unused, so they don't sit in memory and swap

If you switched off closing apps by itself (Settings › Apps › Memory) because of this, it's safe to switch back on after updating.

With alpha.4 or later and Pre-releases on (Settings › Updates), install it from Settings › Updates › Releases. From alpha.3 or earlier, install it with this release's `install.sh`. Your settings carry over.

Contributors: @BlueBeard63

## 0.3.0-alpha.6 · Screens plugged in later (alpha) (2026-11-14)

The sixth 0.3 alpha: a monitor plugged in after you log in now shows up, and screens can be scaled below 100% to fit more on them. If you're on alpha.4 or later with Pre-releases on, it comes through Settings › Updates.

### Added

- Scale at 75% (Settings › Displays) fits more on a screen; apps that can't scale that small are drawn at 100% and shrunk

### Fixed

- A monitor plugged in after logging in never showed up, on screen or in Settings › Displays, until the next login

With alpha.4 or later and Pre-releases on (Settings › Updates), install it from Settings › Updates › Releases. From alpha.3 or earlier, install it with this release's `install.sh`. Your settings carry over.

Contributors: @BlueBeard63

## 0.3.0-alpha.5 · Shortcuts and the keyring (alpha) (2026-11-14)

The fifth 0.3 alpha: a shortcut sheet on SUPER+K, the keyring opened after a fingerprint login, pinch to zoom in apps, and fixes for Settings, memory warnings and failed updates. If you're on alpha.4 with Pre-releases on, it comes through Settings › Updates.

### Added

- SUPER+K shows the keyboard shortcuts worth knowing, on the keys they're on now (your own included); Esc or SUPER+K closes it
- After a fingerprint login, the island asks once for your password to open the keyring, so calendars and other accounts come back
- Unlocking the lock screen with your password opens the keyring too
- Touchpad gestures reach apps: pinch to zoom in browsers (and Figma), swipe and hold
- SUPER+T says which layout the workspace is on and whether it's kept for that workspace; cycling back to the default follows Settings again

### Changed

- Memory warnings count only what an app holds itself: files in a RAM /tmp no longer make the terminal they ran in look like it's leaking
- The lock screen and quick settings share one profile picture, and a new picture shows without restarting

### Fixed

- Settings didn't open again after being closed with SUPER+Q, the dock or the switcher
- Apps that had exited were left behind as zombie processes
- Going back after a failed update deleted the settings changed meanwhile (a calendar added); they're now kept in snapshot-replaced
- The pointer kept an app's resize arrow over the gaps between windows

With alpha.4 and Pre-releases on (Settings › Updates), install it from Settings › Updates › Releases. From alpha.3 or earlier, install it with this release's `install.sh`. Your settings carry over.

Contributors: @BlueBeard63

## 0.3.0-alpha.4 · Reports, memory and releases (alpha) (2026-11-13)

The fourth 0.3 alpha: report a problem from the island, a session that survives memory running out, any release installable from Settings, default apps, and Files fast on Nextcloud and other network drives. Install it by hand with its install.sh; from this release on, pre-releases can come through Settings › Updates.

### Added

- Report a problem, step by step in the island: what WhiteRose recorded is filled in for you, and you see everything before it's sent (SUPER+SHIFT+B, Settings › About, or after a crash)
- Crashes are recorded with a snapshot of the moment (load, open windows, the session log), and the island offers to report them
- Running out of memory no longer ends the session: each app runs on its own, the one at fault is named in the island, and closed if memory is critical. Your terminal and the apps you choose are kept (Settings › Apps › Memory)
- Settings › Updates › Releases: every release by version, alphas under their release, a search, and installing any of them (older ones too)
- Pre-releases switch: alpha and beta versions offered as updates
- Default apps (Settings › Apps › Default apps): what opens each kind of file, by category or by file type; LibreOffice for office files and Notepad for text out of the box
- Nextcloud accounts in Files, signing in with Nextcloud's own browser sign-in
- Notepad says what an empty document is (and how saving names it)

### Changed

- Files is fast on network drives: folders load in the background, open at once when you've been there, and the next ones are read ahead; files open and preview without waiting on the server
- Network drives show by name in Files (Nextcloud, photos on nas), not by their mount folder
- Bug reports on GitHub ask for the version and build; reports from older versions or builds that don't match a release are closed with a note
- pCloud is no longer offered in Add cloud account (accounts already added keep working)

### Fixed

- A newly installed version is started at the next login even when an older one was still waiting to be tried
- Settings › Updates shows a version installed but not running yet, instead of calling the running one the newest
- Logging into GNOME after WhiteRose: apps took 25 s to start (WhiteRose's desktop portal and settings were left behind)
- Files froze ("not responding") opening folders and files on Nextcloud
- Files on a network drive, USB stick or NTFS disk asked to be run instead of opening
- Pictures in folders with % # or ? in their path didn't show
- Settings › About said "development" instead of the version
- Prompts arriving while the shell starts (a crash, the update failure) could be lost

Install it with this release's `install.sh`; alpha.3's updater only follows full releases. Your settings carry over. From this release on, Settings › Updates › Releases can install alphas (switch on Pre-releases), and bug reports can be sent from WhiteRose: earlier versions weren't built with the build IDs a report needs.

Contributors: @BlueBeard63

## 0.3.0-alpha.3 · X11 apps (alpha) (2026-11-13)

Fixes for alpha.2, which could crash at login and go back to alpha.1. Everything else is as in alpha.2. Still installed by hand; the in-app updater stays on full releases.

### Fixed

- Shaking the pointer to find it could crash WhiteRose, so alpha.2 often failed to start and went back to alpha.1
- The pointer grown by shaking it was cut off instead of drawn bigger
- Settings couldn't be resized by dragging its edges while floating

Install it with this release's `install.sh`. If alpha.2 went back to alpha.1 for you, remove it first (`sudo apt remove whiterose-core-0.3.0-alpha.2`, or `sudo dnf remove` on Fedora) so alpha.3 is the one tried at your next login. Your settings carry over.

Contributors: @BlueBeard63

## 0.3.0-alpha.2 · X11 apps (alpha) (2026-11-13)

The second 0.3 alpha: X11 apps such as Spotify and Steam open, the island gets a note, an agenda and music, and the fixes from alpha.1's notes are in. Still installed by hand; the in-app updater stays on full releases.

### Added

- X11 apps (Spotify, Steam, older tools) open through XWayland and work like any other window: tiling, snapping, rules, scratchpads, the switchers and the dock. Xwayland only runs while an X11 app is open
- Copy and paste between X11 and Wayland apps, and drag and drop both ways; X11 copies go into the clipboard history
- Note in the island (SUPER+SHIFT+N): a title, then your lines; lines starting [ ] are tasks to tick, and Tab switches between writing and the list
- Agenda in the island (SUPER+A, or click the clock): today's next event and the day as a line; click the day for the month
- Music in the island (SUPER+SHIFT+M, or Now playing in the bar): the cover, the track and its controls, following whichever player is playing, browsers included
- Clipboard history on SUPER+V
- SUPER+ALT+arrow moves a window to the previous or next workspace, and SUPER+CTRL+arrow to the monitor on that side
- Mouse & touchpad settings: scroll direction, speed, acceleration and tap to click; shake the pointer to find it; hold CTRL+SHIFT to move it faster
- Open and save dialogs in other apps use Files (through the desktop portal), and so does choosing your account picture
- ALT+TAB can show apps from every workspace or only this one (Settings › Windows)

### Changed

- Tabbed groups look like a small island, with each app's icon, and animate as windows join or leave
- Files builds its search index in the background, and Settings › Files shows how far it's got
- The music view moves with the music: song changes slide in, the cover fades, pausing dims it
- Sliders only take the scroll wheel once you've clicked them, so scrolling a page doesn't move them
- Do not disturb shows a bell with a line through it in the bar, not a moon
- Plainer wording in sentence case across the shell, Settings and the apps
- The packages depend on Xwayland

### Fixed

- The screenshot toast's buttons didn't take clicks
- The Security tab of a Wi-Fi network's settings was laid out badly
- Files and Notepad from a development build could hide the installed ones; the installer offers to remove them

Install it with this release's `install.sh` (it installs this version, checked against the release key). Your settings carry over. X11 apps need Xwayland, which the packages now bring with them.

Contributors: @BlueBeard63

## 0.3.0-alpha.1 · Layouts (alpha) (2026-11-12)

A first look at 0.3 Layouts, for trying out: windows can tile themselves, snap to edges and zones, follow per-app rules, and drop down as scratchpads. Expect rough edges; the in-app updater stays on full releases, so this is installed by hand.

### Added

- Tiling: dwindle and master-stack layouts with gaps, chosen for everything and overridden per workspace or monitor (Settings › Windows, SUPER+T, or the button on the bar)
- Tabbed groups: several windows in one tile with a tab strip (SUPER+G, SUPER+. and SUPER+,)
- Snapping: drag a floating window to an edge or corner, or pick a layout from SUPER+Z, a drag to the top, or a WhiteRose app's maximise button
- Snap zones: your own grid per monitor or per workspace, used with SHIFT while dragging; edit it in Settings › Snapping or at full size on the monitor, with the tools in the island
- Window rules: by app and title, open a window on a workspace or monitor, floating or tiled, at a size, in a snap zone, see-through or always on top (Settings › Window rules)
- Scratchpads: apps shown and hidden with a key, sliding down from the island, like a drop-down terminal (Settings › Scratchpads)
- Keyboard control of tiles: focus, move and resize with SUPER and the arrows, SUPER+R to resize, SUPER+J to flip a split, SUPER+M to make master

### Changed

- The window switcher is SUPER+TAB (was SUPER+ALT+TAB); ALT+TAB still switches apps
- Settings fits narrow windows: the sidebar folds away and pages reflow
- Sharper bar icons

### Fixed

- A panel or overlay layer could be drawn under one in a lower layer that opened after it

Install it with this release's `install.sh` (it installs this version, checked against the release key). Your settings carry over, and moving to 0.3.0 when it's out is a normal update.

Contributors: @BlueBeard63

## 0.2.1 · Island views, one-command install (2026-11-11)

A smaller release: an easier way to install WhiteRose, and the centre island's views reworked so new ones are one file each.

### Added

- One command installs WhiteRose: it downloads both packages, checks their signature and installs them (install.sh, attached to every release)

### Changed

- Each of the island's views (dock, clipboard, screenshots, launcher, switcher, the recovery prompt) is declared in its own file; the island sizes and morphs to whatever it shows

### Fixed

- Installing just the whiterose package on its own stopped with a missing whiterose-core; the installer and the release notes now install the pair

Contributors: @BlueBeard63

## 0.2.0 · Files (2026-11-11)

The first WhiteRose release, and it ships two milestones at once: 0.1 Foundations (the compositor, shell, Settings, Files and Notepad, signed updates, fingerprint unlock) and 0.2 Files.

### Added

- Files without dialogs: the Sheet beside your files holds info, renaming many at once, share and compress, connecting, and compare & sync
- Cloud drives in Files: Google Drive, OneDrive, Dropbox, iCloud Drive, pCloud and S3 (through rclone), plus GNOME Online Accounts' drives
- Nextcloud in Files: sync badges on every file, keep offline, free up space, share links
- Network shares: SMB, SFTP, FTP, WebDAV and NFS, hosts from your SSH config, passwords in the keyring
- Compare & sync folders, with the differences marked on the files in both panes
- Your own actions in the right-click menu; search inside files; whiterose-files --find from a terminal

### Changed

- Copies, moves and clashes go in an Activity drawer; questions ask in a strip above the files; new folders are named right where they appear
- Settings asks in place too: questions as a strip, forms and a network's settings as their own page, a Wi-Fi password right under the network
- Notepad asks about unsaved changes in a strip, and Go to line is a bar
- A cleaner look: no chips, rows that don't change height, WhiteRose's own window controls
- Files shows the git branch you're in; git itself stays in your terminal and editor

### Removed

- The gallery view (pictures open as a grid of thumbnails)

Contributors: @BlueBeard63
