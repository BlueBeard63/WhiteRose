// Clocks' daemon-owned state, also used while the app is closed.
pragma Singleton
import QtQuick
import Quickshell
import "Clocks.js" as Format

Singleton {
    id: root
    readonly property var state: Daemon.clocks
    property real now: Date.now()
    property int viewers: 0
    function watch() { viewers++; root.now = Date.now() }
    function unwatch() { viewers = Math.max(0, viewers - 1) }
    readonly property var readout: Format.idle(state, now)
    onStateChanged: root.now = Date.now()
    Timer {
        readonly property int wanted: Format.idleInterval(root.state, root.now, root.viewers)
        running: wanted > 0
        interval: Math.max(16, wanted); repeat: true
        onTriggered: root.now = Date.now()
    }
    function open(view) {
        const id = "whiterose-clocks";
        if (Compositor.windows.some(w => w.app_id === id)) {
            Daemon.request({op:"clocks_open", args:{view:view}});
            Compositor.focusApp(id);
        } else {
            Compositor.launch(id, [Quickshell.env("WHITEROSE_CLOCKS") || id, "--view", view]);
        }
    }
}
