import contextlib
import json
import os
from pathlib import Path
import socket
import select
import struct
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import allocator, clients, runner

XML = b"""<malloc version="1">
<heap nr="0"><sizes/><total type="fast" count="0" size="0"/>
<total type="rest" count="1" size="500"/><system type="current" size="1000"/>
<system type="max" size="1200"/><aspace type="total" size="1000"/>
<aspace type="mprotect" size="1000"/></heap>
<total type="fast" count="0" size="0"/><total type="rest" count="1" size="500"/>
<total type="mmap" count="1" size="200"/><system type="current" size="1000"/>
<system type="max" size="1200"/><aspace type="total" size="1000"/>
<aspace type="mprotect" size="1000"/></malloc>"""


def probe(root, reply):
    value = allocator.Probe.__new__(allocator.Probe)
    value.root = root
    value.report = {"complete": False, "checkpoints": {}}
    value.channel = Mock()
    value._read = Mock(side_effect=[*(bytes([byte]) for byte in reply.split(b"\n", 1)[0] + b"\n"),
                                   reply.split(b"\n", 1)[1]])
    return value


def reply(**changes):
    header = {"schema": 1, "checkpoint": 1, "bytes": len(XML), "libc": "2.43",
              "started_ns": time.monotonic_ns(), "finished_ns": time.monotonic_ns(), **changes}
    return json.dumps(header).encode() + b"\n" + XML


class AllocatorTests(unittest.TestCase):
    def test_totals_are_top_level_virtual_accounting_not_double_counted_arenas(self):
        fields = allocator.parse_xml(XML)
        self.assertEqual(fields, {"arenas": 1, "arena_system_bytes": 1000, "arena_reported_free_bytes": 500,
                                  "arena_fastbin_free_bytes": 0, "arena_rest_free_bytes": 500,
                                  "arena_not_reported_free_bytes": 500, "malloc_mmap_bytes": 200})

    def test_glibc_243_fastbin_absence_stays_null_not_a_fabricated_zero(self):
        fields = allocator.parse_xml(XML.replace(b'<total type="fast" count="0" size="0"/>', b""))
        self.assertIsNone(fields["arena_fastbin_free_bytes"])
        self.assertEqual(fields["arena_reported_free_bytes"], 500)

    def test_schema_versions_entities_text_duplicates_and_limits_fail_closed(self):
        for data in (b"", XML + b" " * allocator.XML_LIMIT, b'<!DOCTYPE x>' + XML,
                     XML.replace(b'version="1"', b'version="2"'),
                     XML.replace(b"<sizes/>", b"<sizes>PRIVATE document</sizes>"),
                     XML.replace(b'count="1"', b'count="PRIVATE path"'),
                     XML.replace(b'type="rest"', b'type="unknown"'),
                     XML.replace(b'size="500"', b'size="1001"'),
                     XML.replace(b'<heap nr="0">', b'<heap nr="1">'),
                     XML.replace(b'</malloc>', b'<system type="current" size="1000"/></malloc>')):
            with self.subTest(data=data[:60]), self.assertRaises(ValueError):
                allocator.parse_xml(data)

    def test_snapshot_bounds_identity_timestamps_and_no_payload_in_error(self):
        with tempfile.TemporaryDirectory() as temp:
            for changes in ({"bytes": 65537}, {"checkpoint": 2}, {"schema": True},
                            {"started_ns": 0}, {"finished_ns": 2**63},
                            {"extra": "PRIVATE document"}, {"libc": ["PRIVATE"]}):
                value = probe(Path(temp), reply(**changes))
                with self.subTest(changes=changes), self.assertRaisesRegex(RuntimeError, "no retry"):
                    value.snapshot("cold")
                self.assertFalse(value.report["complete"])
                self.assertNotIn("cold", value.report["checkpoints"])
                self.assertNotIn("PRIVATE", json.dumps(value.report))
            self.assertEqual(list(Path(temp).iterdir()), [])

    def test_native_failure_code_is_bounded_and_preserved_without_raw_payload(self):
        with tempfile.TemporaryDirectory() as temp:
            value = probe(Path(temp), b'{"schema":1,"error":5}\n' + b"")
            with self.assertRaises(RuntimeError):
                value.snapshot("cold")
            self.assertEqual(value.report["probe_error_code"], 5)
            self.assertFalse(value.report["complete"])
            self.assertEqual(list(Path(temp).iterdir()), [])

    def test_snapshot_has_fixed_count_and_never_overwrites_an_existing_witness(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            value = probe(root, reply())
            with patch.object(allocator.time, "monotonic_ns", side_effect=[0, 2**62]):
                value.snapshot("cold")
            self.assertEqual((root / "allocator-cold.xml").read_bytes(), XML)
            self.assertEqual(value.report["checkpoints"]["cold"]["arena_reported_free_bytes"], 500)
            with self.assertRaises(RuntimeError):
                value.snapshot("cold")
            second = probe(root, reply())
            with patch.object(allocator.time, "monotonic_ns", side_effect=[0, 2**62]), self.assertRaises(RuntimeError):
                second.snapshot("cold")
            self.assertEqual((root / "allocator-cold.xml").read_bytes(), XML)
            value.report["checkpoints"] = dict.fromkeys(allocator.CHECKPOINTS)
            with self.assertRaises(RuntimeError):
                value.snapshot("recovered")

    def test_eof_and_total_deadline_do_not_retry(self):
        value = allocator.Probe.__new__(allocator.Probe)
        value.channel = Mock()
        value.channel.recv.return_value = b""
        with self.assertRaisesRegex(RuntimeError, "EOF"):
            value._read(1, time.monotonic() + 1)
        value.channel.recv.assert_called_once()
        value.channel.reset_mock()
        with self.assertRaises(TimeoutError):
            value._read(1, time.monotonic() - 1)
        value.channel.recv.assert_not_called()

    def test_peer_pid_uid_and_executable_must_all_match_owned_server(self):
        for pid, uid, samefile in ((11, os.getuid(), True), (10, os.getuid() + 1, True),
                                   (10, os.getuid(), False)):
            value = allocator.Probe.__new__(allocator.Probe)
            value.channel = None
            value.endpoint = "owned-test"
            channel = Mock()
            channel.getsockopt.return_value = struct.pack("3i", pid, uid, 0)
            value.executable = Path("/not-executed")
            value.report = {}
            with self.subTest(pid=pid, uid=uid, samefile=samefile), \
                    patch.object(allocator.socket, "socket", return_value=channel), \
                    patch.object(Path, "samefile", return_value=samefile) as inspect, \
                    self.assertRaisesRegex(RuntimeError, "peer"):
                value.connect_server(10)
            channel.connect.assert_called_once_with("\0owned-test-10")
            self.assertEqual(value.report["failure"]["stage"], "startup_peer")
            self.assertEqual(value.report["startup_peer"]["pid"], pid)
            self.assertEqual(value.report["startup_peer"]["expected_pid"], 10)
            if pid != 10 or uid != os.getuid():
                self.assertIsNone(value.report["startup_peer"]["executable_matches"])
                inspect.assert_not_called()
            value.close()
            self.assertIsNone(value.channel)

    def test_startup_timeout_is_retained_and_channel_closed_without_retry(self):
        value = allocator.Probe.__new__(allocator.Probe)
        value.channel = None
        value.endpoint = "owned-test"
        channel = Mock()
        value.report = {}
        channel.connect.side_effect = TimeoutError()
        with patch.object(allocator.socket, "socket", return_value=channel) as create:
            with self.assertRaisesRegex(RuntimeError, "no reconnect"):
                value.connect_server(10)
            with self.assertRaisesRegex(RuntimeError, "no reconnect"):
                value.connect_server(10)
            create.assert_called_once()
        channel.connect.assert_called_once()
        channel.close.assert_called_once()
        self.assertIsNone(value.channel)
        self.assertFalse(value.report["complete"])
        # The original failing connection's error remains available; the
        # repeated API misuse never opens a new connection.
        self.assertEqual(value.report["startup_connection"]["expected_pid"], 10)
        self.assertEqual(value.report["failure"]["error_type"], "TimeoutError")

    def test_startup_connection_timeout_witness_keeps_original_error_type(self):
        value = allocator.Probe.__new__(allocator.Probe)
        value.channel = None
        value.endpoint = "owned-test"
        value.report = {}
        channel = Mock()
        channel.connect.side_effect = TimeoutError()
        with patch.object(allocator.socket, "socket", return_value=channel), self.assertRaises(RuntimeError):
            value.connect_server(10)
        self.assertEqual(value.report["failure"]["error_type"], "TimeoutError")

    def test_existing_interposers_and_allocator_tuning_are_not_removed_or_overridden(self):
        for key in ("LD_PRELOAD", "LD_AUDIT", "MALLOC_ARENA_MAX", "GLIBC_TUNABLES"):
            with patch.dict(os.environ, {key: "existing"}), patch.object(allocator, "selected") as selected, \
                    self.assertRaisesRegex(ValueError, "untuned"):
                allocator.Probe("/not-created")
            selected.assert_not_called()

    def test_build_is_never_implicit_or_unbudgeted(self):
        with patch.dict(os.environ, {}, clear=True), patch.object(subprocess, "run") as build, \
                self.assertRaisesRegex(RuntimeError, "dev-job"):
            allocator.build()
        build.assert_not_called()

    def test_default_off_and_only_short_retention_can_opt_in(self):
        from test_bench_day_retention import arguments
        with patch.object(allocator, "build") as build, patch.object(allocator, "selected") as selected:
            self.assertFalse(runner.plan(arguments(), {"logical_cpus": 16})["office_allocator"])
            settings = runner.plan(arguments(office_allocator=True), {"logical_cpus": 16})
            self.assertTrue(settings["office_allocator"])
            self.assertEqual(settings["iterations"], 50)
            self.assertEqual(settings["max_seconds"], 600)
            for values in ({"workload": "daily-mix"}, {"action": "overnight", "hours": 8}):
                with self.assertRaises(ValueError):
                    runner.plan(arguments(office_allocator=True, **values), {"logical_cpus": 16})
            build.assert_not_called()
            selected.assert_not_called()

    def test_only_app_receives_opt_in_environment_not_uno_helper(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "soffice.pid").write_text("123")
            diagnostic = Mock()
            diagnostic.environment.return_value = {"LD_PRELOAD": "/test.so"}
            with patch.object(clients.subprocess, "Popen") as launch, \
                    patch.object(clients.Office, "action"), patch.object(clients, "stop_group"):
                office = clients.Office(root, "/script", "pipe", allocator=diagnostic)
                self.assertEqual(launch.call_args_list[0].kwargs["env"], {"LD_PRELOAD": "/test.so"})
                self.assertNotIn("env", launch.call_args_list[1].kwargs)
                diagnostic.connect_server.assert_not_called()
                office.close()

    def test_containment_checks_precede_startup_connection_and_failure_prevents_it(self):
        events = []
        diagnostic = Mock()
        diagnostic.connect_server.side_effect = lambda pid: events.append(("connect", pid))
        office = Mock(child=Mock(pid=11), server_pid=22, allocator=diagnostic)
        health = Mock()
        health.memory.require_contained.side_effect = lambda role, pid: events.append((role, pid))
        with tempfile.TemporaryDirectory() as temp, \
                patch.object(runner.subprocess, "check_output", return_value="test version"):
            runner.office_details(Path(temp), {}, health, office)
            self.assertEqual(events, [("office", 11), ("office", 22), ("connect", 22)])
            diagnostic.connect_server.reset_mock()
            health.memory.require_contained.side_effect = RuntimeError("not contained")
            with self.assertRaisesRegex(RuntimeError, "not contained"):
                runner.office_details(Path(temp), {}, health, office)
            diagnostic.connect_server.assert_not_called()


@unittest.skipUnless(os.environ.get("WHITEROSE_TEST_OFFICE_ALLOCATOR") == "1",
                     "opt-in native startup probe test; explicitly build first")
class AllocatorNativeTests(unittest.TestCase):
    @contextlib.contextmanager
    def target(self, diagnostic, script=None, environment=None):
        code = "import sys; print('READY',flush=True); " + (script or "sys.stdin.read()")
        child = subprocess.Popen([sys.executable, "-B", "-c", code],
                                 env=diagnostic.environment() if environment is None else environment,
                                 stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, bufsize=0)
        try:
            self.assertTrue(select.select([child.stdout], [], [], 2)[0], "owned target did not become ready")
            self.assertEqual(child.stdout.readline(), b"READY\n")
            yield child
        finally:
            try:
                child.communicate(timeout=3)
            except subprocess.TimeoutExpired:
                child.kill()
                child.communicate(timeout=3)
                self.fail("owned native-test child failed to exit")

    def test_real_unix_peer_mismatch_is_rejected_not_skipped(self):
        with tempfile.TemporaryDirectory() as temp:
            diagnostic = allocator.Probe(temp)
            diagnostic.executable = Path(sys.executable).resolve()
            try:
                # An owned fixture occupies the requested PID's endpoint, but
                # is NOT that process. SO_PEERCRED must still reject it.
                with self.target(diagnostic, environment=dict(os.environ)) as child, \
                        socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as wrong:
                    wrong.bind("\0" + diagnostic.endpoint + "-" + str(child.pid))
                    wrong.listen(1)
                    with self.assertRaisesRegex(RuntimeError, "no reconnect"):
                        diagnostic.connect_server(child.pid)
                    self.assertEqual(diagnostic.report["startup_peer"]["pid"], os.getpid())
                    self.assertFalse(diagnostic.report["startup_peer"]["pid_matches"])
                    self.assertIsNone(diagnostic.report["startup_peer"]["executable_matches"])
                    self.assertFalse(diagnostic.report["complete"])
                    self.assertIsNone(diagnostic.channel)
            finally:
                diagnostic.close()

    def test_non_target_executable_never_connects_or_starts_sampler(self):
        with tempfile.TemporaryDirectory() as temp:
            diagnostic = allocator.Probe(temp)
            try:
                # The target remains soffice.bin: Python must not bind an endpoint.
                with self.target(diagnostic) as child, self.assertRaises(RuntimeError):
                    diagnostic.connect_server(child.pid)
                self.assertNotIn("startup_peer", diagnostic.report)
                self.assertFalse(diagnostic.report["complete"])
            finally:
                diagnostic.close()

    def test_native_startup_probe_four_snapshots_and_environment_not_inherited(self):
        with tempfile.TemporaryDirectory() as temp:
            diagnostic = allocator.Probe(temp)
            # A fresh owned Python process stands in for the selected ELF here;
            # this test starts no Office and reads no documents.
            diagnostic.executable = Path(sys.executable).resolve()
            try:
                code = ("import os; print(any(k=='LD_PRELOAD' or k.startswith('WHITEROSE_OFFICE_ALLOCATOR_') "
                        "for k in os.environ), flush=True); sys.stdin.read()")
                with self.target(diagnostic, code) as child:
                    self.assertTrue(select.select([child.stdout], [], [], 2)[0])
                    self.assertEqual(child.stdout.readline(), b"False\n")
                    diagnostic.connect_server(child.pid)
                    for name in allocator.CHECKPOINTS:
                        try:
                            diagnostic.snapshot(name)
                        except RuntimeError as exc:
                            self.fail(f"{exc}; bounded report: {diagnostic.report}")
                    self.assertTrue(diagnostic.report["complete"])
                    self.assertEqual(len(list(Path(temp).glob("allocator-*.xml"))), 4)
                    self.assertEqual(set(diagnostic.report["recovered_minus_warm"]), {
                        "arenas", "arena_system_bytes", "arena_reported_free_bytes",
                        "arena_fastbin_free_bytes", "arena_rest_free_bytes",
                        "arena_not_reported_free_bytes", "malloc_mmap_bytes"})
                    diagnostic.close()
            finally:
                diagnostic.close()

    def test_earlier_startup_process_cannot_steal_selected_pid_connection(self):
        with tempfile.TemporaryDirectory() as temp:
            diagnostic = allocator.Probe(temp)
            diagnostic.executable = Path(sys.executable).resolve()
            try:
                with self.target(diagnostic) as early, self.target(diagnostic) as server:
                    diagnostic.connect_server(server.pid)
                    self.assertNotEqual(early.pid, server.pid)
                    self.assertEqual(diagnostic.report["startup_peer"]["pid"], server.pid)
                    self.assertEqual(diagnostic.report["transport"], allocator.TRANSPORT)
                    for name in allocator.CHECKPOINTS:
                        diagnostic.snapshot(name)
                    self.assertTrue(diagnostic.report["complete"])
                    diagnostic.close()
            finally:
                diagnostic.close()

    def test_native_server_rejects_wrong_controller_without_reaccepting(self):
        with tempfile.TemporaryDirectory() as temp:
            diagnostic = allocator.Probe(temp)
            diagnostic.executable = Path(sys.executable).resolve()
            environment = diagnostic.environment()
            environment["WHITEROSE_OFFICE_ALLOCATOR_PARENT"] = str(os.getpid() + 1)
            try:
                with self.target(diagnostic, environment=environment) as server:
                    diagnostic.connect_server(server.pid)
                    with self.assertRaisesRegex(RuntimeError, "no retry"):
                        diagnostic.snapshot("cold")
                    self.assertFalse(diagnostic.report["complete"])
                    self.assertEqual(diagnostic.report["checkpoints"], {})
                    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as second, self.assertRaises(OSError):
                        second.settimeout(2)
                        second.connect("\0" + diagnostic.endpoint + "-" + str(server.pid))
                    with self.assertRaisesRegex(RuntimeError, "no reconnect"):
                        diagnostic.connect_server(server.pid)
            finally:
                diagnostic.close()
