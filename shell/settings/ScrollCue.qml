// A persistent cue when there is more content; no indicator when it fits.
import QtQuick
import QtQuick.Controls as Controls
import qs

Controls.ScrollBar {
    policy: Controls.ScrollBar.AsNeeded
    active: true
    padding: 0
    contentItem: Rectangle {
        implicitWidth: 3
        implicitHeight: 3
        radius: 1.5
        color: Theme.secondaryText
    }
    background: Rectangle {
        implicitWidth: 3
        radius: 1.5
        color: Theme.surface2
    }
}
