// The memory warning's words (MemoryView.qml), free of QML so they can be
// tested (shell/tests/run.mjs).
.pragma library

// "6.2 GB", "850 MB".
function size(bytes) {
    const gb = bytes / (1 << 30);
    if (gb >= 1) return (gb >= 10 ? Math.round(gb) : Math.round(gb * 10) / 10) + " GB";
    return Math.max(1, Math.round(bytes / (1 << 20))) + " MB";
}

// A readable name for an app id with no desktop entry: its last part,
// capitalised ("org.mozilla.firefox" → "Firefox", "code" → "Code").
function appName(id) {
    const last = String(id ?? "").split(".").pop() || "This app";
    return last.charAt(0).toUpperCase() + last.slice(1);
}

// [title, text] after the watcher closed an app by itself (memory_closed).
function closedText(w, name) {
    const a = w?.app ?? {};
    const why = a.reason === "growing" ? " and had grown steadily for 10 minutes"
        : a.reason === "half" ? ", more than half of all memory"
        : ", the most of any app";
    return ["Closed " + name + " to free memory",
        "Memory remained critically low. " + name + " was using " + size(a.bytes ?? 0) + why + ". Anything unsaved in it may be lost."];
}

// [title, text] for a memory_warning ({ level, app: { id, bytes, growing,
// reason }, available, total }); `name` is the app's name.
function warningText(w, name) {
    const a = w?.app ?? {};
    if (a.reason === "swap")
        return ["Swapping is slowing the desktop",
            "The system is actively using swap and waiting on memory or disk. WhiteRose tries bounded disposable-cache reclaim when safe. Pause heavy background jobs; full but inactive swap does not need clearing."];
    if (a.reason === "pressure")
        return ["Memory pressure is slowing the desktop",
            "No unprotected app is large enough to explain the pressure. Pause heavy background jobs or check virtual machines and containers in Task manager."];
    const used = size(a.bytes ?? 0);
    const close = "Closing it may free memory. Save your work first; Close asks the app to exit without forcing it.";
    if (a.reason === "growing" || a.growing)
        return [name + " is using " + used + " and still growing", "It has grown steadily for 10 minutes. This can be normal background work, not necessarily a memory leak. " + close];
    if (a.reason === "half")
        return [name + " is using " + used + ", more than half of memory", close];
    return ["Memory is nearly full", name + " is using the most (" + used + "). " + close];
}
