// The same real display controls in the full page and its inline module.
import QtQuick
import qs
import qs.settings
import "Displays.js" as D

Column {
    id: root
    property var current: null
    property var caps: ({})
    signal edited(var change)
    width: parent?.width ?? 0
    SettingRow {
        readonly property var nativeRes: D.resolutions(root.current?.modes).find(r => r.preferred)
        title: "Resolution"
        subtitle: !root.caps.modes ? "Follows the window size" : nativeRes ? "Native " + nativeRes.width + " × " + nativeRes.height : ""
        dimmed: !root.caps.modes
        Choice {
            enabled: root.caps.modes ?? false
            value: root.current?.mode ? root.current.mode.width + "x" + root.current.mode.height : ""
            options: (root.caps.modes ? D.resolutions(root.current?.modes) : (root.current?.mode ? [root.current.mode] : []))
                .map(r => ({ label: r.width + " × " + r.height, value: r.width + "x" + r.height }))
            onPicked: v => {
                const [w, h] = v.split("x").map(Number);
                root.edited({ mode: D.withResolution(root.current.modes, w, h, root.current.mode?.refresh ?? 60000) });
            }
        }
    }
    SettingRow {
        title: "Refresh rate"
        dimmed: !root.caps.modes
        Choice {
            enabled: root.caps.modes ?? false
            value: root.current?.mode?.refresh ?? 0
            options: (root.current?.mode ? D.refreshes(root.current.modes, root.current.mode.width, root.current.mode.height) : [])
                .map(r => ({ label: D.hzLabel(r), value: r }))
            onPicked: v => root.edited({ mode: Object.assign({}, root.current.mode, { refresh: v }) })
        }
    }
}
