"""One persistent Office session: cold baseline, warm-up, repetitions, recovery."""
import json
from .tools import digest


def configure(settings, args):
    count = getattr(args, "iterations", None)
    count = 50 if count is None else count
    if not 1 <= count <= 100:
        raise ValueError("retention iterations must be 1..100; this is not a crash-point search")
    if settings["mode"] == "overnight" or getattr(args, "keep_awake", False):
        raise ValueError("Office retention is a short run without a browser wake lock; omit --overnight/--keep-awake")
    if getattr(args, "clip", None) or getattr(args, "firefox", None) or getattr(args, "geckodriver", None):
        raise ValueError("Office retention starts no browser or video; omit browser/clip options")
    smoke = settings["smoke"]
    count, warm = (3, 1) if smoke else (count, 3)
    cold, settle, recovery = (2, 2, 2) if smoke else (5, 5, 15)
    estimated = 30 + (count + warm) * 3 + cold + settle + recovery
    maximum = min(settings["max_seconds"], 600)
    if estimated + 30 > maximum:
        raise ValueError("retention plan exceeds the time allowance; reduce iterations or use --max-minutes 10")
    return {**settings, "mode": "retention", "workload": "office-retention", "budgets": [],
            "iterations": count, "warmup_iterations": warm, "cold_seconds": cold, "settle_seconds": settle,
            "recovery_seconds": recovery, "action_gap_seconds": .5, "phase_count": 4,
            "max_seconds": maximum, "estimated_seconds": estimated, "keep_awake": False,
            "video": None, "clip_label": None, "network": "No browser or remote data; private local UNO pipe only.",
            "office_allocator": bool(getattr(args, "office_allocator", False)),
            "activities": ["One private visible Writer instance; fixed generated document, edit, save, verified close",
                           "Cold baseline, fixed warm-up, bounded repetitions, idle recovery; no app recycling"],
            "interpretation": "Descriptive retained-memory growth after warm-up, not a leak verdict or job-capacity score."}


def _office(row, field):
    if not row or not row.get("foreground"):
        return None
    processes = row["foreground"].get("processes", {})
    if (processes.get("truncated") or processes.get("unreadable") or processes.get("skipped") or processes.get("vanished")
            or processes.get("identity_changed") or processes.get("errors")):
        return None
    value = processes.get("roles", {}).get("office", {}).get(field)
    return value if type(value) is int and value >= 0 else None


def _event_change(warm, recovered, key):
    def counter(row):
        group = (row or {}).get("foreground") or {}
        value = (group.get("events") or {}).get(key)
        return value if not group.get("errors") and type(value) is int and value >= 0 else None
    before, after = counter(warm), counter(recovered)
    return after - before if before is not None and after is not None and after >= before else None


def summarize(checkpoints, rows):
    values = {name: _office(row, "pss_bytes") for name, row in checkpoints.items()}
    samples = [value for row in rows if (value := _office(row, "pss_bytes")) is not None]
    warm, final = values.get("warm"), values.get("recovered")
    fields = ("pss_bytes", "pss_anon_bytes", "pss_file_bytes", "pss_shmem_bytes", "private_bytes",
              "processes", "open_fds", "threads")
    breakdown = {name: {field: _office(row, field) for field in fields} for name, row in checkpoints.items()}
    deltas = {}
    for field in fields:
        before, after = (_office(checkpoints.get(name), field) for name in ("warm", "recovered"))
        deltas[field] = after - before if before is not None and after is not None else None
    return {"office_pss_bytes": values, "sampled_office_peak_pss_bytes": max(samples) if samples else None,
             "retained_growth_from_warm_bytes": final - warm if final is not None and warm is not None else None,
             "office_memory_checkpoints": breakdown, "office_recovered_minus_warm": deltas,
             "scope_events_warm_to_recovered": {
                 key: _event_change(checkpoints.get("warm"), checkpoints.get("recovered"), key)
                 for key in ("high", "max", "oom", "oom_kill", "oom_group_kill")},
            "recovered_open_fds": _office(checkpoints.get("recovered"), "open_fds"),
            "recovered_threads": _office(checkpoints.get("recovered"), "threads"),
            "note": "PSS is sampled, missing/partial data is unavailable, not zero. A plateau is not proof of no leak. "
                     "Recovery is measured with the same Office instance still alive, not after restarting it. "
                     "PSS components are a breakdown, not extra memory above total PSS; private bytes overlap these views. "
                     "Anonymous growth does not distinguish live objects, allocator retention or caches. "
                     "Scope event deltas cover the sampled warm-to-recovery window, not an attributed cause."}


def run(root, settings, report, health, office, pause, log):
    checkpoints = {}
    result = {"actions": [], "warmup_actions": [], "checkpoints": checkpoints, "app_recycling": False,
              "fixture_sha256": digest(root / "fixture.odt", "sha256"), "complete": False}
    report["retention"] = result
    report["qualification"] = {"status": "diagnostic_only", "capacity_recommendation": None}

    def checkpoint(name):
        health.context = {"activity": "retention_" + name, "budget": 0}
        checkpoints[name] = health.checkpoint_memory()
        if settings.get("office_allocator"):
            office.allocator.snapshot(name)

    def observe():
        path = root / "memory.jsonl"
        if path.exists():
            with path.open() as stream:
                result["summary"] = summarize(checkpoints, (json.loads(line) for line in stream))
        else:
            result["summary"] = summarize(checkpoints, [])

    try:
        log("Retention: cold idle baseline; no background job")
        health.context = {"activity": "retention_cold_idle", "budget": 0}
        pause(settings["cold_seconds"], health)
        checkpoint("cold")
        health.context = {"activity": "retention_warmup", "budget": 0}
        for _ in range(settings["warmup_iterations"]):
            result["warmup_actions"].append(office.action())
            pause(settings["action_gap_seconds"], health)
        health.context = {"activity": "retention_warm_idle", "budget": 0}
        pause(settings["settle_seconds"], health)
        checkpoint("warm")
        for index in range(settings["iterations"]):
            health.context = {"activity": "retention_repeat", "action": index + 1, "budget": 0}
            result["actions"].append(office.action())
            pause(settings["action_gap_seconds"], health)
            if (index + 1) % 10 == 0:
                log(f"Retention: {index + 1}/{settings['iterations']} generated documents closed")
        checkpoint("repeated")
        log(f"Retention: {settings['recovery_seconds']} seconds idle recovery; Office stays alive")
        health.context = {"activity": "retention_recovery", "budget": 0}
        pause(settings["recovery_seconds"], health)
        checkpoint("recovered")
        if digest(root / "fixture.odt", "sha256") != result["fixture_sha256"]:
            raise RuntimeError("The retention input fixture changed; repetitions are not comparable")
        result["complete"] = report["complete"] = True
    finally:
        observe()
