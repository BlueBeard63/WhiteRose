// Island view: the dock (Figma: Desktop - 1). Launcher tile, pinned and
// running apps, then buttons for the clipboard and screenshot views.
// Simple hover/focus labels do not request window captures. Previews are
// explicit (the window strip or Down on a running app).
import QtQuick
import Quickshell
import Quickshell.Wayland

FocusScope {
    id: root
    implicitWidth: row.implicitWidth + 48
    implicitHeight: 87

    // Extra room below the island for the preview card or the name tip.
    readonly property real overhang: previewing ? previewCard.height + 16 : 34
    readonly property alias previewCard: previewCard
    focus: true
    function controls() {
        const list = [launcherTile];
        for (let i = 0; i < appTiles.count; i++) list.push(appTiles.itemAt(i));
        return list.concat([clipboardButton, screenshotsButton]);
    }
    function step(direction) {
        if (previewing) {
            const windows = [];
            for (let n = 0; n < windowPreviews.count; n++) windows.push(windowPreviews.itemAt(n));
            const current = windows.findIndex(w => w?.activeFocus);
            if (current >= 0) {
                windows[(current + direction + windows.length) % windows.length]?.forceActiveFocus();
                return;
            }
        }
        const list = controls();
        const i = list.findIndex(c => c?.activeFocus);
        list[(i + direction + list.length) % list.length]?.forceActiveFocus();
    }
    Keys.onRightPressed: step(1)
    Keys.onLeftPressed: step(-1)
    Keys.onUpPressed: {
        if (previewing) {
            previewCard.tile?.forceActiveFocus();
            ShellState.dockPreviewKey = "";
        }
    }
    Keys.onPressed: event => {
        if (event.key === Qt.Key_Home) { launcherTile.forceActiveFocus(); event.accepted = true; }
        else if (event.key === Qt.Key_End) { screenshotsButton.forceActiveFocus(); event.accepted = true; }
    }

    // ---- apps ------------------------------------------------------------
    // A window's app id (e.g. "firefox") mapped to its desktop entry id
    // (e.g. "firefox_firefox" for the snap), so pins and windows line up.
    function entryIdFor(appId) {
        const e = appId ? DesktopEntries.heuristicLookup(appId) : null;
        return e ? e.id : (appId ?? "");
    }

    readonly property var apps: {
        // byId() is a function, so QML can't see it change: depend on the
        // entry list itself, or a dock opened while the shell is still
        // scanning apps (just after it starts) would stay empty.
        DesktopEntries.applications.values;
        const wins = Compositor.windows;
        const byKey = {};
        for (const w of wins) {
            const key = entryIdFor(w.app_id);
            if (!key) continue;
            const a = byKey[key] ?? (byKey[key] = { appId: w.app_id, running: true, focused: false });
            a.focused = a.focused || w.focused;
        }
        const list = [];
        for (const key of DockConfig.pinned) {
            const entry = DesktopEntries.byId(key);
            if (!entry) continue;   // not installed
            const run = byKey[key];
            list.push({ key, entry, appId: run?.appId ?? "", running: !!run, focused: run?.focused ?? false, pinned: true });
        }
        // Running apps that aren't pinned, most recently used first.
        for (const w of wins) {
            const key = entryIdFor(w.app_id);
            if (!key || list.some(a => a.key === key)) continue;
            const run = byKey[key];
            list.push({ key, entry: DesktopEntries.byId(key) ?? DesktopEntries.heuristicLookup(w.app_id),
                        appId: run.appId, running: true, focused: run.focused, pinned: false });
        }
        return list;
    }

    function activate(app) {
        if (app.running) Compositor.focusApp(app.appId);
        else Compositor.launchEntry(app.entry);
        ShellState.close();
    }

    Row {
        id: row
        anchors { horizontalCenter: parent.horizontalCenter; top: parent.top; topMargin: 18 }
        spacing: 10

        // Launcher tile (Figma: pearl tile with a grid).
        Rectangle {
            id: launcherTile
            readonly property string label: "Open launcher"
            activeFocusOnTab: true
            Accessible.role: Accessible.Button
            Accessible.name: label
            Accessible.onPressAction: ShellState.show("launcher")
            Keys.onReturnPressed: ShellState.show("launcher")
            Keys.onSpacePressed: ShellState.show("launcher")
            width: 42; height: 42; radius: 13
            color: launcherMouse.containsMouse ? Qt.lighter(Theme.pearl, 1.04) : Theme.pearl
            scale: launcherMouse.pressed ? 0.96 : 1
            Behavior on scale { NumberAnimation { duration: 90 } }
            Icon { anchors.centerIn: parent; name: "grid"; size: 19; color: Theme.bg }
            Rectangle {
                anchors.fill: parent
                anchors.margins: -3
                radius: 16
                color: "transparent"
                border { width: 2; color: Theme.pearl }
                visible: launcherTile.activeFocus
            }
            MouseArea {
                id: launcherMouse
                anchors.fill: parent
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: ShellState.show("launcher")
            }
        }
        Item { width: 1; height: 42; Rectangle { anchors.centerIn: parent; width: 1; height: 24; color: Theme.surface2 } }

        Repeater {
            id: appTiles
            model: root.apps
            delegate: DockTile {
                required property var modelData
                app: modelData
                onActivated: root.activate(modelData)
                onNewWindow: { Compositor.launchEntry(modelData.entry); ShellState.close(); }
                onTogglePin: DockConfig.togglePin(modelData.key)
                onPreviewRequested: {
                    ShellState.dockPreviewKey = modelData.key;
                    Qt.callLater(() => windowPreviews.itemAt(0)?.forceActiveFocus());
                }
            }
        }

        // Clipboard and screenshots: the island morphs into those views.
        Item { width: 1; height: 42; Rectangle { anchors.centerIn: parent; width: 1; height: 24; color: Theme.surface2 } }
        Column {
            spacing: 4
            IconButton {
                id: clipboardButton
                width: 42; height: 24; radius: 7
                icon: "clipboard"; label: "Clipboard history"; iconSize: 12
                activeFocusOnTab: true
                border { width: activeFocus ? 2 : 0; color: Theme.pearl }
                Keys.onReturnPressed: clicked()
                Keys.onSpacePressed: clicked()
                onClicked: ShellState.show("clipboard")
            }
            IconButton {
                id: screenshotsButton
                width: 42; height: 24; radius: 7
                icon: "image"; label: "Screenshots"; iconSize: 12
                activeFocusOnTab: true
                border { width: activeFocus ? 2 : 0; color: Theme.pearl }
                Keys.onReturnPressed: clicked()
                Keys.onSpacePressed: clicked()
                onClicked: ShellState.show("screenshots")
            }
        }
    }

    // ---- hover previews --------------------------------------------------
    property var previewApp: null
    readonly property bool previewing: previewApp !== null && previewWindows.length > 0
    readonly property var previewWindows: previewApp
        ? ToplevelManager.toplevels.values.filter(t => entryIdFor(t.appId) === previewApp.key)
        : []
    Component.onCompleted: {
        if (ShellState.dockPreviewKey) applyPreviewKey();
        Qt.callLater(() => launcherTile.forceActiveFocus());
    }
    function applyPreviewKey() {
        const key = ShellState.dockPreviewKey;
        previewApp = key ? apps.find(a => a.key === key && a.running) ?? null : null;
    }
    Connections {
        target: ShellState
        function onDockPreviewKeyChanged() { root.applyPreviewKey() }
    }

    readonly property var hoveredTile: {
        for (let i = 0; i < row.children.length; i++) {
            const c = row.children[i];
            if (c.hovered && c.app) return c;
        }
        return null;
    }
    readonly property var focusedTile: {
        for (let i = 0; i < row.children.length; i++) {
            const c = row.children[i];
            if (c.activeFocus && c.label) return c;
        }
        return null;
    }

    Rectangle {
        id: previewCard
        visible: root.previewing
        readonly property var tile: {
            for (let i = 0; i < row.children.length; i++) {
                const c = row.children[i];
                if (c.app && root.previewApp && c.app.key === root.previewApp.key) return c;
            }
            return null;
        }
        x: tile ? row.x + tile.x + tile.width / 2 - width / 2 : 0
        y: root.implicitHeight + 8
        width: previews.implicitWidth + 24
        height: previews.implicitHeight + 24
        radius: 18
        color: Theme.bg
        HoverHandler { id: previewHover }
        Row {
            id: previews
            anchors.centerIn: parent
            spacing: 12
            Repeater {
                id: windowPreviews
                model: root.previewWindows
                delegate: WindowPreview {
                    required property var modelData
                    toplevel: modelData
                    onActivated: { modelData.activate(); ShellState.close(); }
                }
            }
        }
    }

    // App name below the island while hovering a tile.
    Rectangle {
        readonly property var tile: root.hoveredTile ?? root.focusedTile
        visible: tile !== null && !root.previewing
        x: tile ? row.x + tile.x + tile.width / 2 - width / 2 : 0
        y: root.implicitHeight + 6
        width: tipText.implicitWidth + 16
        height: 22
        radius: 7
        color: Theme.bg
        Text {
            id: tipText
            anchors.centerIn: parent
            text: parent.tile?.label ?? ""
            color: Theme.text
            font { family: Theme.font; pointSize: Theme.pt(11.5); weight: Font.Medium }
        }
    }
}
