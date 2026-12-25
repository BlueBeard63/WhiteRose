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

function warningText() {
    return ["Memory pressure is critical",
        "Available memory has stayed critically low or the system is stalling while memory is low. Review running apps and background jobs in Task Manager."];
}

// Copy only system measurements, never app names, titles or file paths.
function diagnostics(status) {
    const swap = status.swap ?? {};
    const mib = bytes => Math.round((bytes ?? 0) / (1 << 20)) + " MiB";
    const reason = status.level === "critical"
        ? (status.total > 0 && status.available / status.total < 0.03 ? "very little memory available" : "low memory with sustained stalls")
        : status.level === "tight" ? (swap.stalling ? "active swapping with stalls" : "low memory or memory stalls")
        : "no memory pressure detected";
    return [
        "WhiteRose memory diagnostics",
        "Memory available: " + mib(status.available) + " of " + mib(status.total),
        "Pressure: " + status.level + " (" + reason + ")",
        "Swap used: " + mib(swap.used) + " of " + mib(swap.total),
        "Swap rates: " + mib(swap.read_rate) + "/s in, " + mib(swap.write_rate) + "/s out",
        "Cache reclaim: " + (status.swap_relief || "not attempted")
    ].join("\n");
}
