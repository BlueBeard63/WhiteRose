"""Read-only Linux measurements and conservative unattended stop conditions."""
import ctypes
from collections import deque
import json
import math
import os
from pathlib import Path
import shutil
import socket
import threading
import time

from .statistics import describe
from .memory import MemoryDiagnostics, INTERVAL_SECONDS, JOURNAL_MAX_BYTES

MEMORY_FULL_LIMIT_PERCENT = 1.0
MEMORY_FULL_SUSTAIN_SECONDS = 5.0


class Health:
    def __init__(self, output, on_abort, maximum_seconds, reserve_gib=4):
        self.output = Path(output)
        self.on_abort = on_abort
        self.deadline = time.monotonic() + maximum_seconds
        self.reserve_kib = reserve_gib * 1024**2
        self.done = threading.Event()
        self.lock = threading.Lock()
        self.samples = deque(maxlen=7200)
        self.syncs = deque(maxlen=36000)
        self.pending = None
        self.reason = None
        self.hot = 0
        self.memory_pressure_seconds = 0.0
        self.thermal = [p / "temp" for p in Path("/sys/class/thermal").glob("thermal_zone*")
                        if (p / "type").read_text().strip() == "x86_pkg_temp"]
        self.mains = [p / "online" for p in Path("/sys/class/power_supply").iterdir()
                      if (p / "type").read_text().strip() == "Mains"]
        self.threads = []
        self.unlocked = threading.Event()
        self.displays = []
        self.extrema = {"samples": 0, "max_temperature_c": None, "min_available_kib": None}
        self.journal = None
        group = next(line[3:] for line in Path("/proc/self/cgroup").read_text().splitlines() if line.startswith("0::"))
        self.scope = Path("/sys/fs/cgroup" + group)
        self.background_scope = None
        self.context = {"activity": "startup", "budget": 0}
        self.memory = MemoryDiagnostics(self.scope)
        self.memory_journal = None
        self.next_memory_at = 0
        self.memory_samples = 0
        self.memory_error = None
        self.memory_lock = threading.Lock()
        self.heartbeat = None

    def read(self):
        with self.lock:
            latest_sync = self.syncs[-1].copy() if self.syncs else None
            pending_sync = self.pending
        memory = {k: int(v.split()[0]) for k, v in
                  (line.split(":", 1) for line in Path("/proc/meminfo").read_text().splitlines())}
        cpu = [int(v) for v in Path("/proc/stat").read_text().splitlines()[0].split()[1:]]
        vm = dict(line.split() for line in Path("/proc/vmstat").read_text().splitlines())
        pressure = {}
        for resource in ("cpu", "io", "memory"):
            for line in Path(f"/proc/pressure/{resource}").read_text().splitlines():
                name, *fields = line.split()
                pressure[f"{resource}_{name}"] = int(dict(p.split("=") for p in fields)["total"])
        def memory_current(folder):
            try:
                return int((folder / "memory.current").read_text()) if folder is not None else None
            except OSError:
                return None
        return {"at": time.monotonic(), "boottime": time.clock_gettime(time.CLOCK_BOOTTIME),
                "wall_time": time.time(), "available_kib": memory["MemAvailable"], "total_kib": memory["MemTotal"],
                "latest_wayland_sync_ms": latest_sync["ms"] if latest_sync else None,
                "wayland_sync_sample_age_seconds": time.monotonic() - latest_sync["at"] if latest_sync else None,
                "wayland_pending_seconds": time.monotonic() - pending_sync if pending_sync is not None else None,
                "foreground_memory_bytes": memory_current(self.scope),
                "background_memory_bytes": memory_current(self.background_scope), "context": self.context,
                "temperature_c": max((int(p.read_text()) / 1000 for p in self.thermal), default=None),
                "ac_power": any(p.read_text().strip() == "1" for p in self.mains),
                "disk_free_bytes": shutil.disk_usage(self.output).free, "swap_out_pages": int(vm["pswpout"]),
                "cpu_total": sum(cpu[:8]), "cpu_idle": cpu[3] + cpu[4], "pressure_us": pressure}

    def check(self, sample, previous=None):
        if sample["temperature_c"] is None or not 0 < sample["temperature_c"] < 120:
            return "CPU temperature sensor is missing or invalid; unattended testing is disabled"
        if not sample["ac_power"]:
            return "AC power disconnected or cannot be verified"
        if sample["available_kib"] < max(self.reserve_kib, sample["total_kib"] * .25):
            return "Available memory fell below the 4 GiB / 25% reserve"
        if sample["disk_free_bytes"] < 5 * 1024**3:
            return "Free space fell below 5 GiB"
        if sample["temperature_c"] >= 90:
            return "CPU package reached 90 C"
        self.hot = self.hot + 1 if sample["temperature_c"] >= 85 else 0
        if self.hot >= 3:
            return "CPU package stayed at or above 85 C for three samples"
        if previous and sample["swap_out_pages"] - previous["swap_out_pages"] >= 4096:
            return "New swap-out activity exceeded the conservative limit"
        if previous:
            elapsed = sample["at"] - previous["at"]
            if not math.isfinite(elapsed) or elapsed <= 0:
                return "Health timestamps did not advance; measurements are invalid"
            if "boottime" in sample and "boottime" in previous:
                if sample["boottime"] - previous["boottime"] - elapsed > 2:
                    return "System suspended; foreground timing is invalid after resume"
            if elapsed > 5:
                return "Health sample gap exceeded five seconds; measurements are invalid"
            stalled = sample["pressure_us"]["memory_full"] - previous["pressure_us"]["memory_full"]
            if stalled < 0:
                return "Memory pressure counter went backwards; measurements are invalid"
            percent = stalled / elapsed / 1e4
            # PSI measures stalled time, not RAM occupancy. Keep the same 1%
            # limit, but require consecutive elevated intervals covering five
            # seconds. A single cache/reclaim spike must not end an eight-hour
            # study; any healthy interval resets confirmation immediately.
            self.memory_pressure_seconds = (
                self.memory_pressure_seconds + elapsed if percent > MEMORY_FULL_LIMIT_PERCENT else 0.0
            )
        else:
            elapsed, stalled, percent = None, None, None
            self.memory_pressure_seconds = 0.0
        sample["memory_pressure"] = {
            "full_percent": percent, "sample_seconds": elapsed,
            "stall_ms": stalled / 1000 if stalled is not None else None,
            "above_limit_seconds": self.memory_pressure_seconds,
            "limit_percent": MEMORY_FULL_LIMIT_PERCENT, "required_seconds": MEMORY_FULL_SUSTAIN_SECONDS,
        }
        if self.memory_pressure_seconds >= MEMORY_FULL_SUSTAIN_SECONDS:
            return (f"Memory full-stall pressure exceeded {MEMORY_FULL_LIMIT_PERCENT:g}% for "
                    f"{self.memory_pressure_seconds:.2f} consecutive seconds "
                    f"(latest {percent:.2f}%, {stalled / 1000:.2f} ms stalled in {elapsed:.2f} s)")
        return None

    def abort(self, reason):
        with self.lock:
            if self.reason:
                return
            self.reason = reason
        self.on_abort(reason)

    def start(self):
        sample = self.read()
        reason = self.check(sample)
        if reason:
            raise RuntimeError(reason)
        self.journal = (self.output / "health.jsonl").open("x", buffering=1)
        self.memory_journal = (self.output / "memory.jsonl").open("x", buffering=1)
        self.samples.append(sample)
        self.record(sample)
        for function in (self.watch, self.probe, self.lock_state):
            thread = threading.Thread(target=function, daemon=True)
            self.threads.append(thread)
            thread.start()
        if not self.unlocked.wait(3):
            raise RuntimeError("Could not verify an unlocked WhiteRose session; unattended testing is disabled")

    def record(self, sample, force_memory=False):
        self.extrema["samples"] += 1
        for name, key, function in (("max_temperature_c", "temperature_c", max),
                                    ("min_available_kib", "available_kib", min)):
            previous = self.extrema[name]
            self.extrema[name] = sample[key] if previous is None else function(previous, sample[key])
        current = sample.get("foreground_memory_bytes")
        if current is not None:
            self.extrema["foreground_memory_peak_bytes"] = max(self.extrema.get("foreground_memory_peak_bytes", 0), current)
        if self.journal.tell() >= 64 * 1024**2:
            raise RuntimeError("Health journal reached its 64 MiB cap")
        self.journal.write(json.dumps(sample, separators=(",", ":")) + "\n")
        self.record_memory(sample, force=force_memory)
        if self.heartbeat is not None:
            self.heartbeat.publish(self.deadline)

    def record_memory(self, sample, force=False):
        with self.memory_lock:
            return self._record_memory(sample, force)

    def _record_memory(self, sample, force=False):
        if self.memory_journal is None:
            return
        pressure = sample.get("memory_pressure", {})
        if (not force and sample["at"] < self.next_memory_at
                and (pressure.get("full_percent") or 0) <= MEMORY_FULL_LIMIT_PERCENT):
            return
        value = self.memory.sample(self.background_scope)
        value.update({"health_sample_at": sample["at"], "available_kib": sample["available_kib"],
                      "context": self.context.copy(), "global_memory_pressure": pressure})
        line = json.dumps(value, separators=(",", ":")) + "\n"
        if self.memory_journal.tell() + len(line.encode()) > JOURNAL_MAX_BYTES:
            raise RuntimeError("Memory diagnostic journal reached its 32 MiB cap")
        self.memory_journal.write(line)
        self.memory_samples += 1
        self.next_memory_at = sample["at"] + INTERVAL_SECONDS
        return value

    def checkpoint_memory(self):
        # Reuse the latest checked global sample; don't mutate the watchdog's
        # consecutive-pressure state from a second thread.
        with self.lock:
            sample = self.samples[-1].copy()
        return self.record_memory(sample, force=True)

    def lock_state(self):
        """Subscribe to lock events only; never retain window/tab state or unlock."""
        try:
            with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
                client.settimeout(1)
                client.connect(os.environ["WHITEROSE_SOCKET"])
                tail = b""
                while not self.done.is_set():
                    try:
                        data = client.recv(65536)
                    except TimeoutError:
                        continue
                    if not data:
                        raise RuntimeError("Compositor IPC disconnected")
                    tail += data
                    while b"\n" in tail:
                        line, tail = tail.split(b"\n", 1)
                        if b'"event":"outputs"' in line:
                            self.displays = [{key: item.get(key) for key in
                                              ("connector", "make", "model", "mode", "scale", "enabled", "vrr")}
                                             for item in json.loads(line).get("outputs", [])]
                        if b'"event":"lock"' in line:
                            if json.loads(line).get("locked"):
                                self.abort("Desktop locked; foreground measurements stopped without unlocking")
                                return
                            self.unlocked.set()
                    if len(tail) > 2 * 1024**2:
                        raise RuntimeError("Compositor IPC message exceeded observer limit")
        except (OSError, ValueError, KeyError, RuntimeError) as exc:
            if not self.done.is_set():
                self.abort("Cannot monitor session lock state: " + str(exc))

    def watch(self):
        while not self.done.wait(1):
            try:
                sample = self.read()
                with self.lock:
                    previous = self.samples[-1]
                    pending = self.pending
                reason = self.check(sample, previous)
                self.memory.verify_containment()
                with self.lock:
                    self.samples.append(sample)
                self.record(sample, force_memory=bool(reason))
                if (self.output / "STOP").exists():
                    reason = "Stopped by user"
                if time.monotonic() >= self.deadline:
                    reason = "Maximum configured run time reached"
                if pending is not None and time.monotonic() - pending > 2:
                    reason = "Compositor Wayland sync stalled for over two seconds"
                if reason:
                    self.abort(reason)
                    return
            except (OSError, ValueError, KeyError, RuntimeError) as exc:
                self.abort("Health monitoring failed: " + str(exc))
                return

    def probe(self):
        try:
            lib = ctypes.CDLL("libwayland-client.so.0", use_errno=True)
            lib.wl_display_connect.argtypes = [ctypes.c_char_p]
            lib.wl_display_connect.restype = ctypes.c_void_p
            lib.wl_display_roundtrip.argtypes = [ctypes.c_void_p]
            lib.wl_display_roundtrip.restype = ctypes.c_int
            lib.wl_display_disconnect.argtypes = [ctypes.c_void_p]
            display = lib.wl_display_connect(None)
            if not display:
                raise RuntimeError("Cannot connect the read-only Wayland sync probe")
            try:
                while not self.done.is_set():
                    began = time.monotonic()
                    with self.lock:
                        self.pending = began
                    code = lib.wl_display_roundtrip(display)
                    with self.lock:
                        self.pending = None
                        self.syncs.append({"at": time.monotonic(), "ms": (time.monotonic() - began) * 1000})
                    if code < 0:
                        raise RuntimeError("Wayland sync connection failed")
                    self.done.wait(.2)
            finally:
                lib.wl_display_disconnect(display)
        except (OSError, RuntimeError) as exc:
            self.abort(str(exc))

    def snapshot(self, since):
        with self.lock:
            samples = [p for p in self.samples if p["at"] >= since]
            syncs = [p["ms"] for p in self.syncs if p["at"] >= since]
        if not samples:
            return {"samples": [], "wayland_sync_ms": describe(syncs)}
        first, last = samples[0], samples[-1]
        elapsed = last["at"] - first["at"]
        total = last["cpu_total"] - first["cpu_total"]
        return {"samples": samples, "wayland_sync_ms": describe(syncs),
                "cpu_busy_percent": (1 - (last["cpu_idle"] - first["cpu_idle"]) / total) * 100 if total else None,
                "pressure_percent": {k: (v - first["pressure_us"][k]) / elapsed / 1e4 if elapsed else None
                                     for k, v in last["pressure_us"].items()}}

    def stop(self):
        self.done.set()
        for thread in self.threads:
            thread.join(timeout=3)
        if self.memory_journal is not None:
            try:
                if self.samples:
                    self.record_memory(self.samples[-1], force=True)
            except (OSError, ValueError, KeyError, RuntimeError) as exc:
                # Diagnostics must never prevent app/job cleanup or partial reports.
                self.memory_error = type(exc).__name__ + ": " + str(exc)
            finally:
                self.memory_journal.close()
                self.memory_journal = None
        if self.journal is not None:
            self.journal.close()
