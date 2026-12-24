.pragma library

// Code-owned commands only. No arbitrary event names, settings or payloads.
const ACTIONS = ["sync", "idle", "launcher_open", "launcher_close", "quick_open", "quick_close",
                 "clock_start", "clock_observe", "clock_stop"];
function accepts(id, action, last, busy) {
    return !busy && Number.isInteger(id) && id > 0 && id <= 32 && id === last + 1
        && ACTIONS.includes(action);
}
