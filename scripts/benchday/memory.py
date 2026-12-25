"""Bounded memory diagnostics for benchmark-owned cgroups only."""
import os
from pathlib import Path
import time

INTERVAL_SECONDS = 10
JOURNAL_MAX_BYTES = 32 * 1024**2

# memory.stat contains overlapping categories: these must not be added together.
STAT_FIELDS = (
    "anon", "file", "kernel", "kernel_stack", "pagetables", "sock", "shmem",
    "file_mapped", "file_dirty", "file_writeback", "inactive_anon", "active_anon",
    "inactive_file", "active_file", "slab_reclaimable", "slab_unreclaimable",
    "pgscan", "pgsteal", "pgscan_direct", "pgsteal_direct", "workingset_refault_anon",
    "workingset_refault_file",
)
PROCESS_FIELDS = {
    "Rss": "rss_bytes", "Pss": "pss_bytes", "Pss_Anon": "pss_anon_bytes",
    "Pss_File": "pss_file_bytes", "Pss_Shmem": "pss_shmem_bytes", "Swap": "swap_bytes",
}


def counters(text):
    return {key: int(value) for key, value in (line.split() for line in text.splitlines())}


def cgroup_memory(folder):
    """Keep byte categories, cumulative reclaim/events and local PSI distinct."""
    result = {"errors": []}
    for name in ("current", "peak", "high", "max", "swap.current", "swap.max"):
        try:
            value = (folder / ("memory." + name)).read_text().strip()
            result[name] = value if value == "max" else int(value)
        except (OSError, ValueError) as exc:
            result[name] = None
            result["errors"].append(f"memory.{name}:{type(exc).__name__}")
    for name in ("stat", "events", "events.local"):
        try:
            value = counters((folder / ("memory." + name)).read_text())
            result[name] = {key: value[key] for key in STAT_FIELDS if key in value} if name == "stat" else {
                key: value[key] for key in ("low", "high", "max", "oom", "oom_kill", "oom_group_kill") if key in value
            }
        except (OSError, ValueError) as exc:
            result[name] = None
            result["errors"].append(f"memory.{name}:{type(exc).__name__}")
    try:
        result["pressure_us"] = {}
        for line in (folder / "memory.pressure").read_text().splitlines():
            name, *fields = line.split()
            if name in ("some", "full"):
                result["pressure_us"][name] = int(dict(field.split("=") for field in fields)["total"])
    except (OSError, ValueError, KeyError) as exc:
        result["pressure_us"] = None
        result["errors"].append(f"memory.pressure:{type(exc).__name__}")
    result["pids"] = {}
    for name in ("current", "peak", "max", "events"):
        try:
            text = (folder / ("pids." + name)).read_text().strip()
            result["pids"][name] = counters(text) if name == "events" else (text if text == "max" else int(text))
        except (OSError, ValueError) as exc:
            result["pids"][name] = None
            result["errors"].append(f"pids.{name}:{type(exc).__name__}")
    return result


def identity(folder):
    # comm can contain spaces or ')'; never retain it or read a command line.
    fields = (folder / "stat").read_text().rsplit(")", 1)[1].split()
    return int(fields[1]), int(fields[19])  # parent PID, process start ticks


def membership(folder, group):
    return any(line == "0::" + group or line.startswith("0::" + group + "/")
               for line in (folder / "cgroup").read_text().splitlines())


def process_counters(folder, deadline, clock):
    value = {"threads": None, "open_fds": None}
    try:
        value["threads"] = next(int(line.split()[1]) for line in (folder / "status").read_text().splitlines()
                                if line.startswith("Threads:"))
    except (OSError, ValueError, IndexError, StopIteration):
        pass
    try:
        count = 0
        with os.scandir(folder / "fd") as entries:
            for _entry in entries:  # Count names only; never follow/read fd targets.
                count += 1
                if count > 4096 or clock() >= deadline:
                    return value
        value["open_fds"] = count
    except OSError:
        pass
    return value


def process_memory(folder, group, proc_root, roots, deadline, clock):
    """PSS avoids counting shared pages once per process, unlike summed RSS."""
    result = {"seen": 0, "measured": 0, "vanished": 0, "unreadable": 0,
              "identity_changed": 0, "skipped": 0, "truncated": False, "roles": {}, "errors": []}
    pids = set()
    directories = 0
    for directory, children, _files in os.walk(folder, followlinks=False):
        directories += 1
        if directories > 64 or clock() >= deadline:
            result["truncated"] = True
            break
        children[:] = sorted(child for child in children if not (Path(directory) / child).is_symlink())
        try:
            pids.update(int(pid) for pid in (Path(directory) / "cgroup.procs").read_text().split())
        except (OSError, ValueError) as exc:
            result["errors"].append("cgroup.procs:" + type(exc).__name__)
        if len(pids) > 768:  # Independent of malformed/missing task limits.
            result["truncated"] = True
            break
    result["seen"] = len(pids)
    identities = {}
    for pid in sorted(pids)[:768]:
        if clock() >= deadline:
            result["truncated"] = True
            break
        try:
            target = proc_root / str(pid)
            if membership(target, group):
                identities[pid] = identity(target)
            else:
                result["identity_changed"] += 1
        except FileNotFoundError:
            result["vanished"] += 1
        except (OSError, ValueError, IndexError):
            result["unreadable"] += 1
    for pid, before in identities.items():
        if clock() >= deadline:
            result["truncated"] = True
            break
        try:
            target = proc_root / str(pid)
            if not membership(target, group):
                result["identity_changed"] += 1
                continue
            values = {}
            for line in (target / "smaps_rollup").read_text().splitlines():
                key, _, value = line.partition(":")
                if key in PROCESS_FIELDS or key in ("Private_Clean", "Private_Dirty"):
                    values[key] = int(value.split()[0]) * 1024
            usage = process_counters(target, deadline, clock)
            if identity(target) != before or not membership(target, group):
                result["identity_changed"] += 1
                continue
            if "Pss" not in values or "Rss" not in values:
                raise ValueError("smaps_rollup lacks RSS/PSS")
            role = "other"
            # Prefer the closest registered app ancestor over the controller.
            ancestor, visited = pid, set()
            while ancestor in identities and ancestor not in visited:
                visited.add(ancestor)
                root = roots.get(ancestor)
                if root and identities[ancestor][1] == root[1]:
                    role = root[0]
                    break
                ancestor = identities[ancestor][0]
            total = result["roles"].setdefault(role, {"processes": 0})
            total["processes"] += 1
            for key, name in PROCESS_FIELDS.items():
                # A missing optional field stays null, not a misleading zero.
                value = values.get(key)
                total[name] = (total.get(name, 0) + value
                               if value is not None and total.get(name, 0) is not None else None)
            private = (values["Private_Clean"] + values["Private_Dirty"]
                       if "Private_Clean" in values and "Private_Dirty" in values else None)
            total["private_bytes"] = (total.get("private_bytes", 0) + private
                                      if private is not None and total.get("private_bytes", 0) is not None else None)
            for name, value in usage.items():
                total[name] = (total.get(name, 0) + value
                               if value is not None and total.get(name, 0) is not None else None)
            result["measured"] += 1
        except FileNotFoundError:
            result["vanished"] += 1
        except (OSError, ValueError, IndexError):
            result["unreadable"] += 1
    result["skipped"] = max(0, result["seen"] - sum(result[key] for key in (
        "measured", "vanished", "unreadable", "identity_changed")))
    return result


class MemoryDiagnostics:
    def __init__(self, scope, cgroup_root=Path("/sys/fs/cgroup"), proc_root=Path("/proc")):
        self.scope, self.cgroup_root, self.proc_root = scope, cgroup_root, proc_root
        self.roots = {}
        self.register("controller", os.getpid())

    def register(self, role, pid):
        if role not in ("controller", "browser", "office"):
            raise ValueError("unknown benchmark process role")
        try:
            _, start = identity(self.proc_root / str(pid))
            # Replacement, not mutation: the observer takes an immutable snapshot.
            self.roots = {**self.roots, pid: (role, start)}
        except (OSError, ValueError, IndexError):
            pass  # A short-lived launcher is reported as unattributed, not guessed.

    def require_contained(self, role, pid):
        """Package launchers may move themselves into a different systemd scope."""
        if role not in ("controller", "browser", "office"):
            raise ValueError("unknown benchmark process role")
        try:
            group = "/" + str(self.scope.relative_to(self.cgroup_root))
            target = self.proc_root / str(pid)
            before = identity(target)
            if not membership(target, group) or identity(target) != before:
                raise RuntimeError(f"Benchmark {role} process left the capped app scope; refusing uncapped testing")
        except (OSError, ValueError, IndexError) as exc:
            raise RuntimeError(f"Cannot verify benchmark {role} process containment") from exc
        # Retain the identity that was verified, not a second unverified lookup.
        self.roots = {**self.roots, pid: (role, before[1])}

    def verify_containment(self):
        group = "/" + str(self.scope.relative_to(self.cgroup_root))
        for pid, (role, start) in self.roots.items():
            try:
                target = self.proc_root / str(pid)
                if identity(target)[1] != start or not membership(target, group):
                    raise RuntimeError(f"Benchmark {role} process left the capped app scope or changed identity")
            except (OSError, ValueError, IndexError) as exc:
                raise RuntimeError(f"Cannot verify benchmark {role} process containment") from exc

    def sample(self, background=None):
        began = time.monotonic()
        result = {"at": began, "wall_time": time.time()}
        roots = self.roots
        for label, folder in (("foreground", self.scope), ("background", background)):
            if folder is None:
                result[label] = None
                continue
            group = "/" + str(folder.relative_to(self.cgroup_root))
            value = cgroup_memory(folder)
            value["processes"] = process_memory(folder, group, self.proc_root, roots,
                                                began + .25, time.monotonic)
            result[label] = value
        result["collection_ms"] = (time.monotonic() - began) * 1000
        return result
