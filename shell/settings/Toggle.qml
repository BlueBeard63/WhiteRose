// On/off switch (Figma: rose when on).
import QtQuick
import qs

Rectangle {
    id: root
    property bool checked: false
    // Its name for screen readers and the UI tests: the row's title if
    // it's in a SettingRow.
    property string label: parent?.rowTitle ?? ""
    signal toggled(bool on)
    Accessible.role: Accessible.CheckBox
    Accessible.name: root.label
    Accessible.checkable: true
    Accessible.checked: root.checked
    Accessible.onToggleAction: if (root.enabled) root.toggled(!root.checked)
    Accessible.onPressAction: if (root.enabled) root.toggled(!root.checked)
    activeFocusOnTab: enabled && visible
    Keys.onSpacePressed: if (enabled) toggled(!checked)
    Keys.onReturnPressed: if (enabled) toggled(!checked)
    Rectangle {
        anchors.fill: parent
        anchors.margins: -3
        radius: 12
        color: "transparent"
        border { width: 2; color: Theme.pearl }
        visible: root.activeFocus
    }
    width: 30; height: 18; radius: 9
    anchors.verticalCenter: parent?.verticalCenter
    color: checked ? Theme.rose : Theme.surface2
    opacity: enabled ? 1 : 0.4
    Behavior on color { ColorAnimation { duration: 140 } }
    Rectangle {
        width: 12; height: 12; radius: 6
        y: 3
        x: root.checked ? root.width - width - 3 : 3
        color: root.checked ? Theme.bg : Theme.muted
        Behavior on x { NumberAnimation { duration: 140; easing.type: Easing.OutCubic } }
    }
    MouseArea {
        anchors.fill: parent
        anchors.margins: -6
        enabled: root.enabled
        cursorShape: Qt.PointingHandCursor
        onClicked: root.toggled(!root.checked)
    }
}
