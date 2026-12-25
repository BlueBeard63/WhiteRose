// Isolated rendering fixture: no lock protocol, no PAM checks and no use of
// the real session's settings or credentials.
import QtQuick
import Quickshell

Window {
    id: win
    width: 640
    height: 600
    visible: true

    LockBackdrop { wallpaper: Quickshell.env("WR_TEST_WALLPAPER") }
    LockView { id: view; auth: fixture }

    QtObject {
        id: fixture
        property bool busy: false
        property string error: ""
        property bool fingerAvailable: true
        property bool fingerListening: false
        property bool fingerError: false
        property string fingerMessage: "Touch the fingerprint reader"
        property bool securityKeyAvailable: true
        property bool keyRequested: false
        property bool keyNeedsPin: false
        property string keyMessage: "Couldn't verify the security key. Try again or use your password."
        function wake() {}
    }

    function find(parent, name) {
        if (parent.objectName === name) return parent;
        for (const child of parent.children) {
            const match = find(child, name);
            if (match) return match;
        }
        return null;
    }

    function checkRows(names) {
        let bottom = 0;
        for (const name of names) {
            const row = find(view, name);
            if (!row || !row.visible || row.height <= 0) {
                console.error(name + " is missing, hidden, or empty");
                return false;
            }
            const at = row.mapToItem(view, 0, 0);
            if (at.y < bottom || at.y + row.height > view.height || at.x < 0 || at.x + row.width > view.width) {
                console.error(name + " at " + at + ", size " + row.width + "x" + row.height
                    + ", previous bottom " + bottom + ", view " + view.width + "x" + view.height);
                return false;
            }
            bottom = at.y + row.height;
        }
        return true;
    }

    function fail(message) {
        console.error("Lock rendering fixture: " + message);
        Qt.quit();
    }

    Timer {
        interval: 200
        running: true
        repeat: true
        property int step: 0
        onTriggered: {
            if (step === 0) {
                if (!win.checkRows(["lockPassword", "lockSecurityKey", "lockStatus"])
                    || view.statusMessage !== fixture.keyMessage) {
                    win.fail("key failure rows overlap, clip, or show the wrong message");
                    return;
                }
                step++;
                // Capture only the wallpaper and the test data, never a
                // real desktop or real credentials.
                win.contentItem.grabToImage(result => {
                    if (!result.saveToFile(Quickshell.env("WR_TEST_RENDER"))) {
                        win.fail("failed to save the capture");
                        return;
                    }
                    win.width = 340;
                    win.height = 380;
                    fixture.keyRequested = true;
                    fixture.keyNeedsPin = true;
                    fixture.keyMessage = "Enter your security key PIN. If the key isn't available, you can still unlock with your password.";
                    step++;
                });
            } else if (step === 2) {
                if (!win.checkRows(["lockPassword", "lockSecurityKey", "lockKeyPin", "lockStatus"])) {
                    win.fail("PIN rows overlap or clip at a small size");
                    return;
                }
                fixture.error = "Wrong password";
                step++;
            } else if (step === 3) {
                if (view.statusMessage !== fixture.error) {
                    win.fail("password failure did not take precedence");
                    return;
                }
                console.info("Lock rendering fixture passed (graphics API " + view.GraphicsInfo.api + ")");
                Qt.quit();
            }
        }
    }
}
