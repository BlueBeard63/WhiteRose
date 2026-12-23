"""Independent, payload-free supervision outside the benchmark's app scope."""
import json
import math
import os
from pathlib import Path
import re
import subprocess
import threading
import time

from .memory import identity, membership

STARTUP_SECONDS = 15
HEARTBEAT_SECONDS = 5
CLEANUP_SECONDS = 30
UNIT_CLEANUP_SECONDS = 10
POLL_SECONDS = .2
MAX_UNITS = 1024
DAY_UNIT = re.compile(r"whiterose-day-[0-9a-f]{32}\.scope")
DEV_UNIT = re.compile(r"whiterose-dev-[0-9a-f]{32}\.scope")


def atomic_json(path, value):
    temporary = path.with_suffix(path.suffix + ".tmp")
    temporary.write_text(json.dumps(value, separators=(",", ":")) + "\n")
    temporary.replace(path)


def small_json(path):
    with path.open("rb") as stream:
        value = stream.read(4097)
    if len(value) > 4096:
        raise ValueError("Supervisor metadata exceeds 4 KiB")
    return json.loads(value)


def own_group():
    return next(line[3:] for line in Path("/proc/self/cgroup").read_text().splitlines() if line.startswith("0::"))


class Heartbeat:
    def __init__(self, root):
        self.path = Path(root) / "heartbeat.json"
        self.pid = os.getpid()
        self.start = identity(Path("/proc") / str(self.pid))[1]
        self.group = own_group()
        self.lock = threading.Lock()
        self.cleaning = False

    def publish(self, deadline, state="active"):
        with self.lock:
            if state == "active" and self.cleaning:
                return  # An in-flight health sample must not undo cleanup.
            if state == "cleanup":
                self.cleaning = True
            atomic_json(self.path, {"pid": self.pid, "start_ticks": self.start, "scope": self.group,
                                    "at": time.monotonic(), "deadline": deadline, "state": state})


class Watchdog:
    """A live health-thread heartbeat is required, not merely a live launcher."""
    def __init__(self, root, unit, maximum_seconds, *, proc_root=Path("/proc")):
        if not DAY_UNIT.fullmatch(unit):
            raise ValueError("Not an owned foreground unit")
        self.root, self.unit, self.maximum = Path(root), unit, maximum_seconds
        self.proc_root = proc_root
        self.group = own_group()
        self.began = time.monotonic()
        self.last_at = self.began
        self.last_boot = time.clock_gettime(time.CLOCK_BOOTTIME)
        self.controller = None
        self.active_deadline = None
        self.cleanup_deadline = None
        self.checks = 0
        self.outside_verified = False

    def check(self):
        now = time.monotonic()
        boot = time.clock_gettime(time.CLOCK_BOOTTIME)
        self.checks += 1
        if boot - self.last_boot - (now - self.last_at) > 2:
            return "System suspended; independent watchdog stopped the run"
        if now - self.last_at > HEARTBEAT_SECONDS:
            return "Independent watchdog scheduling gap exceeded five seconds"
        self.last_at, self.last_boot = now, boot
        if (self.root / "STOP").exists():
            return "Stopped by user"
        try:
            beat = small_json(self.root / "heartbeat.json")
        except FileNotFoundError:
            return "Controller did not publish its startup heartbeat" if now - self.began > STARTUP_SECONDS else None
        except (OSError, ValueError):
            return "Controller heartbeat is unreadable or invalid"
        try:
            return self.validate(beat, now)
        except (OSError, ValueError, TypeError, KeyError, IndexError):
            return "Controller heartbeat or process identity is invalid"

    def validate(self, beat, now):
        for key in ("at", "deadline"):
            if type(beat[key]) not in (int, float) or not math.isfinite(beat[key]):
                raise ValueError("Invalid clock")
        if type(beat["pid"]) is not int or beat["pid"] <= 0 or type(beat["start_ticks"]) is not int:
            raise ValueError("Invalid process identity")
        scope = beat["scope"]
        if (not isinstance(scope, str) or not scope.startswith("/") or ".." in scope.split("/")
                or not scope.endswith("/" + self.unit)):
            raise ValueError("Unexpected workload scope")
        if self.group == scope or self.group.startswith(scope + "/"):
            return "Independent watchdog is inside the workload memory cap"
        controller = (beat["pid"], beat["start_ticks"], scope)
        if self.controller is not None and self.controller != controller:
            return "Controller identity changed; refusing a hidden restart"
        age = now - beat["at"]
        if age < 0 or beat["at"] < self.began or beat["deadline"] < beat["at"]:
            return "Controller heartbeat has invalid clock ordering"
        if beat["state"] == "active":
            if self.cleanup_deadline is not None:
                return "Controller resumed work after entering cleanup"
            if self.active_deadline is None:
                if beat["deadline"] > self.began + STARTUP_SECONDS + self.maximum:
                    return "Controller deadline exceeds the declared time allowance"
                self.active_deadline = beat["deadline"]
            if beat["deadline"] != self.active_deadline:
                return "Controller changed its activity deadline"
            if now >= self.active_deadline:
                return "Maximum configured run time reached"
            if age > HEARTBEAT_SECONDS:
                return "Controller health heartbeat stalled for over five seconds"
        elif beat["state"] == "cleanup":
            if self.active_deadline is None:
                return "Controller entered cleanup before monitoring was verified"
            if beat["deadline"] > min(beat["at"] + CLEANUP_SECONDS, self.active_deadline + CLEANUP_SECONDS):
                return "Controller cleanup exceeds the declared allowance"
            if self.cleanup_deadline is None:
                self.cleanup_deadline = beat["deadline"]
            if self.cleanup_deadline != beat["deadline"]:
                return "Controller changed its cleanup deadline"
            if now >= self.cleanup_deadline:
                return "Controller cleanup exceeded thirty seconds"
        else:
            return "Controller heartbeat has an unknown state"
        target = self.proc_root / str(beat["pid"])
        try:
            if identity(target)[1] != beat["start_ticks"] or not membership(target, scope):
                return "Controller exited, changed identity or left its owned scope"
        except FileNotFoundError:
            # systemd-run may still be reaping a controller that finished cleanup.
            if beat["state"] != "cleanup" or self.controller != controller:
                return "Controller exited without a verified cleanup transition"
        self.controller = controller
        self.outside_verified = True
        return None


def child_units(root):
    """Only generated metadata directly inside this run; never follow symlinks."""
    root = Path(root)
    paths = [root / "fixture-scope.json"]
    count = 0
    for entries, folder in enumerate(root.iterdir(), 1):
        if entries > MAX_UNITS * 2:
            raise ValueError("Too many benchmark directory entries")
        if not re.fullmatch(r"phase-\d{3,}", folder.name) or folder.is_symlink() or not folder.is_dir():
            continue
        count += 1
        if count >= MAX_UNITS:
            raise ValueError("Too many benchmark scopes")
        paths.append(folder / "scope.json")
    units = set()
    for path in paths:
        if path.is_symlink():
            raise ValueError("Scope metadata must not be a symlink")
        try:
            value = small_json(path)
        except FileNotFoundError:
            continue
        unit = value["unit"]
        if not isinstance(unit, str) or not DEV_UNIT.fullmatch(unit):
            raise ValueError("Not an owned development unit")
        units.add(unit)
    return sorted(units)


def unit_command(arguments, deadline):
    remaining = deadline - time.monotonic()
    if remaining <= 0:
        raise TimeoutError("Owned-unit cleanup time allowance exhausted")
    return subprocess.run(["systemctl", "--user", *arguments], text=True, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, timeout=min(2, remaining))


def empty_unit(unit, deadline):
    value = unit_command(["show", "--property=LoadState", "--property=ActiveState",
                          "--property=ControlGroup", unit], deadline)
    fields = dict(line.split("=", 1) for line in value.stdout.splitlines() if "=" in line)
    if fields.get("LoadState") == "not-found":
        return True
    if value.returncode or fields.get("LoadState") != "loaded":
        raise RuntimeError("Cannot verify owned-unit state")
    group = fields.get("ControlGroup")
    if group:
        path = Path(group)
        if not path.is_absolute() or ".." in path.parts or path.name != unit:
            raise ValueError("Unexpected owned-unit cgroup")
        try:
            return int((Path("/sys/fs/cgroup") / str(path).lstrip("/") / "pids.current").read_text()) == 0
        except FileNotFoundError:
            pass  # Only a collected inactive unit is accepted below.
    return fields.get("ActiveState") in ("inactive", "failed") and not group


def cleanup(root, foreground):
    """Stop exact owned units, escalate if needed, and return explicit failures."""
    if not DAY_UNIT.fullmatch(foreground):
        raise ValueError("Not an owned foreground unit")
    deadline = time.monotonic() + UNIT_CLEANUP_SECONDS
    errors = []
    units = {foreground}
    # Re-read after stopping the foreground: it cannot create another worker.
    for _ in range(2):
        try:
            units.update(child_units(root))
        except (OSError, ValueError, TypeError, KeyError):
            errors.append({"code": "invalid_child_scope_metadata"})
        ordered = [foreground, *sorted(units - {foreground})]
        for unit in ordered:
            try:
                unit_command(["stop", "--no-block", unit], deadline)
            except (OSError, subprocess.SubprocessError):
                errors.append({"unit": unit, "code": "stop_failed"})
        grace = min(deadline, time.monotonic() + 2)
        remaining = set(ordered)
        while remaining:
            for unit in list(remaining):
                try:
                    if empty_unit(unit, deadline):
                        remaining.remove(unit)
                except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
                    errors.append({"unit": unit, "code": "verification_failed"})
                    remaining.remove(unit)
            if not remaining or time.monotonic() >= grace:
                break
            time.sleep(.1)
        for unit in remaining:
            try:
                unit_command(["kill", "--kill-whom=all", "--signal=SIGKILL", unit], deadline)
                until = min(deadline, time.monotonic() + 1)
                verified = empty_unit(unit, deadline)
                while not verified and time.monotonic() < until:
                    time.sleep(.05)
                    verified = empty_unit(unit, deadline)
                if not verified:
                    errors.append({"unit": unit, "code": "termination_unverified"})
            except (OSError, ValueError, RuntimeError, subprocess.SubprocessError):
                errors.append({"unit": unit, "code": "termination_unverified"})
    return errors


def supervise(root, unit, command, maximum_seconds):
    watcher = Watchdog(root, unit, maximum_seconds)
    child = subprocess.Popen(command)
    reason = None
    try:
        while child.poll() is None:
            reason = watcher.check()
            if reason:
                (Path(root) / "STOP").touch()
                break
            time.sleep(POLL_SECONDS)
    except (Exception, KeyboardInterrupt) as exc:
        reason = "Independent watchdog failed: " + type(exc).__name__
    finally:
        errors = cleanup(root, unit)
        try:
            code = child.wait(timeout=2)
        except subprocess.TimeoutExpired:
            child.kill()  # Our unreaped launcher, never an arbitrary process PID.
            try:
                code = child.wait(timeout=2)
            except subprocess.TimeoutExpired:
                code = None
                errors.append({"code": "launcher_unreaped"})
            errors.append({"code": "launcher_required_kill"})
    status = "stopped" if reason else "complete" if code == 0 else "workload_failed"
    if not watcher.outside_verified:
        reason = reason or "Independent monitoring was not verified"
        status = "stopped"
    if errors:
        status = "cleanup_failed"
    value = {"status": status, "reason": reason, "launcher_exit_code": code, "cleanup_errors": errors,
             "outside_workload_cap_verified": watcher.outside_verified, "checks": watcher.checks,
             "heartbeat_limit_seconds": HEARTBEAT_SECONDS, "controller_cleanup_limit_seconds": CLEANUP_SECONDS,
             "owned_unit_cleanup_limit_seconds": UNIT_CLEANUP_SECONDS}
    atomic_json(Path(root) / "watchdog.json", value)
    return (0 if status == "complete" else 2), value
