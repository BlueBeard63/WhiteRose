import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch
import zipfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import health, memory, runner


def process(root, pid, parent, group="/owned", start=123):
    folder = root / str(pid)
    folder.mkdir()
    fields = ["S", str(parent), *(["0"] * 17), str(start)]
    (folder / "stat").write_text(f"{pid} (private name with ) spaces) " + " ".join(fields))
    (folder / "cgroup").write_text("0::" + group + "\n")
    (folder / "smaps_rollup").write_text(
        "0000-ffff ---p [rollup]\nRss: 100 kB\nPss: 60 kB\nPss_Anon: 40 kB\n"
        "Pss_File: 15 kB\nPss_Shmem: 5 kB\nPrivate_Clean: 5 kB\nPrivate_Dirty: 25 kB\nSwap: 0 kB\n"
    )
    (folder / "cmdline").write_text("private-account@example.invalid DO NOT READ")
    (folder / "status").write_text("Threads:\t3\n")
    (folder / "fd").mkdir()
    (folder / "fd/0").write_text("must not read descriptor contents")
    return folder


class MemoryDiagnosticsTests(unittest.TestCase):
    def test_cgroup_breakdown_preserves_overlaps_limits_and_reclaim_counters(self):
        with tempfile.TemporaryDirectory() as temp:
            folder = Path(temp)
            for name, value in (("current", "4000"), ("peak", "5000"), ("high", "3072"),
                                ("max", "4096"), ("swap.current", "0"), ("swap.max", "0"),
                                ("stat", "anon 1000\nfile 2000\nshmem 500\npgscan_direct 13\nunlisted 999\n"),
                                ("events", "high 7\nmax 0\noom 0\noom_kill 0\n"),
                                ("events.local", "high 6\nmax 0\noom 0\noom_kill 0\n"),
                                ("pressure", "some avg10=0.00 total=1234\nfull avg10=0.00 total=234\n")):
                (folder / ("memory." + name)).write_text(value)
            value = memory.cgroup_memory(folder)
            self.assertTrue(all(error.startswith("pids.") for error in value["errors"]))
            self.assertEqual(value["high"], 3072)
            self.assertEqual(value["stat"], {"anon": 1000, "file": 2000, "shmem": 500, "pgscan_direct": 13})
            self.assertEqual(value["events.local"]["high"], 6)
            self.assertEqual(value["pressure_us"]["full"], 234)
            (folder / "memory.max").write_text("max\n")
            self.assertEqual(memory.cgroup_memory(folder)["max"], "max")

    def test_missing_or_invalid_diagnostics_are_explicit_not_zero(self):
        with tempfile.TemporaryDirectory() as temp:
            folder = Path(temp)
            (folder / "memory.stat").write_text("anon invalid\n")
            value = memory.cgroup_memory(folder)
            self.assertIsNone(value["current"])
            self.assertIsNone(value["stat"])
            self.assertIn("memory.stat:ValueError", value["errors"])
            self.assertIn("memory.pressure:FileNotFoundError", value["errors"])

    def test_process_pss_is_grouped_by_owned_ancestry_without_cmdlines_or_titles(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            scope, proc = root / "owned", root / "proc"
            scope.mkdir()
            proc.mkdir()
            (scope / "cgroup.procs").write_text("10\n20\n30\n40\n50\n99\n")
            child_scope = scope / "child"
            child_scope.mkdir()
            (child_scope / "cgroup.procs").write_text("60\n")
            for pid, parent, group in ((10, 1, "/owned"), (20, 10, "/owned"), (30, 20, "/owned"),
                                       (40, 10, "/owned"), (50, 10, "/owned"),
                                       (60, 20, "/owned/child"), (99, 1, "/unrelated")):
                process(proc, pid, parent, group)
            roots = {10: ("controller", 123), 20: ("browser", 123), 40: ("office", 123)}
            reads = []
            original = Path.read_text
            def read(path, *args, **kwargs):
                reads.append(path)
                return original(path, *args, **kwargs)
            with patch.object(Path, "read_text", read):
                value = memory.process_memory(scope, "/owned", proc, roots, 100, lambda: 0)
            self.assertEqual(value["measured"], 6)
            self.assertEqual(value["identity_changed"], 1)
            self.assertEqual(value["roles"]["browser"]["processes"], 3)
            self.assertEqual(value["roles"]["browser"]["pss_bytes"], 180 * 1024)
            self.assertEqual(value["roles"]["browser"]["threads"], 9)
            self.assertEqual(value["roles"]["browser"]["open_fds"], 3)
            self.assertEqual(value["roles"]["office"]["private_bytes"], 30 * 1024)
            self.assertEqual(value["roles"]["controller"]["processes"], 2)
            self.assertFalse(any(path.name == "cmdline" for path in reads))
            self.assertNotIn(proc / "20/fd/0", reads)
            self.assertNotIn(proc / "99/smaps_rollup", reads)
            self.assertNotIn("private name", json.dumps(value))
            self.assertNotIn("private-account", json.dumps(value))
            self.assertNotIn("spaces", json.dumps(value))

    def test_pid_reuse_missing_pss_and_vanished_processes_are_reported(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            scope, proc = root / "owned", root / "proc"
            scope.mkdir()
            proc.mkdir()
            (scope / "cgroup.procs").write_text("10\n20\n30\n")
            process(proc, 10, 1, start=456)
            folder = process(proc, 20, 10)
            (folder / "smaps_rollup").write_text("Rss: 100 kB\n")
            value = memory.process_memory(scope, "/owned", proc, {10: ("browser", 123)}, 100, lambda: 0)
            self.assertEqual(value["roles"]["other"]["processes"], 1)
            self.assertEqual(value["unreadable"], 1)
            self.assertEqual(value["vanished"], 1)
            self.assertEqual(value["skipped"], 0)

    def test_optional_pss_categories_are_null_when_unsupported(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            scope = root / "owned"
            scope.mkdir()
            (scope / "cgroup.procs").write_text("10\n")
            folder = process(root, 10, 1)
            (folder / "smaps_rollup").write_text("Rss: 100 kB\nPss: 60 kB\n")
            value = memory.process_memory(scope, "/owned", root, {}, 100, lambda: 0)
            self.assertEqual(value["roles"]["other"]["pss_bytes"], 60 * 1024)
            self.assertIsNone(value["roles"]["other"]["pss_anon_bytes"])
            self.assertIsNone(value["roles"]["other"]["private_bytes"])

    def test_process_collection_is_time_bounded_and_reports_truncation(self):
        with tempfile.TemporaryDirectory() as temp:
            value = memory.process_memory(Path(temp), "/owned", Path(temp), {}, 1, lambda: 2)
            self.assertTrue(value["truncated"])
            self.assertEqual(value["measured"], 0)

    def test_containment_rejects_package_launcher_escape_and_later_migration(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            scope, proc = root / "owned", root / "proc"
            scope.mkdir()
            proc.mkdir()
            target = process(proc, 20, 1, group="/snap-owned-but-uncapped")
            observer = memory.MemoryDiagnostics(scope, root, proc)
            with self.assertRaisesRegex(RuntimeError, "left the capped app scope"):
                observer.require_contained("browser", 20)
            self.assertEqual(observer.roots, {})
            (target / "cgroup").write_text("0::/owned/subgroup\n")
            observer.require_contained("browser", 20)
            observer.verify_containment()
            (target / "cgroup").write_text("0::/another-app\n")
            with self.assertRaisesRegex(RuntimeError, "left the capped app scope"):
                observer.verify_containment()
            (target / "stat").unlink()
            with self.assertRaisesRegex(RuntimeError, "Cannot verify"):
                observer.verify_containment()

    def test_containment_rejects_root_pid_reuse_without_misattribution(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            scope = root / "owned"
            scope.mkdir()
            target = process(root, 20, 1)
            observer = memory.MemoryDiagnostics(scope, root, root)
            observer.require_contained("office", 20)
            (target / "stat").write_text((target / "stat").read_text().replace("123", "456"))
            with self.assertRaisesRegex(RuntimeError, "changed identity"):
                observer.verify_containment()

    def test_memory_journal_cadence_pressure_snapshots_bundle_and_shutdown(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            observer = health.Health(root, lambda _: None, 60)
            observer.memory = Mock()
            observer.memory.sample.side_effect = lambda _: {"at": 1}
            observer.memory_journal = (root / "memory.jsonl").open("w")
            observer.record_memory({"at": 1, "available_kib": 100})
            observer.record_memory({"at": 2, "available_kib": 100})
            self.assertEqual(observer.memory_samples, 1)
            observer.record_memory({"at": 3, "available_kib": 100, "memory_pressure": {"full_percent": 2}})
            self.assertEqual(observer.memory_samples, 2)
            observer.record_memory({"at": 13, "available_kib": 100})
            self.assertEqual(observer.memory_samples, 3)
            observer.samples.append({"at": 14, "available_kib": 100})
            observer.stop()
            self.assertEqual(observer.memory_samples, 4)
            rows = [json.loads(line) for line in (root / "memory.jsonl").read_text().splitlines()]
            self.assertEqual(rows[-1]["health_sample_at"], 14)
            self.assertEqual(rows[-1]["context"]["activity"], "startup")
            runner.bundle(root)
            with zipfile.ZipFile(root / "results.zip") as archive:
                self.assertEqual(archive.namelist(), ["memory.jsonl"])

    def test_diagnostic_cap_stops_sampling_but_cannot_prevent_shutdown(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            observer = health.Health(root, lambda _: None, 60)
            observer.memory = Mock()
            observer.memory.sample.return_value = {"at": 1}
            observer.memory_journal = (root / "memory.jsonl").open("w")
            observer.samples.append({"at": 1, "available_kib": 100})
            with patch.object(health, "JOURNAL_MAX_BYTES", 1):
                with self.assertRaisesRegex(RuntimeError, "32 MiB"):
                    observer.record_memory(observer.samples[-1])
                observer.stop()
            self.assertIn("journal", observer.memory_error)
            self.assertIsNone(observer.memory_journal)
            self.assertEqual((root / "memory.jsonl").stat().st_size, 0)
