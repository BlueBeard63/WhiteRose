// What a locked screen shows: the time, who's logged in, and the password
// field. Typing anywhere goes to the field; Enter checks it. A finger on the
// reader unlocks too, when one is enrolled (Auth.qml).
import QtQuick
import Quickshell
import Quickshell.Io
import Quickshell.Widgets
import qs.settings as Settings
import "QuickSettings.js" as QS

Flickable {
    id: root
    anchors.fill: parent
    contentWidth: width
    contentHeight: Math.max(height, form.height + 32)
    boundsBehavior: Flickable.StopAtBounds
    interactive: contentHeight > height
    clip: true

    property QtObject auth: Auth
    readonly property bool compact: height < 560
    readonly property bool showFingerprint: auth.error === "" && auth.keyMessage === ""
        && auth.fingerAvailable && auth.fingerMessage !== ""
    readonly property string statusMessage: auth.error || auth.keyMessage || (showFingerprint ? auth.fingerMessage : "")
    readonly property string user: Quickshell.env("USER") ?? ""
    FileView { id: passwd; path: "/etc/passwd" }
    readonly property string name: QS.displayName(passwd.text(), user)

    SystemClock { id: clock; precision: SystemClock.Minutes }

    function showControl(item) {
        if (!interactive) return;
        const y = item.mapToItem(contentItem, 0, 0).y;
        if (y < contentY + 16) contentY = Math.max(0, y - 16);
        else if (y + item.height > contentY + height - 16)
            contentY = Math.min(contentHeight - height, y + item.height + 16 - height);
    }

    // A PIN or error can make the form taller; the clock moves with it.
    Column {
        id: form
        width: Math.min(320, Math.max(0, root.width - 32))
        x: (root.width - width) / 2
        y: (root.contentHeight - height) / 2
        spacing: root.compact ? 8 : 14

        Column {
            width: parent.width
            spacing: root.compact ? 2 : 6
            Text {
                width: parent.width
                horizontalAlignment: Text.AlignHCenter
                text: Qt.formatTime(clock.date, "HH:mm")
                color: Theme.text
                    font { family: Theme.font; pointSize: Theme.pt(root.compact ? 52 : 88); weight: Font.DemiBold }
            }
            Text {
                width: parent.width
                horizontalAlignment: Text.AlignHCenter
                wrapMode: Text.Wrap
                text: Qt.formatDate(clock.date, "dddd d MMMM")
                color: Theme.text
                font { family: Theme.font; pointSize: Theme.pt(16) }
            }
        }
        Item { width: 1; height: 18; visible: !root.compact }
        Avatar {
            anchors.horizontalCenter: parent.horizontalCenter
            width: root.compact ? 48 : 64
            height: width
            name: root.name
            initialsSize: 24
        }
        Text {
            width: parent.width
            horizontalAlignment: Text.AlignHCenter
            wrapMode: Text.Wrap
            text: root.name
            color: Theme.text
            font { family: Theme.font; pointSize: Theme.pt(15); weight: Font.Medium }
        }

        // Password pill.
            Rectangle {
                id: pill
                objectName: "lockPassword"
            anchors.horizontalCenter: parent.horizontalCenter
            width: Math.min(280, parent.width); height: 44; radius: 22
            color: Theme.surface1
            border { width: 1; color: root.auth.error !== "" ? Theme.rose : field.activeFocus ? Theme.surface2 : "transparent" }

            TextInput {
                id: field
                anchors { fill: parent; leftMargin: 20; rightMargin: 48 }
                verticalAlignment: TextInput.AlignVCenter
                echoMode: TextInput.Password
                Accessible.name: "Password"
                passwordCharacter: "•"
                color: Theme.text
                font { family: Theme.font; pointSize: Theme.pt(15); letterSpacing: 2 }
                focus: true
                enabled: !root.auth.busy
                function submit() { root.auth.tryUnlock(text); text = ""; }
                onAccepted: submit()
                onActiveFocusChanged: if (activeFocus) Qt.callLater(() => root.showControl(pill))
                onTextChanged: if (text !== "") { root.auth.error = ""; root.auth.wake() }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    visible: field.text === ""
                    text: root.auth.busy ? "Checking…" : "Password"
                    color: Theme.muted
                    font { family: Theme.font; pointSize: Theme.pt(14) }
                }
            }
            IconButton {
                anchors { right: parent.right; rightMargin: 6; verticalCenter: parent.verticalCenter }
                width: 32; height: 32; icon: "chevR"; iconSize: 15
                fill: Theme.surface2; hoverFill: Theme.rose
                iconColor: hovered ? Theme.bg : Theme.text
                label: "Submit password"
                onClicked: field.submit()
            }
            // Shake on a wrong password.
            SequentialAnimation on anchors.horizontalCenterOffset {
                id: shake
                running: false
                NumberAnimation { to: -10; duration: 50 }
                NumberAnimation { to: 10; duration: 70 }
                NumberAnimation { to: -6; duration: 60 }
                NumberAnimation { to: 0; duration: 50 }
            }
        }
        // The button vertically centers itself in its parent. Wrap it so
        // that anchor can't fight the Column that positions the rows.
            Item {
                objectName: "lockSecurityKey"
                anchors.horizontalCenter: parent.horizontalCenter
            visible: root.auth.securityKeyAvailable
            width: securityKey.width
            height: securityKey.height
            Settings.Button {
                id: securityKey
                enabled: !root.auth.busy
                text: root.auth.keyRequested ? "Use password instead" : "Use a security key"
                onClicked: {
                    if (root.auth.keyRequested) {
                        root.auth.stopSecurityKey("");
                        field.forceActiveFocus();
                    } else root.auth.startSecurityKey();
                }
            }
        }
            Rectangle {
                id: pinRow
                objectName: "lockKeyPin"
            anchors.horizontalCenter: parent.horizontalCenter
            visible: root.auth.keyNeedsPin
            width: pill.width
            height: 40
            radius: 20
            color: Theme.surface1
            border { width: 1; color: pin.activeFocus ? Theme.pearl : Theme.surface2 }
            TextInput {
                id: pin
                anchors { fill: parent; leftMargin: 16; rightMargin: 44 }
                Accessible.name: "Security key PIN"
                echoMode: TextInput.Password
                inputMethodHints: Qt.ImhHiddenText | Qt.ImhSensitiveData | Qt.ImhNoPredictiveText
                verticalAlignment: TextInput.AlignVCenter
                color: Theme.text
                font { family: Theme.font; pointSize: Theme.pt(14) }
                function submit() { root.auth.submitKeyPin(text); text = ""; }
                onAccepted: submit()
                onActiveFocusChanged: if (activeFocus) Qt.callLater(() => root.showControl(pinRow))
                Keys.onEscapePressed: { root.auth.stopSecurityKey(""); field.forceActiveFocus(); }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    visible: pin.text === ""
                    text: "Security key PIN"
                    color: Theme.muted
                    font: pin.font
                }
            }
            IconButton {
                anchors { right: parent.right; rightMargin: 5; verticalCenter: parent.verticalCenter }
                width: 30; height: 30; icon: "chevR"
                label: "Submit security key PIN"
                onClicked: pin.submit()
            }
        }
        // A password error or key prompt takes priority over fingerprint tips.
            Item {
                objectName: "lockStatus"
                anchors.horizontalCenter: parent.horizontalCenter
            width: Math.min(form.width, message.implicitWidth + (root.showFingerprint ? 21 : 0))
            height: message.implicitHeight
            visible: root.statusMessage !== ""
            Icon {
                id: fingerIcon
                anchors.verticalCenter: parent.verticalCenter
                visible: root.showFingerprint
                name: "fingerprint"; size: 15
                color: root.auth.fingerError ? Theme.rose : Theme.text
                // Breathes while the reader listens.
                SequentialAnimation on opacity {
                    running: root.showFingerprint && root.auth.fingerListening && !root.auth.fingerError
                    loops: Animation.Infinite
                    onRunningChanged: if (!running) fingerIcon.opacity = 1
                    NumberAnimation { to: 0.45; duration: 900; easing.type: Easing.InOutSine }
                    NumberAnimation { to: 1; duration: 900; easing.type: Easing.InOutSine }
                }
            }
            Text {
                id: message
                x: root.showFingerprint ? 21 : 0
                width: parent.width - x
                horizontalAlignment: Text.AlignHCenter
                wrapMode: Text.Wrap
                text: root.statusMessage
                color: root.auth.error !== "" || (root.showFingerprint && root.auth.fingerError) ? Theme.rose : Theme.text
                font { family: Theme.font; pointSize: Theme.pt(12) }
            }
        }
    }

    Connections {
        target: root.auth
        function onErrorChanged() { if (root.auth.error !== "") shake.restart() }
        function onKeyNeedsPinChanged() {
            pin.text = "";
            if (root.auth.keyNeedsPin) pin.forceActiveFocus();
            else field.forceActiveFocus();
        }
    }

    // Any click puts the cursor back in the field (and wakes the reader).
    MouseArea { anchors.fill: parent; z: -1; onClicked: { field.forceActiveFocus(); root.auth.wake() } }
    Component.onCompleted: root.auth.wake()
}
