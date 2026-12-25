// StatusNotifierItem/AppIndicator tray. Menus belong to the applications:
// Quit is their normal graceful exit action, never a process-name kill.
import QtQuick
import QtQuick.Controls
import Quickshell
import Quickshell.Services.SystemTray as TrayService

Flickable {
    id: root
    required property var window
    readonly property int count: TrayService.SystemTray.items.values.length
    implicitWidth: Math.min(144, icons.implicitWidth)
    implicitHeight: 20
    contentWidth: icons.implicitWidth
    contentHeight: 20
    clip: true
    flickableDirection: Flickable.HorizontalFlick
    boundsBehavior: Flickable.StopAtBounds

    Row {
        id: icons
        spacing: 2
        Repeater {
            model: TrayService.SystemTray.items
            delegate: Rectangle {
                id: button
                required property var modelData
                readonly property string name: modelData.title || modelData.tooltipTitle || modelData.id || "Background app"
                width: 22; height: 20; radius: 7
                color: mouse.containsMouse || menu.visible ? Theme.surface2 : "transparent"
                Accessible.role: Accessible.Button
                Accessible.name: button.name + " tray"
                Accessible.description: "Activate; right-click for the application's menu"
                Accessible.onPressAction: button.activate()
                function activate() {
                    if (modelData.onlyMenu) openMenu();
                    else modelData.activate();
                }
                function openMenu() {
                    if (!modelData.hasMenu) return;
                    const p = button.mapToItem(root.window.contentItem, 0, 0);
                    menu.anchor.rect = Qt.rect(p.x, p.y, button.width, button.height);
                    menu.open();
                }
                QsMenuAnchor {
                    id: menu
                    menu: button.modelData.menu
                    anchor.window: root.window
                    anchor.edges: Edges.Bottom
                    anchor.gravity: Edges.Bottom | Edges.Right
                }
                Image {
                    id: image
                    anchors.centerIn: parent
                    width: 16; height: 16
                    sourceSize: Qt.size(32, 32)
                    source: button.modelData.icon
                    fillMode: Image.PreserveAspectFit
                    asynchronous: true
                }
                Icon {
                    anchors.centerIn: parent
                    visible: image.status !== Image.Ready
                    name: "appWindow"; size: 14; color: Theme.muted
                }
                Rectangle {
                    visible: button.modelData.status === TrayService.Status.NeedsAttention
                    anchors { right: parent.right; top: parent.top }
                    width: 4; height: 4; radius: 2; color: Theme.rose
                }
                ToolTip {
                    // A hover hint must not consume the next tray click.
                    closePolicy: Popup.NoAutoClose
                    popupType: Popup.Window
                    y: button.height + 6
                    visible: mouse.containsMouse && !menu.visible
                    delay: 500
                    text: button.name
                }
                MouseArea {
                    id: mouse
                    anchors.fill: parent
                    hoverEnabled: true
                    acceptedButtons: Qt.LeftButton | Qt.RightButton | Qt.MiddleButton
                    cursorShape: Qt.PointingHandCursor
                    onClicked: event => {
                        if (event.button === Qt.RightButton) button.openMenu();
                        else if (event.button === Qt.MiddleButton) button.modelData.secondaryActivate();
                        else button.activate();
                    }
                    onWheel: event => {
                        if (event.modifiers & Qt.ShiftModifier) {
                            root.contentX = Math.max(0, Math.min(root.contentWidth - root.width, root.contentX - event.angleDelta.y / 4));
                        } else {
                            const horizontal = Math.abs(event.angleDelta.x) > Math.abs(event.angleDelta.y);
                            button.modelData.scroll(horizontal ? event.angleDelta.x : event.angleDelta.y, horizontal);
                        }
                        event.accepted = true;
                    }
                }
            }
        }
    }
}
