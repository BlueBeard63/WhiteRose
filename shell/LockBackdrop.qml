// Only the configured wallpaper is drawn behind the lock. Keep it visible
// even if the optional blur module or a usable graphics backend is missing.
import QtQuick

Item {
    id: root
    anchors.fill: parent
    property string wallpaper: Wallpaper.current
    readonly property bool canBlur: GraphicsInfo.api === GraphicsInfo.OpenGL || GraphicsInfo.api === GraphicsInfo.Vulkan

    WallpaperView {
        id: wallpaper
        anchors.fill: parent
        wallpaper: root.wallpaper
        fallbackWhileLoading: true
        // Capture a visible layer for the effect. With no effect, a smaller
        // decode and smooth scaling keep the wallpaper soft on their own.
        layer.enabled: effect.status === Loader.Ready
        readonly property int downsample: layer.enabled ? 2 : 16
        sourceSize: Qt.size(Math.max(1, Math.ceil(root.width / downsample)),
                            Math.max(1, Math.ceil(root.height / downsample)))
    }
    Loader {
        id: effect
        anchors.fill: parent
        active: root.canBlur
        source: "LockWallpaperBlur.qml"
        onLoaded: item.source = wallpaper
    }
    Rectangle {
        anchors.fill: parent
        color: Theme.bg
        opacity: 0.60
    }
}
