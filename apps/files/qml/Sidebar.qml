// Places: your folders, bookmarks (shared with other apps' file choosers),
// drives with how full they are, and network servers (saved, and any
// share mounted now). Right-click a bookmark to remove it.
import QtQuick
import QtQuick.Controls.Basic
import WhiteRose.Kit
import WhiteRose.Files
import "Format.js" as F
import "Reorder.js" as R

Rectangle {
    id: side
    property string current: ""
    property var places: ({ folders: [], bookmarks: [], drives: [] })
    property string placesSnapshot: ""
    // Tags are useful when working with them, not a permanent navigation block.
    property bool showTags: false
    onShowTagsChanged: if (showTags) side.refreshCounts()
    onCurrentChanged: if (current.startsWith("tag:")) side.showTags = true
    signal chosen(string path)
    // Files dropped on a place (the trash trashes them).
    signal dropped(var paths, string dest)
    function refresh() {
        const text = Fs.places();
        if (text !== side.placesSnapshot) {
            side.placesSnapshot = text;
            side.places = JSON.parse(text);
        }
        if (side.showTags) side.refreshCounts();
        side.loadKids();
    }
    function refreshCounts() {
        const text = Fs.tagCounts();
        if (text !== side.countsSnapshot) {
            side.countsSnapshot = text;
            side.counts = JSON.parse(text);
        }
    }
    // ---- the tree: folders opened in the sidebar, with their folders ------------------
    // {path: [{name, path, more}]} for each open folder (and whether a place has folders).
    property var kids: ({})
    // {path: true} for places with folders in them.
    property var hasKids: ({})
    property string treeSnapshot: ""
    function loadKids() {
        const k = {};
        for (const p of Session.sidebarOpen) k[p] = JSON.parse(Fs.subfolders(p, Session.hidden));
        const h = {};
        for (const p of side.places.folders.concat(side.places.bookmarks))
            if (p.path.startsWith("/")) h[p.path] = Fs.hasSubfolders(p.path, Session.hidden);
        const text = JSON.stringify([k, h]);
        if (text !== side.treeSnapshot) {
            side.treeSnapshot = text;
            side.kids = k;
            side.hasKids = h;
        }
    }
    Connections {
        target: Session
        function onSidebarOpenChanged() { side.loadKids() }
        function onHiddenChanged() { side.loadKids() }
    }
    // A section's places with the folders opened under them, as one list:
    // [{name, path, icon, look, depth, more}].
    function withTree(list) {
        const out = [];
        const add = (path, depth) => {
            for (const c of side.kids[path] ?? []) {
                out.push({ name: c.name, path: c.path, icon: side.folderIcon, depth: depth, more: c.more });
                if (Session.sidebarOpen.includes(c.path)) add(c.path, depth + 1);
            }
        };
        for (const p of list) {
            out.push(Object.assign({ depth: 0, more: side.hasKids[p.path] === true }, p));
            if (Session.sidebarOpen.includes(p.path)) add(p.path, 1);
        }
        return out;
    }
    readonly property string folderIcon: Fs.icon("folder", 20)
    // How many files have each tag; the tags shown: Files' own, then any
    // found on files (from other apps).
    property var counts: ({})
    property string countsSnapshot: ""
    // A bookmark being dragged to a new place: which (its index), where it
    // would land (its new index), and how tall it is with any folders open
    // under it (the gap the others open for it).
    property string dragging: ""
    property int dragFrom: -1
    property int dragTo: -1
    property real dragSize: 0
    // The rows in the Bookmarks section, in the list's coordinates.
    function bookmarkRows() { return col.children.filter(c => c.visible && c.inBookmarks).sort((a, b) => a.y - b.y) }
    // How far a row moves aside while another bookmark is dragged.
    function shiftFor(group) {
        if (side.dragFrom < 0 || group === side.dragFrom) return 0;
        if (side.dragFrom < side.dragTo && group > side.dragFrom && group <= side.dragTo) return -side.dragSize;
        if (side.dragTo < side.dragFrom && group >= side.dragTo && group < side.dragFrom) return side.dragSize;
        return 0;
    }
    function moveBookmark(path, to) { Fs.moveBookmark(path, to); side.refresh() }
    readonly property var tagList: Session.tagDefs.map(t => t.name).concat(Object.keys(side.counts).filter(n => !Session.tagDefs.some(d => d.name === n)))
    // Right-click on a tag.
    signal tagMenu(string name, real x, real y)
    // Network servers: saved ones and shares mounted now (shares.rs), looked
    // at less often than drives (it asks GVfs).
    property var servers: []
    property string serversSnapshot: ""
    // Asked for on a thread: it runs gio, which waits on the drives
    // (half a second or more, every 15 s, would stall the window).
    function refreshServers() { Ops.askServers() }
    Connections {
        target: Ops
        function onServersListed(result) {
            if (result !== side.serversSnapshot) {
                side.serversSnapshot = result;
                side.servers = JSON.parse(result);
            }
        }
    }
    Timer { interval: 15000; repeat: true; running: side.visible && Qt.application.state === Qt.ApplicationActive; onTriggered: side.refreshServers() }
    // A server clicked (not mounted), Connect to server…, a right-click.
    signal openServer(var server)
    signal connectServer()
    signal addCloud()
    // The shelf: how much is on it, and its row clicked.
    property int shelfCount: -1
    signal shelfClicked()
    signal serverMenu(var server, real x, real y)
    // A plugged-in drive clicked (not mounted yet), or its eject button.
    signal mountDrive(string device)
    signal ejectDrive(string device)
    Component.onCompleted: { refresh(); refreshServers() }
    // Drives come and go (a USB stick): look again every few seconds.
    Timer { interval: 4000; repeat: true; running: side.visible && Qt.application.state === Qt.ApplicationActive; onTriggered: side.refresh() }
    color: Theme.sidebar

    // Optional sections can fold away. Drives stay directly accessible.
    component Heading: Item {
        id: hd
        property string text
        property bool foldable: true
        readonly property bool folded: hd.foldable && Session.sidebarFolded.includes(hd.text)
        width: side.width; height: label.implicitHeight + 18
        Text {
            id: label
            x: 18; y: 14
            text: hd.text
            color: hdArea.containsMouse ? Theme.muted : Theme.faint
            font { family: Theme.font; pointSize: Theme.pt(10.5); weight: Font.Medium; letterSpacing: 0.8; capitalization: Font.AllUppercase }
        }
        Icon {
            anchors { right: parent.right; rightMargin: 16; verticalCenter: label.verticalCenter }
            visible: hd.foldable && (hdArea.containsMouse || hd.folded)
            name: hd.folded ? "chevR" : "chevDown"
            size: 11
            color: Theme.faint
        }
        MouseArea { id: hdArea; anchors.fill: parent; enabled: hd.foldable; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: Session.foldSidebar(hd.text) }
    }
    function open(section) { return !Session.sidebarFolded.includes(section) }
    component PlaceRow: Rectangle {
        id: pr
        property string name
        property string path
        property string icon
        property var look: null
        // One of WhiteRose's own icons instead of the theme's.
        property string glyph: ""
        // In the tree: how deep, and whether it has folders to open (-1: not a tree row).
        property int depth: 0
        property bool more: false
        property bool tree: false
        readonly property bool open: Session.sidebarOpen.includes(pr.path)
        // A bookmark: dragged up or down to reorder (index in its list).
        property int order: -1
        // In the Bookmarks section (a bookmark or a folder opened under one),
        // and which bookmark it belongs to (its index).
        property bool inBookmarks: false
        property int group: -1
        readonly property bool lifted: side.dragging === pr.path && pr.order >= 0
        // Folders open under the bookmark being dragged go with it (hidden).
        readonly property bool carried: side.dragFrom >= 0 && pr.group === side.dragFrom && pr.order < 0
        // While dragged it follows the pointer, above the other rows; the
        // others slide aside to show where it will land.
        property real lift: 0
        transform: Translate {
            y: pr.lifted ? pr.lift : pr.inBookmarks ? side.shiftFor(pr.group) : 0
            Behavior on y { enabled: !pr.lifted; NumberAnimation { duration: 140; easing.type: Easing.OutCubic } }
        }
        z: pr.lifted ? 10 : 0
        opacity: pr.carried ? 0 : 1
        // A tag: its colour (a dot for an icon) and how many files have it.
        property color dot: "transparent"
        property int count: -1
        property real total: 0
        property real free: 0
        signal secondary()
        // Instead of going to `path` on a click (a drive to mount first).
        property var clickInstead: null
        readonly property bool on: side.current === path
        Accessible.role: Accessible.ListItem
        Accessible.name: pr.name
        Accessible.description: pr.path
        Accessible.selected: pr.on
        Accessible.onPressAction: pr.activate()
        function activate() { if (pr.clickInstead) pr.clickInstead(); else side.chosen(pr.path) }
        x: 8; width: side.width - 16
        height: total > 0 ? 44 : 32
        radius: 9
        color: on || prDrop.over || pr.lifted ? Theme.surface1 : prArea.containsMouse ? Qt.rgba(Theme.surface1.r, Theme.surface1.g, Theme.surface1.b, 0.6) : "transparent"
        // Open or close the folders under it.
        Item {
            visible: pr.tree && pr.more
            x: 2 + pr.depth * 14; width: 16; height: pr.height
            Icon {
                anchors.centerIn: parent
                visible: prArea.containsMouse || pr.open || chevArea.containsMouse
                name: pr.open ? "chevDown" : "chevR"; size: 10
                color: chevArea.containsMouse ? Theme.text : Theme.faint
            }
            MouseArea { id: chevArea; anchors.fill: parent; hoverEnabled: true; z: 2; onClicked: Session.toggleSidebarOpen(pr.path) }
        }
        Image {
            id: prIcon
            x: (pr.tree ? 20 : 10) + pr.depth * 14; y: pr.total > 0 ? 8 : (pr.height - height) / 2
            width: 18; height: 18
            sourceSize: Qt.size(36, 36)
            // (An icon theme's file, or one of Files' own: qrc:.)
            source: !pr.icon ? "" : pr.icon.startsWith("qrc:") ? pr.icon : F.fileUrl(pr.icon)
            visible: !pr.look && pr.dot.a === 0 && pr.glyph === ""
        }
        Icon {
            visible: pr.glyph !== ""
            anchors.centerIn: prIcon
            name: pr.glyph; size: 16
            color: pr.on ? Theme.rose : Theme.muted
        }
        Rectangle {
            visible: pr.dot.a > 0
            anchors.centerIn: prIcon
            width: 11; height: 11; radius: 5.5
            color: pr.dot
        }
        FolderIcon { visible: !!pr.look; anchors.fill: prIcon; size: prIcon.width; look: pr.look ?? ({}) }
        Text {
            anchors { left: prIcon.right; leftMargin: 10; right: countText.left; rightMargin: 6 }
            y: pr.total > 0 ? 7 : (pr.height - height) / 2
            text: pr.name
            elide: Text.ElideRight
            color: Theme.text
            font { family: Theme.font; pointSize: Theme.pt(12.5); weight: pr.on ? Font.Medium : Font.Normal }
        }
        Text {
            id: countText
            anchors { right: parent.right; rightMargin: 10; verticalCenter: parent.verticalCenter }
            visible: pr.count >= 0
            width: visible ? implicitWidth : 0
            text: pr.count
            color: Theme.faint
            font { family: Theme.font; pointSize: Theme.pt(11) }
        }
        // A drive: how full, and what's free.
        Rectangle {
            visible: pr.total > 0
            anchors { left: prIcon.right; leftMargin: 10; right: parent.right; rightMargin: 10 }
            y: 28; height: 4; radius: 2
            color: Theme.surface2
            Rectangle {
                width: parent.width * Math.min(1, (pr.total - pr.free) / Math.max(1, pr.total)); height: 4; radius: 2
                color: (pr.free / Math.max(1, pr.total)) < 0.1 ? Theme.rose : Theme.muted
            }
        }
        border { width: prDrop.over || pr.lifted ? 1 : 0; color: pr.lifted ? Theme.surface2 : Theme.tint(0.6) }
        // A bookmark can be dragged: a grip shows where to hold it.
        Icon {
            visible: pr.order >= 0 && (prArea.containsMouse || pr.lifted) && pr.count < 0
            anchors { right: parent.right; rightMargin: 8; verticalCenter: parent.verticalCenter }
            name: "grip"; size: 12
            color: pr.lifted ? Theme.text : Theme.faint
        }
        FolderDrop { id: prDrop; anchors.fill: parent; dest: pr.path; onFilesDropped: (p, d) => side.dropped(p, d) }
        MouseArea {
            id: prArea
            anchors.fill: parent
            hoverEnabled: true
            acceptedButtons: Qt.LeftButton | Qt.RightButton
            // Dragging a bookmark up or down moves it. The sidebar scrolls,
            // so it mustn't take the drag over once a bookmark is moving.
            preventStealing: pr.order >= 0
            cursorShape: pr.order >= 0 ? (moving ? Qt.ClosedHandCursor : Qt.PointingHandCursor) : Qt.ArrowCursor
            property real startY: 0
            property bool moving: false
            onPressed: m => { startY = prArea.mapToItem(col, m.x, m.y).y; moving = false }
            onPositionChanged: m => {
                if (!pressed || pr.order < 0 || !(m.buttons & Qt.LeftButton)) return;
                const at = prArea.mapToItem(col, m.x, m.y).y;
                if (!moving && Math.abs(at - startY) > 4) {
                    moving = true;
                    // Its block: the row and any folders open under it.
                    const block = side.bookmarkRows().filter(r => r.group === pr.order);
                    side.dragSize = Math.max(...block.map(r => r.y + r.height)) - pr.y + col.spacing;
                    side.dragFrom = pr.order;
                    side.dragging = pr.path;
                }
                if (!moving) return;
                pr.lift = at - startY;
                // The other bookmarks as they'd sit with this one taken out.
                const others = side.bookmarkRows().filter(r => r.order >= 0 && r !== pr)
                    .map(r => ({ y: r.y > pr.y ? r.y - side.dragSize : r.y, height: r.height }));
                side.dragTo = R.slot(others, pr.y + pr.lift + pr.height / 2);
            }
            onReleased: {
                if (!moving) return;
                const to = side.dragTo, path = pr.path, from = pr.order;
                side.dragging = ""; side.dragFrom = -1; side.dragTo = -1; pr.lift = 0;
                // Last: moving it remakes the rows (this one included).
                if (to >= 0 && to !== from) side.moveBookmark(path, to);
            }
            onCanceled: { if (moving) { side.dragging = ""; side.dragFrom = -1; side.dragTo = -1; pr.lift = 0 } moving = false }
            onClicked: m => { if (moving) { moving = false; return } if (m.button === Qt.RightButton) pr.secondary(); else pr.activate() }
        }
        ToolTip.visible: prArea.containsMouse && pr.total > 0
        ToolTip.delay: 600
        ToolTip.text: F.size(pr.free) + " free of " + F.size(pr.total)
    }

    Flickable {
        anchors { left: parent.left; right: parent.right; top: parent.top; bottom: moreButton.top; bottomMargin: 8 }
        contentHeight: col.implicitHeight + 16
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        Column {
            id: col
            width: parent.width
            spacing: 2
            Heading { text: "Places" }
            // Opened or changed lately (off with Settings › Privacy › Recent files).
            PlaceRow { visible: side.open("Places") && Session.recentFiles; tree: true; name: "Recent"; path: "recent:"; icon: Fs.icon("document-open-recent", 20) || Fs.icon("folder-recent", 20) }
            // Drop files here to gather them (the shelf along the bottom).
            PlaceRow { visible: side.open("Places") && side.shelfCount > 0; tree: true; name: "Shelf"; path: "shelf:"; glyph: "briefcase"; count: side.shelfCount; clickInstead: () => side.shelfClicked() }
            Repeater {
                model: side.open("Places") ? side.withTree(side.places.folders) : []
                delegate: PlaceRow { required property var modelData; tree: true; depth: modelData.depth; more: modelData.more; name: modelData.name; path: modelData.path; icon: modelData.icon; look: modelData.look ?? null }
            }
            Heading { visible: side.places.bookmarks.length > 0; text: "Bookmarks" }
            Repeater {
                model: side.open("Bookmarks") ? side.withTree(side.places.bookmarks) : []
                delegate: PlaceRow {
                    required property var modelData
                    tree: true; depth: modelData.depth; more: modelData.more
                    // Only the bookmarks themselves move (not folders opened under them).
                    order: modelData.depth === 0 ? side.places.bookmarks.findIndex(b => b.path === modelData.path) : -1
                    inBookmarks: true
                    // The bookmark it's under (folders opened in the sidebar sit under theirs).
                    group: side.places.bookmarks.findIndex(b => modelData.path === b.path || modelData.path.startsWith(b.path.replace(/\/$/, "") + "/"))
                    name: modelData.name; path: modelData.path; icon: modelData.icon; look: modelData.look ?? null
                    onSecondary: bookmarkMenu.openAt(24, height - 2)
                    Menu {
                        id: bookmarkMenu
                        items: [{ label: "Remove bookmark", run: () => { Fs.setBookmark(modelData.path, false); side.refresh() } }]
                    }
                }
            }
            Heading { visible: side.showTags && side.tagList.length > 0; text: "Tags" }
            Repeater {
                model: side.showTags && side.open("Tags") ? side.tagList : []
                delegate: PlaceRow {
                    id: tagRow
                    required property string modelData
                    name: modelData
                    path: "tag:" + modelData
                    dot: Session.tagColour(modelData)
                    count: side.counts[modelData] ?? 0
                    onSecondary: { const p = tagRow.mapToItem(side, 24, tagRow.height - 2); side.tagMenu(modelData, p.x, p.y) }
                }
            }
            Heading { visible: side.places.drives.length > 0; text: "Drives"; foldable: false }
            Repeater {
                model: side.places.drives
                delegate: PlaceRow {
                    id: driveRow
                    required property var modelData
                    name: modelData.name; path: modelData.path; icon: modelData.icon; total: modelData.total; free: modelData.free
                    // Not mounted: dimmed; a click mounts it.
                    opacity: modelData.mounted ? 1 : 0.6
                    clickInstead: modelData.mounted ? null : () => side.mountDrive(driveRow.modelData.device)
                    IconButton {
                        visible: driveRow.modelData.ejectable && driveRow.modelData.mounted
                        anchors { right: parent.right; rightMargin: 4; top: parent.top; topMargin: 4 }
                        width: 24; height: 24; icon: "eject"; iconSize: 12; fill: "transparent"
                        onClicked: side.ejectDrive(driveRow.modelData.device)
                    }
                }
            }
            Heading { visible: side.servers.length > 0; text: "Network"; foldable: false }
            Repeater {
                model: side.servers
                delegate: PlaceRow {
                    id: serverRow
                    required property var modelData
                    name: modelData.name
                    // Mounted: its folder; else its address (a click connects).
                    path: modelData.path || modelData.uri
                    glyph: modelData.account || modelData.rclone || modelData.uri.startsWith("dav") || modelData.uri.startsWith("onedrive") ? "cloud" : modelData.uri.startsWith("sftp") ? "terminal" : "globe"
                    opacity: modelData.path ? 1 : 0.6
                    clickInstead: modelData.path ? null : () => side.openServer(serverRow.modelData)
                    onSecondary: { const p = serverRow.mapToItem(side, 24, serverRow.height - 2); side.serverMenu(serverRow.modelData, p.x, p.y) }
                    IconButton {
                        visible: !!serverRow.modelData.path
                        anchors { right: parent.right; rightMargin: 4; verticalCenter: parent.verticalCenter }
                        width: 24; height: 24; icon: "eject"; iconSize: 12; fill: "transparent"
                        onClicked: { Ops.disconnectServer(serverRow.modelData.uri); side.refreshServers() }
                    }
                }
            }
        }
    }
    // Secondary destinations are available without crowding everyday places.
    Button {
        id: moreButton
        anchors { verticalCenter: undefined; left: parent.left; right: parent.right; bottom: parent.bottom; margins: 8 }
        text: "More places"
        kind: "ghost"
        onClicked: {
            moreMenu.containersAvailable = Fs.hasContainers();
            moreMenu.openAt(0, -moreMenu.implicitHeight - 4);
        }
        Menu {
            id: moreMenu
            // Keep this navigation menu inside Files, including its input and
            // accessibility coordinates, rather than a separate popup window.
            popupType: Popup.Item
            property bool containersAvailable: false
            items: [
                { label: "Start", run: () => side.chosen("start:") },
                { label: "Storage", run: () => side.chosen("drives:") },
                { label: "Clean up", run: () => side.chosen("cleanup:") },
                ...(containersAvailable ? [{ label: "Containers", run: () => side.chosen("containers:") }] : []),
                { label: "Shelf", shortcut: "Ctrl+Shift+S", run: () => side.shelfClicked() },
                { separator: true },
                { label: "Show tags", checked: side.showTags, run: () => side.showTags = !side.showTags },
                { separator: true },
                { label: "Connect to server…", run: () => side.connectServer() },
                { label: "Add cloud account…", run: () => side.addCloud() },
            ]
        }
    }
}
