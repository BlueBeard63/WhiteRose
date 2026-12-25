// Tests for the shell's pure JS (Calc.js, Search.js, DragData.js, QuickSettings.js, Notifications.js, CalendarGrid.js, Displays.js, Keys.js, Sun.js, Wallpapers.js, Shot.js, Note.js, Agenda.js, Users.js, Updates.js, Files Format.js, Tabs.js, Reorder.js, FilesActions.js the Snapping page's Zones.js the Window rules page's Rules.js, Report.js, Memory.js, Notepad's Placeholder.js, Shortcuts.js, Gestures.js, Strip.js, the Activities page's Activities.js and .github/scripts/old-version.js). Run: node shell/tests/run.mjs
// The files are QML JS libraries; strip the `.pragma library` line and load them.
import { readFileSync } from "node:fs";
import * as fs from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

const here = dirname(fileURLToPath(import.meta.url));
// `deps`: what its `.import "…" as Name` lines bring in, by Name.
function load(file, names, deps = {}) {
    const src = readFileSync(join(here, "..", file), "utf8").replace(/^\.pragma library\s*$/m, "").replace(/^\.import .*$/gm, "");
    return new Function(...Object.keys(deps), `${src}\nreturn { ${names.join(", ")} };`)(...Object.values(deps));
}
const Calc = load("Calc.js", ["evaluate", "calculate"]);
const CalcInput = load("../apps/calculator/qml/Input.js", ["operandRange", "transform", "keys"]);
const Clocks = load("Clocks.js", ["duration", "remaining", "elapsed", "alarmTime", "alarmNext", "repeat", "offset", "zoneTime", "zoneDate", "idle", "idleInterval"]);
const Search = load("Search.js", ["score", "rankApps", "frequent", "parseRecent", "parseCommands", "matchFiles", "tildify", "matchCommands", "pushHistory", "terminalCommand", "results", "shellQuote", "rankWindows", "sectionOf"]);
const DragData = load("DragData.js", ["fileUri", "forFiles", "forEntry"]);
const QS = load("QuickSettings.js", ["uptime", "duration", "batteryLine", "nightLightUntil", "nextProfile", "profileName", "initials", "displayName"]);
const N = load("Notifications.js", ["ago", "shouldPopup", "popupTimeout", "buttons", "hasDefault", "iconKind", "themedImageName", "rememberApp"]);
const D = load("settings/modules/displays/Displays.js", ["modeString", "hzLabel", "resolutions", "refreshes", "withResolution", "logicalSize", "draftFrom", "snap", "dragTo", "resolveOverlap", "connected", "normalize", "place", "profilesFor", "profileName", "toConfig", "differs"]);
const K = load("settings/modules/keyboard/Keys.js", ["isModifier", "keyName", "combo", "normalize", "expand", "conflict", "forRange", "caps", "spoken", "setKeys", "assign", "padShortcut", "newId", "parseLayouts", "searchLayouts"]);
const Sun = load("Sun.js", ["times", "isDay", "untilChange"]);
const Note = load("Note.js", ["parse", "toggle", "withoutDone"]);
const Ag = load("Agenda.js", ["timed", "next", "when", "span", "at", "blocks"]);
const W = load("Wallpapers.js", ["builtin", "isBuiltin", "expand", "tildify", "parseList", "all", "next", "rotationText"]);
const Shot = load("Shot.js", ["fromDrag", "clampMove", "resize", "toRegion", "windowAt", "sizeLabel"]);
const U = load("settings/modules/users/Users.js", ["suggestName", "nameProblem", "passwordProblem", "lastSeen", "fingers", "fingerName", "nextFinger", "enrollText", "enrollFraction"]);
const Rep = load("Report.js", ["kinds", "areas", "pickSnapshot", "kindFor", "whereFor", "areaOptions", "titleFor", "newDraft", "fill", "snapshotLabel", "canGoOn", "crashToPrompt", "promptText"]);
const Mem = load("Memory.js", ["size", "warningText", "appName", "closedText", "diagnostics"]);
const Up = load("settings/modules/updates/Updates.js", ["ago", "day", "headline", "badge", "note", "fraction", "filterSeries", "seriesNote", "releaseFacts", "releaseAction", "newestRelease"]);
const F = load("../apps/files/qml/Format.js", ["size", "date", "kind", "click", "eta", "stemLength", "fullDate", "exactSize", "hasBit", "withBit", "sumMatch", "pathsAs", "groupName", "fileUrl"]);
const Ph = load("../apps/notepad/qml/Placeholder.js", ["text"]);
const Drops = load("../apps/files/qml/Drops.js", ["uris", "paths", "parent", "plan", "accepts"]);
const Lay = load("../apps/files/qml/Layout.js", ["adaptive", "treemap"]);
const Reorder = load("../apps/files/qml/Reorder.js", ["slot"]);
const Act = load("settings/modules/files/FilesActions.js", ["trim", "applies", "command", "quote", "menu", "toolbar"]);
const Arr = load("../apps/files/qml/Arrange.js", ["groupOf", "arrange", "rows", "step"], { F });
const Tabs = load("../apps/files/qml/Tabs.js", ["move", "slot", "afterClose", "tearOff", "insertAt", "mime", "pack", "unpack"]);
const Z = load("settings/modules/snapping/Zones.js", ["fallback", "normalize", "valid", "split", "canMerge", "merge", "lines", "moveLine", "click", "remove", "zoneAt", "draw", "add", "aspect", "monitorName", "shown", "save"]);
const R = load("settings/modules/rules/Rules.js", ["escape", "exactly", "exactApp", "isPair", "patternError", "complete", "parseLength", "lengthText", "set", "move", "remove", "name", "tiling", "position", "opens", "percent", "summary", "zoneCount", "offers"]);
const P = load("settings/modules/scratchpads/Pads.js", ["ownInstance", "complete", "newId", "make", "name", "place", "size", "summary", "set"], { R });
const Sc = load("Shortcuts.js", ["groups", "columns"], { K });
const G = load("Gestures.js", ["DEFAULT", "KINDS", "bindings", "actionOf", "set", "usable", "options", "sheet"]);
const St = load("Strip.js", ["MAX_ICONS", "shown", "cell", "cellAt", "preview", "caption"]);
const Act2 = load("settings/modules/activities/Activities.js", ["rename", "remove", "newName", "add", "subtitle"]);
const Cal = load("CalendarGrid.js", ["key", "monthGrid", "gridRange", "busyDays", "onDay", "dayLabel", "timeRange"]);
const Tk = load("../apps/tasks/Tasks.js", ["size", "rate", "percent", "name", "rows"]);
const Im = load("../apps/imager/Imager.js", ["size", "rate", "percent", "eta", "shortHash"]);
const DriveRequests = load("../apps/files/qml/DriveRequests.js", ["finish", "canOpen"]);
const TraceProtocol = load("TraceProtocol.js", ["accepts"]);

let passed = 0, failed = 0;
function test(name, fn) {
    try { fn(); passed++; } catch (e) { failed++; console.error(`FAIL ${name}\n  ${e.message}`); }
}

test("shell trace commands are bounded, sequential and code-owned", () => {
    assert.equal(TraceProtocol.accepts(1, "launcher_open", 0, false), true);
    for (const [id, action, last, busy] of [
        [0, "sync", 0, false], [33, "sync", 32, false], [1.5, "sync", 0, false],
        [1, "sync", 1, false], [3, "sync", 1, false], [2, "sync", 1, true],
        [1, "PRIVATE_REQUEST", 0, false], [1, "__proto__", 0, false]
    ]) assert.equal(TraceProtocol.accepts(id, action, last, busy), false);
    const entry = readFileSync(join(here, "..", "shell.qml"), "utf8");
    assert.match(entry, /LazyLoader\s*\{\s*active: Quickshell\.env\("WHITEROSE_SHELL_TRACE"\) === "1"\s*TraceController \{\}/);
});

test("a critical memory warning sends people to Task Manager, not to a close action", () => {
    const text = Mem.warningText({ app: { reason: "growing" } }, "Firefox");
    assert.equal(text[0], "Memory pressure is critical");
    assert.ok(text[1].includes("Task Manager"));
    assert.ok(!text.join(" ").includes("Firefox"));
});
test("memory diagnostics describe active swap without copying app details", () => {
    const text = Mem.diagnostics({ level: "tight", available: 1 << 30, total: 8 * 2 ** 30,
        swap: { used: 2 ** 30, total: 2 * 2 ** 30, stalling: true, read_rate: 1 << 20 },
        swap_relief: "io_busy", apps: [{ id: "Firefox", title: "private" }] });
    assert.ok(text.includes("Memory available: 1024 MiB of 8192 MiB"));
    assert.ok(text.includes("tight (active swapping with stalls)"));
    assert.ok(text.includes("1 MiB/s in"));
    assert.ok(!text.includes("Firefox") && !text.includes("private"));
});
test("drive mount completion only navigates its requesting pane", () => {
    const pane = { path: "/home/me" };
    const pending = { 42: { pane, path: pane.path } };
    assert.equal(DriveRequests.finish({}, { id: 42 }).request, null, "another window stays put");
    const done = DriveRequests.finish(pending, { id: 42 });
    assert.equal(done.request.pane, pane, "keeps the original pane, not the now-active tab");
    assert.deepEqual(done.pending, {});
    assert.equal(DriveRequests.canOpen(done.request), true);
    pane.path = "/home/me/Documents";
    assert.equal(DriveRequests.canOpen(done.request), false, "navigation while mounting cancels opening");
    assert.equal(DriveRequests.canOpen({ pane: null, path: "/home/me" }), false, "closed pane");
    assert.equal(DriveRequests.finish(done.pending, { id: 42 }).request, null, "duplicate completion");
});

// ---- Calc --------------------------------------------------------------
test("clock formatting keeps boundaries, hundredths and half-hour zones", () => {
    assert.equal(Clocks.duration(1), "00:01");
    assert.equal(Clocks.duration(60000), "01:00");
    assert.equal(Clocks.duration(3600000), "01:00:00");
    assert.equal(Clocks.duration(12345, true), "00:00:12.34");
    assert.equal(Clocks.remaining({running:true,deadline:1000},2000), 0);
    assert.equal(Clocks.remaining({running:false,remaining:1234},9999), 1234);
    assert.equal(Clocks.elapsed({running:true,elapsed:1000,started:2000},5000), 4000);
    assert.equal(Clocks.repeat([0,4]), "Mon, Fri");
    assert.equal(Clocks.repeat([]), "Once");
    assert.equal(Clocks.offset(19800), "5 h 30 min ahead");
    assert.equal(Clocks.offset(-3600), "1 hour behind");
    const now = Date.UTC(2026,10,26,15,26);
    assert.equal(Clocks.zoneTime(now,9*3600), "00:26");
    assert.equal(Clocks.zoneDate(now,9*3600), "Fri 27 Nov");
});
test("idle clocks prioritise alerts then earliest timer, stopwatch and alarm", () => {
    const state = { timers:[], alarms:[], alerts:[], stopwatch:{running:false} };
    assert.equal(Clocks.idle(state,0), null);
    state.alarms.push({id:"a",enabled:true,next:60000,hour:7,minute:30});
    assert.equal(Clocks.idle(state,0).view, "alarms");
    state.stopwatch = {running:true,started:0,elapsed:0};
    assert.equal(Clocks.idle(state,5000).view, "stopwatch");
    state.timers = [{name:"Later",running:true,deadline:20000},{name:"Soon",running:true,deadline:10000}];
    assert.equal(Clocks.idle(state,0).label, "Soon");
    assert.equal(Clocks.idle(state,0).extra, "+1");
    state.alerts = [{kind:"alarm",name:"Wake-up"}];
    assert.equal(Clocks.idle(state,0).alert, true);
    state.alerts[0].silenced = true;
    assert.equal(Clocks.idle(state,0).value, "Silent");
    assert.equal(Clocks.idle(state,0).view, "alarms");
    state.alerts = []; state.timers = [];
    state.stopwatch.running = false;
    state.alarms[0].enabled = false; state.alarms[0].snooze = 300000;
    assert.equal(Clocks.idle(state,0).view, "alarms");
});
test("clock presentation sleeps without viewers or while showing static state", () => {
    const state = { timers:[], alarms:[], alerts:[], stopwatch:{running:false} };
    assert.equal(Clocks.idleInterval(state, 0, 1), 0);
    state.stopwatch.running = true;
    assert.equal(Clocks.idleInterval(state, 0, 0), 0, "a hidden readout must not poll");
    assert.equal(Clocks.idleInterval(state, 0, 2), 1000, "multiple viewers share one cadence");
    state.alerts = [{kind:"alarm"}];
    assert.equal(Clocks.idleInterval(state, 0, 1), 0, "alerts are daemon-driven static labels");
    state.alerts = []; state.stopwatch.running = false;
    state.timers = [{running:false, remaining:10000, duration:20000}];
    assert.equal(Clocks.idleInterval(state, 0, 1), 0, "paused values do not tick");
    state.timers[0].running = true;
    assert.equal(Clocks.idleInterval(state, 0, 1), 1000);
});
test("visible alarm countdowns wake at their next displayed minute, not every second", () => {
    const state = { timers:[], alarms:[{enabled:true,next:125000}], alerts:[] };
    assert.equal(Clocks.idleInterval(state, 0, 1), 5000);
    assert.equal(Clocks.idleInterval(state, 5000, 1), 60000);
    assert.equal(Clocks.idleInterval(state, 125000, 1), 0, "the daemon publishes expiry");
    assert.equal(Clocks.idleInterval(state, 0, 0), 0);
});

// ---- Task manager ------------------------------------------------------
test("task manager formats counters, names apps, and filters/sorts rows", () => {
    assert.equal(Tk.size(null), "Unavailable");
    assert.equal(Tk.size(0), "0 B");
    assert.equal(Tk.size(1536), "1.5 KiB");
    assert.equal(Tk.size(1048576), "1.0 MiB");
    assert.equal(Tk.rate(undefined), "Unavailable");
    assert.equal(Tk.rate(2048), "2.0 KiB/s");
    assert.equal(Tk.percent(null), "Unavailable");
    assert.equal(Tk.percent(12.34), "12.3%");
    assert.equal(Tk.name("com.example.Demo"), "Demo");
    assert.equal(Tk.name("whiterose-tasks"), "tasks");
    assert.equal(Tk.name(""), "Unknown app");
    const apps = [
        { id: "com.a.Alpha", unit: "app-whiterose-com.a.Alpha-1-0.scope", memory: 100, cpu: 5, processes: [{ name: "alpha", pid: 11 }] },
        { id: "com.b.Beta", unit: "app-whiterose-com.b.Beta-2-0.scope", memory: 300, cpu: 1, processes: [{ name: "beta", pid: 22 }] },
        { id: "loose", unit: "pid:33", memory: 50, cpu: null, processes: [{ name: "loose", pid: 33 }] },
    ];
    // onlyApps hides out-of-scope processes; memory sorts descending.
    assert.deepEqual(Tk.rows(apps, "", "memory", true).map(a => a.id), ["com.b.Beta", "com.a.Alpha"]);
    assert.deepEqual(Tk.rows(apps, "", "cpu", true).map(a => a.id), ["com.a.Alpha", "com.b.Beta"]);
    assert.deepEqual(Tk.rows(apps, "", "name", true).map(a => a.id), ["com.a.Alpha", "com.b.Beta"]);
    // All processes include loose ones; search matches ids, process names and PIDs.
    assert.deepEqual(Tk.rows(apps, "33", "memory", false).map(a => a.id), ["loose"]);
    assert.deepEqual(Tk.rows(apps, "beta", "memory", true).map(a => a.id), ["com.b.Beta"]);
    assert.equal(Tk.rows(apps, "nothing", "memory", false).length, 0);
});

// ---- Disk imager -------------------------------------------------------
test("disk imager formats sizes, rates, percent, eta and hashes", () => {
    assert.equal(Im.size(32010928128), "32.0 GB");
    assert.equal(Im.size(5900000000), "5.9 GB");
    assert.equal(Im.size(16000000000), "16.0 GB");
    assert.equal(Im.size(0), "0 B");
    assert.equal(Im.rate(92000000), "92 MB/s");
    assert.equal(Im.rate(0), "");
    assert.equal(Im.percent(47, 100), 47);
    assert.equal(Im.percent(120, 100), 100, "clamped");
    assert.equal(Im.percent(5, 0), 0, "no total yet");
    assert.equal(Im.eta(2800000000, 5900000000, 92000000), "about 34s left");
    assert.equal(Im.eta(100, 100, 50), "", "already done");
    assert.equal(Im.shortHash("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"), "e3b0c44298…1b7852b855");
});

// ---- Calc --------------------------------------------------------------
test("arithmetic and precedence", () => {
    assert.equal(Calc.evaluate("2+3*4"), "14");
    assert.equal(Calc.evaluate("(2+3)*4"), "20");
    assert.equal(Calc.evaluate("10/4"), "2.5");
    assert.equal(Calc.evaluate("7 % 3"), "1");
    assert.equal(Calc.evaluate("2^3^2"), "512", "^ is right-associative");
    assert.equal(Calc.evaluate("-2^2"), "-4", "unary minus binds looser than ^");
    assert.equal(Calc.evaluate("3--2"), "5");
    assert.equal(Calc.evaluate("2^-1"), "0.5", "unary minus in an exponent");
    assert.equal(Calc.evaluate("-3*2"), "-6");
    assert.equal(Calc.evaluate("-(2+3)"), "-5");
    assert.equal(Calc.evaluate("+5*2"), "10");
    assert.equal(Calc.evaluate("1.5e3 + 1"), "1501");
    assert.equal(Calc.evaluate("6×7"), "42");
    assert.equal(Calc.evaluate("9÷3="), "3");
});
test("functions and constants", () => {
    assert.equal(Calc.evaluate("sqrt(16)"), "4");
    assert.equal(Calc.evaluate("2*pi"), "6.28318530718");
    assert.equal(Calc.evaluate("log(1000)"), "3");
    assert.equal(Calc.evaluate("round(2.6)+abs(-1)"), "4");
    assert.equal(Calc.evaluate("pi"), "3.14159265359", "a constant alone is a calculation");
});
test("floating point noise is trimmed", () => {
    assert.equal(Calc.evaluate("0.1+0.2"), "0.3");
});
test("not calculations", () => {
    for (const s of ["", "firefox", "12", "  42 ", "1/0", "2+", "(2+3", "2+3)", "alert(1)", "2+foo", "process.exit()", "sqrt"])
        assert.equal(Calc.evaluate(s), null, JSON.stringify(s));
});

// ---- Search ------------------------------------------------------------
test("command parsing keeps the existing blank/dot-name policy without trimming", () => {
    for (const text of ["", "\n", ".\n..\n.hidden\n", "echo\nfish\n",
        "\n.hidden\necho\n\nfish", "b\na\na\n .visible\n\tname\nécho\n工具\nx\r\n--flag\n"]) {
        assert.deepEqual(Search.parseCommands(text), text.split("\n").filter(c => c !== "" && !c.startsWith(".")));
    }
    const config = readFileSync(join(here, "..", "LauncherConfig.qml"), "utf8");
    assert.match(config, /onStreamFinished: root\.commands = Search\.parseCommands\(text\)/);
    assert.match(config, /Component\.onCompleted: scanCommands\(\)/, "keep the initial scan, including All's exact command matches");
});
test("command parsing compacts the one split array instead of allocating a filter result", () => {
    const names = ["", "alpha", ".hidden", "beta", "", "gamma", ""];
    let splits = 0;
    const text = { split(separator) {
        assert.equal(separator, "\n");
        splits++;
        return names;
    } };
    assert.equal(Search.parseCommands(text), names);
    assert.equal(splits, 1);
    assert.deepEqual(names, ["alpha", "beta", "gamma"]);
});
test("large generated command inventories match the previous parser exactly", () => {
    const names = Array.from({ length: 8192 }, (_, i) =>
        i % 13 === 0 ? "" : i % 7 === 0 ? `.hidden-${i}` : i % 5 === 0 ? `tool ${i}` : `tool-${i % 4096}`);
    const text = names.join("\n");
    assert.deepEqual(Search.parseCommands(text), names.filter(c => c !== "" && !c.startsWith(".")));
});
test("unloaded island views ignore animated geometry while selected/fading views stay centred", () => {
    const island = readFileSync(join(here, "..", "Island.qml"), "utf8");
    const view = island.slice(island.indexOf("component View: Loader {"), island.indexOf("// ---- keyboard"));
    assert.match(view, /active: selected \|\| opacity > 0/, "keep loaded until fade-out ends");
    const expression = view.match(/^\s*x:\s*(.+)$/m)?.[1];
    assert.ok(expression, "test the actual inline loader's position binding");
    const position = new Function("view", `with (view) { return (${expression}); }`);
    const unloaded = { active: false, get parent() { throw Error("inactive parent geometry read"); },
        get width() { throw Error("inactive view geometry read"); } };
    assert.equal(position(unloaded), 0);
    const visible = { active: true, parent: { width: 640 }, width: 160 };
    assert.equal(position(visible), 240);
    visible.parent.width = 730;
    visible.width = 190;
    assert.equal(position(visible), 270, "active/fading geometry stays reactive");
});
test("scientific functions and angle modes share the calculator engine", () => {
    assert.equal(Calc.calculate("sin(30)+2^3", { angle: "deg" }).result, "8.5");
    assert.equal(Calc.calculate("asin(0.5)", { angle: "deg" }).result, "30");
    assert.equal(Calc.evaluate("sin(pi/2)"), "1");
    assert.equal(Calc.evaluate("acos(1)"), "0");
    assert.equal(Calc.evaluate("sin(1e-20)"), "1e-20");
    assert.equal(Calc.evaluate("log2(8)+log10(100)"), "5");
    assert.equal(Calc.evaluate("cbrt(-27)"), "-3");
    assert.equal(Calc.evaluate("exp(ln(2))"), "2");
    assert.equal(Calc.evaluate("sinh(0)+cosh(0)+tanh(0)"), "1");
    assert.equal(Calc.evaluate("asinh(0)+acosh(1)+atanh(0)"), "0");
    assert.equal(Calc.evaluate("5!"), "120");
    assert.equal(Calc.evaluate("fact(0)"), "1");
    assert.equal(Calc.evaluate("2^3!"), "64");
    assert.equal(Calc.evaluate("-3!"), "-6");
    assert.equal(Calc.evaluate("percent(25)*80"), "20");
    assert.equal(Calc.evaluate("π*2"), Calc.evaluate("tau"));
    assert.equal(Calc.calculate("42").result, "42", "app accepts bare numbers");
    assert.equal(Calc.evaluate("42"), null, "launcher still hides bare numbers");
});
test("calculator rejects malformed syntax, domain errors and executable input", () => {
    for (const input of ["1 2+", "2pi", "2(3)", "sqrt 16", "sin()", "1..2", "constructor(1)", "toString(1)",
        "1/0", "2%0", "sqrt(-1)", "ln(-1)", "asin(2)", "(-1)!", "1.5!", "171!", "exp(10000)",
        "1e999", "Math.sin(1)", "alert(1)", "globalThis", "x=1", "1;2"]) {
        assert.equal(Calc.calculate(input).ok, false, input);
    }
    assert.equal(Calc.calculate("tan(90)", { angle: "deg" }).ok, false);
    assert.equal(Calc.calculate("(".repeat(100) + "1" + ")".repeat(100)).ok, false);
    assert.equal(Calc.calculate("1+".repeat(3000) + "1").ok, false);
    assert.equal(Calc.calculate("1+".repeat(700) + "1").ok, false);
    assert.equal(Calc.calculate("-0").result, "0");
    assert.equal(Calc.calculate("1e-20").result, "1e-20");
});
test("calculator operand buttons respect selection, parentheses and exponents", () => {
    const edit = (text, op) => CalcInput.transform(text, text.length, 0, 0, op).text;
    assert.equal(edit("12+3", "square"), "12+(3)^2");
    assert.equal(edit("12+-3", "square"), "12+(-3)^2");
    assert.equal(edit("2*1e-3", "negate"), "2*-(1e-3)");
    assert.equal(edit("2+sin(30)", "reciprocal"), "2+1/(sin(30))");
    assert.equal(edit("(2+3)", "sqrt"), "sqrt((2+3))");
    assert.equal(edit("25", "percent"), "percent(25)");
    assert.equal(edit("2+3", "clear"), "2+");
    assert.equal(edit("12+(3)^2", "clear"), "12+");
    assert.equal(edit("12+3^-2", "clear"), "12+");
    assert.equal(CalcInput.transform("12+3", 4, 0, 2, "sqrt").text, "sqrt(12)+3");
    assert.equal(CalcInput.keys(false).length, 24);
    assert.equal(CalcInput.keys(true).length, 36);
});

// ---- Search ------------------------------------------------------------
const apps = [
    { id: "org.gnome.Nautilus", name: "Files", genericName: "File Manager", keywords: ["folder", "explorer"] },
    { id: "firefox_firefox", name: "Firefox", genericName: "Web Browser", keywords: ["internet"] },
    { id: "org.gnome.Ptyxis", name: "Ptyxis", genericName: "Terminal", keywords: ["shell", "command"] },
    { id: "org.gnome.TextEditor", name: "Text Editor", genericName: "Text Editor", keywords: [] },
    { id: "spotify", name: "Spotify", genericName: "Music Player", keywords: [] },
];
test("score tiers", () => {
    assert.ok(Search.score("fire", "Firefox") > Search.score("fox", "Firefox"));
    assert.equal(Search.score("ed", "Text Editor"), 80, "word prefix");
    assert.equal(Search.score("xt", "Text Editor"), 60, "substring");
    assert.ok(Search.score("tte", "Text Editor") > 0, "subsequence");
    assert.equal(Search.score("zzz", "Firefox"), -1);
    assert.equal(Search.score("", "Firefox"), -1);
});
test("apps match by name, generic name and keywords", () => {
    assert.equal(Search.rankApps("fire", apps, {})[0].app.id, "firefox_firefox");
    assert.equal(Search.rankApps("terminal", apps, {})[0].app.id, "org.gnome.Ptyxis", "generic name");
    assert.equal(Search.rankApps("folder", apps, {})[0].app.id, "org.gnome.Nautilus", "keyword");
    assert.equal(Search.rankApps("browser", apps, {})[0].app.id, "firefox_firefox");
    assert.equal(Search.rankApps("qqq", apps, {}).length, 0);
});
test("descriptions don't produce scattered-letter matches", () => {
    // Real entries that matched "term" before the fix.
    const real = apps.concat([
        { id: "thunderbird", name: "Thunderbird Mail", genericName: "Mail Client", comment: "Send and receive mail with Thunderbird", keywords: ["Email", "Newsgroup"] },
        { id: "discord_discord", name: "Discord", genericName: "Internet Messenger", comment: "All-in-one voice and text chat for gamers that's free, secure, and works on both your desktop and phone." },
        { id: "guymager", name: "Guymager", genericName: "Imager", comment: "Forensic imager for media acquisition" },
    ]);
    const ids = Search.rankApps("term", real, {}).map(r => r.app.id);
    assert.deepEqual(ids, ["org.gnome.Ptyxis"], `only the terminal should match, got ${ids}`);
    // Scattered letters still work on the app's own name ("ttx" -> Text Editor).
    assert.equal(Search.rankApps("txed", real, {})[0]?.app.id, "org.gnome.TextEditor");
    // A description word prefix still counts, just weakly.
    assert.equal(Search.rankApps("forensic", real, {})[0]?.app.id, "guymager");
});

test("usage breaks ties toward what you launch", () => {
    // "t" prefixes Text Editor (name) and Terminal (generic); heavy use flips it.
    const plain = Search.rankApps("t", apps, {});
    const used = Search.rankApps("t", apps, { "org.gnome.Ptyxis": 50 });
    assert.equal(plain[0].app.id, "org.gnome.TextEditor");
    assert.equal(used[0].app.id, "org.gnome.Ptyxis");
});
test("frequent: pinned first, then most launched, skipping unknown ids", () => {
    const f = Search.frequent(apps, { spotify: 9, "org.gnome.TextEditor": 3 }, ["firefox_firefox", "gone.app"], 12);
    assert.deepEqual(f.map(a => a.id), ["firefox_firefox", "spotify", "org.gnome.TextEditor"]);
});
test("recent files: local only, decoded, newest first, deduped", () => {
    const xml = `
      <bookmark href="davs://host/remote.php/x.png" added="a" modified="2026-10-05T21:38:38Z" visited="v">
      <bookmark href="file:///home/u/Projects/shell.qml" added="a" modified="2026-11-09T10:00:00Z" visited="v">
      <bookmark href="file:///home/u/Pictures/top%20bar%20flows.png" added="a" modified="2026-11-09T11:00:00Z" visited="v">
      <bookmark href="file:///home/u/Projects/shell.qml" added="a" modified="2026-11-01T10:00:00Z" visited="v">
      <bookmark href="file:///home/u/R%26D.txt" added="a" modified="2026-11-08T10:00:00Z" visited="v">`;
    const r = Search.parseRecent(xml);
    assert.deepEqual(r.map(f => f.name), ["top bar flows.png", "shell.qml", "R&D.txt"]);
    assert.equal(r[0].dir, "/home/u/Pictures");
    assert.deepEqual(Search.parseRecent(""), []);
});
test("file matching and display paths", () => {
    const files = [{ name: "shell.qml" }, { name: "compositor.go" }, { name: "notes.txt" }];
    assert.equal(Search.matchFiles("comp", files)[0].file.name, "compositor.go");
    assert.equal(Search.matchFiles("xyz", files).length, 0);
    assert.equal(Search.matchFiles("term", [{ name: "01-start-here.md" }]).length, 0, "no scattered-letter file matches");
    assert.equal(Search.matchFiles("here", [{ name: "01-start-here.md" }]).length, 1);
    assert.equal(Search.tildify("/home/u/Projects", "/home/u"), "~/Projects");
    assert.equal(Search.tildify("/etc/x", "/home/u"), "/etc/x");
});

// ---- DragData --------------------------------------------------------------
test("dragged files: encoded uri list plus plain paths", () => {
    assert.equal(DragData.fileUri("/home/me/Pictures/Screenshot 2026-11-09 #1?.png"),
        "file:///home/me/Pictures/Screenshot%202026-11-09%20%231%3F.png");
    assert.equal(DragData.fileUri("/tmp/café.txt"), "file:///tmp/caf%C3%A9.txt");
    assert.deepEqual(DragData.forFiles(["/a b", "/c"]), {
        "text/uri-list": "file:///a%20b\r\nfile:///c\r\n",
        "text/plain": "/a b\n/c",
    });
    assert.equal(DragData.forFiles([]), null);
});
test("clipboard entries drag as what they are", () => {
    assert.deepEqual(DragData.forEntry({ kind: "text", available: true, text: "hi" }), { "text/plain": "hi" });
    assert.equal(DragData.forEntry({ kind: "text", available: true, text: null }), null, "too long to drag");
    assert.deepEqual(DragData.forEntry({ kind: "image", available: true, drag_path: "/run/d/Clipboard image.png" }),
        { "text/uri-list": "file:///run/d/Clipboard%20image.png\r\n", "text/plain": "/run/d/Clipboard image.png" });
    const files = [{ path: "/gone", exists: false }, { path: "/here", exists: true }];
    assert.deepEqual(DragData.forEntry({ kind: "files", available: true, files }),
        { "text/uri-list": "file:///here\r\n", "text/plain": "/here" }, "only files still on disk");
    assert.equal(DragData.forEntry({ kind: "files", available: false, files: [{ path: "/gone", exists: false }] }), null);
});

// ---- QuickSettings -----------------------------------------------------------
test("uptime and durations", () => {
    assert.equal(QS.uptime(11520.4), "Up 3h 12m");
    assert.equal(QS.uptime(420), "Up 7m");
    assert.equal(QS.uptime(2 * 86400 + 4 * 3600 + 59), "Up 2d 4h");
    assert.equal(QS.duration(15000), "4h 10m");
    assert.equal(QS.duration(2700), "45m");
    assert.equal(QS.duration(0), "");
});
test("battery footer", () => {
    assert.equal(QS.batteryLine(82, "discharging", 15000, 0), "82% · 4h 10m left");
    assert.equal(QS.batteryLine(82, "discharging", 0, 0), "82%", "UPower still estimating");
    assert.equal(QS.batteryLine(64, "charging", 0, 3900), "64% · 1h 5m to full");
    assert.equal(QS.batteryLine(64, "charging", 0, 0), "64% · Charging");
    assert.equal(QS.batteryLine(100, "full", 0, 0), "Fully charged");
});
test("night light runs until the next 07:00", () => {
    const at = (h, m) => new Date(2026, 10, 9, h, m).getTime();
    assert.equal(QS.nightLightUntil(at(21, 30)), new Date(2026, 10, 10, 7, 0).getTime());
    assert.equal(QS.nightLightUntil(at(2, 0)), new Date(2026, 10, 9, 7, 0).getTime(), "after midnight: this morning");
    assert.equal(QS.nightLightUntil(at(7, 0)), new Date(2026, 10, 10, 7, 0).getTime(), "exactly 07:00: tomorrow");
});
test("power profiles cycle and skip performance when missing", () => {
    assert.deepEqual([0, 1, 2].map(p => QS.nextProfile(p, true)), [1, 2, 0]);
    assert.deepEqual([0, 1].map(p => QS.nextProfile(p, false)), [1, 0]);
    assert.equal(QS.profileName(1), "Balanced");
});
test("user name and initials", () => {
    const passwd = "root:x:0:0:root:/root:/bin/bash\njack:x:1000:1000:Jack Morrison,,,:/home/jack:/bin/zsh\nbluebeard:x:1001:1001:,,,:/home/b:/bin/zsh";
    assert.equal(QS.displayName(passwd, "jack"), "Jack Morrison");
    assert.equal(QS.displayName(passwd, "bluebeard"), "bluebeard", "empty GECOS: login name");
    assert.equal(QS.displayName(passwd, "nobody"), "nobody");
    assert.equal(QS.initials("Jack Morrison"), "JM");
    assert.equal(QS.initials("bluebeard"), "b");
    assert.equal(QS.initials("  "), "?");
});

// ---- Notifications -----------------------------------------------------------
test("notification age", () => {
    assert.deepEqual([0, 59, 120, 3599, 3600, 86399, 86400 * 3].map(N.ago), ["now", "now", "2m", "59m", "1h", "23h", "3d"]);
});
test("popups respect the panel and Do not disturb", () => {
    assert.equal(N.shouldPopup(1, false, false), true);
    assert.equal(N.shouldPopup(1, false, true), false, "already visible in the open panel");
    assert.equal(N.shouldPopup(1, true, false), false, "Do not disturb");
    assert.equal(N.shouldPopup(0, true, false), false);
    assert.equal(N.shouldPopup(2, true, false), true, "critical gets through Do not disturb");
    assert.equal(N.shouldPopup(1, false, false, true), false, "a muted app doesn't pop up");
    assert.equal(N.shouldPopup(2, false, false, true), true, "unless it's critical");
});
test("popup timeouts", () => {
    assert.equal(N.popupTimeout(2, 5000), 0, "critical stays until dismissed");
    assert.equal(N.popupTimeout(1, -1), 5000, "server default");
    assert.equal(N.popupTimeout(1, 0), 5000, "'never expire' still leaves the screen; it stays in the panel");
    assert.equal(N.popupTimeout(1, 500), 3000, "not too short to read");
    assert.equal(N.popupTimeout(1, 120000), 30000, "not forever");
    assert.equal(N.popupTimeout(1, 8000), 8000);
    assert.equal(N.popupTimeout(1, -1, 12000), 12000, "the user's popup duration");
    assert.equal(N.popupTimeout(1, 8000, 12000), 8000, "an app's own timeout wins");
    assert.deepEqual(N.rememberApp(["Mail", "Chat"], "Chat"), ["Chat", "Mail"]);
    assert.deepEqual(N.rememberApp(["Mail"], ""), ["Mail"]);
});
test("action buttons leave out the default action", () => {
    const acts = [{ identifier: "default", text: "View" }, { identifier: "open", text: "Open" }, { identifier: "folder", text: "Show in folder" }];
    assert.deepEqual(N.buttons(acts).map(a => a.text), ["Open", "Show in folder"]);
    assert.equal(N.hasDefault(acts), true);
    assert.equal(N.hasDefault(N.buttons(acts)), false);
    assert.deepEqual(N.buttons(null), []);
});
test("theme icons hidden in image URLs", () => {
    assert.equal(N.themedImageName("image://icon/battery-caution"), "battery-caution");
    assert.equal(N.themedImageName("image://icon/folder-download?fallback=x"), "folder-download");
    assert.equal(N.themedImageName("image://qsimage/12/34"), "", "real pixel data");
    assert.equal(N.themedImageName("file:///tmp/a.png"), "");
    assert.equal(N.themedImageName(""), "");
});
test("icon strings", () => {
    assert.deepEqual(N.iconKind("/usr/share/icons/x.png"), { kind: "url", value: "file:///usr/share/icons/x.png" });
    assert.deepEqual(N.iconKind("file:///tmp/a.png"), { kind: "url", value: "file:///tmp/a.png" });
    assert.deepEqual(N.iconKind("image://qsimage/12"), { kind: "url", value: "image://qsimage/12" });
    assert.deepEqual(N.iconKind("thunderbird"), { kind: "name", value: "thunderbird" });
    assert.deepEqual(N.iconKind(""), { kind: "none", value: "" });
    assert.deepEqual(N.iconKind(undefined), { kind: "none", value: "" });
});

// ---- CalendarGrid --------------------------------------------------------------
test("month grid starts on Monday and covers six weeks", () => {
    const g = Cal.monthGrid(2026, 10, new Date(2026, 10, 9));   // November 2026
    assert.equal(g.length, 42);
    assert.equal(Cal.key(g[0].date), "2026-10-26", "Monday before the 1st (a Sunday)");
    assert.deepEqual(g.slice(0, 7).map(c => c.day), [26, 27, 28, 29, 30, 31, 1]);
    assert.equal(g[6].inMonth, true);
    assert.equal(g.filter(c => c.today).map(c => c.day)[0], 9);
    assert.equal(g[5].weekend && g[6].weekend && !g[4].weekend, true);
    assert.equal(Cal.key(g[41].date), "2026-12-06");
    assert.deepEqual(Cal.gridRange(2026, 10), { from: "2026-10-26", to: "2026-12-07" });
    const jun = Cal.monthGrid(2026, 5, new Date(2026, 0, 1));    // June 2026 starts on a Monday
    assert.equal(Cal.key(jun[0].date), "2026-06-01");
});
test("days with events, including multi-day and midnight ends", () => {
    const iso = (y, m, d, h = 0, mi = 0) => new Date(y, m, d, h, mi).toISOString();
    const events = [
        { start: iso(2026, 10, 12, 15), end: iso(2026, 10, 12, 16), all_day: false },
        { start: iso(2026, 10, 18), end: iso(2026, 10, 20), all_day: true },        // 18th and 19th
        { start: iso(2026, 10, 24, 22), end: iso(2026, 10, 25, 0), all_day: false }, // ends at midnight
    ];
    assert.deepEqual(Object.keys(Cal.busyDays(events)).sort(), ["2026-11-12", "2026-11-18", "2026-11-19", "2026-11-24"]);
    assert.equal(Cal.onDay(events, new Date(2026, 10, 19)).length, 1);
    assert.equal(Cal.onDay(events, new Date(2026, 10, 25)).length, 0);
});
test("day labels and times", () => {
    const today = new Date(2026, 10, 9, 14, 32);
    assert.equal(Cal.dayLabel(new Date(2026, 10, 9), today), "TODAY");
    assert.equal(Cal.dayLabel(new Date(2026, 10, 10), today), "TOMORROW");
    assert.equal(Cal.dayLabel(new Date(2026, 10, 8), today), "YESTERDAY");
    assert.equal(Cal.dayLabel(new Date(2026, 10, 12), today), "THU 12 NOV");
    const iso = (d, h, m = 0) => new Date(2026, 10, d, h, m).toISOString();
    const day = new Date(2026, 10, 9);
    assert.equal(Cal.timeRange({ start: iso(9, 15), end: iso(9, 16), all_day: false }, day), "15:00 – 16:00");
    assert.equal(Cal.timeRange({ start: iso(9, 18, 30), end: iso(9, 18, 30), all_day: false }, day), "18:30");
    assert.equal(Cal.timeRange({ start: iso(8, 22), end: iso(9, 2), all_day: false }, day), "until 02:00");
    assert.equal(Cal.timeRange({ start: iso(9, 0), end: iso(10, 0), all_day: true }, day), "All day");
});

// ---- Launcher results per chip ------------------------------------------------
{
    const app = (id, name, extra = {}) => ({ id, name, genericName: "", keywords: [], comment: "", ...extra });
    const apps = [app("firefox", "Firefox"), app("ptyxis", "Terminal", { genericName: "Terminal" }), app("files", "Files"), app("calc", "Calculator")];
    const files = [{ name: "notes.md", path: "/h/notes.md", dir: "/h" }, { name: "terminal-tips.txt", path: "/h/t.txt", dir: "/h" }];
    const commands = ["htop", "htpasswd", "firefox", "fish", "ls", "lsblk", "ethtool", "gp-display-html"];
    const base = { apps, files, commands, usage: { firefox: 3 }, pinned: ["files"], history: ["sudo apt update", "htop"], calcHistory: [{ expr: "2+2", result: "4" }] };
    const kinds = r => r.items.map(i => i.kind + ":" + (i.app?.id ?? i.file?.name ?? (i.cmd !== undefined ? i.cmd + (i.terminal ? "@term" : "") : i.result)));
    test("each chip has its own empty state", () => {
        const all = Search.results({ ...base, query: "", category: "all" });
        assert.deepEqual(kinds(all), ["app:files", "app:firefox", "file:notes.md", "file:terminal-tips.txt"]);
        assert.equal(all.grid, 2, "pinned then used apps form the grid");
        const a = Search.results({ ...base, query: "", category: "apps" });
        assert.deepEqual(kinds(a), ["app:calc", "app:files", "app:firefox", "app:ptyxis"], "every app, A-Z");
        assert.equal(a.grid, 4);
        assert.deepEqual(kinds(Search.results({ ...base, query: "", category: "files" })), ["file:notes.md", "file:terminal-tips.txt"]);
        assert.deepEqual(kinds(Search.results({ ...base, query: "", category: "commands" })), ["cmd:sudo apt update", "cmd:htop"], "recent commands");
        assert.deepEqual(kinds(Search.results({ ...base, query: "", category: "calculator" })), ["calc:4"]);
    });
    test("commands chip lists programs and offers a terminal", () => {
        const r = Search.results({ ...base, query: "ht", category: "commands" });
        // Run as typed (in the background or a terminal), then the programs
        // that match; a recent command already listed isn't repeated.
        assert.deepEqual(kinds(r), ["cmd:ht", "cmd:ht@term", "cmd:htop", "cmd:htpasswd", "cmd:gp-display-html"]);
        assert.deepEqual(kinds(Search.results({ ...base, query: "apt", category: "commands" })).slice(2), ["cmd:sudo apt update"], "recent commands match anywhere");
        const args = Search.results({ ...base, query: "ls -la", category: "commands" });
        assert.deepEqual(kinds(args), ["cmd:ls -la", "cmd:ls -la@term"], "no program list once arguments are typed");
        assert.deepEqual(Search.matchCommands("ht", ["ethtool", "htop", "gp-display-html", "pod2html"], 6), ["htop", "gp-display-html"], "prefixes only, not the middle of a name");
        const gt = Search.results({ ...base, query: "> htop", category: "all" });
        assert.deepEqual(kinds(gt).slice(0, 2), ["cmd:htop", "cmd:htop@term"], "> works from any chip");
    });
    test("other chips filter while typing", () => {
        assert.deepEqual(kinds(Search.results({ ...base, query: "term", category: "apps" })), ["app:ptyxis"]);
        assert.deepEqual(kinds(Search.results({ ...base, query: "term", category: "files" })), ["file:terminal-tips.txt"]);
        assert.deepEqual(kinds(Search.results({ ...base, query: "2*3", category: "calculator", calc: "6" })), ["calc:6"]);
        assert.deepEqual(kinds(Search.results({ ...base, query: "fire", category: "all" })), ["app:firefox"]);
        assert.deepEqual(kinds(Search.results({ ...base, query: "htop", category: "all" })), ["cmd:htop"], "a known program can be run from All");
    });
    test("history and terminals", () => {
        assert.deepEqual(Search.pushHistory(["a", "b", "c"], "b", 3), ["b", "a", "c"]);
        assert.deepEqual(Search.pushHistory(["a", "b", "c"], "d", 3), ["d", "a", "b"]);
        assert.deepEqual(Search.terminalCommand("ptyxis", "htop"), ["ptyxis", "--standalone", "--", "sh", "-c", 'htop; exec "${SHELL:-sh}"']);
        assert.deepEqual(Search.terminalCommand("ptyxis --standalone", "x").slice(0, 3), ["ptyxis", "--standalone", "--"]);
        assert.deepEqual(Search.terminalCommand("foot", "x").slice(0, 2), ["foot", "sh"]);
        assert.deepEqual(Search.terminalCommand("/usr/bin/alacritty", "x").slice(0, 2), ["/usr/bin/alacritty", "-e"]);
        assert.deepEqual(Search.terminalCommand("weird-term", "x").slice(0, 2), ["weird-term", "-e"]);
    });
}

// ---- Displays ------------------------------------------------------------
const laptop = {
    id: "builtin", strong: true, builtin: true, connector: "eDP-1", make: "BOE", model: "NE160QDM",
    modes: [{ width: 2560, height: 1600, refresh: 165000, preferred: true }, { width: 2560, height: 1600, refresh: 60000, preferred: false },
            { width: 1920, height: 1200, refresh: 60000, preferred: false }],
    mode: { width: 2560, height: 1600, refresh: 165000, preferred: true }, scale: 1.6, transform: "normal",
    position: [0, 0], enabled: true, vrr: false,
};
const dell = {
    id: "edid:3f9a1c2b7e44", strong: true, builtin: false, connector: "DP-5", make: "DEL", model: "DELL U2723QE",
    modes: [{ width: 2560, height: 1440, refresh: 59951, preferred: true }], mode: { width: 2560, height: 1440, refresh: 59951 },
    scale: 1, transform: "normal", position: [1600, 0], enabled: true, vrr: false,
};

test("modes: strings the daemon accepts, labels, choices", () => {
    assert.equal(D.modeString({ width: 2560, height: 1440, refresh: 165000 }), "2560x1440@165");
    assert.equal(D.modeString({ width: 1920, height: 1080, refresh: 59951 }), "1920x1080@59.951");
    assert.match(D.modeString({ width: 1920, height: 1080, refresh: 59951 }), /^([1-9][0-9]{2,4})x([1-9][0-9]{2,4})(?:@([0-9]{1,3}(?:\.[0-9]{1,3})?))?$/);
    assert.equal(D.hzLabel(165000), "165 Hz");
    assert.equal(D.hzLabel(59951), "59.95 Hz");
    assert.equal(D.hzLabel(60020), "60 Hz");
    assert.deepEqual(D.resolutions(laptop.modes).map(r => r.width), [2560, 1920]);
    assert.deepEqual(D.refreshes(laptop.modes, 2560, 1600), [165000, 60000]);
    assert.deepEqual(D.withResolution(laptop.modes, 1920, 1200, 165000), { width: 1920, height: 1200, refresh: 60000 });
});

test("logical size follows scale and rotation", () => {
    const d = D.draftFrom([laptop])[0];
    assert.deepEqual(D.logicalSize(d), { w: 1600, h: 1000 });
    assert.deepEqual(D.logicalSize(Object.assign({}, d, { transform: "90" })), { w: 1000, h: 1600 });
});

test("labels: saved, else Built-in or the model", () => {
    const draft = D.draftFrom([laptop, dell], { monitor: [{ id: dell.id, label: "Desk left" }] });
    assert.deepEqual(draft.map(d => d.label), ["Built-in", "Desk left"]);
});

// ---- Window rules (Rules.js) ---------------------------------------------
test("rules: an app id becomes an exact pattern and back", () => {
    assert.equal(R.exactly("org.gnome.Ptyxis"), "^org\\.gnome\\.Ptyxis$");
    assert.equal(R.exactApp(R.exactly("org.gnome.Ptyxis")), "org.gnome.Ptyxis");
    assert.equal(R.exactApp(R.exactly("a+b(c)")), "a+b(c)");
    assert.equal(R.exactApp("^firefox"), "", "not anchored at both ends");
    assert.equal(R.exactApp("^fire.*$"), "", "a wildcard isn't one app");
    assert.equal(R.exactApp(undefined), "");
});
test("rules: patterns the compositor can't use are refused", () => {
    assert.equal(R.patternError(""), "");
    assert.equal(R.patternError("^code(-oss)?$"), "");
    assert.notEqual(R.patternError("("), "");
    assert.notEqual(R.patternError("a(?=b)"), "", "no lookahead in Rust's regex");
    assert.notEqual(R.patternError("(?<!x)y"), "");
    assert.notEqual(R.patternError("(a)\\1"), "", "no backreferences");
    assert.equal(R.complete({ app: "a" }), true);
    assert.equal(R.complete({ title: "b", workspace: 2 }), true);
    assert.equal(R.complete({}), false, "it needs a pattern");
    assert.equal(R.complete({ app: "(" }), false);
});
test("rules: sizes and positions are pixels or percentages", () => {
    assert.equal(R.parseLength("900", 1), 900);
    assert.equal(R.parseLength(" 60 % ", 1), "60%");
    assert.equal(R.parseLength("12.5%", 1), "12.5%");
    assert.equal(R.parseLength("0", 1), null, "a size is at least 1px");
    assert.equal(R.parseLength("0", 0), 0, "a position can be 0");
    assert.equal(R.parseLength("120%", 0), null);
    assert.equal(R.parseLength("-5", 0), null);
    assert.equal(R.parseLength("1.5", 0), null, "whole pixels");
    assert.equal(R.parseLength("wide", 0), null);
    assert.equal(R.isPair([900, "60%"]), true);
    assert.equal(R.isPair({ length: 2, 0: 1, 1: 2 }), true, "a Qt list counts too");
    assert.equal(R.isPair("ab"), false);
    assert.equal(R.isPair([1]), false);
    assert.equal(R.isPair(undefined), false);
    assert.equal(R.lengthText(undefined), "");
    assert.equal(R.lengthText("60%"), "60%");
});
test("rules: editing, moving and deleting", () => {
    const rules = [{ app: "a" }, { app: "b", workspace: 2 }, { app: "c" }];
    assert.deepEqual(R.set(rules, 1, "float", true)[1], { app: "b", workspace: 2, float: true });
    assert.deepEqual(R.set(rules, 1, "workspace", null)[1], { app: "b" });
    assert.deepEqual(rules[1], { app: "b", workspace: 2 }, "not changed in place");
    assert.deepEqual(R.move(rules, 0, 1).map(r => r.app), ["b", "a", "c"]);
    assert.deepEqual(R.move(rules, 0, -1).map(r => r.app), ["a", "b", "c"], "the first stays first");
    assert.deepEqual(R.move(rules, 2, 1).map(r => r.app), ["a", "b", "c"]);
    assert.deepEqual(R.remove(rules, 1).map(r => r.app), ["a", "c"]);
});
test("rules: the header names a rule and says what it does", () => {
    assert.equal(R.name({ app: "^org\\.gnome\\.Ptyxis$" }), "org.gnome.Ptyxis");
    assert.equal(R.name({ app: "^code" }), "^code");
    assert.equal(R.name({ title: "^Picture-in-Picture$" }), "^Picture-in-Picture$");
    assert.equal(R.name({}), "New rule");
    assert.equal(
        R.summary({ app: "a", workspace: 3, float: true, size: [900, "60%"], position: "centre" }, 1),
        "1 · Workspace 3 · Floats · 900 × 60% · Centred");
    assert.equal(R.summary({ app: "a", title: "^x", float: false, position: [0, "5%"], fullscreen: true }, 2),
        "2 · Title ^x · Tiles · At 0, 5% · Full screen");
    assert.equal(R.summary({ app: "a", monitor: "edid:1", maximized: true }, 3, id => "Dell"), "3 · On Dell · Maximised");
    assert.equal(R.summary({ app: "a", activity: "every" }, 4), "4 · Every activity");
    assert.equal(R.summary({ app: "a", activity: "a1" }, 5, null, id => id === "a1" ? "Home" : ""), "5 · Home");
    assert.equal(R.summary({ app: "a", activity: "gone" }, 6, null, id => ""), "6 · Activity gone");
    assert.equal(R.summary({ app: "a" }, 4), "4 · Does nothing yet");
    assert.equal(R.summary({ app: "a", gesturesToApp: true }, 4), "4 · Gestures to app");
    assert.equal(R.summary({ app: "a", gesturesToApp: false }, 4), "4 · Desktop gestures");
    assert.deepEqual(R.set([{ app: "a", gesturesToApp: true }], 0, "gesturesToApp", false),
        [{ app: "a", gesturesToApp: false }], "an exception can restore desktop bindings");
    assert.equal(R.summary({ title: "^PiP$", opacity: [1, 0.85], onTop: true }, 6), "6 · Opacity 100% / 85% · On top");
    assert.equal(R.percent(0.849), "85%");
    assert.equal(R.summary({ app: "a", zone: 2 }, 7), "7 · Zone 2");
    assert.equal(R.zoneCount({}, {}), 2, "the default grid");
    assert.equal(R.zoneCount({ "edid:1": [[0, 0, 1, 1]] }, { "2": { "edid:1": [[0, 0, 0.25, 1], [0.25, 0, 0.25, 1], [0.5, 0, 0.5, 1]] } }), 3);
    assert.equal(R.zoneCount(undefined, undefined, 5), 5, "a rule's own zone is offered");
    assert.match(R.summary({}, 5), /^5 · Not saved/);
    assert.equal(R.tiling({}), "");
    assert.equal(R.position({ position: "center" }), "centre");
    assert.equal(R.opens({ maximized: true, fullscreen: true }), "fullscreen");
});
test("rules: open windows are offered once per app id", () => {
    const windows = [
        { app_id: "firefox", title: "Mozilla Firefox", workspace: 1 },
        { app_id: "firefox", title: "Private", workspace: 2 },
        { app_id: null, title: "no id", workspace: 1 },
        { app_id: "org.gnome.Ptyxis", title: "~", workspace: 2 },
    ];
    const offers = R.offers(windows, [{ app: R.exactly("org.gnome.Ptyxis") }]);
    assert.deepEqual(offers.map(o => [o.app, o.title, o.has]), [["firefox", "Mozilla Firefox", false], ["org.gnome.Ptyxis", "~", true]]);
    assert.deepEqual(R.offers(undefined, undefined), []);
});

test("snapping: side by side and aligned, only within reach", () => {
    const other = { x: 0, y: 0, w: 1600, h: 1000 };
    assert.deepEqual(D.snap({ x: 1612, y: 9, w: 2560, h: 1440 }, [other], 20), { x: 1600, y: 0, to: 0 });
    assert.deepEqual(D.snap({ x: 1700, y: 300, w: 2560, h: 1440 }, [other], 20), { x: 1700, y: 300, to: -1 });
    // Bottoms line up.
    assert.equal(D.snap({ x: 1600, y: -446, w: 2560, h: 1440 }, [other], 20).y, -440);
});

test("dropping never overlaps and the layout starts at 0,0", () => {
    let draft = D.draftFrom([laptop, dell]);
    draft = D.place(draft, 1, 800, 100, 20);
    const [a, b] = draft.map(d => ({ x: d.position[0], y: d.position[1], w: D.logicalSize(d).w, h: D.logicalSize(d).h }));
    assert.ok(!(a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h), JSON.stringify([a, b]));
    assert.equal(Math.min(a.x, b.x), 0);
    assert.equal(Math.min(a.y, b.y), 0);
    assert.ok(D.connected(draft));
    // Dragged far away: still placed, but no longer touching.
    const apart = D.place(D.draftFrom([laptop, dell]), 1, 5000, 3000, 20);
    assert.ok(!D.connected(apart));
});

test("toConfig keeps other monitors, writes a profile first, and round-trips", () => {
    const saved = {
        monitor: [{ id: "edid:aaaaaaaaaaaa", scale: 2 }, { id: "builtin", scale: 1.25 }],
        profile: [{ name: "Old", output: [{ id: "builtin", position: [0, 0] }] }],
    };
    let draft = D.draftFrom([laptop, dell], saved);
    draft[1].label = "Desk left";
    draft[1].vrr = true;
    draft[1].enabled = false;
    const cfg = D.toConfig(saved, draft, "");
    assert.deepEqual(cfg.monitor[0], { id: "edid:aaaaaaaaaaaa", scale: 2 }, "other monitors untouched");
    assert.deepEqual(cfg.monitor[1], { id: "builtin", mode: "2560x1600@165", scale: 1.6 });
    assert.deepEqual(cfg.monitor[2], { id: dell.id, label: "Desk left", mode: "2560x1440@59.951", vrr: "on" });
    assert.equal(cfg.profile[0].name, "Built-in + Desk left");
    assert.deepEqual(cfg.profile[0].output[1], { id: dell.id, position: [1600, 0], disabled: true });
    assert.equal(cfg.profile[1].name, "Old");
    assert.deepEqual(D.profilesFor(cfg, ["builtin", dell.id]).map(p => p.name), ["Built-in + Desk left"]);
    // Saving again under the same name replaces, not duplicates.
    const again = D.toConfig(cfg, draft, "Built-in + Desk left");
    assert.equal(again.profile.length, 2);
    // One monitor: no profile.
    assert.equal(D.toConfig({}, D.draftFrom([laptop]), "").profile.length, 0);
    assert.equal(D.profileName(draft, { profile: [{ name: "Built-in + Desk left", output: [] }] }), "Built-in + Desk left 2");
});

test("differs notices changes and only changes", () => {
    const a = D.draftFrom([laptop, dell]);
    const b = D.draftFrom([laptop, dell]);
    assert.ok(!D.differs(a, b));
    b[0].scale = 2;
    assert.ok(D.differs(a, b));
});

test("a dragged tile stays inside the card; fine moves go a quarter as far", () => {
    const eq = (a, b, m) => assert.deepEqual(a, b, m);
    eq(D.dragTo(100, 50, 40, -20, false, 500, 200), { x: 140, y: 30 }, "drag: follows the pointer");
    eq(D.dragTo(100, 50, 40, -20, true, 500, 200), { x: 110, y: 45 }, "drag: fine moves a quarter as far");
    eq(D.dragTo(100, 50, -400, 900, false, 500, 200), { x: 0, y: 200 }, "drag: can't leave the card");
    eq(D.dragTo(100, 50, 900, -400, false, 500, 200), { x: 500, y: 0 }, "drag: nor off the other sides");
    eq(D.dragTo(10, 10, 5, 5, false, -20, -20), { x: 0, y: 0 }, "drag: a tile bigger than the card stays at its corner");
});

test("a dragged bookmark lands before the first row whose middle is below the pointer", () => {
    // Three other bookmarks, 32 tall, 2 apart; the second has a folder open under it (rows 102-134).
    const others = [{ y: 0, height: 32 }, { y: 34, height: 32 }, { y: 136, height: 32 }];
    assert.equal(Reorder.slot(others, -10), 0, "above everything: first");
    assert.equal(Reorder.slot(others, 20), 1, "past the first one's middle");
    assert.equal(Reorder.slot(others, 110), 2, "over the open folder: after its bookmark");
    assert.equal(Reorder.slot(others, 400), 3, "below everything: last");
});

test("Files' menus: entries left out, separators tidied, your actions applied", () => {
    const items = [{ label: "Open" }, { label: "Quick look" }, { separator: true }, { label: "Duplicate" }, { label: "Copy path", items: [] }, { separator: true },
                   { label: "Tags", items: [] }, { label: "Move to other side" }, { separator: true }, { label: "Delete permanently…" }];
    assert.deepEqual(Act.trim(items, ["quick-look", "duplicate", "copy-path", "tags", "other-side", "delete"]).map(i => i.label ?? "—"), ["Open"]);
    assert.deepEqual(Act.trim(items, ["duplicate"]).map(i => i.label ?? "—"), ["Open", "Quick look", "—", "Copy path", "—", "Tags", "Move to other side", "—", "Delete permanently…"]);
    assert.equal(Act.trim(items, []), items);
    // Applies to: files / folders / types.
    const a = { on: "files", types: "jpg, .PNG" };
    assert.ok(Act.applies(a, [{ name: "a.jpg", dir: false }, { name: "b.png", dir: false }]));
    assert.ok(!Act.applies(a, [{ name: "a.jpg", dir: false }, { name: "c.txt", dir: false }]));
    assert.ok(!Act.applies({ on: "folders", types: "" }, [{ name: "x", dir: false }]));
    assert.ok(Act.applies({ on: "any", types: "" }, [{ name: "x", dir: true }]));
    // Commands: quoted paths in place, or on the end.
    assert.equal(Act.command("convert %f -resize 50% out.png", ["/a b/it's.jpg"], "/a b"), "convert '/a b/it'\\''s.jpg' -resize 50% out.png");
    assert.equal(Act.command("gimp", ["/x/1.png", "/x/2.png"], "/x"), "gimp '/x/1.png' '/x/2.png'");
    assert.equal(Act.command("cd %d && zip out.zip %n", ["/p/a.txt"], "/p"), "cd '/p' && zip out.zip 'a.txt'");
    // Every id is unique.
    for (const list of [Act.menu, Act.toolbar]) assert.equal(new Set(list.map(x => x.id)).size, list.length);
});

// ---- Keys (Keyboard & shortcuts) -------------------------------------------
const views = [
    { id: "launcher", keys: ["SUPER"], defaults: ["SUPER"] },
    { id: "fullscreen", keys: ["SUPER+F"], defaults: ["SUPER+F"] },
    { id: "close-window", keys: ["SUPER+Q"], defaults: ["SUPER+Q"] },
    { id: "workspace", keys: ["SUPER+1-9"], defaults: ["SUPER+1-9"] },
    { id: "custom-files", keys: ["SUPER+E"], defaults: [], command: "nautilus" },
];

test("keys: names by position and by function", () => {
    assert.equal(K.keyName(0x46, 41), "F", "letters by position");
    assert.equal(K.keyName(0x21, 10), "1", "SHIFT+1 is still 1");
    assert.equal(K.keyName(0x01000031, 0), "F2");
    assert.equal(K.keyName(0x01000072, 0), "XF86AudioRaiseVolume");
    assert.equal(K.keyName(0x01000004, 36), "RETURN");
    assert.equal(K.keyName(0x12345, 999), "", "unknown keys can't be shortcuts");
    assert.ok(K.isModifier(0x01000053) && K.isModifier(0x01000020) && !K.isModifier(0x46));
});

test("keys: combos are written one way", () => {
    assert.equal(K.combo({ logo: true, shift: true }, "S"), "SUPER+SHIFT+S");
    assert.equal(K.combo({ logo: true }, ""), "SUPER");
    assert.equal(K.normalize("shift+super+s"), "SUPER+SHIFT+S");
    assert.equal(K.normalize("ctrl+alt+BackSpace"), "CTRL+ALT+BACKSPACE");
    assert.equal(K.normalize("logo"), "SUPER");
    assert.deepEqual(K.expand("SUPER+1-9").length, 9);
    assert.equal(K.expand("SUPER+1-9")[2], "SUPER+3");
    assert.equal(K.forRange("SUPER+SHIFT+4"), "SUPER+SHIFT+1-9");
    assert.equal(K.forRange("SUPER+W"), null);
    assert.equal(K.forRange("SUPER+SHIFT+Left", "arrows"), "SUPER+SHIFT+ARROWS");
    assert.equal(K.forRange("SUPER+4", "arrows"), null);
    assert.deepEqual(K.expand("super+arrows"), ["SUPER+LEFT", "SUPER+RIGHT", "SUPER+UP", "SUPER+DOWN"]);
    assert.deepEqual(K.caps("SUPER+ARROWS"), ["SUPER", "←→↑↓"]);
    // A single arrow shortcut clashes with the range that includes it.
    assert.equal(K.conflict([{ id: "focus-direction", keys: ["SUPER+ARROWS"] }], "SUPER+Up", "x")?.id, "focus-direction");
    assert.deepEqual(K.caps("SUPER+1-9"), ["SUPER", "1–9"]);
    assert.deepEqual(K.caps("XF86AudioRaiseVolume"), ["VOL +"]);
    assert.equal(K.spoken("SUPER+SPACE"), "SUPER + SPACE");
});

test("keys: conflicts, including inside 1-9", () => {
    assert.equal(K.conflict(views, "super+f", "close-window").id, "fullscreen");
    assert.equal(K.conflict(views, "SUPER+F", "fullscreen"), null, "not with itself");
    assert.equal(K.conflict(views, "SUPER+3", "fullscreen").id, "workspace");
    assert.equal(K.conflict(views, "SUPER+SHIFT+F", "x"), null);
});

test("keys: assigning replaces, takes over, and drops back to defaults", () => {
    const st = { shortcuts: views, overrides: {}, custom: [{ id: "custom-files", name: "Files", command: "nautilus", keys: ["SUPER+E"] }] };
    // SUPER+E for fullscreen: taken from the custom shortcut.
    let r = K.assign(st, "fullscreen", "SUPER+E", false);
    assert.deepEqual(r.overrides, { fullscreen: ["SUPER+E"] });
    assert.deepEqual(r.custom[0].keys, []);
    // Close window gets SUPER+F (taken from fullscreen's default).
    r = K.assign(st, "close-window", "SUPER+F", true);
    assert.deepEqual(r.overrides, { fullscreen: [], "close-window": ["SUPER+Q", "SUPER+F"] });
    // Setting a shortcut back to its default removes the override.
    const st2 = Object.assign({}, st, { overrides: { "close-window": ["ALT+F4"] }, shortcuts: views.map(v => v.id === "close-window" ? Object.assign({}, v, { keys: ["ALT+F4"] }) : v) });
    assert.deepEqual(K.assign(st2, "close-window", "SUPER+Q", false).overrides, {});
    // A plain number key taken by the workspaces leaves the other eight.
    r = K.assign(st, "fullscreen", "SUPER+3", false);
    assert.deepEqual(r.overrides.workspace, [], "the range can't lose one key, so it's turned off");
});

test("keys: scratchpads' keys live in their pads", () => {
    const pads = [{ id: "term", name: "Terminal", command: "foot", keys: ["SUPER+GRAVE"] }];
    const withPad = views.concat([{ id: "scratchpad:term", name: "Terminal", group: "Scratchpads", keys: ["SUPER+GRAVE"], defaults: ["SUPER+GRAVE"] }]);
    const st = { shortcuts: withPad, overrides: {}, custom: [], pads };
    // Re-recorded on the Keyboard page: the pad's keys change, nothing else.
    let r = K.assign(st, "scratchpad:term", "SUPER+T", false);
    assert.deepEqual(r.pads[0].keys, ["SUPER+T"]);
    assert.deepEqual(r.overrides, {}, "not a built-in override");
    assert.deepEqual(pads[0].keys, ["SUPER+GRAVE"], "the old state is left alone");
    // A built-in taking the pad's key takes it from the pad.
    r = K.assign(st, "fullscreen", "SUPER+GRAVE", false);
    assert.deepEqual(r.pads[0].keys, []);
    assert.deepEqual(r.overrides, { fullscreen: ["SUPER+GRAVE"] });
    // The pad taking a built-in's key.
    r = K.assign(st, "scratchpad:term", "SUPER+F", false);
    assert.deepEqual(r.overrides, { fullscreen: [] });
    assert.deepEqual(r.pads[0].keys, ["SUPER+F"]);
    assert.equal(K.padShortcut("term"), "scratchpad:term");
});

test("scratchpads: new pads, own instances and summaries", () => {
    assert.equal(P.ownInstance("ghostty"), "ghostty --gtk-single-instance=false");
    assert.equal(P.ownInstance("/usr/bin/ghostty -e htop"), "/usr/bin/ghostty --gtk-single-instance=false -e htop");
    assert.equal(P.ownInstance("ghostty --gtk-single-instance=true"), "ghostty --gtk-single-instance=true", "the user's choice stays");
    assert.equal(P.ownInstance("ptyxis"), "ptyxis --standalone");
    assert.equal(P.ownInstance("  foot  "), "foot");
    assert.equal(P.ownInstance(""), "");
    const free = () => true;
    const first = P.make([], "ghostty", free);
    assert.deepEqual(first, { id: "pad-1", name: "Terminal", command: "ghostty --gtk-single-instance=false", keys: ["SUPER+GRAVE"] });
    assert.deepEqual(P.make([], "", () => false).keys, [], "a taken key isn't given");
    assert.equal(P.make([], "", free).command, "ptyxis --standalone", "the default terminal");
    const second = P.make([first], "ghostty", free);
    assert.deepEqual(second, { id: "pad-2", name: "Scratchpad 2", command: "", keys: [] });
    assert.ok(P.complete(first) && !P.complete(second));
    assert.equal(P.newId([{ id: "pad-2" }]), "pad-1");
    assert.equal(P.summary(first, K.spoken), "SUPER + ` · ghostty · Under the island · 60% × 50%");
    assert.equal(P.summary({ command: "whiterose-notepad", keys: ["SUPER+N"], size: [900, "40%"], place: "centre", hideOnBlur: true }, K.spoken),
        "SUPER + N · whiterose-notepad · Centred · 900 × 40% · Hides when it loses focus");
    assert.equal(P.name({ command: "/usr/bin/foot -e x" }), "/usr/bin/foot");
    assert.deepEqual(P.set([first], 0, { place: "centre", name: null }), [{ id: "pad-1", command: first.command, keys: first.keys, place: "centre" }]);
});

test("keys: new ids and the XKB layout list", () => {
    assert.equal(K.newId("Open Files!", []), "custom-open-files");
    assert.equal(K.newId("Open Files", [{ id: "custom-open-files" }]), "custom-open-files-2");
    const db = K.parseLayouts("! model\n  pc105           Generic 105-key PC\n\n! layout\n  gb              English (UK)\n  es              Spanish\n\n! variant\n  extd            gb: English (UK, extended, Windows)\n  nodeadkeys      es: Spanish (no dead keys)\n\n! option\n  grp             Switching\n");
    assert.deepEqual(db.layouts.map(l => l.layout), ["gb", "es"]);
    assert.deepEqual(db.variants[1], { layout: "es", variant: "nodeadkeys", name: "Spanish (no dead keys)" });
    assert.deepEqual(K.searchLayouts(db, "spanish").map(l => l.variant), ["", "nodeadkeys"]);
    assert.equal(K.searchLayouts(db, "").length, 2, "browsing shows plain layouts");
});

// ---- Sun (Auto theme) ------------------------------------------------------
const near = (a, b, mins) => Math.abs(a - b) <= mins * 60000;
test("sun: London's longest day and a winter day", () => {
    const june = Sun.times(Date.UTC(2026, 5, 21, 12), 51.5074, -0.1278);
    assert.ok(near(june.rise, Date.UTC(2026, 5, 21, 3, 43), 3), new Date(june.rise).toISOString());
    assert.ok(near(june.set, Date.UTC(2026, 5, 21, 20, 21), 3), new Date(june.set).toISOString());
    const dec = Sun.times(Date.UTC(2026, 11, 21, 12), 51.5074, -0.1278);
    assert.ok(near(dec.rise, Date.UTC(2026, 11, 21, 8, 4), 3), new Date(dec.rise).toISOString());
    assert.ok(near(dec.set, Date.UTC(2026, 11, 21, 15, 53), 3), new Date(dec.set).toISOString());
});
test("sun: day and night, poles, and no location", () => {
    assert.equal(Sun.isDay(Date.UTC(2026, 5, 21, 12), 51.5, -0.13), true);
    assert.equal(Sun.isDay(Date.UTC(2026, 5, 21, 23), 51.5, -0.13), false);
    assert.equal(Sun.times(Date.UTC(2026, 5, 21, 12), 78.2, 15.6).polar, "day", "Svalbard in June");
    assert.equal(Sun.isDay(Date.UTC(2026, 11, 21, 12), 78.2, 15.6), false, "Svalbard in December");
    const noon = new Date(2026, 10, 9, 12).getTime();
    assert.equal(Sun.isDay(noon, null, null), true);
    assert.equal(Sun.isDay(new Date(2026, 10, 9, 22).getTime(), null, null), false);
    assert.equal(Sun.untilChange(noon, null, null), 7 * 3600000 + 1000 > 6 * 3600000 ? 6 * 3600000 : 7 * 3600000 + 1000);
    const evening = new Date(2026, 10, 9, 18, 30).getTime();
    assert.equal(Sun.untilChange(evening, null, null), 30 * 60000 + 1000);
});

// ---- Wallpapers --------------------------------------------------------------
test("wallpapers: paths, listing and rotation", () => {
    assert.equal(W.expand("~/Pictures/Wallpapers", "/home/me"), "/home/me/Pictures/Wallpapers");
    assert.equal(W.expand("/srv/bg", "/home/me"), "/srv/bg");
    assert.equal(W.tildify("/home/me/Pictures/a.jpg", "/home/me"), "~/Pictures/a.jpg");
    assert.deepEqual(W.parseList("/w/b.JPG\n/w/a.png\n/w/notes.txt\n\n/w/a.png\n"), ["/w/a.png", "/w/b.JPG"]);
    assert.ok(W.isBuiltin("builtin:rose") && W.builtin("builtin:rose").name === "Rose");
    assert.equal(W.all(["/w/a.png"], ["/x/c.jpg", "/w/a.png"]).length, 4 + 2);
    assert.equal(W.next(["/w/a.png", "/w/b.png"], [], "/w/a.png"), "/w/b.png");
    assert.equal(W.next(["/w/a.png", "/w/b.png"], [], "/w/b.png"), "/w/a.png", "wraps");
    assert.equal(W.next(["/w/a.png"], [], "builtin:rose"), "/w/a.png", "from a gradient to your images");
    assert.equal(W.next([], [], "builtin:rose"), "builtin:dusk", "no images: through the gradients");
    assert.equal(W.rotationText(30), "changes every 30 min");
    assert.equal(W.rotationText(0), "");
});

// ---- Shot (screenshot tool) --------------------------------------------------
test("shot: drawing a selection, any direction, square with shift", () => {
    assert.deepEqual(Shot.fromDrag({ x: 100, y: 100 }, { x: 300, y: 250 }), { x: 100, y: 100, w: 200, h: 150 });
    assert.deepEqual(Shot.fromDrag({ x: 300, y: 250 }, { x: 100, y: 100 }), { x: 100, y: 100, w: 200, h: 150 }, "dragged up-left");
    assert.deepEqual(Shot.fromDrag({ x: 100, y: 100 }, { x: 300, y: 250 }, true), { x: 100, y: 100, w: 150, h: 150 });
    assert.deepEqual(Shot.fromDrag({ x: 300, y: 300 }, { x: 100, y: 250 }, true), { x: 250, y: 250, w: 50, h: 50 });
});
test("shot: moving stays on screen, resizing keeps the other side", () => {
    const screen = { x: 0, y: 0, w: 1440, h: 808 };
    assert.deepEqual(Shot.clampMove({ x: 1400, y: -20, w: 200, h: 100 }, screen), { x: 1240, y: 0, w: 200, h: 100 });
    const r = { x: 100, y: 100, w: 200, h: 100 };
    assert.deepEqual(Shot.resize(r, "se", 50, 20), { x: 100, y: 100, w: 250, h: 120 });
    assert.deepEqual(Shot.resize(r, "w", -30, 999), { x: 70, y: 100, w: 230, h: 100 }, "an edge only moves its own side");
    assert.deepEqual(Shot.resize(r, "e", -260, 0), { x: 40, y: 100, w: 60, h: 100 }, "dragged past the other side flips");
    assert.deepEqual(Shot.resize(r, "nw", -10, -10, true), { x: 190, y: 90, w: 110, h: 110 }, "square from a corner");
});
test("shot: regions, windows under the pointer, size label", () => {
    assert.deepEqual(Shot.toRegion({ x: 10.4, y: 20.6, w: 100.2, h: 50 }), [10, 21, 101, 50]);
    const wins = [
        { id: 2, workspace: 1, geometry: [100, 100, 400, 300] },
        { id: 1, workspace: 1, geometry: [0, 0, 1000, 800] },
        { id: 3, workspace: 2, geometry: [0, 0, 1000, 800] },
    ];
    assert.equal(Shot.windowAt(wins, 150, 150, 1).id, 2, "the topmost");
    assert.equal(Shot.windowAt(wins, 700, 700, 1).id, 1);
    assert.equal(Shot.windowAt(wins, 1200, 10, 1), null);
    assert.equal(Shot.sizeLabel({ w: 560, h: 330 }, 1.25), "700 × 413");
});

// ---- Users -------------------------------------------------------------------
test("users: suggested usernames, checks, last seen", () => {
    assert.equal(U.suggestName("Anna-Maria Smith"), "annamaria");
    assert.equal(U.suggestName("Zoë Ångström"), "zoe");
    assert.equal(U.suggestName("  "), "");
    assert.equal(U.suggestName("2pac"), "u2pac");
    assert.equal(U.nameProblem("jack", []), "");
    assert.equal(U.nameProblem("Jack", []), "Lowercase letters, digits, - and _, starting with a letter");
    assert.equal(U.nameProblem("root", []), "That name is reserved");
    assert.equal(U.nameProblem("jack", ["jack"]), "Someone already has that username");
    assert.equal(U.passwordProblem("short", "short"), "At least 8 characters");
    assert.equal(U.passwordProblem("longenough", "longenougH"), "The passwords don't match");
    assert.equal(U.passwordProblem("longenough", "longenough"), "");
    const now = new Date(2026, 10, 9, 15).getTime();
    assert.equal(U.lastSeen(0, now), "Never signed in");
    assert.equal(U.lastSeen(new Date(2026, 10, 9, 8).getTime() / 1000, now), "Signed in today");
    assert.equal(U.lastSeen(new Date(2026, 10, 8, 23).getTime() / 1000, now), "Signed in yesterday");
    assert.equal(U.lastSeen(new Date(2026, 10, 5).getTime() / 1000, now), "Signed in 4 days ago");
    assert.equal(U.lastSeen(new Date(2026, 9, 2).getTime() / 1000, now), "Signed in on 2 Oct");
    assert.equal(U.lastSeen(new Date(2025, 9, 2).getTime() / 1000, now), "Signed in on 2 Oct 2025");
});

test("releases tab", () => {
    const series = [
        { name: "0.3", releases: [
            { version: "0.3.0-alpha.3", pre: true, state: "running", published: 1794571000, changes: ["Resize floating windows from any edge"] },
            { version: "0.3.0-alpha.2", pre: true, state: "installed", published: 1794480000, changes: ["Drag and drop between X11 and Wayland apps"] }] },
        { name: "0.2", releases: [{ version: "0.2.1", pre: false, state: "available", published: 1794380000, changes: ["One command installs WhiteRose"] }] },
    ];
    assert.equal(Up.filterSeries(series, "").length, 2);
    assert.equal(Up.filterSeries(series, "0.2").map(s => s.name).join(), "0.2");
    assert.equal(Up.filterSeries(series, "v0.3").map(s => s.releases.length).join(), "2");
    assert.equal(Up.filterSeries(series, "alpha.2")[0].releases.map(r => r.version).join(), "0.3.0-alpha.2");
    assert.equal(Up.filterSeries(series, "drag")[0].releases[0].version, "0.3.0-alpha.2");
    assert.equal(Up.filterSeries(series, "nothing like it").length, 0);
    assert.equal(Up.seriesNote(series[0]), "2 releases · 0.3.0-alpha.3 running");
    assert.equal(Up.seriesNote(series[1]), "1 release");
    assert.equal(Up.releaseFacts(series[0].releases[0], 1794571000000), "alpha · 13 Nov");
    assert.equal(Up.releaseFacts(series[1].releases[0], 1794571000000), "11 Nov");
    assert.equal(Up.releaseAction({ state: "installed" }).join("|"), "|Switch to it");
    assert.equal(Up.releaseAction({ state: "available" }).join("|"), "|Install");
    assert.equal(Up.newestRelease(series), "0.3.0-alpha.3");
    assert.equal(Up.newestRelease([]), "");
});

test("updates page text", () => {
    const now = Date.UTC(2026, 10, 10, 12, 0, 0);
    const t = now / 1000;
    assert.equal(Up.ago(t - 20, now), "just now");
    assert.equal(Up.ago(t - 300, now), "5 minutes ago");
    assert.equal(Up.ago(t - 60, now), "1 minute ago");
    assert.equal(Up.ago(t - 7200, now), "2 hours ago");
    assert.equal(Up.ago(t - 86400 * 1.5, now), "yesterday");
    assert.equal(Up.ago(Date.UTC(2026, 10, 2, 12) / 1000, now), "on 2 Nov");
    assert.equal(Up.ago(Date.UTC(2025, 10, 2, 12) / 1000, now), "on 2 Nov 2025");
    assert.equal(Up.ago(0, now), "never");
    assert.equal(Up.headline({ running: "0.4.2", supported: true, checked: t - 300 }, now), "WhiteRose 0.4.2 · checked 5 minutes ago");
    assert.equal(Up.headline({ running: "", supported: false }, now), "A build being worked on");
    assert.equal(Up.headline({ running: "0.4.2", supported: true, busy: "checking" }, now), "WhiteRose 0.4.2 · checking…");
    assert.deepEqual(Up.badge({ state: "ready", pending: true }), ["Ready to apply", "ready"]);
    assert.deepEqual(Up.badge(null), ["", "plain"]);
    assert.match(Up.note({ state: "ready" }, { running: "0.4.2", launcher: true }), /session restarts/);
    assert.match(Up.note({ state: "ready" }, { running: "0.4.2", launcher: false }), /log out/i);
    assert.match(Up.note({ state: "downloaded" }, { running: "0.4.2" }), /beside 0.4.2/);
    assert.equal(Up.fraction({ progress: [25, 100] }), 0.25);
    assert.equal(Up.fraction({ progress: [0, 0] }), 0);
});

test("files: dragging out of archives", () => {
    const a = "archive:/home/me/My Trip.zip!/photos/a b.jpg";
    const u = Drops.uris([a, "/home/me/x y.txt"]);
    assert.equal(u, "archive:/home/me/My%20Trip.zip!/photos/a%20b.jpg\r\nfile:///home/me/x%20y.txt\r\n");
    assert.deepEqual(Drops.paths(u.trim().split("\r\n")), [a, "/home/me/x y.txt"]);
    // Out of an archive: always copied, never into an archive or the trash.
    assert.deepEqual(Drops.plan([a], "/home/me/Desktop", false, true, true), { kind: "copy", paths: [a] });
    assert.equal(Drops.plan([a], "trash:", false, false, false), null);
    assert.equal(Drops.plan(["/home/me/x"], "archive:/t.zip!/", false, false, false), null);
    assert.equal(Drops.accepts([a], "/tmp"), true);
    assert.equal(Drops.accepts(["/home/me/x"], "archive:/t.zip!/"), false);
});

test("files: checksums, paths as text, group names", () => {
    const sums = { md5: "900150983cd24fb0d6963f7d28e17f72", sha1: "a9993e364706816aba3e25717850c26c9cd0d89d", sha256: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" };
    assert.equal(F.sumMatch(sums, " SHA256:BA7816BF8F01CFEA414140DE5DAE2223B00361A396177A9CB410FF61F20015AD "), "SHA-256");
    assert.equal(F.sumMatch(sums, "900150983cd24fb0d6963f7d28e17f72"), "MD5");
    assert.equal(F.sumMatch(sums, "a999 3e36 4706 816a ba3e 2571 7850 c26c 9cd0 d89d"), "SHA-1");
    assert.equal(F.sumMatch(sums, "nope"), "");
    assert.equal(F.sumMatch(sums, ""), "");
    const ps = ["/home/me/My Notes/it's.md", "/tmp/a b"];
    assert.equal(F.pathsAs(ps, "plain"), "/home/me/My Notes/it's.md\n/tmp/a b");
    assert.equal(F.pathsAs(ps, "quoted"), "'/home/me/My Notes/it'\\''s.md' '/tmp/a b'");
    assert.equal(F.pathsAs(["/home/me/My Notes/ü#1.md"], "uri"), "file:///home/me/My%20Notes/%C3%BC%231.md");
    assert.equal(F.pathsAs(ps, "name"), "it's.md\na b");
    assert.equal(F.groupName(["Holiday 2024 - 01.jpg", "Holiday 2024 - 02.jpg"]), "Holiday 2024");
    assert.equal(F.groupName(["a.txt", "b.txt"]), "New folder");
    assert.equal(F.groupName(["report.pdf"]), "report");
    assert.equal(F.groupName([]), "New folder");
});

test("fingerprint names and progress", () => {
    assert.equal(U.fingerName("right-index-finger"), "Right index finger");
    assert.equal(U.fingerName("left-thumb"), "Left thumb");
    assert.equal(U.nextFinger([]), "right-index-finger");
    assert.equal(U.nextFinger(["right-index-finger"]), "left-index-finger");
    assert.equal(U.nextFinger(U.fingers), "");
    assert.equal(U.enrollText(null, "press"), "Touch the reader");
    assert.equal(U.enrollText({ state: "stage", stage: 0, stages: 16 }, "swipe"), "Swipe your finger across the reader");
    assert.match(U.enrollText({ state: "stage", stage: 3, stages: 16 }, "press"), /Lift and touch again/);
    assert.equal(U.enrollText({ state: "retry", message: "Put your finger in the middle" }, "press"), "Put your finger in the middle");
    assert.equal(U.enrollFraction({ stage: 4, stages: 16 }), 0.25);
    assert.equal(U.enrollFraction({ stage: 20, stages: 16 }), 1);
    assert.equal(U.enrollFraction(null), 0);
});

// ---- Files (Format.js) ----------------------------------------------------------
test("files: sizes, dates, kinds", () => {
    assert.equal(F.size(512), "512 B");
    assert.equal(F.size(1234), "1.2 kB");
    assert.equal(F.size(52_400_000), "52 MB");
    assert.equal(F.size(3_100_000_000), "3.1 GB");
    const now = new Date(2026, 10, 9, 15).getTime();
    assert.equal(F.date(new Date(2026, 10, 9, 8, 5).getTime(), now), "Today 08:05");
    assert.equal(F.date(new Date(2026, 10, 8, 23, 0).getTime(), now), "Yesterday 23:00");
    assert.equal(F.date(new Date(2026, 2, 4).getTime(), now), "4 Mar");
    assert.equal(F.date(new Date(2024, 2, 4).getTime(), now), "4 Mar 2024");
    assert.equal(F.kind("image/png"), "Image");
    assert.equal(F.kind("application/vnd.oasis.opendocument.text"), "Document");
    assert.equal(F.kind("inode/directory"), "Folder");
});
test("files: selection by click, ctrl and shift", () => {
    const e = ["a", "b", "c", "d", "e"].map(n => ({ path: "/" + n }));
    let s = F.click(e, {}, -1, 1, false, false);
    assert.deepEqual(Object.keys(s.selected), ["/b"]);
    s = F.click(e, s.selected, s.anchor, 3, false, true);
    assert.deepEqual(Object.keys(s.selected), ["/b", "/c", "/d"], "shift: a range from the anchor");
    s = F.click(e, s.selected, s.anchor, 2, true, false);
    assert.deepEqual(Object.keys(s.selected), ["/b", "/d"], "ctrl: toggle one");
    s = F.click(e, s.selected, s.anchor, 0, false, false);
    assert.deepEqual(Object.keys(s.selected), ["/a"], "plain: just that one");
});

test("files: time left and the part of a name renaming selects", () => {
    assert.equal(F.eta(0, 100), "");
    assert.equal(F.eta(500, 0), "", "no rate yet: nothing");
    assert.equal(F.eta(4500, 1000), "5 s left");
    assert.equal(F.eta(180_000, 1000), "3 min left");
    assert.equal(F.eta(4_800_000, 1000), "1 h 20 min left");
    assert.equal(F.stemLength("notes.txt", false), 5);
    assert.equal(F.stemLength("backup.tar.gz", false), 6);
    assert.equal(F.stemLength(".bashrc", false), 7);
    assert.equal(F.stemLength("my.folder", true), 9);
});
test("files: properties formatting and permission bits", () => {
    assert.equal(F.fullDate(new Date(2026, 10, 9, 20, 43).getTime()), "9 Nov 2026, 20:43");
    assert.equal(F.fullDate(0), "");
    assert.equal(F.exactSize(1), "1 byte");
    assert.equal(F.exactSize(6600), "6.6 kB (6,600 bytes)");
    assert.equal(F.hasBit(0o640, 0, 1), true, "owner write");
    assert.equal(F.hasBit(0o640, 1, 1), false, "group write");
    assert.equal(F.hasBit(0o640, 1, 0), true, "group read");
    assert.equal(F.withBit(0o644, 0, 2, true), 0o744, "owner run on");
    assert.equal(F.withBit(0o755, 2, 2, false), 0o754, "others run off");
    assert.equal(F.withBit(0o4755, 0, 2, false), 0o4655, "other bits kept");
});
test("files: what's dragged and what a drop does", () => {
    assert.equal(Drops.uris(["/home/me/a b#1.txt", "/x"]), "file:///home/me/a%20b%231.txt\r\nfile:///x\r\n");
    assert.deepEqual(Drops.paths(["file:///home/me/a%20b%231.txt", "https://example.com/x", "file://localhost/tmp/y/"]), ["/home/me/a b#1.txt", "/tmp/y"]);
    const a = ["/home/me/a.txt", "/home/me/photos"];
    assert.deepEqual(Drops.plan(a, "/home/me/Documents", false, false, true), { kind: "move", paths: a }, "same drive: move");
    assert.deepEqual(Drops.plan(a, "/media/usb", false, false, false), { kind: "copy", paths: a }, "other drive: copy");
    assert.equal(Drops.plan(a, "/home/me/Documents", true, false, true).kind, "copy", "Ctrl copies");
    assert.equal(Drops.plan(a, "/media/usb", false, true, false).kind, "move", "Shift moves");
    assert.deepEqual(Drops.plan(a, "/home/me/photos", false, false, true), { kind: "move", paths: ["/home/me/a.txt"] }, "not onto itself");
    assert.equal(Drops.plan(["/home/me/photos"], "/home/me/photos/2024", false, false, true), null, "not into itself");
    assert.equal(Drops.plan(a, "/home/me", false, false, true), null, "moving where it already is: nothing");
    assert.equal(Drops.plan(a, "/home/me", true, false, true).kind, "copy", "copying there: numbered copies");
    assert.deepEqual(Drops.plan(a, "trash:", false, false, false), { kind: "trash", paths: a });
    assert.equal(Drops.accepts(["/home/me/photos"], "/home/me/photos"), false);
    assert.equal(Drops.accepts([], "/x"), false);
});
test("files: a view to suit the folder", () => {
    const f = (name, mime) => ({ name, mime, dir: false });
    const photos = ["a", "b", "c", "d"].map(n => f(n + ".jpg", "image/jpeg")).concat([f("notes.txt", "text/plain")]);
    assert.equal(Lay.adaptive(photos, "list"), "grid", "pictures: thumbnails");
    assert.equal(Lay.adaptive(photos.slice(0, 2), "list"), "list", "too few to say");
    assert.equal(Lay.adaptive([{ name: ".git", dir: true, mime: "inode/directory" }, f("x.png", "image/png")], "grid"), "list", "a repository");
    assert.equal(Lay.adaptive([f("Cargo.toml", "application/toml")], "cards"), "list");
    assert.equal(Lay.adaptive([f("a.pdf", "application/pdf"), f("b.odt", "x")], "cards"), "cards", "else what it was");
});
test("files: disk usage map", () => {
    const items = [{ value: 6 }, { value: 6 }, { value: 4 }, { value: 3 }, { value: 2 }, { value: 2 }, { value: 1 }, { value: 0 }];
    const r = Lay.treemap(items, 0, 0, 600, 400);
    assert.equal(r.length, 7, "nothing for empty ones");
    const area = r.reduce((a, b) => a + b.w * b.h, 0);
    assert.ok(Math.abs(area - 240000) < 1, "fills the space");
    for (const b of r) {
        assert.ok(b.x >= -1e-6 && b.y >= -1e-6 && b.x + b.w <= 600 + 1e-6 && b.y + b.h <= 400 + 1e-6, "inside");
        assert.ok(Math.abs(b.w * b.h - b.item.value * 10000) < 1, "area for size");
    }
    // No overlaps.
    for (let i = 0; i < r.length; i++) for (let j = i + 1; j < r.length; j++) {
        const a = r[i], b = r[j];
        const ox = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x), oy = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
        assert.ok(ox <= 1e-6 || oy <= 1e-6, "overlap " + i + " " + j);
    }
    assert.deepEqual(Lay.treemap([], 0, 0, 10, 10), []);
});
test("files: grouping", () => {
    const now = new Date(2026, 10, 9, 15).getTime();
    const day = 86400000;
    const f = (name, extra) => Object.assign({ name, dir: false, mime: "text/plain", size: 10, modified: now }, extra);
    const items = [
        f("old.txt", { modified: new Date(2023, 4, 1).getTime() }),
        f("today.txt"),
        f("Photos", { dir: true, mime: "inode/directory", modified: now - day }),
        f("pic.png", { mime: "image/png", modified: new Date(2026, 1, 3).getTime() }),
    ];
    const by = (k, d) => Arr.arrange(items, k, d, now).map(e => e.group + ":" + e.name);
    assert.deepEqual(by("modified"), ["Today:today.txt", "Yesterday:Photos", "Earlier this year:pic.png", "2023:old.txt"]);
    assert.deepEqual(by("modified", true), ["2023:old.txt", "Earlier this year:pic.png", "Yesterday:Photos", "Today:today.txt"]);
    assert.deepEqual(by("kind"), ["Folders:Photos", "Images:pic.png", "Text:old.txt", "Text:today.txt"], "folders first, then kinds; order kept inside");
    assert.equal(Arr.groupOf(f("x", { size: 2e9 }), "size", now).label, "Huge (over 1 GB)");
    assert.equal(Arr.groupOf(f("x", { size: 0 }), "size", now).label, "Empty");
    assert.equal(Arr.groupOf(f(".bashrc"), "name", now).label, "B");
    assert.equal(Arr.groupOf(f("2024 taxes"), "name", now).label, "0–9");
    assert.equal(Arr.groupOf(f("a", { tags: ["Work", "Urgent"] }), "tag", now).label, "Work", "its first tag");
    assert.equal(Arr.groupOf(f("a"), "tag", now).label, "No tags");
    assert.ok(Arr.groupOf(f("a"), "tag", now).key > Arr.groupOf(f("b", { tags: ["Zed"] }), "tag", now).key, "untagged last");
    assert.equal(Arr.arrange(items, "", false, now), items, "no grouping: as it was");
    assert.equal(items[0].group, undefined, "the originals untouched");
});
test("files: grouped grid rows and moving through them", () => {
    const e = (name, group) => ({ name, group });
    const list = [e("a", "A"), e("b", "A"), e("c", "A"), e("d", "B"), e("f", "C"), e("g", "C")];
    const r = Arr.rows(list, 2, {});
    assert.deepEqual(r.map(x => x.header ?? x.items.map(it => it.e.name).join("")), ["A", "ab", "c", "B", "d", "C", "fg"]);
    assert.equal(r[0].count, 3);
    const folded = Arr.rows(list, 2, { B: true });
    assert.deepEqual(folded.map(x => x.header ?? x.items.map(it => it.e.name).join("")), ["A", "ab", "c", "B", "C", "fg"]);
    assert.equal(folded[3].folded, true);
    // a b / c / d / f g
    assert.equal(Arr.step(r, 1, "down"), 2, "b down: c (nearest column)");
    assert.equal(Arr.step(r, 2, "down"), 3);
    assert.equal(Arr.step(r, 3, "down"), 4);
    assert.equal(Arr.step(r, 5, "up"), 3, "g up: d");
    assert.equal(Arr.step(r, 2, "right"), 3, "on to the next group");
    assert.equal(Arr.step(r, 0, "left"), -1);
    assert.equal(Arr.step(r, 5, "down"), -1);
    assert.equal(Arr.step(folded, 2, "down"), 4, "over a folded group");
});
test("files: moving tabs", () => {
    assert.deepEqual(Tabs.move(["a", "b", "c", "d"], 0, 2), ["b", "c", "a", "d"]);
    assert.deepEqual(Tabs.move(["a", "b", "c", "d"], 3, 0), ["d", "a", "b", "c"]);
    assert.deepEqual(Tabs.move(["a", "b"], 0, 9), ["b", "a"], "past the end: last");
    const list = ["a", "b"];
    Tabs.move(list, 0, 1);
    assert.deepEqual(list, ["a", "b"], "the original stays as it was");
});
test("files: where a dragged tab lands", () => {
    const geo = [[0, 100], [104, 100], [208, 100]];       // left, width
    assert.equal(Tabs.slot(geo, 0, 140), 0, "not yet past the neighbour's middle");
    assert.equal(Tabs.slot(geo, 0, 160), 1);
    assert.equal(Tabs.slot(geo, 0, 290), 2, "past two middles");
    assert.equal(Tabs.slot(geo, 2, 120), 1);
    assert.equal(Tabs.slot(geo, 2, 10), 0);
    assert.equal(Tabs.slot(geo, 1, 150), 1, "over itself: stays");
});
test("files: where a tab from another window lands, and what it carries", () => {
    const geo = [[0, 100], [104, 100], [208, 100]];
    assert.equal(Tabs.insertAt(geo, 10), 0);
    assert.equal(Tabs.insertAt(geo, 60), 1, "past the first one's middle");
    assert.equal(Tabs.insertAt(geo, 290), 3, "past the last: at the end");
    assert.equal(Tabs.insertAt([], 50), 0);
    const d = Tabs.unpack(Tabs.pack("abc", 2, 1, { path: "/x", second: { path: "/y" } }, "abc2x1"));
    assert.deepEqual(d, { token: "abc", win: 2, index: 1, tab: { path: "/x", second: { path: "/y" } }, id: "abc2x1" });
    assert.equal(Tabs.unpack("not json"), null);
    assert.equal(Tabs.unpack('{"tab": 5}'), null, "no tab in it");
});
test("files: the tab shown after a close", () => {
    assert.equal(Tabs.afterClose(1, 0, 0), -1, "the last one: none");
    assert.equal(Tabs.afterClose(4, 1, 1), 1, "the shown one: its right neighbour takes its place");
    assert.equal(Tabs.afterClose(4, 3, 3), 2, "the shown last one: the one before");
    assert.equal(Tabs.afterClose(4, 0, 2), 1, "one before the shown: shown shifts left");
    assert.equal(Tabs.afterClose(4, 3, 1), 1, "one after: shown stays");
});

// ---- Zones (Settings > Snapping) ------------------------------------
test("zone grids are checked as the compositor does", () => {
    assert.ok(Z.valid(Z.fallback()));
    assert.ok(Z.valid([[0, 0, 0.4, 1], [0.6, 0, 0.4, 1]]), "gaps are fine");
    assert.ok(!Z.valid([]));
    assert.ok(!Z.valid([[0, 0, 0.6, 1], [0.5, 0, 0.5, 1]]), "overlap");
    assert.ok(!Z.valid([[0.6, 0, 0.5, 1]]), "outside");
    assert.ok(!Z.valid([[0, 0, 0.05, 1]]), "too small");
    assert.ok(!Z.valid([[0, 0, 1]]), "not four numbers");
    assert.ok(!Z.valid(Array.from({ length: 17 }, () => [0, 0, 0.1, 0.1])), "too many");
});
test("splitting a zone", () => {
    const halves = Z.split([[0, 0, 1, 1]], 0, "side");
    assert.deepEqual(halves, [[0, 0, 0.5, 1], [0.5, 0, 0.5, 1]]);
    assert.deepEqual(Z.split(halves, 1, "stacked"), [[0, 0, 0.5, 1], [0.5, 0, 0.5, 0.5], [0.5, 0.5, 0.5, 0.5]]);
    // A third split in two: the halves still meet (well within the
    // compositor's 1e-6).
    const t = Z.split(Z.fallback(), 1, "side");
    assert.ok(Math.abs(t[1][0] + t[1][2] - t[2][0]) < 1e-9);
    assert.ok(Z.valid(t));
    assert.equal(Z.split([[0, 0, 0.15, 1]], 0, "side"), null, "halves too small");
    assert.equal(Z.split([[0, 0, 1, 1]], 3, "side"), null, "no such zone");
});
test("merging two zones that make a rectangle", () => {
    const three = [[0, 0, 0.5, 1], [0.5, 0, 0.5, 0.6], [0.5, 0.6, 0.5, 0.4]];
    assert.ok(Z.canMerge(three, 1, 2));
    assert.ok(!Z.canMerge(three, 0, 1), "an L shape");
    assert.deepEqual(Z.merge(three, 2, 1), [[0, 0, 0.5, 1], [0.5, 0, 0.5, 1]]);
    assert.deepEqual(Z.merge([[0, 0, 0.5, 1], [0.5, 0, 0.5, 1]], 0, 1), [[0, 0, 1, 1]]);
    assert.equal(Z.merge(three, 0, 1), null);
});
test("the lines between zones, once each", () => {
    const quarters = [[0, 0, 0.5, 0.5], [0.5, 0, 0.5, 0.5], [0, 0.5, 0.5, 0.5], [0.5, 0.5, 0.5, 0.5]];
    const ls = Z.lines(quarters);
    assert.equal(ls.length, 2, "one upright, one across");
    assert.deepEqual(ls.map(l => [l.axis, l.at, l.lo, l.hi]), [["x", 0.5, 0, 1], ["y", 0.5, 0, 1]]);
    assert.deepEqual(Z.lines([[0, 0, 1, 1]]), []);
});
test("moving a line moves every zone on it", () => {
    const quarters = [[0, 0, 0.5, 0.5], [0.5, 0, 0.5, 0.5], [0, 0.5, 0.5, 0.5], [0.5, 0.5, 0.5, 0.5]];
    const moved = Z.moveLine(quarters, 0, "right", 0.3);
    assert.deepEqual(moved.map(z => [z[0], z[2]]), [[0, 0.3], [0.3, 0.7], [0, 0.3], [0.3, 0.7]]);
    // Never under a tenth.
    assert.deepEqual(Z.moveLine([[0, 0, 0.5, 1], [0.5, 0, 0.5, 1]], 0, "right", 0.99), [[0, 0, 0.9, 1], [0.9, 0, 0.1, 1]]);
    // Only zones lined up along the line: the bottom-right one ends before it.
    const three = [[0, 0, 0.5, 1], [0.5, 0, 0.5, 0.6], [0.5, 0.6, 0.5, 0.4]];
    assert.deepEqual(Z.moveLine(three, 1, "down", 0.5), [[0, 0, 0.5, 1], [0.5, 0, 0.5, 0.5], [0.5, 0.5, 0.5, 0.5]]);
    assert.equal(Z.moveLine(three, 0, "down", 0.5), three, "the area's own edge doesn't move");
    assert.ok(Z.valid(Z.moveLine(Z.fallback(), 0, "right", 0.123456)));
});
test("clicking a zone with each tool", () => {
    const three = [[0, 0, 0.5, 1], [0.5, 0, 0.5, 0.6], [0.5, 0.6, 0.5, 0.4]];
    assert.deepEqual(Z.click(three, "resize", -1, 1), { zones: null, picked: -1 }, "resize: zones aren't clicked");
    assert.deepEqual(Z.click(three, "stacked", -1, 0).zones, [[0, 0, 0.5, 0.5], [0, 0.5, 0.5, 0.5], [0.5, 0, 0.5, 0.6], [0.5, 0.6, 0.5, 0.4]]);
    assert.deepEqual(Z.click(three, "side", -1, 0).zones[1], [0.25, 0, 0.25, 1]);
    assert.equal(Z.click([[0, 0, 0.15, 1], [0.15, 0, 0.85, 1]], "side", -1, 0).zones, null, "too thin to split");
    assert.deepEqual(Z.click(three, "merge", -1, 1), { zones: null, picked: 1 }, "merge: the first click picks");
    assert.deepEqual(Z.click(three, "merge", 1, 2), { zones: [[0, 0, 0.5, 1], [0.5, 0, 0.5, 1]], picked: -1 }, "the second merges");
    assert.deepEqual(Z.click(three, "merge", 1, 0), { zones: null, picked: 0 }, "one it can't merge with is picked instead");
    assert.deepEqual(Z.click(three, "merge", 1, 1), { zones: null, picked: -1 }, "the same one again unpicks");
});
test("deleting a zone leaves empty space, never the last one", () => {
    const three = [[0, 0, 0.5, 1], [0.5, 0, 0.5, 0.6], [0.5, 0.6, 0.5, 0.4]];
    assert.deepEqual(Z.remove(three, 1), [[0, 0, 0.5, 1], [0.5, 0.6, 0.5, 0.4]]);
    assert.ok(Z.valid(Z.remove(three, 1)), "gaps are allowed");
    assert.equal(Z.remove([[0, 0, 1, 1]], 0), null, "the last zone stays");
    assert.deepEqual(Z.click(three, "delete", -1, 2).zones, [[0, 0, 0.5, 1], [0.5, 0, 0.5, 0.6]]);
    assert.equal(Z.zoneAt(three, 0.7, 0.3), 1);
    assert.equal(Z.zoneAt(Z.remove(three, 1), 0.7, 0.3), -1, "empty space");
});
test("drawing a zone over empty space", () => {
    const two = [[0, 0, 0.5, 1], [0.5, 0.6, 0.5, 0.4]]; // empty top right
    // Snapped to 24ths, and to the zones' edges near the pointer.
    const d = Z.draw(two, 0.51, 0.01, 0.99, 0.59);
    assert.deepEqual(d, { zone: [0.5, 0, 0.5, 0.6], ok: true });
    assert.deepEqual(Z.add(two, d.zone), [[0, 0, 0.5, 1], [0.5, 0.6, 0.5, 0.4], [0.5, 0, 0.5, 0.6]]);
    // Dragged on into the zones: it stops at them.
    assert.deepEqual(Z.draw(two, 0.9, 0.05, 0.2, 0.9).zone, [0.5, 0.0417, 0.4167, 0.5583]);
    // Too small, or started inside a zone.
    assert.equal(Z.draw(two, 0.6, 0.1, 0.62, 0.3).ok, false);
    assert.equal(Z.draw(two, 0.2, 0.2, 0.9, 0.3), null);
    // Sixteen zones already: no room for another.
    const full = Array.from({ length: 16 }, (_, i) => [(i % 8) / 8, i < 8 ? 0 : 0.5, 1 / 8, 0.25]);
    assert.equal(Z.draw(full, 0.5, 0.9, 0.9, 0.99).ok, false);
});
test("a monitor's shape below the bar", () => {
    assert.equal(Z.aspect({ mode: { width: 2880, height: 1612 }, scale: 2, transform: "normal" }, 26), 1440 / 780);
    assert.equal(Z.aspect({ mode: { width: 1920, height: 1080 }, scale: 1, transform: "90" }, 26), 1080 / 1894, "turned");
    assert.equal(Z.aspect(null, 26), 16 / 9);
    assert.equal(Z.aspect({ mode: null }, 26), 16 / 9);
});
test("a monitor's or a workspace's grid is shown and saved", () => {
    const a = [[0, 0, 1, 1]], b = Z.fallback();
    const grids = { m1: a }, ws = { "2": { m1: b } };
    assert.deepEqual(Z.shown(grids, ws, "", "m1"), a);
    assert.deepEqual(Z.shown(grids, ws, "2", "m1"), b, "the workspace's own");
    assert.deepEqual(Z.shown(grids, ws, "3", "m1"), a, "else the monitor's");
    assert.equal(Z.shown({}, {}, "", "m1"), null);
    assert.deepEqual(Z.save(grids, ws, "", "m2", b), { key: "windows.snap.zones", value: { m1: a, m2: b } });
    assert.deepEqual(Z.save(grids, ws, "", "m1", ""), { key: "windows.snap.zones", value: {} });
    assert.deepEqual(Z.save(grids, ws, "3", "m1", a), { key: "windows.snap.zones.workspaces", value: { "2": { m1: b }, "3": { m1: a } } });
    assert.deepEqual(Z.save(grids, ws, "2", "m1", ""), { key: "windows.snap.zones.workspaces", value: {} }, "an empty workspace goes");
    assert.deepEqual(grids, { m1: a }, "unchanged");
    assert.equal(Z.monitorName({ builtin: true }), "Built-in display");
    assert.equal(Z.monitorName({ make: "Dell", model: "U2723", connector: "DP-1" }), "Dell U2723");
    assert.equal(Z.monitorName({ connector: "DP-1" }), "DP-1");
});

test("the note: a title, lines and tasks", () => {
    const text = "Today\n[ ] Call mom\n[x] Gym at six\n\nPay rent\n  [X] Bins";
    const n = Note.parse(text);
    assert.equal(n.title, "Today");
    assert.deepEqual(n.lines.map(l => [l.text, l.task, l.done, l.at]), [
        ["Call mom", true, false, 1], ["Gym at six", true, true, 2], ["Pay rent", false, false, 4], ["Bins", true, true, 5],
    ], "blank lines left out; [X] is done too");
    assert.equal(n.tasks, 3);
    assert.equal(n.done, 2);
    assert.deepEqual(Note.parse(""), { title: "", lines: [], tasks: 0, done: 0 });
    assert.equal(Note.parse("[ ] Not a task: the title").tasks, 0, "the first line is always the title");
    // The ways people write a task.
    const forms = Note.parse("T\n[] a\n- [ ] b\n* [x] c\n[ ]d");
    assert.deepEqual(forms.lines.map(l => [l.text, l.done]), [["a", false], ["b", false], ["c", true], ["d", false]]);
    assert.equal(Note.toggle("T\n- [] a", 1), "T\n- [x] a");
});

test("the note: ticking tasks and clearing the done ones", () => {
    const text = "Today\n[ ] Call mom\n[x] Gym\nPay rent";
    assert.equal(Note.toggle(text, 1), "Today\n[x] Call mom\n[x] Gym\nPay rent");
    assert.equal(Note.toggle(text, 2), "Today\n[ ] Call mom\n[ ] Gym\nPay rent");
    assert.equal(Note.toggle(text, 3), text, "not a task: unchanged");
    assert.equal(Note.withoutDone(text), "Today\n[ ] Call mom\nPay rent");
});

test("the agenda: what's next today, and when", () => {
    const now = new Date(2026, 10, 12, 14, 12);
    const at = (h, m = 0, d = 12) => new Date(2026, 10, d, h, m).toISOString();
    const events = [
        { title: "Gym", start: at(18, 30), end: at(19, 30) },
        { title: "Standup", start: at(9), end: at(9, 30) },
        { title: "Design review", start: at(15), end: at(16) },
        { title: "Holiday", start: at(0), end: at(0, 0, 13), all_day: true },
        { title: "Tomorrow", start: at(9, 0, 13), end: at(10, 0, 13) },
    ];
    assert.deepEqual(Ag.timed(events, now).map(e => e.title), ["Standup", "Design review", "Gym"], "today's timed ones, in order");
    const n = Ag.next(events, now);
    assert.equal(n.event.title, "Design review");
    assert.equal(Ag.when(n), "in 48 min");
    assert.equal(Ag.when(Ag.next(events, new Date(2026, 10, 12, 12, 0))), "in 3 h");
    assert.equal(Ag.when(Ag.next(events, new Date(2026, 10, 12, 12, 40))), "in 2 h 20 min");
    const on = Ag.next(events, new Date(2026, 10, 12, 15, 20));
    assert.equal(on.now, true);
    assert.equal(Ag.when(on), "now · until 16:00");
    assert.equal(Ag.next(events, new Date(2026, 10, 12, 20, 0)), null, "nothing else today");
});

test("the agenda: the day as a line", () => {
    const now = new Date(2026, 10, 12, 14, 0);
    const at = (h, m = 0) => new Date(2026, 10, 12, h, m).toISOString();
    const events = [{ title: "Review", start: at(15), end: at(16) }];
    const sp = Ag.span(events, now);
    assert.deepEqual(sp, { from: 8, to: 20 });
    assert.equal(Ag.at(now, now, sp), 0.5, "14:00 is halfway through 08–20");
    const b = Ag.blocks(events, now, sp, events[0]);
    assert.deepEqual(b.map(x => [Math.round(x.x0 * 12), Math.round(x.x1 * 12), x.next, x.past]), [[7, 8, true, false]]);
    // An early start and a late finish widen it.
    assert.deepEqual(Ag.span([{ title: "Flight", start: at(6, 30), end: at(7, 30) }, { title: "Late", start: at(21), end: at(22, 15) }], now), { from: 6, to: 23 });
});

// ---------------------------------------------------------------- UI text
// Every string in the shell's and the apps' QML and JS reads as plain text
// (the copy rules in ARCHITECTURE.md, "UI text"): no em dashes, no filler,
// no buzzwords, no apologies, no exclamation marks. (Title Case can't be
// told from proper nouns by a script: that's for review.)
test("UI text follows the copy rules", () => {
    const { readdirSync, statSync } = fs;
    const roots = [join(here, ".."), join(here, "..", "..", "apps")];
    const files = [];
    const walk = dir => {
        for (const name of readdirSync(dir)) {
            if (name === "tests" || name === "target" || name === "node_modules" || name.startsWith(".")) continue;
            const path = join(dir, name);
            if (statSync(path).isDirectory()) walk(path);
            else if (/\.(qml|js)$/.test(name) || name === "module.json") files.push(path);
        }
    };
    roots.forEach(walk);
    const rules = [
        [/—/, "an em dash"],
        [/\b(please|kindly|in order to|feel free)\b/i, "filler"],
        [/\b(delve|seamless\w*|empower\w*|elevate\w*|streamline\w*|robust|intuitive|magic(al)?|journey|ecosystem)\b/i, "a buzzword"],
        [/^\s*(oops|uh oh|sorry|unfortunately)\b/i, "an apology"],
        [/[A-Za-z)]!(\s|$)/, "an exclamation mark"],
    ];
    const problems = [];
    for (const file of files) {
        readFileSync(file, "utf8").split("\n").forEach((line, i) => {
            if (/^\s*(\/\/|\*|import )/.test(line)) return;
            for (const [, text] of line.matchAll(/"((?:[^"\\]|\\.)*)"/g)) {
                // Factorial notation and parser operator alphabets are maths,
                // not enthusiastic prose.
                if (["n!", ")!", "+-*/%^()!"].includes(text)) continue;
                for (const [re, what] of rules) {
                    if (re.test(text)) problems.push(`${file.replace(join(here, "..", ".."), "")}:${i + 1} has ${what}: ${text}`);
                }
            }
        });
    }
    assert.deepEqual(problems, []);
});

test("shell quoting for desktop entries run in a terminal", () => {
    assert.equal(Search.shellQuote("htop"), "htop");
    assert.equal(Search.shellQuote("/usr/bin/x"), "/usr/bin/x");
    assert.equal(Search.shellQuote("two words"), "'two words'");
    assert.equal(Search.shellQuote("it's"), "'it'\\''s'");
    assert.equal(Search.shellQuote("$(rm -rf ~)"), "'$(rm -rf ~)'");
});

test("memory warning words", () => {
    const GB = 1 << 30;
    const [ct, cx] = Mem.closedText({ app: { bytes: 9 * GB, reason: "half" } }, "Firefox");
    assert.equal(ct, "Closed Firefox to free memory");
    assert.ok(cx.includes("Firefox was using 9 GB, more than half of all memory."), cx);
    assert.ok(Mem.closedText({ app: { bytes: GB, reason: "growing" } }, "Code")[1].includes("Code was using 1 GB and had grown steadily for 10 minutes."));
    assert.equal(Mem.appName("org.mozilla.firefox"), "Firefox");
    assert.equal(Mem.appName("code"), "Code");
    assert.equal(Mem.appName(""), "This app");
    assert.equal(Mem.size(6.2 * GB), "6.2 GB");
    assert.equal(Mem.size(12.4 * GB), "12 GB");
    assert.equal(Mem.size(850 * (1 << 20)), "850 MB");
});

test("notepad's empty documents say what they are", () => {
    assert.equal(Ph.text({ scratch: true }), "Notes, lists, anything. It saves itself.");
    assert.ok(Ph.text({ path: "" }).startsWith("Start typing."));
    assert.equal(Ph.text({ path: "/home/x/todo.txt", syntax: "" }), "todo.txt is empty.");
    assert.equal(Ph.text({ path: "/home/x/README.md", syntax: "Markdown", language: "Markdown" }), "README.md is empty. # starts a heading, - starts a list.");
    assert.equal(Ph.text({ path: "/src/main.go", syntax: "Go", language: "Go" }), "main.go is empty. It's highlighted as Go.");
});

test("files: file addresses keep names with % # ?", () => {
    assert.equal(F.fileUrl("/run/user/1000/gvfs/dav:host=s,prefix=%2Fremote.php%2Fwebdav/a b.jpg"),
        "file:///run/user/1000/gvfs/dav%3Ahost%3Ds%2Cprefix%3D%252Fremote.php%252Fwebdav/a%20b.jpg");
    assert.equal(decodeURIComponent(F.fileUrl("/x/#1?.png").split("/").pop()), "#1?.png");
    assert.equal(F.fileUrl(""), "");
});

// ---- the bug report flow (Report.js) -------------------------------------------
test("report flow guesses", () => {
    const now = Date.UTC(2026, 10, 13, 14, 0);
    const list = [
        { id: "b", what: "manual", time: now - 60_000, ready: true, title: "Snapshot you took" },
        { id: "a", what: "shell", time: now - 3_600_000, ready: true, title: "The shell crashed (signal 11, SIGSEGV)" },
    ];
    assert.equal(Rep.pickSnapshot(list, "a", now), "a");
    assert.equal(Rep.pickSnapshot(list, "gone", now), "b");
    assert.equal(Rep.pickSnapshot(list.slice(1), "", now), "", "an hour old: take one now");
    assert.equal(Rep.kindFor({ what: "shell" }, null), "crashed");
    assert.equal(Rep.kindFor({ what: "memory" }, null), "slow");
    assert.equal(Rep.kindFor({ what: "manual" }, { load: { mem_used_mb: 950, mem_total_mb: 1000 } }), "slow");
    assert.equal(Rep.kindFor({ what: "manual" }, { load: { mem_used_mb: 500, mem_total_mb: 1000 } }), "wrong");
    assert.equal(Rep.whereFor({ what: "compositor" }, null), "The whole desktop");
    assert.equal(Rep.whereFor({ what: "manual" }, { windows: { focused: "whiterose-files" } }), "Files");
    assert.equal(Rep.whereFor({ what: "manual" }, { windows: { focused: "firefox" } }), "firefox");
    assert.equal(Rep.whereFor({ what: "manual" }, { windows: { focused: "(no app ID)" } }), "The whole desktop");
    const opts = Rep.areaOptions({ windows: { apps: { firefox: 2, "whiterose-files": 1, "(no app ID)": 1 } } }, "Custom place");
    assert.ok(opts.includes("firefox") && opts.filter(o => o === "Files").length === 1 && opts.at(-1) === "Custom place");
    assert.equal(Rep.titleFor("froze", "Files", ""), "Files froze");
    assert.equal(Rep.titleFor("crashed", "The bar", "The shell crashed (signal 11, SIGSEGV)"), "The shell crashed (signal 11, SIGSEGV)");
    assert.equal(Rep.titleFor("wrong", "Displays", ""), "Displays doesn't do what it should");
    // Filling keeps what you chose and a title you edited.
    assert.equal(Rep.newDraft(list, "a", now).step, 2, "opened from a crash: the problem is known");
    assert.equal(Rep.newDraft(list, "", now).step, 1);
    const crashes = [
        { id: "m", what: "manual", time: now - 1000, ready: true },
        { id: "s2", what: "shell", time: now - 2000, ready: false },
        { id: "s1", what: "shell", time: now - 3000, ready: true, prompted: true },
        { id: "c", what: "compositor", time: now - 4000, ready: true, title: "The compositor exited with code 101" },
    ];
    assert.equal(Rep.crashToPrompt(crashes, now).id, "c", "not a snapshot you took, not before it's ready, not twice");
    assert.equal(Rep.crashToPrompt([{ id: "o", what: "shell", time: now - 2 * 86400000, ready: true }], now), null, "too old");
    assert.equal(Rep.promptText(crashes[3], now)[0], "WhiteRose crashed last time");
    assert.equal(Rep.promptText({ what: "shell", title: "The shell crashed (signal 11, SIGSEGV)", time: now }, now)[0], "The shell crashed (signal 11, SIGSEGV)");
    assert.equal(Rep.promptText({ what: "manual", time: now }, now)[0], "Snapshot saved");
    let d = Rep.fill(Rep.newDraft(list, "a", now), { what: "shell" }, null, "The shell crashed (signal 11, SIGSEGV)");
    assert.equal(d.kind + "|" + d.where + "|" + d.title, "crashed|The bar|The shell crashed (signal 11, SIGSEGV)");
    d = Rep.fill(Object.assign(d, { kind: "froze", title: "My title", edited: true }), { what: "shell" }, null, "");
    assert.equal(d.title, "My title");
    assert.equal(Rep.canGoOn({ step: 4, what: "short" }), false);
    assert.equal(Rep.canGoOn({ step: 4, what: "the bar went away" }), true);
    assert.equal(Rep.canGoOn({ step: 3, title: "  " }), false);
});

// ---- the old-version issue workflow (.github/scripts/old-version.js) ------------
test("old-version reports: versions", () => {
    const Old = createRequire(import.meta.url)(join(here, "..", "..", ".github", "scripts", "old-version.js"));
    const order = ["0.2.0", "0.2.1", "0.3.0-alpha", "0.3.0-alpha.2", "0.3.0-alpha.10", "0.3.0-beta.1", "0.3.0", "v0.3.1", "1.0.0"];
    for (let i = 0; i < order.length; i++)
        for (let j = 0; j < order.length; j++)
            assert.equal(Old.compare(order[i], order[j]), Math.sign(i - j), order[i] + " vs " + order[j]);
    assert.equal(Old.compare("0.3.0~alpha.3", "0.3.0-alpha.3"), 0);
    const form = v => "### WhiteRose version\n\n" + v + "\n\n### What happened\n\nIt broke";
    assert.equal(Old.reportedVersion(form("0.3.0-alpha.3")), "0.3.0-alpha.3");
    assert.equal(Old.reportedVersion(form("WhiteRose v0.2.1")), "0.2.1");
    assert.equal(Old.reportedVersion(form("latest")), "");
    assert.equal(Old.reportedVersion("no form at all"), "");
    const id = "ab".repeat(32);
    assert.equal(Old.reportedBuild("### Build\n\n" + id.toUpperCase() + "\n\n### What happened"), id);
    assert.equal(Old.reportedBuild("### Build\n\nnot one\n"), "");
    const sums = "cd".repeat(32) + "  whiterose_0.3.1_amd64.deb\n" + id + "  build-0.3.1-rpm\n";
    assert.equal(Old.listsBuild(sums, "0.3.1", id), true);
    assert.equal(Old.listsBuild(sums, "0.3.2", id), false, "another version's build");
    assert.equal(Old.listsBuild(sums, "0.3.1", "ef".repeat(32)), false);
});

// ---- Shortcuts (the SUPER+K sheet) ---------------------------------------------
test("shortcut sheet: live keys, turned-off ones left out, yours last", () => {
    const list = [
        { id: "close-window", keys: ["SUPER+W"] },               // changed from SUPER+Q
        { id: "fullscreen", keys: [] },                          // turned off
        { id: "workspace", keys: ["SUPER+1-9"] },
        { id: "move-direction", keys: ["SUPER+SHIFT+ARROWS", "SUPER+SHIFT+H"] },
        { id: "launcher", keys: ["SUPER"] },
        { id: "custom-1", name: "Open Spotify", command: "spotify", keys: ["SUPER+SHIFT+P"] },
        { id: "custom-2", name: "Off", command: "x", keys: [] },
        { id: "scratchpad:term", name: "Terminal pad", keys: ["SUPER+GRAVE"] },
    ];
    const g = Sc.groups(list);
    assert.deepEqual(g.map(x => x.name), ["Windows", "Workspaces", "Desktop", "Yours"]);
    const w = Object.fromEntries(g[0].rows.map(r => [r.label, r.keys]));
    assert.deepEqual(w["Close"], ["SUPER", "W"]);
    assert.equal(w["Fullscreen"], undefined);
    assert.deepEqual(w["Move"], ["SUPER", "DRAG"]);
    assert.deepEqual(w["Snap to a side"], ["SUPER", "SHIFT", "←→↑↓"]);
    assert.deepEqual(g[1].rows[0], { label: "Go to workspace", keys: ["SUPER", "1–9"] });
    assert.deepEqual(g[2].rows[0], { label: "Launcher", keys: ["SUPER"] });
    assert.deepEqual(g[3].rows, [
        { label: "Open Spotify", keys: ["SUPER", "SHIFT", "P"] },
        { label: "Terminal pad", keys: ["SUPER", "`"] },
    ]);
    // Before the compositor has sent its list: the mouse moves only.
    assert.deepEqual(Sc.groups([]).map(x => x.name), ["Windows"]);
    assert.deepEqual(Sc.groups(undefined)[0].rows.length, 2);
});

test("shortcut sheet: gestures go under the desktop's shortcuts", () => {
    const list = [{ id: "launcher", keys: ["SUPER"] }, { id: "custom-1", name: "Mine", command: "x", keys: ["SUPER+P"] }];
    const g = Sc.groups(list, [{ label: "Switch workspace", keys: ["3 FINGERS", "SWIPE ←→"] }]);
    assert.deepEqual(g.map(x => x.name), ["Windows", "Desktop", "Gestures", "Yours"]);
    assert.deepEqual(Sc.columns(g).map(c => c.map(x => x.name)), [["Windows"], ["Desktop", "Gestures"], ["Yours"]]);
    assert.deepEqual(Sc.groups(list, []).map(x => x.name), ["Windows", "Desktop", "Yours"]);
});

// ---- The overview's search ---------------------------------------------------
test("overview search: windows by title or app, not by scattered letters", () => {
    const ws = [
        { id: 1, app_id: "code", title: "compositor.go — wm" },
        { id: 2, app_id: "com.mitchellh.ghostty", title: "~/WhiteRose — nvim" },
        { id: 3, app_id: "firefox", title: "Codeberg — Mozilla Firefox" },
    ];
    assert.deepEqual(Search.rankWindows("code", ws).map(r => r.window.id), [1, 3]);
    assert.deepEqual(Search.rankWindows("ghostty", ws).map(r => r.window.id), [2]);
    assert.deepEqual(Search.rankWindows("cwm", ws), [], "scattered letters don't count");
    assert.deepEqual(Search.rankWindows("  ", ws), []);
    assert.equal(Search.sectionOf("window"), "Windows");
    assert.equal(Search.sectionOf("calc"), "Calculator");
});

// ---- Gestures (Settings › Mouse & touchpad, and the sheet) ----------------------
test("gestures: three fingers switch workspace and open the overview to start with; app otherwise", () => {
    assert.equal(G.actionOf(undefined, 3, "swipe-horizontal"), "workspaces");
    assert.equal(G.actionOf(undefined, 3, "swipe-up"), "overview-open");
    assert.equal(G.actionOf(undefined, 3, "swipe-down"), "overview-close");
    assert.equal(G.actionOf(undefined, 3, "pinch-out"), "app");
    assert.equal(G.actionOf(undefined, 4, "swipe-up"), "app");
    assert.equal(G.actionOf({}, 3, "swipe-horizontal"), "app", "a saved setting replaces the defaults");
});

test("gestures: set adds, changes and takes out (app)", () => {
    let b = G.set(undefined, 3, "swipe-up", "launcher");
    assert.deepEqual(b, { "3-swipe-horizontal": "workspaces", "3-swipe-up": "launcher",
                          "3-swipe-down": "overview-close", "3-pinch-in": "overview-open" });
    b = G.set({ "3-swipe-horizontal": "workspaces", "3-swipe-up": "launcher" }, 3, "swipe-horizontal", "app");
    assert.deepEqual(b, { "3-swipe-up": "launcher" });
    assert.equal(G.DEFAULT["3-swipe-horizontal"], "workspaces", "the defaults aren't changed");
});

test("gestures: the dropdown offers the app, workspaces for left or right, the overview otherwise, and single shortcuts", () => {
    const shortcuts = [
        { id: "launcher", name: "App launcher", group: "Shell", defaults: ["SUPER"] },
        { id: "workspace", name: "Switch to workspace 1–9", group: "Workspaces", defaults: ["SUPER+1-9"] },
        { id: "focus-direction", name: "Focus window", group: "Windows", defaults: ["SUPER+ARROWS"] },
        { id: "scratchpad:term", name: "Terminal pad", keys: ["SUPER+GRAVE"] },
        { id: "custom-1", name: "Open Spotify", command: "spotify", keys: [] },
    ];
    assert.deepEqual(G.options("swipe-horizontal", shortcuts).map(o => o.value), ["app", "workspaces", "launcher", "custom-1"]);
    assert.deepEqual(G.options("pinch-in", shortcuts).map(o => o.value),
                     ["app", "overview-open", "overview-close", "launcher", "custom-1"]);
    assert.equal(G.options("swipe-up", shortcuts)[4].hint, "Yours");
    assert.equal(G.options("swipe-up", shortcuts)[3].hint, "Shell");
});

test("gestures: the sheet shows what's bound, on four fingers when drag is on", () => {
    const shortcuts = [{ id: "launcher", name: "App launcher" }];
    const b = { "3-swipe-horizontal": "workspaces", "3-swipe-up": "launcher", "2-pinch-in": "launcher",
                "4-swipe-down": "launcher", "3-pinch-out": "gone" };
    assert.deepEqual(G.sheet(b, false, shortcuts), [
        { label: "Switch workspace", keys: ["3 FINGERS", "SWIPE ←→"] },
        { label: "App launcher", keys: ["3 FINGERS", "SWIPE ↑"] },
        { label: "App launcher", keys: ["4 FINGERS", "SWIPE ↓"] },
        { label: "App launcher", keys: ["2 FINGERS", "PINCH IN"] },
    ]);
    assert.deepEqual(G.sheet(b, true, shortcuts), [
        { label: "Move a window", keys: ["3 FINGERS", "DRAG"] },
        { label: "Switch workspace", keys: ["4 FINGERS", "SWIPE ←→"] },
        { label: "App launcher", keys: ["4 FINGERS", "SWIPE ↑"] },
        { label: "App launcher", keys: ["2 FINGERS", "PINCH IN"] },
    ]);
});

test("strip: at least five workspaces, more when a later one is in use", () => {
    assert.equal(St.shown(1, []), 5);
    assert.equal(St.shown(7, [1]), 7);
    assert.equal(St.shown(2, [2, 8]), 8);
});

test("strip: a cell's icons, oldest first, then how many more", () => {
    const ws = [5, 3, 9, 1, 7, 4].map(id => ({ id, workspace: 2 })).concat([{ id: 2, workspace: 1 }]);
    const c = St.cell(ws, 2);
    assert.deepEqual(c.windows.map(w => w.id), [1, 3, 4, 5]);
    assert.equal(c.more, 2);
    assert.deepEqual(St.cell(ws, 3), { windows: [], more: 0 });
});

test("strip: which cell the pointer is over", () => {
    const rects = [{ x: 0, width: 20 }, { x: 23, width: 40 }];
    assert.equal(St.cellAt(rects, 5), 0);
    assert.equal(St.cellAt(rects, 30), 1);
    assert.equal(St.cellAt(rects, 21), -1, "the gap between");
    assert.equal(St.cellAt(rects, 90), -1);
});

test("strip: a workspace's preview is its windows on that screen, scaled, bottom first", () => {
    const screen = { x: 1920, y: 0, width: 2560, height: 1440 };
    const ws = [
        { id: 1, workspace: 3, place: [1920 + 1280, 0, 1280, 1440] },
        { id: 2, workspace: 3, place: [1920, 0, 1280, 720] },
        { id: 3, workspace: 3, place: [0, 0, 800, 600] },      // the other screen
        { id: 4, workspace: 2, place: [1920, 0, 100, 100] },   // another workspace
        { id: 5, workspace: 3, place: null },                  // minimised
    ];
    assert.deepEqual(St.preview(ws, 3, screen, 256), [
        { id: 2, x: 0, y: 0, width: 128, height: 72 },
        { id: 1, x: 128, y: 0, width: 128, height: 144 },
    ]);
    assert.deepEqual(St.preview(ws, 3, null, 256), []);
});

test("strip: the preview's caption", () => {
    const ws = [{ id: 1, workspace: 1, title: "notes.md" }, { id: 2, workspace: 1, title: "", app_id: "foot" }];
    assert.equal(St.caption(ws, 1), "notes.md, foot");
    assert.equal(St.caption(ws, 4), "No windows");
});

test("activities page: rename, remove, add", () => {
    const list = [{ id: "default", name: "Main" }, { id: "a1", name: "Home" }];
    assert.deepEqual(Act2.rename(list, "a1", "  Gaming "), [{ id: "default", name: "Main" }, { id: "a1", name: "Gaming" }]);
    assert.equal(Act2.rename(list, "a1", " "), null, "a blank name won't do");
    assert.equal(Act2.rename(list, "a1", "x".repeat(41)), null);
    assert.equal(Act2.rename(list, "nope", "X"), null);
    assert.deepEqual(Act2.remove(list, "a1"), [{ id: "default", name: "Main" }]);
    assert.deepEqual(Act2.remove(list, "default"), list, "the default stays");
    const more = Act2.add(list, 255);
    assert.deepEqual(more[2], { id: "aff", name: "Activity 2" });
    assert.equal(Act2.add(more.concat([]), 255)[3].id, "affx", "ids stay apart");
    assert.equal(Act2.newName([{ name: "Activity 2" }]), "Activity 3");
    assert.equal(Act2.subtitle(5, true), "Current · 5 windows");
    assert.equal(Act2.subtitle(1, false), "1 window");
    assert.equal(Act2.subtitle(undefined, false), "No windows");
});

console.log(`${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
