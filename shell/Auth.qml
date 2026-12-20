// Unlocking the lock screen (PAM, configs in shell/pam, installed in
// /etc/pam.d). Password and fingerprint unlock remain available:
//   - the password (whiterose-lock), one try at a time, never kept. Once
//     PAM takes it, it's handed to whiterosed once to unlock the keyring
//     too (a fingerprint login leaves it locked: no password to open it);
//   - a fingerprint (whiterose-fingerprint, fprintd), listening while the
//     lock screen shows. With no reader or no enrolled finger it fails at
//     once and isn't offered. It gives up after 30 s or three misses (the
//     reader draws power while it listens); any key or click starts it again.
//   - a security key is started explicitly. Its PIN is only sent to its
//     own PAM conversation, never to the password or keyring services.
pragma Singleton
import QtQuick
import Quickshell
import Quickshell.Services.Pam

Singleton {
    id: root

    property bool busy: pam.active
    property string error: ""
    // True between a correct password and the lock going away.
    property bool unlocking: false
    property string pending: ""
    // The password PAM is checking, until it answers.
    property string checking: ""

    // ---- fingerprint ----------------------------------------------------------------------
    // Seen a reader with a finger enrolled (since the shell started).
    property bool fingerAvailable: false
    readonly property bool fingerListening: finger.active && fingerAvailable
    // What the reader says ("Place your finger…", "No match, try again").
    property string fingerMessage: ""
    property bool fingerError: false
    // The reader spoke this round (so a failure is a timeout or a miss, not
    // "no reader").
    property bool fingerHeard: false
    property bool securityKeyAvailable: false
    property string keyRevision: ""
    property int keyAttempt: 0
    property string keyAttemptRevision: ""
    property bool keyRequested: false
    readonly property bool keyNeedsPin: keyRequested && keyPam.responseRequired
    property string keyMessage: ""
    Component.onCompleted: if (ShellState.locked) refreshSecurityKey()

    function refreshSecurityKey() {
        securityKeyAvailable = false;
        keyRevision = "";
        Daemon.request({ op: "security_keys" }, (value, err) => {
            if (!err && ShellState.locked) {
                keyRevision = value?.revision ?? "";
                securityKeyAvailable = keyRevision !== "" && value?.enabled?.lock === true && value?.integrated?.lock === true;
            }
        });
    }

    function startSecurityKey() {
        if (!ShellState.locked || !securityKeyAvailable || pam.active || keyRequested || keyPam.active || unlocking) return;
        if (finger.active) finger.abort();
        error = "";
        keyMessage = "Connect an enrolled security key.";
        keyAttempt++;
        keyAttemptRevision = keyRevision;
        keyRequested = true;
        keyTimeout.restart();
        keyPam.start();
    }

    function submitKeyPin(pin) {
        if (keyNeedsPin && pin !== "") {
            keyMessage = "Touch your security key.";
            keyPam.respond(pin);
        }
    }

    function stopSecurityKey(message) {
        keyRequested = false;
        keyAttempt++;
        keyAttemptRevision = "";
        keyTimeout.stop();
        if (keyPam.active) keyPam.abort();
        keyMessage = message;
    }

    function tryUnlock(password) {
        if (pam.active || password === "") return;
        stopSecurityKey("");
        error = "";
        pending = password;
        pam.start();
    }

    // The lock screen is showing (or you touched it): listen for a finger.
    function wake() {
        if (!ShellState.locked || finger.active || keyRequested || unlocking) return;
        fingerMessage = "";
        fingerError = false;
        fingerHeard = false;
        finger.start();
    }

    function unlocked() {
        if (pam.active) pam.abort();
        if (finger.active) finger.abort();
        stopSecurityKey("");
        root.unlocking = true;
        ShellState.locked = false;
        root.unlocking = false;
    }

    function stopped(tooMany) {
        if (!fingerHeard) fingerAvailable = false;
        fingerMessage = tooMany ? "Too many tries. Use your password." : "";
        fingerError = tooMany;
    }

    Connections {
        target: ShellState
        function onLockedChanged() {
            if (ShellState.locked) {
                root.refreshSecurityKey();
                root.wake();
            } else {
                root.stopSecurityKey("");
                if (finger.active) finger.abort();
            }
        }
    }

    Timer {
        id: keyTimeout
        interval: 45000
        onTriggered: root.stopSecurityKey("Security key timed out. Try again or use your password.")
    }

    PamContext {
        id: keyPam
        config: "whiterose-security-key-lock"
        configDirectory: "/etc/pam.d"
        onResponseRequiredChanged: {
            if (responseRequired && root.keyRequested) root.keyMessage = "Enter your security key PIN.";
        }
        onCompleted: result => {
            if (!root.keyRequested || !ShellState.locked) return;
            if (result !== PamResult.Success) {
                root.stopSecurityKey("Couldn't verify the security key. Try again or use your password.");
                return;
            }
            // Account settings can change while PAM is waiting for touch.
            // Do not use a successful conversation from a retired mapping.
            root.keyMessage = "Checking security key settings…";
            const attempt = root.keyAttempt, revision = root.keyAttemptRevision;
            Daemon.request({ op: "security_keys" }, (value, err) => {
                if (!root.keyRequested || !ShellState.locked || root.keyAttempt !== attempt) return;
                if (!err && value?.enabled?.lock && value.revision === revision) root.unlocked();
                else {
                    root.stopSecurityKey("Security key settings changed. Try again or use your password.");
                    root.refreshSecurityKey();
                }
            });
        }
        onError: {
            if (root.keyRequested) root.stopSecurityKey("Security key unavailable. Use your password.");
        }
    }

    PamContext {
        id: pam
        config: "whiterose-lock"
        configDirectory: Quickshell.shellDir + "/pam"
        onResponseRequiredChanged: {
            if (!responseRequired) return;
            respond(root.pending);
            root.checking = root.pending;
            root.pending = "";
        }
        onCompleted: result => {
            const password = root.checking;
            root.pending = root.checking = "";
            if (result === PamResult.Success) {
                Daemon.request({ op: "keyring_unlock", args: { password: password } });
                root.unlocked();
            } else {
                root.error = result === PamResult.MaxTries ? "Too many tries. Wait a moment and try again." : "Wrong password";
            }
        }
        onError: err => {
            root.pending = root.checking = "";
            root.error = "Can't check the password (" + PamError.toString(err) + ")";
        }
    }

    PamContext {
        id: finger
        config: "whiterose-fingerprint"
        configDirectory: Quickshell.shellDir + "/pam"
        // pam_fprintd only talks (it never needs typing): "Place your …
        // finger on …" when it starts listening, "Failed to match" on a miss.
        onMessageChanged: {
            if (message === "") return;
            root.fingerHeard = root.fingerAvailable = true;
            if (/timed out/i.test(message)) {
                root.fingerMessage = "";
                return;
            }
            root.fingerError = messageIsError || /fail|no match|not match|try again/i.test(message);
            root.fingerMessage = root.fingerError ? "Not recognised. Try again." : "Or touch the fingerprint reader";
        }
        onResponseRequiredChanged: if (responseRequired) respond("")
        onCompleted: result => {
            if (result === PamResult.Success) {
                root.unlocked();
                return;
            }
            // No reader / nothing enrolled: not offered. Timed out or three
            // misses: stopped until you touch the screen.
            root.stopped(result === PamResult.MaxTries);
        }
        // (A timeout comes as an error too.)
        onError: () => root.stopped(false)
    }
}
