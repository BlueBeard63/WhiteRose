// A dropdown: shows the current option; click for the list. The list opens
// below, or above when there isn't room below, and always stays inside the
// window (scrolling when it's taller than that).
// options: [{ label, value, hint?, disabled? }] (or plain strings). `hint`
// is shown faintly after the label (e.g. "Unplugged"); disabled options
// can't be picked.
import QtQuick
import QtQuick.Controls
import qs

Rectangle {
    id: root
    property var options: []
    property var value
    // Its name (screen readers, tests): the row's title in a SettingRow.
    property string label: parent?.rowTitle ?? ""
    signal picked(var value)
    Accessible.role: Accessible.ComboBox
    Accessible.name: root.label || root.current
    Accessible.description: root.current
    Accessible.onPressAction: if (root.enabled) menu.open()
    activeFocusOnTab: enabled && visible
    Keys.onReturnPressed: if (enabled) menu.open()
    Keys.onSpacePressed: if (enabled) menu.open()
    Keys.onDownPressed: if (enabled) menu.open()
    Rectangle {
        anchors.fill: parent
        anchors.margins: -3
        radius: 12
        color: "transparent"
        border { width: 2; color: Theme.pearl }
        visible: root.activeFocus
    }
    readonly property var items: options.map(o => typeof o === "object" ? o : { label: String(o), value: o })
    readonly property string current: (items.find(o => o.value === value) ?? { label: "" }).label

    implicitWidth: Math.max(80, row.implicitWidth + 22)
    implicitHeight: 30
    width: implicitWidth; height: implicitHeight
    radius: 9
    anchors.verticalCenter: parent?.verticalCenter
    color: mouse.containsMouse || menu.opened ? Theme.grip : Theme.surface2
    opacity: enabled ? 1 : 0.4
    Row {
        id: row
        anchors.centerIn: parent
        spacing: 6
        Text {
            anchors.verticalCenter: parent.verticalCenter
            text: root.current
            color: Theme.text
            font { family: Theme.font; pointSize: Theme.pt(12); weight: Font.Medium }
        }
        Icon { anchors.verticalCenter: parent.verticalCenter; name: "chevDown"; size: 12; color: Theme.muted }
    }
    MouseArea {
        id: mouse
        anchors.fill: parent
        enabled: root.enabled
        hoverEnabled: true
        cursorShape: Qt.PointingHandCursor
        onClicked: menu.open()
    }
    Popup {
        id: menu
        focus: true
        property int highlighted: -1
        function step(direction) {
            for (let n = 1; n <= root.items.length; n++) {
                const i = (highlighted + direction * n + root.items.length) % root.items.length;
                if (!root.items[i].disabled) { highlighted = i; return; }
            }
        }
        function choose() {
            const item = root.items[highlighted];
            if (!item || item.disabled) return;
            close();
            if (item.value !== root.value) root.picked(item.value);
        }
        onAboutToShow: {
            highlighted = root.items.findIndex(o => o.value === root.value && !o.disabled);
            if (highlighted < 0) step(1);
        }
        onOpened: optionsFlick.forceActiveFocus()
        onClosed: root.forceActiveFocus()
        // Kept this far inside the window.
        margins: 8
        readonly property real full: list.implicitHeight + topPadding + bottomPadding
        readonly property real winH: root.Window.window ? root.Window.window.height : 10000
        readonly property real atY: opened || visible ? root.mapToItem(null, 0, 0).y : 0
        readonly property bool above: atY + root.height + 4 + full > winH - margins && atY - 4 - full >= margins
        height: Math.min(full, Math.max(80, above ? atY - 4 - margins : winH - margins - atY - root.height - 4))
        y: above ? -height - 4 : root.height + 4
        // Right edges lined up, unless that runs off the left: then left edges.
        readonly property real atX: opened || visible ? root.mapToItem(null, 0, 0).x : 0
        x: atX + root.width - width < margins ? 0 : root.width - width
        width: Math.max(root.width, list.implicitWidth + 12)
        padding: 6
        background: Rectangle { color: Theme.surface1; radius: 12; border { width: 1; color: Theme.surface2 } }
        contentItem: Flickable {
            id: optionsFlick
            focus: true
            Keys.onDownPressed: menu.step(1)
            Keys.onUpPressed: menu.step(-1)
            Keys.onReturnPressed: menu.choose()
            Keys.onEnterPressed: menu.choose()
            Keys.onSpacePressed: menu.choose()
            clip: true
            contentHeight: list.implicitHeight
            boundsBehavior: Flickable.StopAtBounds
            interactive: contentHeight > height
            Column {
                id: list
                spacing: 2
                Repeater {
                    model: root.items
                    delegate: Rectangle {
                        required property var modelData
                        required property int index
                        Accessible.role: Accessible.MenuItem
                        Accessible.name: modelData.label
                        Accessible.checkable: true
                        Accessible.checked: modelData.value === root.value
                        Accessible.onPressAction: if (!modelData.disabled) { menu.close(); if (modelData.value !== root.value) root.picked(modelData.value) }
                        width: Math.max(menu.width - 12, optText.implicitWidth + hintText.implicitWidth + 52)
                        height: 30
                        radius: 8
                        opacity: modelData.disabled ? 0.45 : 1
                        color: (optMouse.containsMouse || menu.highlighted === index) && !modelData.disabled ? Theme.surface2 : "transparent"
                        Icon {
                            anchors { left: parent.left; leftMargin: 8; verticalCenter: parent.verticalCenter }
                            visible: modelData.value === root.value
                            name: "check"; size: 12; color: Theme.rose
                        }
                        Text {
                            id: optText
                            anchors { left: parent.left; leftMargin: 28; verticalCenter: parent.verticalCenter }
                            text: modelData.label
                            color: Theme.text
                            font { family: Theme.font; pointSize: Theme.pt(12) }
                        }
                        Text {
                            id: hintText
                            anchors { left: optText.right; leftMargin: 8; verticalCenter: parent.verticalCenter }
                            text: modelData.hint ?? ""
                            color: Theme.faint
                            font { family: Theme.font; pointSize: Theme.pt(11) }
                        }
                        MouseArea {
                            id: optMouse
                            anchors.fill: parent
                            enabled: !modelData.disabled
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: { menu.close(); if (modelData.value !== root.value) root.picked(modelData.value) }
                        }
                    }
                }
            }
        }
    }
}
