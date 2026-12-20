import QtQuick
import Quickshell
import qs
import qs.settings
import "../../../Search.js" as Search

Column {
    id: page
    spacing: 16
    property var status: null
    property string error: ""
    readonly property var settingsWindow: Window.window
    function refresh() {
        Daemon.request({op: "security_keys"}, (value, err) => {
            status = err ? null : value;
            error = err ? "Couldn't read Security Keys status." : "";
        });
    }
    function manage(op, target, recovery) {
        if (!status?.user) return;
        const argv = ["/usr/bin/pkexec", "/usr/bin/whiterosed", "security-keys-root", op, status.user, target];
        if (recovery) argv.push(recovery);
        openTerminal(argv);
    }
    function openTerminal(argv) {
        const terminal = Daemon.setting("apps.terminal", "") || Quickshell.env("TERMINAL") || "ptyxis";
        Quickshell.execDetached(Search.terminalCommand(terminal, argv.map(Search.shellQuote).join(" ")));
    }
    Component.onCompleted: refresh()
    Connections {
        target: page.settingsWindow
        function onActiveChanged() { if (page.settingsWindow?.active) page.refresh(); }
    }

    PageHeader {
        title: "Security Keys"
        subtitle: "Preview · Use a FIDO2 key with a PIN and a deliberate touch. Your password remains available."
    }
    Card {
        SettingRow {
            title: "Setup"
            subtitle: page.error || (!page.status ? "Reading Security Keys status…" : page.status.tools
                ? "Keep your spare key somewhere separate. PINs are entered in the terminal for setup."
                : page.status.can_install ? "Install the FIDO2 authentication tools. This won't enable any sign-in options."
                : "Install pam-u2f 1.4 or later and pamtester, along with the WhiteRose PAM files.")
            Button {
                visible: page.status?.can_install === true && !page.status?.tools
                text: "Install tools…"
                onClicked: page.openTerminal(["/usr/bin/pkexec", "/usr/bin/whiterosed", "security-keys-root", "install-tools"])
            }
            Button { text: "Refresh"; onClicked: page.refresh() }
        }
    }
    Section { text: "Enrolled keys" }
    Card {
        Repeater {
            model: [{ key: "primary", label: "Primary key" }, { key: "spare", label: "Spare key" }]
            delegate: SettingRow {
                id: keyRow
                required property var modelData
                readonly property bool enrolled: page.status?.[modelData.key] === true
                title: modelData.label
                subtitle: enrolled ? "Enrolled" : "Not enrolled"
                Button {
                    visible: !keyRow.enrolled
                    enabled: page.status?.tools ?? false
                    text: "Enroll"
                    label: "Enroll " + keyRow.title.toLowerCase()
                    onClicked: page.manage("enroll", keyRow.modelData.key)
                }
                Button {
                    visible: keyRow.enrolled
                    enabled: page.status?.tools ?? false
                    text: "Verify"
                    label: "Verify " + keyRow.title.toLowerCase()
                    onClicked: page.manage("verify", keyRow.modelData.key)
                }
                Button {
                    visible: keyRow.enrolled
                    enabled: (page.status?.tools || page.status?.recovery) ?? false
                    text: "Revoke…"
                    label: "Revoke " + keyRow.title.toLowerCase()
                    kind: "danger"
                    onClicked: {
                        recovery.slot = keyRow.modelData.key;
                        recovery.open();
                    }
                }
            }
        }
    }

    Section { text: "Use a security key for" }
    Card {
        Repeater {
            model: [
                { key: "signin", label: "Sign in after boot" },
                { key: "lock", label: "Screen unlock" },
                { key: "sudo", label: "sudo" },
                { key: "polkit", label: "Graphical admin approvals" }
            ]
            delegate: SettingRow {
                id: scopeRow
                required property var modelData
                readonly property bool integrated: page.status?.integrated?.[modelData.key] === true
                readonly property bool canSetup: page.status?.can_setup?.[modelData.key] === true
                readonly property bool on: page.status?.enabled?.[modelData.key] === true
                title: modelData.label
                subtitle: !page.status ? "Checking availability…"
                    : on && integrated ? "On · Password fallback available"
                    : !integrated && !canSetup ? (on ? "Key use paused. " : "")
                        + (page.status?.setup_error?.[modelData.key] ?? "Not available. See the setup guide.")
                    : !integrated ? "Off · WhiteRose will set this up when you turn it on."
                    : page.status?.primary && page.status?.spare ? "Off" : "Enroll a primary and spare key first."
                Button {
                    enabled: scopeRow.on || ((scopeRow.integrated || scopeRow.canSetup) && page.status?.tools && page.status?.primary && page.status?.spare)
                    text: scopeRow.on ? "Turn off" : "Turn on…"
                    label: (scopeRow.on ? "Turn off " : "Turn on ") + scopeRow.title
                    onClicked: page.manage(scopeRow.on ? "disable" : "enable", scopeRow.modelData.key)
                }
            }
        }
    }
    Card {
        SettingRow {
            title: "Your other passwords"
            subtitle: "Security Keys don't unlock your keyring or encrypted disks, and don't change SSH sign-in."
        }
    }
    Dialog {
        id: recovery
        strip: true
        property string slot: ""
        title: "Revoke " + slot + " key?"
        subtitle: "Verify your other enrolled key or your account password before removing this key."
        initialFocus: cancelRevoke
        footer: [
            Button { id: cancelRevoke; text: "Cancel"; onClicked: recovery.close() },
            Button {
                visible: recovery.slot === "primary" ? page.status?.spare === true : page.status?.primary === true
                enabled: page.status?.tools ?? false
                text: "Use other key"
                onClicked: { recovery.close(); page.manage("revoke", recovery.slot, "other-key"); }
            },
            Button {
                text: "Use password"
                enabled: page.status?.recovery ?? false
                onClicked: { recovery.close(); page.manage("revoke", recovery.slot, "password"); }
            }
        ]
    }
}
