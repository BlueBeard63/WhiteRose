// Presentation helpers, shared by QML and the JS tests.
function size(n) {
    if (n === null || n === undefined || !Number.isFinite(n)) return "";
    if (n >= 1e9) return (n / 1e9).toFixed(n < 100e9 ? 1 : 0) + " GB";
    if (n >= 1e6) return (n / 1e6).toFixed(0) + " MB";
    if (n >= 1e3) return (n / 1e3).toFixed(0) + " KB";
    return n + " B";
}
function rate(bytesPerSec) {
    if (!bytesPerSec || bytesPerSec <= 0) return "";
    return size(bytesPerSec) + "/s";
}
function percent(done, total) {
    if (!total || total <= 0) return 0;
    return Math.max(0, Math.min(100, Math.round(done / total * 100)));
}
function eta(done, total, bytesPerSec) {
    if (!bytesPerSec || bytesPerSec <= 0 || !total || done >= total) return "";
    var s = Math.round((total - done) / bytesPerSec);
    if (s < 60) return "about " + s + "s left";
    if (s < 3600) return "about " + Math.round(s / 60) + " min left";
    return "about " + (s / 3600).toFixed(1) + " h left";
}
function shortHash(h) {
    if (!h || h.length < 16) return h || "";
    return h.slice(0, 10) + "…" + h.slice(-10);
}
