// Snapping (Figma: "Settings - Snapping"): floating windows snap to the
// edges and corners of the screen, or with SHIFT held onto a monitor's own
// zones. Each monitor's zone grid is edited in place (ZoneEditor.qml), with
// the tool picked in its header; "For" picks whose grid: all workspaces'
// (the monitor's), or one workspace's own. The compositor follows
// windows.snap, windows.snap.zones and windows.snap.zones.workspaces live.
import QtQuick
import Quickshell
import qs
import qs.settings
import "Zones.js" as Z

Column {
    id: page
    spacing: 16

    readonly property var grids: Daemon.setting("windows.snap.zones", ({}))
    // {"<workspace slot>": {"<monitor id>": grid}}: a workspace's own grids.
    // (The current activity's: Activities.qml.)
    readonly property var workspaceGrids: Activities.setting("windows.snap.zones.workspaces", ({}))

    // Saves (or, for "", clears) monitor `id`'s grid for workspace `ws` ("" for all).
    function save(ws, id, zones) {
        const out = Z.save(page.grids, page.workspaceGrids, ws, id, zones);
        Activities.save(out.key, out.value);
    }
    // The shell edits a grid on screen (ZonesOverlay.qml), over that
    // monitor with its tools in the island; it saves as it goes, as here.
    function editOnScreen(ws, id, tool) {
        Quickshell.execDetached([Quickshell.shellDir + "/bin/whiterose-shell", "zones", "edit", id, ws, tool]);
    }

    PageHeader { title: "Snapping"; subtitle: "Drag a floating window to an edge or corner to fill part of the screen." }

    Card {
        SettingRow {
            title: "Snap windows"
            subtitle: "SUPER+Z or a WhiteRose app's maximise button shows the layouts"
            Toggle { checked: Daemon.setting("windows.snap", true); onToggled: v => Daemon.set("windows.snap", v) }
        }
    }

    Section { text: "Zones" }
    Card {
        SettingRow {
            title: "Each monitor"
            subtitle: "Hold SHIFT while dragging a window to drop it into a zone"
        }
        Repeater {
            model: Compositor.outputs
            delegate: Column {
                id: zonesFor
                required property var modelData
                readonly property string monitor: modelData.id
                // "" for the monitor's grid, else a stable workspace slot.
                property string forWs: ""
                readonly property int workspaceNumber: forWs ? Compositor.workspaceNumber(forWs) : 0
                Connections {
                    target: Compositor
                    function onWorkspaceSlotsChanged() {
                        if (zonesFor.forWs && !Compositor.workspaceNumber(zonesFor.forWs))
                            zonesFor.forWs = "";
                    }
                }
                readonly property var monitorOwn: page.grids?.[monitor] ?? null
                readonly property var workspaceOwn: forWs ? page.workspaceGrids?.[forWs]?.[monitor] ?? null : null
                // What Reset clears and edits save to: the workspace's own, or the monitor's.
                readonly property var own: forWs ? workspaceOwn : monitorOwn
                // The grid shown (and edited from): a workspace without its own shows the monitor's.
                readonly property var shown: Z.shown(page.grids, page.workspaceGrids, forWs, monitor)
                function save(zones) { page.save(forWs, monitor, zones) }
                width: parent.width
                Rectangle { width: parent.width; height: 1; color: Theme.surface2 }
                SettingRow {
                    divider: false
                    title: Z.monitorName(zonesFor.modelData)
                    subtitle: zonesFor.modelData.connector + " · " + (zonesFor.forWs
                        ? (zonesFor.workspaceOwn ? "Workspace " + zonesFor.workspaceNumber + "'s own zones" : "Same as all workspaces")
                        : (zonesFor.monitorOwn ? "Your zones" : "Two thirds and a third"))
                    // Whose grid: all workspaces', or one workspace's own.
                    Choice {
                        label: "Zones for"
                        value: zonesFor.forWs
                        options: [{ label: "All workspaces", value: "" }].concat(
                            Compositor.visibleWorkspaceSlots.map((key, i) => {
                                const slot = String(key);
                                return { label: "Workspace " + (i + 1) + (page.workspaceGrids?.[slot]?.[zonesFor.monitor] ? " · own" : ""),
                                    value: slot };
                            }))
                        onPicked: v => zonesFor.forWs = v
                    }
                    // The editor's tool (it stays picked).
                    Segmented {
                        value: editor.tool
                        iconOnly: true
                        options: Z.toolOptions()
                        onPicked: v => editor.tool = v
                    }
                    Button {
                        visible: !!zonesFor.own
                        text: "Reset"
                        onClicked: zonesFor.save("")
                    }
                }
                // The editor, and "Edit on screen" beside it (under it where narrow).
                Item {
                    readonly property bool beside: editor.screenRight + 20 + onScreenSlot.width + 18 <= width
                    width: parent.width
                    height: editor.implicitHeight + (beside ? 0 : onScreenSlot.height + 8)
                    ZoneEditor {
                        id: editor
                        // A workspace without its own shows (and starts from) the monitor's.
                        saved: zonesFor.shown
                        targetKey: Compositor.activity + ":" + zonesFor.forWs
                        ratio: Z.aspect(zonesFor.modelData, Theme.barHeight)
                        onSave: zones => zonesFor.save(zones)
                    }
                    // (In its own slot: a Button centres itself on its parent.)
                    Item {
                        id: onScreenSlot
                        x: parent.beside ? editor.screenRight + 20 : 18
                        y: parent.beside ? 4 : editor.implicitHeight - 8
                        width: onScreenButton.width; height: onScreenButton.height
                        Button {
                            id: onScreenButton
                            text: "Edit on screen"
                            icon: "monitor"
                            onClicked: page.editOnScreen(zonesFor.forWs, zonesFor.monitor, editor.tool)
                        }
                    }
                }
            }
        }
    }
}
