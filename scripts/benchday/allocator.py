"""Four bounded glibc snapshots, only in an opted-in new private Office."""
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import struct
import subprocess
import time
import xml.etree.ElementTree as ET

from .tools import ROOT, digest

SOURCE = ROOT / "scripts/office-allocator/startup.c"
TOOLS = ROOT / "build/office-allocator"
CHECKPOINTS = ("cold", "warm", "repeated", "recovered")
XML_LIMIT = 65536
TIMEOUT = 2
TRANSPORT = "pid-addressed-unix-v2"
NOTE = ("glibc virtual allocator accounting for the server only, not resident PSS or live-object sizes. "
        "Reported free bins omit thread caches; absent fastbin totals remain null (glibc 2.43 removed fastbins). "
        "Not-reported-free includes metadata and application caches. "
        "Arenas are traversed sequentially, not atomically. Non-glibc mappings are outside these totals. "
        "The observer adds a thread, stream and bounded buffer; do not pool with ordinary runs.")


def build():
    """Explicit local build, no downloads or automatic compilation during runs."""
    if not os.environ.get("WHITEROSE_DEV_JOB_ACTIVE"):
        raise RuntimeError("Build the Office allocator probe through scripts/dev-job")
    compiler = shutil.which("cc")
    if not compiler:
        raise ValueError("A C compiler and glibc headers must already be installed")
    directory = TOOLS / secrets.token_hex(8)
    directory.mkdir(mode=0o700, parents=True)
    library = directory / "startup.so"
    source_hash = digest(SOURCE, "sha256")
    command = [compiler, "-std=c11", "-O2", "-Wall", "-Wextra", "-Werror", "-fPIC", "-shared",
               "-fvisibility=hidden", "-Wl,-z,relro,-z,now", "-pthread", str(SOURCE), "-o", str(library)]
    subprocess.run(command, check=True, timeout=60)
    if digest(SOURCE, "sha256") != source_hash:
        raise RuntimeError("Allocator probe source changed while building")
    value = {"schema": 1, "library": str(library), "source_sha256": source_hash,
             "binary_sha256": digest(library, "sha256"), "command": command,
             "compiler": subprocess.check_output([compiler, "--version"], text=True, timeout=5).splitlines()[0]}
    (directory / "build.json").write_text(json.dumps(value, indent=2) + "\n")
    temporary = TOOLS / "selected.tmp"
    temporary.write_text(json.dumps(value, indent=2) + "\n")
    temporary.replace(TOOLS / "selected.json")
    return value


def selected():
    try:
        value = json.loads((TOOLS / "selected.json").read_text())
        if not isinstance(value, dict) or value.get("schema") != 1:
            raise ValueError("Invalid probe build metadata")
        library = Path(value["library"]).resolve(strict=True)
        if (not library.is_relative_to(TOOLS.resolve()) or not library.is_file()
                or not 0 < library.stat().st_size <= 1024**2
                or digest(library, "sha256") != value["binary_sha256"]
                or digest(SOURCE, "sha256") != value["source_sha256"]):
            raise ValueError("Office allocator probe changed; explicitly rebuild before use")
    except (KeyError, TypeError) as exc:
        raise ValueError("Invalid probe build metadata; explicitly rebuild before use") from exc
    if re.search(r"[\s:]", str(library)):
        raise ValueError("LD_PRELOAD cannot safely name this probe path")
    return value


def parse_xml(data):
    if not 0 < len(data) <= XML_LIMIT or b"<!" in data:
        raise ValueError("Invalid or oversized allocator XML")
    root = ET.fromstring(data)
    if root.tag != "malloc" or root.attrib != {"version": "1"}:
        raise ValueError("Unsupported allocator XML version")
    # Raw snapshots contain only this numeric schema, never strings/addresses.
    attributes = {"malloc": {"version"}, "heap": {"nr"}, "sizes": set(),
                  "size": {"from", "to", "total", "count"}, "unsorted": {"from", "to", "total", "count"},
                  "total": {"type", "count", "size"}, "system": {"type", "size"},
                  "aspace": {"type", "size"}}
    nodes = list(root.iter())
    if len(nodes) > 4096:
        raise ValueError("Allocator XML node limit")
    for node in nodes:
        if node.tag not in attributes or set(node.attrib) != attributes[node.tag] or (node.text or "").strip():
            raise ValueError("Unexpected allocator XML schema")
        if (node.tail or "").strip():
            raise ValueError("Unexpected allocator XML text")
        for key, value in node.attrib.items():
            if key == "type":
                if value not in ("fast", "rest", "mmap", "current", "max", "total", "mprotect", "subheaps"):
                    raise ValueError("Unknown allocator counter")
            elif not re.fullmatch(r"\d{1,20}", value) or int(value) > 2**64 - 1:
                raise ValueError("Invalid allocator counter")
    def total(tag, kind, optional=False):
        matches = [node for node in root.findall(tag) if node.get("type") == kind]
        if optional and not matches:
            return None
        if len(matches) != 1:
            raise ValueError("Missing or duplicate allocator total")
        return int(matches[0].attrib["size"])
    system, fast, rest = total("system", "current"), total("total", "fast", optional=True), total("total", "rest")
    # Sum only explicitly REPORTED free categories, not a claim about all free
    # memory. glibc 2.43 removed fastbins; retain absence separately, not as zero.
    reported = rest + (fast if fast is not None else 0)
    if reported > system:
        raise ValueError("Inconsistent allocator totals")
    heaps = root.findall("heap")
    if not 1 <= len(heaps) <= 512 or [node.get("nr") for node in heaps] != [str(n) for n in range(len(heaps))]:
        raise ValueError("Invalid allocator arena inventory")
    return {"arenas": len(heaps), "arena_system_bytes": system,
            "arena_fastbin_free_bytes": fast, "arena_rest_free_bytes": rest,
            "arena_reported_free_bytes": reported, "arena_not_reported_free_bytes": system - reported,
            "malloc_mmap_bytes": total("total", "mmap")}


class Probe:
    def __init__(self, root):
        self.root = Path(root)
        self.report = {"complete": False, "checkpoints": {}, "note": NOTE, "transport": TRANSPORT}
        self.channel = None
        # Do not remove/change an existing allocator, interposer or tuning policy.
        if any(key in ("LD_PRELOAD", "LD_AUDIT", "GLIBC_TUNABLES") or key.startswith("MALLOC_") for key in os.environ):
            raise ValueError("Allocator diagnostics require an untuned environment without existing preload/audit")
        self.build = selected()
        launcher = shutil.which("libreoffice")
        if not launcher:
            raise ValueError("LibreOffice not found")
        self.executable = Path(launcher).resolve(strict=True).with_name("soffice.bin")
        with self.executable.open("rb") as source:
            if source.read(4) != b"\x7fELF":
                raise ValueError("Allocator diagnostics require a native soffice.bin")
        self.endpoint = "whiterose-office-allocator-" + secrets.token_hex(16)
        self.report["provenance"] = {key: self.build[key] for key in (
            "source_sha256", "binary_sha256", "compiler")}
        self.report["provenance"]["executable_sha256"] = digest(self.executable, "sha256")
        self.report["provenance"]["harness_sha256"] = {
            name: digest(Path(__file__).with_name(name), "sha256")
            for name in ("allocator.py", "clients.py", "retention.py", "runner.py")}

    def environment(self):
        if selected() != self.build:
            raise RuntimeError("Allocator probe selection changed before launch")
        return {**os.environ, "LD_PRELOAD": self.build["library"],
                "WHITEROSE_OFFICE_ALLOCATOR_EXE": str(self.executable),
                "WHITEROSE_OFFICE_ALLOCATOR_SOCKET_PREFIX": self.endpoint,
                "WHITEROSE_OFFICE_ALLOCATOR_PARENT": str(os.getpid())}

    def connect_server(self, pid):
        """Connect once to the contained, ready server's startup-only endpoint."""
        try:
            if self.channel is not None or "startup_connection" in self.report:
                raise RuntimeError("Allocator startup connection already attempted")
            self.report["startup_connection"] = {"expected_pid": pid if type(pid) is int else None,
                                                 "started_at": time.monotonic()}
            if type(pid) is not int or pid <= 0:
                raise ValueError("Invalid owned Office server PID")
            self.channel = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            self.channel.settimeout(TIMEOUT)
            # The PID is part of the endpoint, not a filter over a queue of
            # unrelated startup peers. There is no accept/retry/reconnect loop.
            self.channel.connect("\0" + self.endpoint + "-" + str(pid))
            actual_pid, uid, _gid = struct.unpack("3i", self.channel.getsockopt(
                socket.SOL_SOCKET, socket.SO_PEERCRED, struct.calcsize("3i")))
            peer = {"observed_at": time.monotonic(), "pid": actual_pid, "expected_pid": pid,
                    "pid_matches": actual_pid == pid, "uid_matches": uid == os.getuid(),
                    "executable_matches": None}
            self.report["startup_peer"] = peer
            # Never inspect /proc for a mismatched/unattributed socket peer.
            if peer["pid_matches"] and peer["uid_matches"]:
                peer["executable_matches"] = Path(f"/proc/{pid}/exe").samefile(self.executable)
            if not all(peer[key] is True for key in ("pid_matches", "uid_matches", "executable_matches")):
                raise RuntimeError("Allocator startup peer is not the owned Office server")
            self.report["server_pid"] = pid
            self.report["peer_verified"] = True
        except (OSError, ValueError, RuntimeError) as exc:
            self.report["complete"] = False
            self.report.setdefault("failure", {"stage": "startup_peer", "error_type": type(exc).__name__})
            self.close()
            raise RuntimeError("Office allocator startup peer verification failed; no reconnect or fallback") from None

    def _read(self, count, deadline):
        data = b""
        while len(data) < count:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError("Allocator snapshot deadline")
            self.channel.settimeout(remaining)
            chunk = self.channel.recv(count - len(data))
            if not chunk:
                raise RuntimeError("Allocator snapshot EOF")
            data += chunk
        return data

    def snapshot(self, name):
        try:
            index = len(self.report["checkpoints"])
            if index >= 4 or name != CHECKPOINTS[index]:
                raise ValueError("Allocator checkpoint order/limit")
            requested = time.monotonic_ns()
            deadline = time.monotonic() + TIMEOUT
            self.channel.settimeout(TIMEOUT)
            self.channel.sendall(bytes([index + 1]))
            header = b""
            while not header.endswith(b"\n") and len(header) < 256:
                header += self._read(1, deadline)
            if not header.endswith(b"\n"):
                raise ValueError("Allocator header limit")
            value = json.loads(header)
            if (isinstance(value, dict) and set(value) == {"schema", "error"}
                    and type(value["schema"]) is int and value["schema"] == 1
                    and type(value["error"]) is int and 1 <= value["error"] <= 6):
                self.report["probe_error_code"] = value["error"]
                raise RuntimeError("Startup allocator probe reported a bounded error code")
            if (not isinstance(value, dict) or set(value) != {
                    "schema", "checkpoint", "bytes", "libc", "started_ns", "finished_ns"}
                    or any(type(value.get(key)) is not int for key in (
                        "schema", "checkpoint", "bytes", "started_ns", "finished_ns"))
                    or value["schema"] != 1 or value["checkpoint"] != index + 1
                    or not 0 < value["bytes"] <= XML_LIMIT
                    or not isinstance(value["libc"], str)
                    or not re.fullmatch(r"\d+\.\d+(?:\.\d+)?", value.get("libc", ""))
                    or len(value["libc"]) > 32):
                raise ValueError("Invalid allocator snapshot header")
            data = self._read(value["bytes"], deadline)
            received = time.monotonic_ns()
            if not requested <= value["started_ns"] <= value["finished_ns"] <= received:
                raise ValueError("Allocator timestamp ordering")
            fields = parse_xml(data)
            path = self.root / f"allocator-{name}.xml"
            with path.open("xb") as stream:
                stream.write(data)
            self.report["checkpoints"][name] = {**fields, **value, "requested_ns": requested,
                                                "received_ns": received, "file": path.name,
                                                "sha256": digest(path, "sha256")}
            self.report["complete"] = len(self.report["checkpoints"]) == 4
            if self.report["complete"]:
                warm, recovered = (self.report["checkpoints"][key] for key in ("warm", "recovered"))
                self.report["recovered_minus_warm"] = {
                    key: recovered[key] - warm[key] if type(recovered[key]) is int and type(warm[key]) is int else None
                    for key in fields}
        except (OSError, ValueError, TypeError, KeyError, ET.ParseError, RuntimeError) as exc:
            self.report["complete"] = False
            self.report["failure"] = {"checkpoint": name, "error_type": type(exc).__name__}
            raise RuntimeError("Office allocator diagnostic failed; no retry or unprofiled fallback") from None

    def close(self):
        if self.channel is not None:
            self.channel.close()
            self.channel = None
