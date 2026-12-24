// Loaded only by the explicit startup opt-in in shell.qml. Uses QuickShell's
// existing private session IPC, never a QML debugger or a new network listener.
import QtQuick
import Quickshell
import Quickshell.Io
import "TraceProtocol.js" as Protocol

Scope {
    id: root
    property int sequence: 0
    property bool busy: false
    property var last: ({})

    function snapshot() {
        return {
            ready: Daemon.connected && Compositor.connected && Quickshell.screens.length > 0
                && ShellState.islandViews.includes("launcher"),
            island: ShellState.islandView === "idle" ? "idle"
                : ShellState.islandView === "launcher" ? "launcher" : "other",
            panel: ShellState.panel === "" ? "none" : ShellState.panel === "quick" ? "quick" : "other",
            clock_running: Daemon.clocks?.stopwatch?.running === true,
            clock_now_ms: Clocks.now,
            clock_viewers: Clocks.viewers
        };
    }
    function marker(id, action, phase) {
        const mark = {id, action, phase};
        if (root.last.daemon_request_id) mark.daemon_request_id = root.last.daemon_request_id;
        console.info("WR_SHELL_TRACE " + JSON.stringify(mark));
    }
    function finish(id, action, failed) {
        if (id !== root.sequence) return;
        root.busy = false;
        root.last = Object.assign({}, root.last, {
            phase: failed ? "failed" : "applied", replied_wall_ms: Date.now()
        });
        marker(id, action, root.last.phase);
    }
    function run(id, action) {
        if (!Protocol.accepts(id, action, root.sequence, root.busy))
            return JSON.stringify({error: "invalid_command"});
        root.sequence = id;
        root.busy = true;
        root.last = {id, action, phase: "received", received_wall_ms: Date.now()};
        marker(id, action, "received");
        switch (action) {
        case "idle": ShellState.closePanel(); ShellState.close(); break;
        case "launcher_open": ShellState.show("launcher"); break;
        case "launcher_close": ShellState.close(); break;
        case "quick_open":
            if (ShellState.panel !== "quick") ShellState.togglePanel("quick");
            break;
        case "quick_close": ShellState.closePanel(); break;
        case "clock_start":
        case "clock_stop":
            const request = {op: "clocks_command", args: {
                action: action === "clock_start" ? "stopwatch_start" : "stopwatch_reset"
            }};
            Daemon.request(request, (value, error) => root.finish(id, action, !!error));
            root.last = Object.assign({}, root.last, {daemon_request_id: request.id});
            return JSON.stringify(Object.assign({}, root.last, snapshot()));
        }
        finish(id, action, false);
        return JSON.stringify(Object.assign({}, root.last, snapshot()));
    }
    IpcHandler {
        target: "wr_trace"
        function state(): string { return JSON.stringify(root.snapshot()) }
        function run(id: int, action: string): string { return root.run(id, action) }
        function status(id: int): string {
            return JSON.stringify(id === root.sequence
                ? Object.assign({}, root.last, root.snapshot()) : {error: "unknown_id"});
        }
    }
}
