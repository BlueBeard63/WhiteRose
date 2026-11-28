// Approved Disk imager review: Figma 230:1661. Native kit, daemon-owned writes.
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Dialogs
import WhiteRose.Kit
import WhiteRose.Imager
import "Imager.js" as Fmt

AppWindow {
    id: win
    title: "Disk imager"; visible: true
    width: 720; height: 600
    minimumWidth: 440; minimumHeight: 470
    readonly property var data: JSON.parse(Imager.state)
    readonly property var drives: data.drives || []
    readonly property var img: JSON.parse(Imager.image)
    readonly property var prog: JSON.parse(Imager.progress)
    readonly property var ventoy: JSON.parse(Imager.ventoy)
    property string page: "write"            // write | ventoy
    property string selected: ""
    property string selectedToken: ""
    property var confirmed: null
    property string removeName: ""
    property string dialog: ""               // "" | confirm | confirmVentoy
    property bool acked: false
    property real speed: 0
    property real _lastDone: 0
    property real _lastAt: 0
    readonly property bool wide: width >= 560
    readonly property var sel: win.drives.find(d => d.device === win.selected && (d.token || "") === selectedToken) || null
    readonly property bool busy: Imager.busy || !!win.prog.running
    readonly property bool active: win.busy
    readonly property bool finished: !win.busy && !!win.prog.complete && !win.acked
    readonly property bool failed: !win.busy && !!win.prog.error && !win.acked

    toolbar: Text {
        anchors.verticalCenter: parent.verticalCenter
        text: "Disk imager"; color: Theme.text
        font { family: Theme.font; pointSize: Theme.pt(13); weight: Font.Medium }
    }
    FontLoader { id: doto; source: "qrc:/qt/qml/WhiteRose/Imager/fonts/Doto.ttf" }
    FileDialog {
        id: imageDialog
        title: "Choose an image"; nameFilters: ["Disk images (*.iso *.img)", "All files (*)"]
        onAccepted: Imager.pickImage(selectedFile)
    }
    FileDialog {
        id: isoDialog
        title: "Add an ISO"; nameFilters: ["ISO images (*.iso)"]
        onAccepted: Imager.ventoyAdd(win.selected, String(selectedFile))
    }
    Timer {
        interval: 2500; running: win.visible; repeat: true
        onTriggered: { Imager.refresh(); if (!win.busy && win.page === "ventoy" && win.sel) Imager.ventoyStatus(win.selected); }
    }
    Connections {
        target: Imager
        function onBusyChanged() { if (Imager.busy) { win.acked = false; win.speed = 0; win._lastDone = 0; win._lastAt = 0; } }
        function onProgressChanged() {
            const p = win.prog;
            if (p.phase === "write" || p.phase === "copy") {
                const now = Date.now();
                if (win._lastAt > 0 && now > win._lastAt && p.done > win._lastDone)
                    win.speed = (p.done - win._lastDone) / ((now - win._lastAt) / 1000);
                win._lastDone = p.done; win._lastAt = now;
            }
        }
    }
    onPageChanged: if (win.page === "ventoy" && win.selected) Imager.ventoyStatus(win.selected)
    function choose(d) {
        win.selectedToken = d.token || "";
        win.selected = d.device;
        if (win.page === "ventoy") Imager.ventoyStatus(win.selected);
    }
    function confirm(kind) {
        if (!win.sel) return;
        win.confirmed = Object.assign({},win.sel);
        win.dialog = kind;
    }
    readonly property bool confirmationValid: confirmed !== null && drives.some(d => d.device === confirmed.device && d.token === confirmed.token) && !!confirmed.token

    component Label: Text {
        color: Theme.text; textFormat: Text.PlainText
        font { family: Theme.font; pointSize: Theme.pt(13) }
        Accessible.role: Accessible.StaticText; Accessible.name: text
    }
    component Note: Label { color: Theme.muted; wrapMode: Text.Wrap; width: parent.width; font.pointSize: Theme.pt(12) }
    component Card: Rectangle { radius: 12; color: Theme.surface1 }

    function driveLabel(d) { return d ? d.name + " · " + Fmt.size(d.size) + " · " + d.device : ""; }

    Item {
        anchors.fill: parent
        Flickable {
            id: scroll
            anchors.fill: parent; clip: true
            enabled: win.dialog === "" && !win.active && !win.finished && !win.failed
            contentHeight: content.implicitHeight + 40
            boundsBehavior: Flickable.StopAtBounds
            ScrollBar.vertical: ScrollBar {}
            Column {
                id: content
                x: 20; y: 20; width: scroll.width - 40; spacing: 14

                // ---- nav ----
                Row {
                    spacing: 4
                    Repeater {
                        model: [{ id: "write", label: "Write image", icon: "download" }, { id: "ventoy", label: "Ventoy", icon: "layers" }]
                        delegate: Action {
                            required property var modelData
                            text: modelData.label; icon: modelData.icon; height: 30; radius: 8
                            color: win.page === modelData.id ? Theme.grip : "transparent"
                            opacity: win.page === modelData.id ? 1 : 0.7
                            Accessible.role: Accessible.RadioButton; Accessible.checkable: true
                            Accessible.checked: win.page === modelData.id
                            onClicked: win.page = modelData.id
                        }
                    }
                }
                Note {
                    visible: !Imager.connected || Imager.error !== ""
                    text: Imager.error || "Reconnecting to WhiteRose… Actions are disabled."; color: Theme.rose
                }

                // ================= WRITE =================
                Label { visible: win.page === "write"; width: parent.width; wrapMode: Text.Wrap; text: "Write an image to a USB drive"; font { pointSize: Theme.pt(20); weight: Font.Medium } }

                Card {
                    visible: win.page === "write"
                    width: parent.width; height: imgCol.implicitHeight + 28
                    Item {
                        id: imgCol
                        x: 16; y: 14; width: parent.width - 32
                        implicitHeight: win.wide ? 62 : 106
                        Icon { x: 0; y: 22; name: "disc"; size: 22; color: Theme.text }
                        Column {
                            x: 34; width: parent.width - (win.wide ? 150 : 34); spacing: 3
                            Label { text: "IMAGE"; color: Theme.muted; font.pointSize: Theme.pt(11) }
                            Label { width: parent.width; elide: Text.ElideRight; text: win.img.name || "Choose an ISO or IMG file"; font.weight: Font.Medium }
                            Label { visible: !!win.img.size; width: parent.width; wrapMode: Text.Wrap; text: Fmt.size(win.img.size) + " · SHA-256 verified after writing"; color: Theme.muted; font.pointSize: Theme.pt(12) }
                        }
                        Action { x: win.wide ? parent.width - width : 0; y: win.wide ? 14 : 72; text: "Browse…"; icon: "folder"; width: win.wide ? 104 : parent.width; onClicked: imageDialog.open() }
                    }
                }

                Card {
                    visible: win.page === "write"
                    width: parent.width; height: driveBody.implicitHeight + 24
                    Column {
                        id: driveBody
                        x: 10; y: 12; width: parent.width - 20; spacing: 4
                        Item {
                            width: parent.width; height: 22
                            Label { x: 6; text: "TARGET DRIVE"; color: Theme.muted; font.pointSize: Theme.pt(11) }
                            Action { anchors.right: parent.right; text: "Refresh"; icon: "restart"; kind: "ghost"; height: 26; onClicked: Imager.refresh() }
                        }
                        Repeater {
                            model: win.drives
                            delegate: Rectangle {
                                required property var modelData
                                width: parent.width; height: 58; radius: 10
                                color: win.selected === modelData.device ? Theme.tint(0.12) : driveMouse.containsMouse ? Theme.surface2 : "transparent"
                                border { width: win.selected === modelData.device ? 1 : 0; color: Theme.tint(0.4) }
                                Accessible.role: Accessible.RadioButton
                                Accessible.name: modelData.name + " drive"
                                Accessible.description: win.driveLabel(modelData)
                                Accessible.checked: win.selected === modelData.device
                                Accessible.onPressAction: win.choose(modelData)
                                MouseArea { id: driveMouse; anchors.fill: parent; hoverEnabled: true; onClicked: win.choose(modelData) }
                                Rectangle {
                                    x: 14; width: 18; height: 18; radius: 9; anchors.verticalCenter: parent.verticalCenter
                                    color: "transparent"; border { width: 1.5; color: win.selected === modelData.device ? Theme.rose : Theme.faint }
                                    Rectangle { anchors.centerIn: parent; visible: win.selected === modelData.device; width: 10; height: 10; radius: 5; color: Theme.rose }
                                }
                                Icon { x: 44; name: "usbDrive"; size: 20; color: Theme.text; anchors.verticalCenter: parent.verticalCenter }
                                Column {
                                    x: 76; width: parent.width - 200; spacing: 3; anchors.verticalCenter: parent.verticalCenter
                                    Label { width: parent.width; elide: Text.ElideRight; text: modelData.name; font.weight: Font.Medium }
                                    Label { text: Fmt.size(modelData.size) + " · " + modelData.device; color: Theme.muted; font.pointSize: Theme.pt(12) }
                                }
                                Rectangle {
                                    anchors { right: parent.right; rightMargin: 14; verticalCenter: parent.verticalCenter }
                                    width: badge.implicitWidth + 16; height: 20; radius: 7; color: Theme.tint(0.16)
                                    Label { id: badge; anchors.centerIn: parent; text: "Removable"; color: Theme.rose; font { pointSize: Theme.pt(11); weight: Font.Medium } }
                                }
                            }
                        }
                        Label {
                            visible: win.drives.length === 0
                            width: parent.width; height: 120; horizontalAlignment: Text.AlignHCenter; verticalAlignment: Text.AlignVCenter
                            wrapMode: Text.Wrap; color: Theme.muted
                            text: Imager.connected ? "Plug in a USB drive.\nOnly removable drives are shown; your system disk is never listed." : "Connecting…"
                        }
                    }
                }

                Item {
                    visible: win.page === "write"
                    width: parent.width; height: win.wide ? 40 : 90
                    Row {
                        y: 0; spacing: 8; width: parent.width - (win.wide ? 170 : 0)
                        Icon { name: "alert"; size: 18; color: Theme.rose; anchors.verticalCenter: parent.verticalCenter }
                        Label { width: parent.width - 28; wrapMode: Text.Wrap; anchors.verticalCenter: parent.verticalCenter
                            text: "Writing erases everything on the selected drive."; font.weight: Font.Medium }
                    }
                    Action {
                        anchors.right: parent.right
                        y: win.wide ? 0 : 54
                        text: "Write image…"; icon: "download"; kind: "primary"; width: win.wide ? 150 : parent.width
                        enabled: Imager.connected && !win.busy && !!win.img.path && win.sel !== null
                        onClicked: win.confirm("confirm")
                    }
                }

                // ================= VENTOY =================
                Note { visible: win.page === "write"; text: "Unmount the target in Files first. Mounted drives, active swap and storage pools are refused." }
                Label { visible: win.page === "ventoy"; width: parent.width; wrapMode: Text.Wrap; text: win.ventoy.ventoy ? "Ventoy · " + (win.sel ? win.sel.name : "") : "Set up Ventoy on a USB drive"; font { pointSize: Theme.pt(20); weight: Font.Medium } }

                Card {
                    visible: win.page === "ventoy" && !win.ventoy.ventoy
                    width: parent.width; height: vintro.implicitHeight + 28
                    Row {
                        id: vintro
                        x: 16; y: 14; width: parent.width - 32; spacing: 12
                        Icon { name: "layers"; size: 24; color: Theme.rose }
                        Column {
                            width: parent.width - 36; spacing: 6
                            Label { text: "One stick, several ISOs"; font.weight: Font.Medium }
                            Note { text: "Ventoy holds many ISOs at once and lets you pick one at boot. Add and remove them any time, without erasing again." }
                        }
                    }
                }

                // Ventoy drive picker (reuses the same drive list)
                Card {
                    visible: win.page === "ventoy"
                    width: parent.width; height: vdriveBody.implicitHeight + 24
                    Column {
                        id: vdriveBody
                        x: 10; y: 12; width: parent.width - 20; spacing: 4
                        Label { x: 6; text: "DRIVE"; color: Theme.muted; font.pointSize: Theme.pt(11) }
                        Repeater {
                            model: win.drives
                            delegate: Rectangle {
                                required property var modelData
                                width: parent.width; height: 52; radius: 10
                                color: win.selected === modelData.device ? Theme.tint(0.12) : vMouse.containsMouse ? Theme.surface2 : "transparent"
                                border { width: win.selected === modelData.device ? 1 : 0; color: Theme.tint(0.4) }
                                Accessible.role: Accessible.RadioButton; Accessible.name: modelData.name + " drive"
                                Accessible.checked: win.selected === modelData.device
                                Accessible.onPressAction: win.choose(modelData)
                                MouseArea { id: vMouse; anchors.fill: parent; hoverEnabled: true; onClicked: win.choose(modelData) }
                                Icon { x: 16; name: "usbDrive"; size: 20; color: Theme.text; anchors.verticalCenter: parent.verticalCenter }
                                Label { x: 48; width: parent.width - 60; elide: Text.ElideRight; anchors.verticalCenter: parent.verticalCenter; text: modelData.name + " · " + Fmt.size(modelData.size); font.weight: Font.Medium }
                            }
                        }
                        Label { visible: win.drives.length === 0; width: parent.width; height: 80; horizontalAlignment: Text.AlignHCenter; verticalAlignment: Text.AlignVCenter; color: Theme.muted; text: "Plug in a USB drive." }
                    }
                }

                // Ventoy: not set up yet → install
                Item {
                    visible: win.page === "ventoy" && !!win.sel && !win.ventoy.ventoy
                    width: parent.width; height: win.wide ? 56 : 110
                    Row {
                        y: 0; spacing: 8; width: parent.width - (win.wide ? 170 : 0)
                        Icon { name: "download"; size: 18; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                        Label { width: parent.width - 28; wrapMode: Text.Wrap; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter
                            text: "Ventoy is downloaded and checksum-checked the first time. Installing erases the drive once." }
                    }
                    Action {
                        anchors.right: parent.right
                        y: win.wide ? 0 : 76
                        text: "Install Ventoy…"; icon: "layers"; kind: "primary"; width: 160
                        enabled: Imager.connected && !win.busy
                        onClicked: win.confirm("confirmVentoy")
                    }
                }

                // Ventoy: set up → capacity + ISO list
                Card {
                    visible: win.page === "ventoy" && win.ventoy.ventoy
                    width: parent.width; height: 64
                    Column {
                        x: 16; y: 12; width: parent.width - 32; spacing: 8
                        Label { text: Fmt.size(win.ventoy.free) + " free of " + Fmt.size(win.ventoy.total); font.weight: Font.Medium }
                        Rectangle {
                            width: parent.width; height: 8; radius: 4; color: Theme.surface2
                            Rectangle { height: 8; radius: 4; color: Theme.muted
                                width: win.ventoy.total > 0 ? parent.width * (1 - win.ventoy.free / win.ventoy.total) : 0 }
                        }
                    }
                }
                Card {
                    visible: win.page === "ventoy" && win.ventoy.ventoy
                    width: parent.width; height: isoBody.implicitHeight + 24
                    Column {
                        id: isoBody
                        x: 16; y: 12; width: parent.width - 32; spacing: 2
                        Label { text: "ISOS ON THIS DRIVE"; color: Theme.muted; font.pointSize: Theme.pt(11); bottomPadding: 6 }
                        Repeater {
                            model: win.ventoy.isos || []
                            delegate: Item {
                                required property var modelData
                                width: parent.width; height: 48
                                Icon { x: 2; name: "disc"; size: 20; color: Theme.text; anchors.verticalCenter: parent.verticalCenter }
                                Column {
                                    x: 34; width: parent.width - 90; spacing: 3; anchors.verticalCenter: parent.verticalCenter
                                    Label { width: parent.width; elide: Text.ElideRight; text: modelData.name; font.weight: Font.Medium }
                                    Label { text: Fmt.size(modelData.size); color: Theme.muted; font.pointSize: Theme.pt(12) }
                                }
                                Action {
                                    anchors { right: parent.right; verticalCenter: parent.verticalCenter }
                                    icon: "trash"; kind: "ghost"; width: 34; height: 30
                                    Accessible.name: "Remove " + modelData.name
                                    enabled: Imager.connected && !win.busy
                                    onClicked: { win.removeName = modelData.name; win.confirm("remove"); }
                                }
                            }
                        }
                        Label { visible: (win.ventoy.isos || []).length === 0; width: parent.width; height: 60; verticalAlignment: Text.AlignVCenter; color: Theme.muted; text: "No ISOs yet. Add one below." }
                    }
                }
                Row {
                    visible: win.page === "ventoy" && win.ventoy.ventoy
                    width: parent.width; spacing: 12
                    Action { text: "Add ISO…"; icon: "plus"; kind: "primary"; width: 120; enabled: Imager.connected && !win.busy; onClicked: isoDialog.open() }
                    Action { text: "Eject"; icon: "eject"; width: 100; enabled: Imager.connected && !win.busy; onClicked: Imager.eject(win.selected) }
                }
            }
        }

        // ================= overlays =================
        Rectangle {
            anchors.fill: parent; color: "#99000000"
            visible: win.dialog !== "" || win.active || win.finished || win.failed
            MouseArea { anchors.fill: parent; onClicked: {} }

            // confirm write / ventoy
            Card {
                visible: win.dialog !== ""
                anchors.centerIn: parent; width: Math.min(460, parent.width - 40); height: confirmCol.implicitHeight + 40
                Column {
                    id: confirmCol
                    x: 20; y: 20; width: parent.width - 40; spacing: 16
                    Row { spacing: 10
                        Icon { name: "alert"; size: 24; color: Theme.rose }
                        Label { text: win.dialog === "remove" ? "Remove this ISO?" : win.dialog === "confirmVentoy" ? "Install Ventoy on this drive?" : "Write this image to the drive?"; width: parent.parent.width - 40; wrapMode: Text.Wrap; font { pointSize: Theme.pt(19); weight: Font.Medium } }
                    }
                    Label { width: parent.width; wrapMode: Text.Wrap; font.weight: Font.Medium
                        text: win.dialog === "remove" ? win.removeName : win.dialog === "confirmVentoy" ? (win.confirmed?.name || "") : (win.img.name + "  →  " + (win.confirmed?.name || "")) }
                    Note { text: win.dialog === "remove" ? "This permanently removes only this ISO from the stick. Other files are kept."
                        : "This erases everything on " + (win.confirmed?.name || "the drive") + " (" + Fmt.size(win.confirmed?.size) + " · " + (win.confirmed?.device || "") + "). This can’t be undone. You’ll be asked for your password." }
                    Note { visible: !win.confirmationValid; text: "Drive identity is unavailable or changed. Select the drive again."; color: Theme.rose }
                    Rectangle { width: parent.width; height: 1; color: Theme.surface2 }
                    Row { spacing: 8
                        Action { text: "Cancel"; icon: "x"; width: 100; onClicked: win.dialog = "" }
                        Action {
                            text: win.dialog === "remove" ? "Remove ISO" : win.dialog === "confirmVentoy" ? "Erase and install" : "Erase and write"
                            icon: win.dialog === "confirmVentoy" ? "layers" : "download"; kind: "danger"; width: 180
                            enabled: Imager.connected && !win.busy && win.confirmationValid
                            onClicked: {
                                if (win.dialog === "remove") Imager.ventoyRemove(win.confirmed.device,win.removeName);
                                else if (win.dialog === "confirmVentoy") Imager.ventoyInstall(win.confirmed.device, win.confirmed.token);
                                else Imager.write(win.confirmed.device, win.img.path,win.confirmed.token);
                                win.dialog = "";
                            }
                        }
                    }
                }
            }

            // progress
            Card {
                visible: win.active
                anchors.centerIn: parent; width: Math.min(480, parent.width - 40); height: 230
                Column {
                    x: 20; y: 20; width: parent.width - 40; spacing: 10
                    Label { text: (win.prog.phase === "authorize" ? "WAITING FOR AUTHORIZATION" : win.prog.phase === "verify" ? "VERIFYING" : win.prog.phase === "download" ? "DOWNLOADING VENTOY" : win.prog.phase === "install" ? "INSTALLING VENTOY" : win.prog.kind === "ventoy-add" ? "COPYING" : "WRITING"); color: Theme.rose; font { pointSize: Theme.pt(11); weight: Font.Medium } }
                    Label { text: win.prog.total > 0 ? Fmt.percent(win.prog.done, win.prog.total) + "%" : "…"; font { family: doto.name; pointSize: Theme.pt(40); weight: Font.Bold } }
                    Rectangle { width: parent.width; height: 8; radius: 4; color: Theme.surface2
                        Rectangle { height: 8; radius: 4; color: Theme.rose; width: win.prog.total > 0 ? parent.width * Fmt.percent(win.prog.done, win.prog.total) / 100 : 0 } }
                    Label { color: Theme.muted; font.pointSize: Theme.pt(12); width: parent.width
                        text: (win.prog.total > 0 ? Fmt.size(win.prog.done) + " of " + Fmt.size(win.prog.total) : "Working…") + (win.speed > 0 ? "  ·  " + Fmt.rate(win.speed) + "  ·  " + Fmt.eta(win.prog.done, win.prog.total, win.speed) : "") }
                    Note { text: win.prog.kind === "write" ? "Keep the drive plugged in." : "" }
                    Action { anchors.right: parent.right; text: "Cancel"; icon: "x"; kind: "danger"; width: 100; onClicked: Imager.cancel() }
                }
            }

            // done / failed
            Card {
                visible: win.finished || win.failed
                anchors.centerIn: parent; width: Math.min(480, parent.width - 40); height: doneCol.implicitHeight + 40
                Column {
                    id: doneCol
                    x: 20; y: 20; width: parent.width - 40; spacing: 12
                    Rectangle { anchors.horizontalCenter: parent.horizontalCenter; width: 56; height: 56; radius: 28; color: Theme.tint(0.16)
                        Icon { anchors.centerIn: parent; name: win.failed ? "x" : "check"; size: 30; color: Theme.rose } }
                    Label { width: parent.width; horizontalAlignment: Text.AlignHCenter; font { pointSize: Theme.pt(19); weight: Font.Medium }
                        text: win.failed ? "That didn’t finish" : win.prog.kind === "ventoy-install" ? "Ventoy installed" : win.prog.kind === "ventoy-add" ? "ISO added" : "Written and verified" }
                    Note { horizontalAlignment: Text.AlignHCenter
                        text: win.failed ? win.prog.error : win.prog.kind === "write" ? "The written bytes match the image. Bootability depends on the source image." : win.prog.kind === "ventoy-install" ? "Ventoy's written ranges were verified. Add ISOs on the Ventoy tab." : "Copied onto the stick." }
                    Rectangle {
                        visible: !win.failed && win.prog.kind === "write" && !!win.prog.sha256
                        width: parent.width; height: 42; radius: 10; color: Theme.surface2
                        Icon { x: 14; name: "hash"; size: 18; color: Theme.rose; anchors.verticalCenter: parent.verticalCenter }
                        Column { x: 42; anchors.verticalCenter: parent.verticalCenter; spacing: 2
                            Label { text: "SHA-256 matches"; font { pointSize: Theme.pt(12); weight: Font.Medium } }
                            Label { text: Fmt.shortHash(win.prog.sha256); color: Theme.muted; font { family: Theme.mono; pointSize: Theme.pt(11) } } }
                        Icon { name: "check"; size: 18; color: Theme.rose; anchors { right: parent.right; rightMargin: 14; verticalCenter: parent.verticalCenter } }
                    }
                    Row { anchors.horizontalCenter: parent.horizontalCenter; spacing: 8
                        Action { visible: !win.failed && win.prog.kind === "write"; text: "Eject drive"; icon: "eject"; width: 140; enabled: Imager.connected; onClicked: { Imager.eject(win.prog.device); win.acked = true; } }
                        Action { text: win.failed ? "Close" : "Done"; icon: win.failed ? "x" : "check"; kind: "primary"; width: 120; onClicked: win.acked = true }
                    }
                }
            }
        }
    }
}
