// Modules (Figma: "Settings - Modules"): every settings page is a module,
// loaded only while it's open. Core pages can't be turned off; others can.
// Installed modules (~/.local/share/whiterose/modules) show up here too.
import QtQuick
import Quickshell
import Quickshell.Io
import qs
import qs.settings

Column {
    id: page
    spacing: 16

    readonly property var modules: SettingsState.modules
    readonly property var disabled: Daemon.setting("settings.modules.disabled", [])
    readonly property int core: modules.filter(m => m.core).length
    property var expanded: ({})
    property var loaded: ({})
    function setLoaded(id, ready) {
        const next = Object.assign({}, loaded);
        if (ready) next[id] = true; else delete next[id];
        loaded = next;
    }
    function expand(id) {
        const next = Object.assign({}, expanded);
        if (next[id]) delete next[id]; else next[id] = true;
        expanded = next;
    }

    // This process's memory (the whole Settings app).
    FileView { id: status; path: "/proc/self/status"; blockLoading: true }
    property real rssKb: 0
    function measure() { status.reload(); const m = /VmRSS:\s*(\d+)/.exec(status.text() ?? ""); page.rssKb = m ? parseInt(m[1]) : 0 }
    Component.onCompleted: measure()
    Timer { interval: 3000; running: true; repeat: true; onTriggered: page.measure() }

    function toggle(id, on) {
        Daemon.set("settings.modules.disabled", on ? page.disabled.filter(d => d !== id) : [...page.disabled, id]);
    }

    PageHeader { title: "Modules"; subtitle: "Turn modules on or off. Expand a module to adjust its settings here." }

    // Narrow (a tiled window): one figure per row.
    readonly property bool narrow: width < 560
    Flow {
        width: parent.width
        spacing: 12
        Repeater {
            model: [
                ["Installed", String(page.modules.length), page.core + " core · " + (page.modules.length - page.core) + " optional"],
                ["Loaded now", String(1 + Object.keys(page.loaded).length), ["Modules"].concat(page.modules.filter(m => page.loaded[m.id]).map(m => m.name)).join(", ")],
                ["Settings memory", Math.round(page.rssKb / 1024) + " MB", "Collapsed sections stay unloaded"],
            ]
            delegate: Rectangle {
                required property var modelData
                width: page.narrow ? page.width : (page.width - 24) / 3; height: 90; radius: 16
                color: Theme.surface1
                Column {
                    x: 14; anchors.verticalCenter: parent.verticalCenter
                    spacing: 2
                    Text { text: modelData[0]; color: Theme.muted; font { family: Theme.font; pointSize: Theme.pt(11.5) } }
                    Text { text: modelData[1]; color: Theme.text; font { family: Theme.mono; pointSize: Theme.pt(18); weight: Font.Medium } }
                    Text { width: parent.parent.width - 28; elide: Text.ElideRight; text: modelData[2]; color: Theme.secondaryText; font { family: Theme.font; pointSize: Theme.pt(10.5) } }
                }
            }
        }
    }

    Section { text: "Installed" }
    Card {
        Repeater {
            model: page.modules
            delegate: Column {
                id: mod
                required property var modelData
                required property int index
                readonly property bool on: modelData.core || !page.disabled.includes(modelData.id)
                readonly property bool hasPage: modelData.hasSettings !== false && modelData.id !== "modules"
                readonly property bool expanded: hasPage && !!page.expanded[modelData.id] && on
                readonly property int bodyStart: page.width < 480 ? 14 : 56
                // Don't discard an uncommitted display edit by collapsing it.
                readonly property bool pending: body.item?.dirty === true || body.item?.trying === true
                width: parent.width
                Rectangle { visible: mod.index > 0; width: parent.width; height: 1; color: Theme.surface2 }
                Rectangle {
                id: header
                width: parent.width; height: page.width < 480 ? 78 : 56
                color: mod.expanded ? Theme.tint(0.04) : "transparent"
                Rectangle {
                    id: modIcon
                    x: 14; anchors.verticalCenter: parent.verticalCenter
                    width: 30; height: 30; radius: 9
                    color: Theme.surface2
                    Icon { anchors.centerIn: parent; name: mod.modelData.icon; size: 16; color: Theme.text }
                }
                Column {
                    // Up to its status and switch: the description is cut short there.
                    anchors { left: modIcon.right; leftMargin: 12; right: modState.left; rightMargin: 12; verticalCenter: parent.verticalCenter }
                    spacing: 2
                    Row {
                        width: parent.width
                        clip: true
                        spacing: 6
                        Text { text: mod.modelData.name; color: Theme.text; font { family: Theme.font; pointSize: Theme.pt(13); weight: Font.Medium } }
                        Badge { visible: mod.modelData.core; text: "core" }
                        Badge { visible: !mod.modelData.builtin; text: "installed" }
                        Text { text: "v" + (mod.modelData.version ?? "?"); color: Theme.secondaryText; anchors.verticalCenter: parent.verticalCenter; font { family: Theme.mono; pointSize: Theme.pt(10) } }
                    }
                    Text { width: parent.width; elide: Text.ElideRight; text: mod.modelData.description ?? ""; color: Theme.secondaryText; font { family: Theme.font; pointSize: Theme.pt(11) } }
                }
                Row {
                    id: modState
                    anchors { right: parent.right; rightMargin: 14; verticalCenter: parent.verticalCenter }
                    spacing: 12
                    Row {
                        visible: page.width >= 560
                        anchors.verticalCenter: parent.verticalCenter
                        spacing: 5
                        Rectangle { visible: SettingsState.page === mod.modelData.id; width: 6; height: 6; radius: 3; color: Theme.rose; anchors.verticalCenter: parent.verticalCenter }
                        Text {
                            text: !mod.on ? "disabled" : page.loaded[mod.modelData.id] || SettingsState.page === mod.modelData.id ? "loaded" : mod.hasPage ? "idle" : "enabled"
                            color: Theme.secondaryText; font { family: Theme.mono; pointSize: Theme.pt(10.5) }
                        }
                    }
                    Toggle {
                        label: mod.modelData.name
                        checked: mod.on
                        enabled: !mod.modelData.core
                        onToggled: on => page.toggle(mod.modelData.id, on)
                    }
                    Button {
                        visible: mod.hasPage
                        text: page.width >= 560 ? "Open full page" : ""
                        icon: page.width < 560 ? "link" : ""
                        label: "Open full page for " + mod.modelData.name
                        kind: "ghost"
                        enabled: mod.on && !mod.pending
                        onClicked: SettingsState.open(mod.modelData.id)
                    }
                    Button {
                        visible: mod.hasPage
                        width: 32
                        icon: mod.expanded ? "chevUp" : "chevDown"
                        label: (mod.expanded ? "Collapse " : "Expand ") + mod.modelData.name
                        Accessible.description: mod.pending ? "Apply or revert changes before collapsing" : mod.expanded ? "Expanded" : "Collapsed"
                        kind: "ghost"
                        enabled: mod.on && !mod.pending
                        onClicked: page.expand(mod.modelData.id)
                    }
                }
                }
                Item {
                    x: mod.bodyStart
                    width: Math.max(0, mod.width - x - 14)
                    visible: mod.expanded && body.status === Loader.Ready
                    // An unloaded Loader can retain its previous size. Only
                    // reserve space while its content is actually on screen.
                    height: visible ? body.height + 24 : 0
                    Loader {
                        id: body
                        y: 12
                        width: parent.width
                        active: mod.expanded
                        source: active ? "file://" + mod.modelData.dir + "/Page.qml" : ""
                        onLoaded: if ("embedded" in item) item.embedded = true
                        onStatusChanged: page.setLoaded(mod.modelData.id, status === Loader.Ready)
                    }
                }
                Loader {
                    x: mod.bodyStart
                    width: Math.max(0, mod.width - x - 14)
                    height: visible ? 54 : 0
                    visible: body.active && sourceComponent !== null && (mod.modelData.id !== "displays" || mod.pending)
                    sourceComponent: body.item?.footer ?? null
                }
            }
        }
    }
}
