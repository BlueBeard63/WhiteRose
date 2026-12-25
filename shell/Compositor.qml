// Connection to whiterose-wm over $WHITEROSE_SOCKET (newline-delimited JSON).
// State arrives as events; nothing is polled.
pragma Singleton
import QtQuick
import Quickshell
import Quickshell.Io
import Quickshell.Wayland
import "Search.js" as Search

Singleton {
    id: root

    readonly property bool available: socketPath !== ""
    readonly property string socketPath: Quickshell.env("WHITEROSE_SOCKET") ?? ""
    readonly property bool connected: socket.connected

    property int activeWorkspace: 1
    property int workspaceCount: 9
    property var occupiedWorkspaces: []
    // Nonempty only in dynamic mode, indexed by displayed workspace number.
    property var workspaceSlots: []
    readonly property bool dynamicWorkspaces: workspaceSlots.length > 0
    readonly property var visibleWorkspaceSlots: dynamicWorkspaces ? workspaceSlots : [1, 2, 3, 4, 5, 6, 7, 8, 9]
    function workspaceSlot(number) { return root.visibleWorkspaceSlots[number - 1] ?? 0 }
    function workspaceNumber(slot) { return root.dynamicWorkspaces ? root.workspaceSlots.indexOf(Number(slot)) + 1 : Number(slot) }
    function emptyWorkspace(number) {
        return root.dynamicWorkspaces && number === root.workspaceCount && !root.occupiedWorkspaces.includes(number);
    }
    // The active workspace's window layout on each screen, by screen name:
    // "floating", "dwindle" or "master".
    property var windowLayouts: ({})
    property string focusedAppId: ""
    property string focusedTitle: ""
    // Every window, most recently used first:
    // { id, app_id, title, workspace (1-based), focused }.
    property var windows: []
    // ALT+TAB / SUPER+TAB, run by the compositor: null when closed, else
    // { mode: "apps"|"windows", items: [{ app_id, windows: [id] }], selected, sub }.
    property var switcher: null
    // The snap layout picker while it's open (SnapPicker.qml draws it).
    property var snapPicker: null
    // The overview (compositor/src/overview.rs; OverviewView.qml draws the
    // search and titles), null when closed:
    // { outputs: [{ output, windows: [{ id, x, y, width, height }] }],
    //   hovered (window id or null), dragging, search (output name) }.
    property var overview: null
    // Activities (compositor/src/activities.rs): the current one's id, and
    // { enabled, current, everywhere: [window id], picker (the chosen card,
    // one past the last: a new activity; null when closed),
    // activities: [{ id, windows, places: [[x, y, w, h] as shares of the
    // screen]}] }.
    property string activity: "default"
    // The window menu (WindowMenu.qml): { id, x, y } (global), null when closed.
    property var windowMenu: null
    property var activities: null
    // Clipboard history, newest first:
    // { id, time, kind: "text"|"image"|"files", preview, image, files: [{ path, exists }], available }.
    property var clipboard: []
    // Newest screenshots in the Screenshots folder (absolute paths).
    property var screenshots: []
    // A window sits right under the idle island (e.g. a maximized title bar).
    // Screens (by name) whose idle island has a window right under it.
    property var islandCovered: []
    // Screens with a fullscreen window (the bar isn't drawn there).
    property var fullscreen: []
    // The screen a view should open on (the focused window's, else the
    // pointer's): with several monitors it opens on the one in use, and only
    // that island takes the keyboard. "" (the first/only screen) when unknown.
    property string activeScreen: ""

    // Connected monitors, built-in first: { id, strong, connector, make, model,
    // builtin, physical_mm, modes: [{ width, height, refresh (mHz), preferred }],
    // mode, scale, transform, position: [x, y], enabled, vrr, profile }.
    property var outputs: []
    // What the backend can change: { modes, rotation, position, disable, vrr }.
    property var outputCaps: ({})
    // While a layout is being tried: when it reverts (ms since the epoch), else 0.
    property real trialUntil: 0

    // Every shortcut: { id, name, group, keys: ["SUPER+Q"], defaults, command? }.
    property var shortcuts: []
    // Keyboard layouts in use ({ layout, variant, name }) and the active one.
    property var keyboardLayouts: []
    property int activeLayout: 0

    function windowById(id) { return root.windows.find(w => w.id === id) ?? null }

    // The QuickShell Toplevel (for live previews) behind a compositor window id.
    // Handles arrive in creation order, so the k-th window of an app (by id)
    // is the k-th toplevel with that app id.
    function toplevelFor(id) {
        const win = windowById(id);
        if (!win) return null;
        const appId = win.app_id ?? "";
        const k = root.windows.filter(w => (w.app_id ?? "") === appId).map(w => w.id).sort((a, b) => a - b).indexOf(id);
        return ToplevelManager.toplevels.values.filter(t => t.appId === appId)[k] ?? null;
    }

    // A shortcut the shell should handle, e.g. "screenshot_region", "app_launcher".
    signal action(string name)
    // A screenshot was saved (already on the clipboard as image/png).
    signal screenshotSaved(string path, int width, int height)
    signal screenshotFailed(string error)

    function workspace(n) { send({ cmd: "workspace", n: n }) }
    function moveToWorkspace(n) { send({ cmd: "move_to_workspace", n: n }) }
    // Activities: go to one (closes the picker), make a new one and go
    // there, close the picker, put a window on one (null: every activity).
    // The window menu: close it, or close its window.
    function closeWindowMenu() { send({ cmd: "close_window_menu" }) }
    function closeWindowById(id) { send({ cmd: "close_window_by_id", id: id }) }
    function goToActivity(id) { send({ cmd: "activity", id: id }) }
    function newActivity() { send({ cmd: "new_activity" }) }
    function closeActivityPicker() { send({ cmd: "close_activity_picker" }) }
    // Rename or delete an activity from the picker (its pencil or trash).
    function startActivityRename(id) { send({ cmd: "start_activity_rename", id: id }) }
    function deleteActivity(id) { send({ cmd: "delete_activity", id: id }) }
    function windowActivity(id, activity) { send({ cmd: "window_activity", id: id, activity: activity }) }
    // Window `id` to workspace `n`, wherever it is (the workspace strip).
    function moveWindow(id, n) {
        if (root.dynamicWorkspaces) {
            const slot = root.workspaceSlot(n);
            if (slot) send({ cmd: "move_window", id, n, slot, activity: root.activity });
        } else {
            send({ cmd: "move_window", id, n });
        }
    }
    function spawn(command) { send({ cmd: "spawn", command: command }) }
    // Start an app in its own systemd scope (compositor/src/app_scope.rs:
    // running out of memory then closes that app, not the session). `appId`
    // "" names it after its program. Without the compositor (a test, a
    // restart), it's started from here as before.
    function launch(appId, argv, cwd) {
        if (!argv || argv.length === 0) return;
        if (connected) send({ cmd: "launch", app_id: appId ?? "", argv: Array.from(argv), cwd: cwd || null });
        else Quickshell.execDetached({ command: Array.from(argv), workingDirectory: cwd || "" });
    }
    // A desktop entry (launcher, dock): its own command line, in a terminal
    // if it asks for one.
    function launchEntry(entry) {
        if (!entry) return;
        if (!connected) { entry.execute(); return; }
        const argv = entry.runInTerminal
            ? Search.terminalCommand(Quickshell.env("TERMINAL") || "ptyxis", Array.from(entry.command).map(Search.shellQuote).join(" "))
            : Array.from(entry.command);
        launch(entry.id, argv, entry.workingDirectory);
    }
    function closeWindow() { send({ cmd: "close_window" }) }
    // Opens or closes the overview.
    function setOverview(open) { send({ cmd: "overview", open: open }) }
    // The next window layout on `screenName` (as SUPER+T), saved for the workspace.
    function nextWindowLayout(screenName) { send({ cmd: "next_window_layout", output: screenName }) }
    function screenshot() { send({ cmd: "screenshot" }) }
    // Focus an app's most recent window, or cycle if it already has focus.
    function focusApp(appId) { send({ cmd: "focus_app", app_id: appId }) }
    function focusWindow(id) { send({ cmd: "focus_window", id: id }) }
    // Re-sends the history, re-checking copied files on disk.
    // Night light: warm the screen to `kelvin` while on.
    function nightLight(on, kelvin) { send({ cmd: "night_light", on: on, temperature: kelvin }) }
    // Ends the session (Log out).
    function quit() { send({ cmd: "quit" }) }
    // Shows each monitor's number and name on it (Displays page).
    function identifyOutputs() { send({ cmd: "identify_outputs" }) }
    // While Settings records a new shortcut, keys reach it instead of
    // triggering shortcuts (undone if Settings closes).
    function pauseShortcuts(on) { send({ cmd: "pause_shortcuts", on: on }) }
    function clipboardList() { send({ cmd: "clipboard_list" }) }
    function clipboardPaste(id) { send({ cmd: "clipboard_paste", id: id }) }
    // Makes the named copy of an image entry that a drag hands out.
    function clipboardPrepareDrag(id) { send({ cmd: "clipboard_prepare_drag", id: id }) }
    function clipboardDelete(id) { send({ cmd: "clipboard_delete", id: id }) }
    function clipboardClear() { send({ cmd: "clipboard_clear" }) }
    function screenshotList() { send({ cmd: "screenshot_list" }) }
    function screenshotCopy(path) { send({ cmd: "screenshot_copy", path: path }) }
    // The compositor only deletes files it saved itself.
    function deleteScreenshot(path) { send({ cmd: "delete_screenshot", path: path }) }

    function send(obj) {
        if (!socket.connected) return;
        socket.write(JSON.stringify(obj) + "\n");
        socket.flush();
    }

    function handle(line) {
        let msg;
        try { msg = JSON.parse(line); } catch (e) { console.warn("whiterose ipc: bad message", line); return; }
        switch (msg.event) {
        case "workspaces":
            if (root.workspaceSlots.join(",") !== (msg.slots ?? []).join(",")) root.workspaceSlots = msg.slots ?? [];
            root.activeWorkspace = msg.active;
            root.workspaceCount = msg.count;
            root.occupiedWorkspaces = msg.occupied;
            root.activity = msg.activity || "default";
            root.windowLayouts = msg.layouts ?? {};
            break;
        case "activities":
            root.activities = msg;
            break;
        case "window_menu":
            root.windowMenu = msg.menu;
            break;
        case "focus":
            root.focusedAppId = msg.app_id ?? "";
            root.focusedTitle = msg.title ?? "";
            break;
        case "windows":
            root.windows = msg.windows;
            break;
        case "switcher":
            root.switcher = msg.state;
            break;
        case "snap_picker":
            root.snapPicker = msg.picker;
            break;
        case "overview":
            root.overview = msg.overview;
            break;
        case "clipboard":
            root.clipboard = msg.entries;
            break;
        case "outputs":
            root.outputs = msg.outputs;
            root.outputCaps = msg.capabilities;
            root.trialUntil = msg.trial_until ?? 0;
            break;
        case "shortcuts":
            root.shortcuts = msg.shortcuts;
            break;
        case "keyboard":
            root.keyboardLayouts = msg.layouts;
            root.activeLayout = msg.active;
            break;
        case "island":
            root.islandCovered = Array.isArray(msg.covered) ? msg.covered : [];
            root.fullscreen = Array.isArray(msg.fullscreen) ? msg.fullscreen : [];
            root.activeScreen = msg.active ?? "";
            break;
        case "lock":
            // A restarted shell finds the session still locked: lock again.
            if (msg.locked && !ShellState.locked) ShellState.locked = true;
            break;
        case "screenshots":
            root.screenshots = msg.files;
            break;
        case "action":
            root.action(msg.name);
            break;
        case "screenshot":
            root.screenshotSaved(msg.path, msg.width, msg.height);
            break;
        case "screenshot_failed":
            root.screenshotFailed(msg.error);
            break;
        }
    }

    Socket {
        id: socket
        path: root.socketPath
        connected: root.available
        parser: SplitParser { onRead: line => root.handle(line) }
        onConnectedChanged: {
            if (connected) return;
            root.snapPicker = null; // (it closed with the compositor)
            if (root.available) reconnect.start();
        }
    }

    // If the compositor restarts, reconnect after a short pause (not a poll loop:
    // it only runs while disconnected).
    Timer {
        id: reconnect
        interval: 1000
        onTriggered: socket.connected = true
    }
}
