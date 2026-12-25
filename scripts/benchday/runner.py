"""Unattended orchestration, with private app scopes and incremental results."""
import argparse
import contextlib
import csv
import datetime
from fractions import Fraction
import importlib.util
import json
import math
import os
from pathlib import Path
import platform
import re
import secrets
import shutil
import signal
import subprocess
import sys
import time
import zipfile

from .clients import Browser, Office, office_action, office_serve
from .fixtures import Pages, writer_document
from .health import Health, MEMORY_FULL_LIMIT_PERCENT, MEMORY_FULL_SUSTAIN_SECONDS
from .memory import INTERVAL_SECONDS, JOURNAL_MAX_BYTES
from .statistics import describe, quality, summarize
from .tools import browser_tools, browser_provenance, prepare
from . import allocator, retention, watchdog

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts/bench-day"
MARKER = ".whiterose-day-benchmark"


def atomic_json(path, value):
    temporary = path.with_suffix(path.suffix + ".tmp")
    temporary.write_text(json.dumps(value, indent=2) + "\n")
    temporary.replace(path)


def hardware():
    memory = dict(line.split(":", 1) for line in Path("/proc/meminfo").read_text().splitlines())
    model = next((line.split(":", 1)[1].strip() for line in Path("/proc/cpuinfo").read_text().splitlines()
                  if line.startswith("model name")), "unknown")
    graphics = []
    for card in Path("/sys/class/drm").glob("card*"):
        if not card.name[4:].isdigit():
            continue
        device = card / "device"
        try:
            graphics.append({"vendor_id": (device / "vendor").read_text().strip(),
                             "device_id": (device / "device").read_text().strip(),
                             "driver": (device / "driver").resolve().name})
        except OSError:
            pass
    policy = Path("/sys/devices/system/cpu/cpu0/cpufreq")
    performance = {}
    for name in ("scaling_driver", "scaling_governor", "energy_performance_preference"):
        if (policy / name).exists():
            performance[name] = (policy / name).read_text().strip()
    return {"cpu_model": model, "logical_cpus": os.cpu_count(), "graphics": graphics, "cpu_policy": performance,
            "ram_gib": int(memory["MemTotal"].split()[0]) / 1024**2,
            "kernel": platform.release(), "architecture": platform.machine(), "python": platform.python_version()}


def plan(args, spec):
    overnight = getattr(args, "action", None) == "overnight" or getattr(args, "overnight", False)
    retaining = getattr(args, "workload", "daily-mix") == "office-retention"
    if not retaining and getattr(args, "iterations", None) is not None:
        raise ValueError("--iterations is only for --workload office-retention")
    if not retaining and getattr(args, "office_allocator", False):
        raise ValueError("--office-allocator is only for --workload office-retention")
    budgets = [int(n) for n in args.budgets.split(",")]
    ceiling = min(4, max(1, spec["logical_cpus"] // 4))
    if budgets != sorted(set(budgets)) or any(n < 1 or n > ceiling for n in budgets):
        raise ValueError(f"budgets must be ascending, distinct values from 1..{ceiling}; no unrestricted mode")
    if not 1 <= args.batches <= 10 or not 10 <= args.phase_seconds <= 180 or not 5 <= args.max_minutes <= 60:
        raise ValueError("batches must be 1..10, phase seconds 10..180, maximum minutes 5..60")
    if not 2 <= args.tabs <= 6:
        raise ValueError("tabs must be 2..6")
    repeats, seconds, cooldown = args.batches, args.phase_seconds, 10
    if args.smoke:
        budgets, repeats, seconds, cooldown = [1], 1, 10, 2
    phases = len(budgets) * repeats * 2
    phase_estimate = seconds + cooldown + 10  # Allow finishing a paced activity cycle.
    expected = phases * phase_estimate + 60
    maximum_seconds = min(args.max_minutes * 60, 300) if args.smoke else args.max_minutes * 60
    if overnight:
        hours = getattr(args, "hours", None)
        hours = 8 if hours is None else hours
        rest = getattr(args, "rest_minutes", 3)
        if not .5 <= hours <= 8 or not 3 <= rest <= 15:
            raise ValueError("overnight hours must be 0.5..8; rest minutes must be 3..15")
        if any(value > 2 for value in budgets) or seconds > 60:
            raise ValueError("overnight mode caps budgets at two workers and activity windows at 60 seconds")
        maximum_seconds = 300 if args.smoke else int(hours * 3600)
        expected = 104 if args.smoke else maximum_seconds
        phases = 2 if args.smoke else 0  # Duration-based: do not invent an exact phase count.
    elif getattr(args, "hours", None) is not None:
        raise ValueError("use 'overnight' or 'plan --overnight' for an hours-long study")
    if not overnight and not retaining and expected + 30 > maximum_seconds:
        raise ValueError("planned phases exceed the time allowance; reduce the plan or explicitly raise --max-minutes")
    settings = {"schema": 1, "protocol": 2, "mode": "overnight" if overnight else "capacity", "workload": "daily-mix",
            "budgets": budgets, "batches": repeats, "phase_seconds": seconds,
            "cooldown_seconds": cooldown, "tabs": args.tabs, "max_seconds": maximum_seconds,
            "estimated_phase_seconds": phase_estimate,
            "keep_awake": getattr(args, "keep_awake", False),
            "estimated_seconds": expected, "phase_count": phases, "smoke": args.smoke,
            "rest_seconds": (2 if args.smoke else int(rest * 60)) if overnight else 0,
            "minimum_pairs_per_budget": repeats,
            "video": {"settle_seconds": 1, "sample_seconds": 3 if args.smoke else 8,
                      "metric": "Browser frame counters and media events, not KMS presentation or input-to-photon"},
            "foreground_memory_high_mib": 3072, "foreground_memory_max_mib": 4096,
            "background_memory_max_mib": 2048,
            "watchdog": {"placement": "launcher outside the private application scope",
                         "heartbeat_limit_seconds": watchdog.HEARTBEAT_SECONDS,
                         "controller_cleanup_limit_seconds": watchdog.CLEANUP_SECONDS,
                         "owned_unit_cleanup_limit_seconds": watchdog.UNIT_CLEANUP_SECONDS},
            "memory_diagnostics": {"file": "memory.jsonl", "interval_seconds": INTERVAL_SECONDS,
                                   "journal_max_bytes": JOURNAL_MAX_BYTES,
                                   "scope": "Only benchmark-owned cgroups and processes; no command lines or titles",
                                   "note": "Extra snapshots on elevated global memory pressure and at shutdown. "
                                           "PSS is proportional shared memory; summed RSS double-counts sharing. "
                                           "Cgroup memory.stat categories overlap; counters are cumulative."},
            "activities": ["Firefox local reading/inbox pages, tab changes, scrolling and typing",
                           "LibreOffice open, edit and save a generated Writer document",
                           "Local 1080p60 H.264 playback", "Optional background WhiteRose Go race tests"],
            "network": "All workload pages are loopback fixtures; browser background networking is not disabled.",
            "limits": {"stop_temperature_c": 90, "stop_sustained_temperature_c": 85,
                       "memory_reserve_gib": 4, "memory_reserve_percent": 25,
                       "minimum_disk_free_gib": 5, "max_wayland_sync_seconds": 2,
                       "memory_full_stall_limit_percent": MEMORY_FULL_LIMIT_PERCENT,
                       "memory_full_stall_sustain_seconds": MEMORY_FULL_SUSTAIN_SECONDS},
            "hardware": spec,
            "clip_label": Path(args.clip).name if getattr(args, "clip", None) else "generated-1080p60-h264.mp4",
            "interpretation": "Long-run stability at fixed capped budgets, not a maximum-capacity search." if overnight else
                               "Highest tested comfortable job budget for this fixed activity mix, not an absolute maximum."}
    return retention.configure(settings, args) if retaining else settings


def manager_available():
    return subprocess.run(["systemctl", "--user", "show-environment"], timeout=5,
                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0


def scope_command(unit, maximum_seconds, command):
    return ["systemd-run", "--user", "--scope", "--quiet", "--collect", f"--unit={unit}",
            "--property=MemoryHigh=3G", "--property=MemoryMax=4G", "--property=MemorySwapMax=0",
            "--property=TasksMax=512", f"--property=RuntimeMaxSec={maximum_seconds + 30}", "--", *command]


def budget_observation():
    group = next(line[3:] for line in Path("/proc/self/cgroup").read_text().splitlines() if line.startswith("0::"))
    directory = Path("/sys/fs/cgroup" + group)
    result = {"cgroup": group, "nice": os.getpriority(os.PRIO_PROCESS, 0)}
    for name in ("cpu.max", "cpu.weight", "memory.high", "memory.max", "memory.swap.max", "pids.max"):
        result[name] = (directory / name).read_text().strip() if (directory / name).exists() else None
    return result


def worker(root, phase):
    root, phase = Path(root), Path(phase)
    if not (root / MARKER).is_file() or phase.parent != root:
        raise ValueError("not an owned benchmark phase")
    atomic_json(phase / "ready.json", budget_observation())
    while not (root / "STOP").exists():
        began = time.monotonic()
        atomic_json(phase / "current-job.json", {"started_at": began, "active": True})
        code = subprocess.call(["make", "--no-print-directory", "race"], cwd=ROOT,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        with (phase / "jobs.jsonl").open("a") as events:
            events.write(json.dumps({"started_at": began, "seconds": time.monotonic() - began, "code": code}) + "\n")
        atomic_json(phase / "current-job.json", {"started_at": began, "active": False})
        if code:
            return code
        time.sleep(1)
    return 0


def stop_work(child):
    if child is None or child.poll() is not None:
        return
    child.terminate()
    try:
        child.wait(timeout=15)
    except subprocess.TimeoutExpired:
        child.kill()
        child.wait(timeout=5)


def stop_owned_scopes(root):
    # A long run can have many retired units. Stop the newest possible live
    # worker first and bound the whole cleanup, not five seconds per old unit.
    paths = [*(folder / "scope.json" for folder in sorted(root.glob("phase-*"), reverse=True) if folder.is_dir()),
             root / "fixture-scope.json"]
    deadline = time.monotonic() + 10
    for path in paths:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            break
        try:
            unit = json.loads(path.read_text())["unit"]
            if not re.fullmatch(r"whiterose-dev-[0-9a-f]{32}\.scope", unit):
                continue
            subprocess.run(["systemctl", "--user", "stop", unit], timeout=min(2, remaining),
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        except (OSError, ValueError, KeyError, subprocess.SubprocessError):
            continue


def pause(seconds, health, load=None):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if health.reason:
            raise RuntimeError(health.reason)
        if load is not None and load.poll() is not None:
            raise RuntimeError(f"Background workload stopped with status {load.returncode}; phase is invalid")
        time.sleep(min(.2, max(0, deadline - time.monotonic())))


def jobs_read(folder):
    path = folder / "jobs.jsonl"
    if not path.exists():
        return []
    return [json.loads(line) for line in path.read_text().splitlines() if line.strip()]


def verify_background_stopped(folder):
    if folder is None:
        return
    try:
        count = int((folder / "pids.current").read_text())
    except FileNotFoundError:
        if folder.exists():
            raise RuntimeError("Cannot verify background process count in an existing scope")
        return  # The collected scope no longer exists.
    except (OSError, ValueError) as exc:
        raise RuntimeError("Cannot verify background cleanup; refusing to add more work") from exc
    if count:
        raise RuntimeError("Background scope still has processes; refusing overlapping work or a false quiet rest")


def activity_phase(root, settings, pages, health, browser, office, budget, number, batch, signature):
    folder = root / f"phase-{number:03d}"
    folder.mkdir()
    loaded = None
    began = time.monotonic()
    phase = {"phase": number, "batch": batch, "budget": budget, "complete": False, "events": [],
             "started_elapsed_seconds": settings["max_seconds"] - (health.deadline - began)
             if hasattr(health, "deadline") else None}
    health.context = {"activity": "daily_mix", "phase": number, "budget": budget}
    pages.update(f"Batch {batch}; job budget {budget}; starting", number, settings["phase_count"])
    try:
        if budget:
            loaded = subprocess.Popen(
                [str(ROOT / "scripts/dev-job"), "--scope", "required", "--jobs", str(budget),
                 "--memory-max-mib", str(settings["background_memory_max_mib"]),
                 "--runtime-max-seconds", str(max(1, min(settings["phase_seconds"] + 90,
                                                       math.ceil(health.deadline - time.monotonic())))),
                 "--status-file", str(folder / "scope.json"),
                 "--", sys.executable, "-B", str(SCRIPT), "_worker", str(root), str(folder)],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            )
            deadline = time.monotonic() + 30
            while not (folder / "ready.json").exists():
                pause(.1, health, loaded)
                if time.monotonic() > deadline:
                    raise RuntimeError("Shared development budget was busy for 30 seconds; no capacity result")
            observed = json.loads((folder / "ready.json").read_text())
            if observed["cpu.max"] != f"{budget * 100000} 100000" or observed["memory.max"] != str(2048 * 1024**2):
                raise RuntimeError("Could not verify the background CPU/memory caps; refusing to continue")
            if observed["memory.swap.max"] != "0" or observed["nice"] < 10 or observed["pids.max"] != "256":
                raise RuntimeError("Could not verify background swap/priority/task limits")
            phase["observed_background_budget"] = observed
            health.background_scope = Path("/sys/fs/cgroup" + observed["cgroup"])
            pause(2, health, loaded)
        until = time.monotonic() + settings["phase_seconds"]
        cycle = 0
        while time.monotonic() < until or cycle == 0:
            event_began = time.monotonic()
            # Keep the current attempt on failure, including invalid raw counters.
            # Only completed attempts enter the phase's summary statistics.
            event = {"started_at": event_began, "stage": "browse", "complete": False}
            phase["incomplete_event"] = event
            pages.update(f"Batch {batch}; budget {budget}; browsing and typing", number, settings["phase_count"])
            browse = browser.browse(pages, cycle)
            event.update(browse)
            event["stage"] = "office"
            pages.update(f"Batch {batch}; budget {budget}; opening/editing/saving generated document",
                         number, settings["phase_count"])
            document = office.action()
            event["document"] = document
            event["stage"] = "video_start"
            pages.update(f"Batch {batch}; budget {budget}; local video", number, settings["phase_count"])
            startup = browser.video_start(pages)
            event["video_start"] = startup
            event["stage"] = "video_settle"
            video_settings = settings.get("video", {"settle_seconds": 1, "sample_seconds": 3 if settings["smoke"] else 8})
            pause(video_settings["settle_seconds"], health, loaded)
            first = browser.video_sample()
            event["video_counter_start"] = first
            settling_total = first["total"] - startup["total"]
            settling_dropped = first["dropped"] - startup["dropped"]
            if not 0 <= settling_dropped <= settling_total:
                raise RuntimeError("Video counters reset during the declared settling window")
            if signature[0] is not None and first["geometry"] != signature[0]:
                raise RuntimeError("Browser/window geometry changed; comparisons would be invalid")
            signature[0] = first["geometry"]
            event["stage"] = "video_measure"
            pause(video_settings["sample_seconds"], health, loaded)
            last = browser.video_sample()
            event["video_counter_end"] = last
            if first["geometry"] != last["geometry"]:
                raise RuntimeError("The video window was resized or moved during measurement")
            total, dropped = last["total"] - first["total"], last["dropped"] - first["dropped"]
            if total < (60 if settings["smoke"] else 240) or not 0 <= dropped <= total:
                raise RuntimeError("Insufficient or reset video counters")
            event.update({"video_frames": total, "dropped_frames": dropped,
                          "video_width": last["width"], "video_height": last["height"],
                          "finished_at": time.monotonic(), "stage": "complete", "complete": True,
                          "video_start_command_ms": startup["command_ms"],
                          "video_settling_frames": settling_total, "video_settling_dropped_frames": settling_dropped})
            phase["events"].append(event)
            del phase["incomplete_event"]
            cycle += 1
        navigations = describe([e["navigation_ms"] for e in phase["events"]])
        scrolls = describe([e["scroll_ms"] for e in phase["events"]])
        documents = describe([e["document"]["open_ms"] for e in phase["events"]])
        frames = sum(e["video_frames"] for e in phase["events"])
        phase.update({"navigation_p95_ms": navigations["p95"], "scroll_p95_ms": scrolls["p95"],
                      "document_open_median_ms": documents["median"],
                      "video_drop_percent": sum(e["dropped_frames"] for e in phase["events"]) / frames * 100,
                      "typing_command_ms": describe([e["typing_command_ms"] for e in phase["events"]]),
                      "navigation_ms": navigations, "scroll_ms": scrolls, "document_open_ms": documents,
                      "video_geometry": signature[0], "video_frames": frames, "complete": True})
        return phase
    finally:
        if "incomplete_event" in phase:
            phase["incomplete_event"]["finished_at"] = time.monotonic()
        stop_work(loaded)
        cleanup_error = None
        try:
            verify_background_stopped(getattr(health, "background_scope", None))
        except RuntimeError as exc:
            cleanup_error = str(exc)
        try:
            browser.rest()
        except (OSError, RuntimeError) as exc:
            cleanup_error = cleanup_error or "Cannot verify that the benchmark video paused: " + str(exc)
        health.background_scope = None
        phase["elapsed_seconds"] = time.monotonic() - began
        phase["jobs"] = jobs_read(folder)
        current = folder / "current-job.json"
        phase["partial_final_job"] = False
        if current.exists():
            value = json.loads(current.read_text())
            completed = next((event for event in phase["jobs"] if event.get("started_at") == value["started_at"]), None)
            phase["partial_final_job"] = value["active"] and completed is None
            phase["last_job_elapsed_seconds_at_stop"] = completed["seconds"] if completed else max(
                0, time.monotonic() - value["started_at"])
        if any(event["code"] for event in phase["jobs"]):
            phase["complete"] = False
        if cleanup_error:
            phase["complete"] = False
            phase["cleanup_error"] = cleanup_error
        phase["system"] = health.snapshot(began)
        atomic_json(folder / "measurements.json", phase)
        if cleanup_error:
            raise RuntimeError(cleanup_error)
        if not phase["complete"] and sys.exc_info()[0] is None:
            raise RuntimeError("A background job failed; phase is invalid")


def cooldown(settings, pages, health, number):
    health.context = {"activity": "cooldown", "phase": number, "budget": 0}
    pages.update("Cooling down; no background work", number, settings["phase_count"])
    pause(settings["cooldown_seconds"], health)
    deadline = time.monotonic() + 60
    while health.read()["temperature_c"] > 70:
        if time.monotonic() > deadline:
            raise RuntimeError("CPU did not cool below 70 C within the cooldown allowance")
        pause(1, health)


def save_report(root, report, settings):
    known = {phase["phase"] for phase in report["phases"]}
    for path in sorted(root.glob("phase-*/measurements.json")):
        value = json.loads(path.read_text())
        if value["phase"] not in known:
            report["phases"].append(value)
            known.add(value["phase"])
    report["phases"].sort(key=lambda value: value["phase"])
    night = settings.get("mode") == "overnight"
    report["analysis"] = (
        {"mode": "retention", "highest_tested_comfortable_budget": None,
         "summary": report.get("retention", {}).get("summary"), "interpretation": settings["interpretation"]}
        if settings.get("mode") == "retention" else
        summarize(report["pairs"], settings["budgets"], None if night else settings["batches"],
                  minimum=settings.get("minimum_pairs_per_budget", 3))
    )
    if settings.get("office_allocator"):
        report["analysis"]["office_allocator"] = report.get("office_allocator")
    if night:
        report["analysis"]["mode"] = "overnight bounded soak, not a search for a higher budget"
    atomic_json(root / "results.json", report)
    atomic_json(root / "summary.json", report["analysis"])
    fields = ("phase", "batch", "budget", "complete", "elapsed_seconds", "navigation_p95_ms",
              "scroll_p95_ms", "document_open_median_ms", "video_drop_percent")
    with (root / "phases.csv").open("w") as file:
        writer = csv.DictWriter(file, fieldnames=fields, extrasaction="ignore")
        writer.writeheader()
        writer.writerows(report["phases"])


def bundle(root):
    # Explicit allowlist: never package profiles, browser databases or arbitrary files.
    with zipfile.ZipFile(root / "results.zip", "w", compression=zipfile.ZIP_DEFLATED) as archive:
        for name in ("plan.json", "results.json", "summary.json", "phases.csv", "progress.log",
                     "health.jsonl", "memory.jsonl", "office.jsonl", "watchdog.json"):
            path = root / name
            if path.is_file():
                archive.write(path, arcname=name)


def run_capacity(root, settings, report, pages, health, browser, office, signature, log):
    number = 0
    stop_escalating = False
    for budget in settings["budgets"]:
        consecutive_bad = 0
        for batch in range(1, settings["batches"] + 1):
            pair = {}
            order = [0, budget] if batch % 2 else [budget, 0]
            for condition in order:
                number += 1
                log(f"Phase {number}/{settings['phase_count']}: batch {batch}, job budget {condition}")
                value = activity_phase(root, settings, pages, health, browser, office, condition, number, batch, signature)
                report["phases"].append(value)
                pair["baseline" if condition == 0 else "loaded"] = value
                save_report(root, report, settings)
                cooldown(settings, pages, health, number)
            baseline = pair["baseline"]
            if baseline["video_drop_percent"] > 2 or baseline["navigation_p95_ms"] > 3000:
                raise RuntimeError("Idle baseline was already poor; no valid capacity conclusion")
            failures = quality(pair["loaded"], baseline)
            report["pairs"].append({"budget": budget, "batch": batch, **pair, "failures": failures})
            consecutive_bad = consecutive_bad + 1 if failures else 0
            log(f"Budget {budget}, batch {batch}: " + ("outside comfort thresholds" if failures else "within comfort thresholds"))
            save_report(root, report, settings)
            if consecutive_bad >= 2:
                report["stop_reason"] = "Two consecutive batches exceeded comfort thresholds; no higher budgets attempted"
                stop_escalating = True
                break
        rows = [p for p in report["pairs"] if p["budget"] == budget]
        if any(p["failures"] for p in rows):
            report.setdefault("stop_reason", "A comfort pair failed; higher budgets were not attempted")
            stop_escalating = True
        if stop_escalating:
            break
    report["complete"] = number == settings["phase_count"]
    report["all_planned_levels_tested"] = report["complete"]


def run_overnight(root, settings, report, pages, health, browser, office, signature, log):
    """Repeat bounded pairs with real quiet gaps; only ever reduce the budget set."""
    active = list(settings["budgets"])
    counts = {budget: 0 for budget in active}
    report["rests"] = []
    report["retired_budgets"] = []
    number = pairs = 0
    end = health.deadline - 10  # Leave time for normal saving and app shutdown.
    allowance = 2 * settings["estimated_phase_seconds"] + 30
    while time.monotonic() + allowance < end:
        budget = active[pairs % len(active)]
        batch = counts[budget] + 1
        pair = {}
        for condition in ([0, budget] if batch % 2 else [budget, 0]):
            number += 1
            log(f"Overnight phase {number}: budget {condition}, pair {pairs + 1}")
            value = activity_phase(root, settings, pages, health, browser, office, condition, number, batch, signature)
            report["phases"].append(value)
            pair["baseline" if condition == 0 else "loaded"] = value
            save_report(root, report, settings)
            cooldown(settings, pages, health, number)
        baseline = pair["baseline"]
        if baseline["video_drop_percent"] > 2 or baseline["navigation_p95_ms"] > 3000:
            raise RuntimeError("Overnight idle control was poor; stopping instead of adding load")
        failures = quality(pair["loaded"], baseline)
        report["pairs"].append({"budget": budget, "batch": batch, **pair, "failures": failures})
        counts[budget] += 1
        pairs += 1
        if failures:
            retired = [value for value in active if value >= budget]
            active = [value for value in active if value < budget]
            report["retired_budgets"].append({"pair": pairs, "budgets": retired, "reasons": failures})
            log(f"Comfort degraded at budget {budget}; retiring it and any higher budgets")
        save_report(root, report, settings)
        browser.rest()  # Both phase workload wrappers have already been stopped.
        health.context = {"activity": "quiet_rest", "phase": number, "budget": 0}
        if not active:
            report["stop_reason"] = "No comfortable configured overnight budgets remain"
            return
        rest = min(settings["rest_seconds"], max(0, end - time.monotonic()))
        pages.update("Quiet rest: video paused; no background jobs", number, settings["phase_count"])
        log(f"Quiet rest for {rest:.0f} seconds; no background job")
        began = time.monotonic()
        pause(rest, health)
        report["rests"].append({"started_elapsed_seconds": settings["max_seconds"] - (health.deadline - began),
                                "seconds": time.monotonic() - began})
        save_report(root, report, settings)
        if settings["smoke"]:
            report["complete"] = True
            report["duration_reached"] = False
            return
    browser.rest()
    health.context = {"activity": "final_quiet_rest", "phase": number, "budget": 0}
    pages.update("Final quiet rest; finishing at the configured duration", number, settings["phase_count"])
    pause(max(0, end - time.monotonic()), health)
    report["complete"] = True
    report["duration_reached"] = True
    report["valid_pairs_by_budget"] = {str(key): value for key, value in counts.items()}


def office_details(root, report, health, office):
    health.memory.require_contained("office", office.child.pid)
    health.memory.require_contained("office", office.server_pid)
    if office.allocator is not None:
        office.allocator.connect_server(office.server_pid)
    report["office_automation"] = {"protocol": "persistent UNO bridge",
                                  "open_documents_between_actions": 0, "app_recycling": False}
    report["libreoffice_version"] = subprocess.check_output(
        ["libreoffice", f"-env:UserInstallation={(root / 'office-profile').as_uri()}", "--version"],
        text=True, timeout=5,
    ).strip()


def observe_office_failure(health, office):
    if office is None or not office.last_failure:
        return
    try:
        # Later read-only observation, not the instant of the UNO exception.
        office.last_failure["memory_observation"] = health.checkpoint_memory()
    except (OSError, ValueError, KeyError, RuntimeError) as exc:
        office.last_failure["memory_observation_error"] = type(exc).__name__


def inside(root):
    root = Path(root).resolve()
    settings = json.loads((root / "plan.json").read_text())
    report = {"schema": 1, "complete": False, "phases": [], "pairs": [], "plan": settings,
              "metrics_note": "WebDriver scroll includes command dispatch and two animation frames, not hardware flip "
                              "or physical input-to-photon latency. Wayland sync is an event-loop response proxy."}
    browser = office = pages = probe = None
    health = Health(root, lambda reason: os.kill(os.getpid(), signal.SIGTERM), settings["max_seconds"])
    health.heartbeat = watchdog.Heartbeat(root)
    log_file = (root / "progress.log").open("a", buffering=1)
    def log(message):
        line = f"{datetime.datetime.now(datetime.timezone.utc).isoformat()} {message}"
        print(line, flush=True)
        log_file.write(line + "\n")
    try:
        observed = budget_observation()
        if (observed["memory.high"] != str(3072 * 1024**2) or observed["memory.max"] != str(4096 * 1024**2)
                or observed["memory.swap.max"] != "0"
                or observed["pids.max"] != "512"):
            raise RuntimeError("Could not verify the private app scope's memory/swap/task cap")
        report["foreground_scope"] = observed
        health.start()
        writer_document(root / "fixture.odt")
        pipe = "whiterosebench" + secrets.token_hex(16)
        atomic_json(root / "session.json", {"office_pipe": pipe})
        if settings.get("mode") == "retention":
            log("Starting one private Office instance for warm/repeat/recover measurements; no browser or job")
            if settings.get("office_allocator"):
                probe = allocator.Probe(root)
                report["office_allocator"] = probe.report
            office = Office(root, SCRIPT, pipe, allocator=probe)
            office_details(root, report, health, office)
            retention.run(root, settings, report, health, office, pause, log)
        else:
            clip = root / "fixture.mp4"
            inputs = json.loads((root / "inputs.json").read_text())
            source = inputs.get("clip")
            if source:
                log("Copying the explicitly selected local fixture; no re-encoding")
                shutil.copyfile(source, clip)
            else:
                log("Preparing generated local fixtures under the two-worker budget")
                subprocess.run(
                    [str(ROOT / "scripts/dev-job"), "--scope", "required", "--jobs", "2", "--memory-max-mib", "1024",
                     "--runtime-max-seconds", "120", "--status-file", str(root / "fixture-scope.json"),
                     "--", "ffmpeg", "-hide_banner", "-loglevel", "error", "-n",
                     "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=60", "-t", "12", "-an", "-c:v", "libx264",
                     "-preset", "veryfast", "-crf", "20", "-pix_fmt", "yuv420p", "-threads", "2", str(clip)],
                    check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=150,
                )
            metadata = json.loads(subprocess.check_output(
                ["ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-select_streams", "v:0",
                 "-show_entries", "stream=codec_name,width,height,r_frame_rate", "-of", "json", str(clip)],
                timeout=10,
            ))["streams"]
            if not metadata or metadata[0].get("codec_name") != "h264":
                raise RuntimeError("The local fixture must contain H.264 video")
            video = metadata[0]
            if not (0 < video["width"] <= 1920 and 0 < video["height"] <= 1080 and 0 < Fraction(video["r_frame_rate"]) <= 60):
                raise RuntimeError("The local fixture exceeds the 1080p60 safety preset")
            report["video_fixture"] = video
            pages = Pages(root, clip, settings["estimated_seconds"], settings["keep_awake"],
                          hard_deadline=health.deadline,
                          phase_estimate=None if settings.get("mode") == "overnight" else settings["estimated_phase_seconds"])
            if settings.get("mode") == "overnight":
                pages.deadline = health.deadline - 10
            pages.start()
            log("Starting private Firefox and LibreOffice instances; existing profiles are not used")
            browser = Browser(root, pages, settings["tabs"], **inputs["browser_tools"])
            health.memory.require_contained("browser", browser.child.pid)
            if type(browser.browser_pid) is not int or browser.browser_pid <= 0:
                raise RuntimeError("Firefox did not report its process ID; cannot verify browser containment")
            health.memory.require_contained("browser", browser.browser_pid)
            if settings["keep_awake"]:
                deadline = time.monotonic() + 3
                while not browser.script("return window.benchWakeLock===true"):
                    if time.monotonic() >= deadline:
                        raise RuntimeError("Browser could not acquire the requested temporary screen wake lock")
                    pause(.1, health)
            office = Office(root, SCRIPT, pipe)
            office_details(root, report, health, office)
            report["firefox_version"] = browser.version
            report["browser_tools_source"] = inputs["browser_tools_source"]
            report["browser_tools_provenance"] = inputs["browser_tools_provenance"]
            report["browser_host_limitations"] = browser.host_limitations
            signature = [None]
            # Exclude profile/service startup from the first paired baseline.
            browser.browse(pages, 0)
            office.action()
            browser.video_start(pages)
            pause(5 if settings["smoke"] else 15, health)
            browser.rest()
            if settings.get("mode") == "overnight":
                run_overnight(root, settings, report, pages, health, browser, office, signature, log)
            else:
                run_capacity(root, settings, report, pages, health, browser, office, signature, log)
        outcome = "Finished" if report["complete"] else "Ended early: " + report.get("stop_reason", "incomplete study")
        log(outcome + ". Results are local; no upload was performed.")
    except (Exception, KeyboardInterrupt) as exc:
        report["stop_reason"] = health.reason or str(exc) or "Stopped by user"
        log("Stopped: " + report["stop_reason"])
        observe_office_failure(health, office)
    finally:
        cleanup_errors = []
        try:
            health.heartbeat.publish(min(time.monotonic() + watchdog.CLEANUP_SECONDS,
                                         health.deadline + watchdog.CLEANUP_SECONDS), "cleanup")
        except OSError:
            cleanup_errors.append("cleanup_heartbeat_failed")
            report["complete"] = False
        health.stop()
        report["health_stop"] = health.reason
        report["activity_time_limit_seconds"] = settings["max_seconds"]
        report["cleanup_allowance_seconds"] = 30
        report["health"] = health.snapshot(0)
        report["health_extrema"] = health.extrema
        report["full_health_timeseries"] = "health.jsonl"
        report["memory_diagnostics"] = {"file": "memory.jsonl", "samples": health.memory_samples,
                                        "interval_seconds": INTERVAL_SECONDS, "error": health.memory_error}
        report["displays"] = health.displays
        if office is not None and office.last_failure:
            report["office_failure"] = office.last_failure
        # Save partial evidence before cleanup; a hung app must not hide it.
        save_report(root, report, settings)
        stop_owned_scopes(root)
        for client in (probe, browser, office, pages):
            if client is not None:
                try:
                    client.close()
                except (OSError, RuntimeError, subprocess.SubprocessError) as exc:
                    cleanup_errors.append(type(exc).__name__)
        if cleanup_errors:
            report["cleanup_errors"] = cleanup_errors
            report["complete"] = False
            save_report(root, report, settings)
        log_file.close()
        bundle(root)
    return 0 if report["complete"] else 2


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    preparation = sub.add_parser("prepare-tools",
                                 help="explicitly prepare checkout-local Mozilla tools; no system install")
    preparation.add_argument("--build-driver", action="store_true",
                             help="explicitly build the published driver source with Cargo.lock instead of a binary release")
    sub.add_parser("prepare-office-allocator", help="explicitly build the optional local glibc snapshot probe")
    for name in ("plan", "run", "overnight"):
        command = sub.add_parser(name)
        command.add_argument("--budgets", default="1,2", help="ascending worker budgets; up to four, never unrestricted")
        command.add_argument("--batches", type=int, default=3,
                             help="pairs per budget; in overnight mode, minimum pairs needed for a recommendation")
        command.add_argument("--phase-seconds", type=int, default=60)
        command.add_argument("--max-minutes", type=int, default=30)
        command.add_argument("--tabs", type=int, default=3)
        command.add_argument("--workload", choices=("daily-mix", "office-retention"), default="daily-mix",
                             help="paired daily-use work, or a short Office-only warm/repeat/recover diagnostic")
        command.add_argument("--iterations", type=int, help="Office retention repetitions, 1..100 (default 50)")
        command.add_argument("--office-allocator", action="store_true",
                             help="opt-in startup glibc snapshots for office-retention only; diagnostic, not timing")
        command.add_argument("--smoke", action="store_true", help="short wiring check, not a capacity estimate")
        command.add_argument("--output")
        command.add_argument("--clip", help="reuse a selected local MP4 fixture (at most 64 MiB), avoiding re-encoding")
        command.add_argument("--firefox", help="explicit native Firefox binary; select together with --geckodriver")
        command.add_argument("--geckodriver", help="explicit native driver; otherwise use prepared checkout-local tools")
        command.add_argument("--keep-awake", action="store_true",
                              help="opt in to a temporary browser screen wake lock; can keep the desktop unlocked")
        command.add_argument("--hours", type=float, help="overnight only: 0.5..8 hours (default 8)")
        command.add_argument("--rest-minutes", type=int, default=3, help="overnight only: 3..15 quiet minutes between pairs")
        if name == "plan":
            command.add_argument("--overnight", action="store_true", help="preview the bounded overnight preset")
    for name in ("report", "stop", "_inside", "_office", "_worker"):
        command = sub.add_parser(name)
        command.add_argument("directory")
        if name == "_worker":
            command.add_argument("phase")
        if name == "_office":
            modes = command.add_mutually_exclusive_group()
            modes.add_argument("--ping", action="store_true")
            modes.add_argument("--serve", action="store_true")
    args = parser.parse_args(argv)
    try:
        if args.action == "prepare-office-allocator":
            if not os.environ.get("WHITEROSE_DEV_JOB_ACTIVE"):
                return subprocess.call([str(ROOT / "scripts/dev-job"), "--", sys.executable, "-B", str(SCRIPT),
                                        "prepare-office-allocator"], cwd=ROOT)
            print(json.dumps(allocator.build(), indent=2))
            return 0
        if args.action == "prepare-tools":
            if not os.environ.get("WHITEROSE_DEV_JOB_ACTIVE"):
                return subprocess.call(
                    [str(ROOT / "scripts/dev-job"), "--scope", "required", "--memory-max-mib",
                     "2048" if args.build_driver else "1024",
                     "--runtime-max-seconds", "1800" if args.build_driver else "600",
                     "--", sys.executable, "-B", str(SCRIPT), "prepare-tools",
                     *(["--build-driver"] if args.build_driver else [])],
                    cwd=ROOT,
                )
            print(json.dumps(prepare(build_from_source=args.build_driver), indent=2))
            return 0
        if args.action == "_office":
            if args.serve:
                return office_serve(args.directory)
            print(json.dumps(office_action(args.directory, args.ping)))
            return 0
        if args.action == "_worker":
            return worker(Path(args.directory).resolve(), Path(args.phase).resolve())
        if args.action in ("stop", "report", "_inside"):
            root = Path(args.directory).resolve()
            if not (root / MARKER).is_file():
                raise ValueError("not a WhiteRose daily-use benchmark directory")
            if args.action == "stop":
                (root / "STOP").touch()
                print("Stop requested; only this run's test applications/jobs will be closed.")
                return 0
            if args.action == "report":
                print((root / "summary.json").read_text())
                return 0
            for sig in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
                signal.signal(sig, lambda _signum, _frame: (_ for _ in ()).throw(KeyboardInterrupt()))
            return inside(root)
        settings = plan(args, hardware())
        if args.action == "plan":
            print(json.dumps(settings, indent=2))
            return 0
        if os.environ.get("WHITEROSE_DEV_JOB_ACTIVE") or not os.environ.get("WAYLAND_DISPLAY") or not os.environ.get("WHITEROSE_SOCKET"):
            raise ValueError("Run in the physical WhiteRose Wayland desktop, outside dev-job")
        if settings["hardware"]["ram_gib"] < 12:
            raise ValueError("This conservative preset requires at least 12 GiB RAM")
        retaining = settings["mode"] == "retention"
        selected_tools, tools_source = ({}, "not used") if retaining else browser_tools(args.firefox, args.geckodriver)
        tools_provenance = {} if retaining else browser_provenance(selected_tools)
        dependencies = ("systemd-run", "systemctl", "libreoffice") if retaining else (
            "systemd-run", "systemctl", "libreoffice", "ffmpeg", "ffprobe", "go")
        for tool in dependencies:
            if not shutil.which(tool):
                raise ValueError(f"Missing dependency: {tool}. No packages were installed.")
        if not importlib.util.find_spec("uno") or not manager_available():
            raise ValueError("Python UNO and a working systemd user manager are required; no unbounded fallback")
        if settings.get("office_allocator"):
            allocator.selected()  # Fail before creating a run; never build/download implicitly.
        source = None
        if args.clip:
            source = Path(args.clip).resolve(strict=True)
            if source.suffix.lower() != ".mp4" or not source.is_file() or not 0 < source.stat().st_size <= 64 * 1024**2:
                raise ValueError("the selected clip must be a nonempty local .mp4 of at most 64 MiB")
        stamp = datetime.datetime.now().strftime("%Y%m%d-%H%M%S") + "-" + secrets.token_hex(3)
        root = Path(args.output or ROOT / "build/day-bench" / stamp).resolve()
        root.mkdir(mode=0o700, parents=True, exist_ok=False)
        (root / MARKER).write_text("1\n")
        atomic_json(root / "plan.json", settings)
        atomic_json(root / "inputs.json", {"clip": str(source) if source else None,
                                          "browser_tools": selected_tools, "browser_tools_source": tools_source,
                                          "browser_tools_provenance": tools_provenance})
        print(f"Estimated {math_minutes(settings['estimated_seconds'])}; hard stop at {settings['max_seconds'] // 60} minutes. "
              "Use only on a ventilated, AC-powered laptop. Leave the test windows alone.", flush=True)
        print(f"Results: {root}\nStop: scripts/bench-day stop {root}", flush=True)
        unit = "whiterose-day-" + secrets.token_hex(16) + ".scope"
        def request_stop(_signum, _frame):
            (root / "STOP").touch()
        previous = {sig: signal.signal(sig, request_stop) for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)}
        try:
            code, observed = watchdog.supervise(
                root, unit, scope_command(unit, settings["max_seconds"],
                                          [sys.executable, "-B", str(SCRIPT), "_inside", str(root)]),
                settings["max_seconds"],
            )
            finalize_watchdog(root, observed)
            if observed["status"] != "complete":
                print("bench-day: independent supervisor: " + (observed["reason"] or observed["status"]),
                      file=sys.stderr)
            return code if observed["status"] == "complete" else 2
        finally:
            for sig, handler in previous.items():
                signal.signal(sig, handler)
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as exc:
        print("bench-day: " + str(exc), file=sys.stderr)
        return 2


def math_minutes(seconds):
    if seconds >= 3600:
        return f"{int(seconds) // 3600}:{int(seconds) // 60 % 60:02}:{int(seconds) % 60:02}"
    return f"{int(seconds) // 60}:{int(seconds) % 60:02}"


def finalize_watchdog(root, observed):
    path = root / "results.json"
    try:
        report = json.loads(path.read_text())
        if not isinstance(report, dict):
            raise ValueError("Controller result must be an object")
    except FileNotFoundError:
        report = {"schema": 1, "complete": False}
    except ValueError:
        path.rename(root / "results.invalid.json")
        report = {"schema": 1, "complete": False}
    if observed["status"] == "complete" and report.get("complete") is not True:
        observed["status"] = "workload_failed"
        observed["reason"] = "Controller did not publish a completed result"
        watchdog.atomic_json(root / "watchdog.json", observed)
    report["watchdog"] = observed
    if observed["status"] != "complete":
        report["complete"] = False
        report.setdefault("stop_reason", observed["reason"] or "Independent supervision or cleanup failed")
        report["qualification"] = {"status": "incomplete", "capacity_recommendation": None}
        summary_path = root / "summary.json"
        try:
            summary = json.loads(summary_path.read_text())
            if not isinstance(summary, dict):
                raise ValueError("Controller summary must be an object")
        except FileNotFoundError:
            summary = {}
        except ValueError:
            summary_path.rename(root / "summary.invalid.json")
            summary = {}
        summary["highest_tested_comfortable_budget"] = None
        summary["watchdog_status"] = observed["status"]
        atomic_json(summary_path, summary)
        report["analysis"] = summary
    atomic_json(path, report)
    bundle(root)
