import json
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
import zipfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import health, runner, watchdog

FOREGROUND = "whiterose-day-" + "a" * 32 + ".scope"
BACKGROUND = "whiterose-dev-" + "b" * 32 + ".scope"
GROUP = "/user/bench/" + FOREGROUND


def process(root, *, start=123, group=GROUP):
    folder = root / "42"
    folder.mkdir(exist_ok=True)
    fields = ["S", "1", *(["0"] * 17), str(start)]
    (folder / "stat").write_text("42 (private app name) " + " ".join(fields))
    (folder / "cgroup").write_text("0::" + group + "\n")
    return folder


def beat(**values):
    return {"pid": 42, "start_ticks": 123, "scope": GROUP, "at": 100., "deadline": 400.,
            "state": "active", **values}


class WatchdogTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.proc = self.root / "proc"
        self.proc.mkdir()
        process(self.proc)
        self.clock = [100.]
        self.boot = [100.]
        for name, value in (("own_group", lambda: "/outside"),
                            ("time.monotonic", lambda: self.clock[0]),
                            ("time.clock_gettime", lambda _: self.boot[0])):
            p = patch("benchday.watchdog." + name, side_effect=value)
            p.start()
            self.addCleanup(p.stop)
        self.watcher = watchdog.Watchdog(self.root, FOREGROUND, 300, proc_root=self.proc)

    def publish(self, **values):
        watchdog.atomic_json(self.root / "heartbeat.json", beat(**values))

    def test_startup_is_bounded_and_a_live_healthy_controller_is_verified_outside_cap(self):
        self.assertIsNone(self.watcher.check())
        self.publish()
        self.assertIsNone(self.watcher.check())
        self.assertTrue(self.watcher.outside_verified)
        self.clock[0] = self.boot[0] = 104.
        self.assertIsNone(self.watcher.check())
        self.clock[0] = self.boot[0] = 106.
        self.assertIn("heartbeat stalled", self.watcher.check())
        self.assertFalse((self.root / "STOP").exists(), "evaluation itself performs no process actions")

    def test_missing_startup_heartbeat_never_permits_an_unmonitored_run(self):
        for second in (104, 108, 112, 116):
            self.clock[0] = self.boot[0] = second
            reason = self.watcher.check()
        self.assertIn("startup heartbeat", reason)

    def test_pid_reuse_scope_escape_and_hidden_restarts_are_rejected(self):
        self.publish()
        self.assertIsNone(self.watcher.check())
        process(self.proc, start=456)
        self.assertIn("changed identity", self.watcher.check())
        process(self.proc, group="/unrelated")
        self.assertIn("left its owned scope", self.watcher.check())
        process(self.proc, start=456)
        self.publish(start_ticks=456)
        self.assertIn("hidden restart", self.watcher.check())

    def test_controller_death_is_not_mistaken_for_a_healthy_launcher(self):
        self.publish()
        self.assertIsNone(self.watcher.check())
        (self.proc / "42/stat").unlink()
        self.assertIn("exited without", self.watcher.check())

    def test_guard_cannot_share_the_app_cap_or_accept_a_different_foreground_unit(self):
        self.publish()
        self.watcher.group = GROUP + "/child"
        self.assertIn("inside the workload", self.watcher.check())
        self.watcher.group = "/outside"
        self.publish(scope="/unrelated.scope")
        self.assertIn("invalid", self.watcher.check())

    def test_clock_errors_and_unbounded_deadlines_fail_closed(self):
        for values in ({"at": float("nan")}, {"deadline": float("inf")}, {"at": True},
                       {"at": 101.}, {"at": 99.}, {"deadline": 99.}, {"deadline": 500.},
                       {"pid": True}, {"state": "not-a-state"}):
            with self.subTest(values=values):
                self.publish(**values)
                self.assertIsNotNone(self.watcher.check())
        self.publish()
        self.assertIsNone(self.watcher.check())
        self.publish(deadline=401.)
        self.assertIn("changed its activity deadline", self.watcher.check())

    def test_suspend_and_observer_starvation_are_detected_outside_the_controller(self):
        self.clock[0], self.boot[0] = 101, 110
        self.assertIn("suspended", self.watcher.check())
        self.clock[0] = self.boot[0] = 110
        self.assertIn("scheduling gap", self.watcher.check())

    def test_cleanup_has_one_fixed_allowance_and_cannot_restart_activity(self):
        self.publish()
        self.assertIsNone(self.watcher.check())
        self.publish(at=101, deadline=131, state="cleanup")
        self.clock[0] = self.boot[0] = 101
        self.assertIsNone(self.watcher.check())
        for second in range(105, 130, 4):
            self.clock[0] = self.boot[0] = second
            self.assertIsNone(self.watcher.check())
        self.publish(at=101, deadline=132, state="cleanup")
        self.assertIn("exceeds", self.watcher.check())
        self.publish(at=101, deadline=130, state="cleanup")
        self.assertIn("changed its cleanup deadline", self.watcher.check())
        self.publish(at=129)
        self.assertIn("resumed work", self.watcher.check())
        self.publish(at=101, deadline=131, state="cleanup")
        self.clock[0] = self.boot[0] = 132
        self.assertIn("cleanup exceeded", self.watcher.check())

    def test_normal_controller_exit_during_verified_cleanup_is_not_a_false_alarm(self):
        self.publish()
        self.assertIsNone(self.watcher.check())
        self.publish(state="cleanup", deadline=130)
        (self.proc / "42/stat").unlink()
        self.assertIsNone(self.watcher.check())

    def test_stop_and_corrupt_or_oversized_metadata_stop_without_interpreting_payloads(self):
        (self.root / "heartbeat.json").write_text("x" * 4097)
        self.assertIn("invalid", self.watcher.check())
        (self.root / "heartbeat.json").write_text("{")
        self.assertIn("invalid", self.watcher.check())
        (self.root / "STOP").touch()
        self.assertEqual(self.watcher.check(), "Stopped by user")

    def test_active_deadline_is_enforced_even_with_fresh_heartbeats(self):
        self.publish(deadline=101)
        self.assertIsNone(self.watcher.check())
        self.clock[0] = self.boot[0] = 101
        self.publish(at=101, deadline=101)
        self.assertIn("Maximum configured", self.watcher.check())


class CleanupTests(unittest.TestCase):
    def test_health_lease_is_not_refreshed_before_a_failed_diagnostic_returns(self):
        observer = SimpleNamespace(
            extrema={"samples": 0, "max_temperature_c": None, "min_available_kib": None},
            journal=Mock(), heartbeat=Mock(), deadline=300,
            record_memory=Mock(side_effect=RuntimeError("diagnostic failed")),
        )
        observer.journal.tell.return_value = 0
        sample = {"temperature_c": 60, "available_kib": 8000000}
        with self.assertRaisesRegex(RuntimeError, "diagnostic failed"):
            health.Health.record(observer, sample)
        observer.heartbeat.publish.assert_not_called()
        observer.record_memory.side_effect = None
        health.Health.record(observer, sample)
        observer.heartbeat.publish.assert_called_once_with(300)

    def test_cleanup_heartbeat_cannot_be_overwritten_by_an_in_flight_health_sample(self):
        with tempfile.TemporaryDirectory() as temp:
            heartbeat = watchdog.Heartbeat(temp)
            heartbeat.publish(300)
            heartbeat.publish(130, "cleanup")
            heartbeat.publish(300)
            value = watchdog.small_json(Path(temp) / "heartbeat.json")
            self.assertEqual(value["state"], "cleanup")
            self.assertEqual(value["deadline"], 130)
            self.assertEqual(set(value), {"pid", "start_ticks", "scope", "at", "deadline", "state"})

    def test_only_direct_generated_metadata_can_name_owned_background_units(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            phase = root / "phase-001"
            phase.mkdir()
            (phase / "scope.json").write_text(json.dumps({"unit": BACKGROUND}))
            (root / "unrelated.json").write_text(json.dumps({"unit": "personal.scope"}))
            self.assertEqual(watchdog.child_units(root), [BACKGROUND])
            (phase / "scope.json").write_text(json.dumps({"unit": "personal.scope"}))
            with self.assertRaisesRegex(ValueError, "owned development"):
                watchdog.child_units(root)
            (phase / "scope.json").unlink()
            (phase / "scope.json").symlink_to(root / "unrelated.json")
            with self.assertRaisesRegex(ValueError, "symlink"):
                watchdog.child_units(root)

    def test_collected_unit_is_accepted_but_unverifiable_units_are_not(self):
        with patch.object(watchdog, "unit_command", return_value=SimpleNamespace(
                returncode=4, stdout="LoadState=not-found\nActiveState=inactive\nControlGroup=\n")):
            self.assertTrue(watchdog.empty_unit(FOREGROUND, 100))
        with patch.object(watchdog, "unit_command", return_value=SimpleNamespace(
                returncode=1, stdout="")):
            with self.assertRaisesRegex(RuntimeError, "Cannot verify"):
                watchdog.empty_unit(FOREGROUND, 100)

    def test_cleanup_verifies_all_units_and_uses_a_second_snapshot_for_startup_races(self):
        with tempfile.TemporaryDirectory() as temp, \
                patch.object(watchdog, "child_units", side_effect=[[], [BACKGROUND]]), \
                patch.object(watchdog, "unit_command", return_value=SimpleNamespace(returncode=0)) as command, \
                patch.object(watchdog, "empty_unit", return_value=True) as empty:
            self.assertEqual(watchdog.cleanup(Path(temp), FOREGROUND), [])
            targets = [call.args[0][-1] for call in command.call_args_list]
            self.assertEqual(targets, [FOREGROUND, FOREGROUND, BACKGROUND])
            self.assertEqual(empty.call_count, 3)
            self.assertTrue(all(call.args[0][0] == "stop" for call in command.call_args_list))

    def test_cleanup_escalates_only_owned_units_and_reports_failed_verification(self):
        clock = [0.]
        def advance(seconds):
            clock[0] += seconds
        with tempfile.TemporaryDirectory() as temp, \
                patch.object(watchdog, "child_units", return_value=[]), \
                patch.object(watchdog.time, "monotonic", side_effect=lambda: clock[0]), \
                patch.object(watchdog.time, "sleep", side_effect=advance), \
                patch.object(watchdog, "empty_unit", return_value=False), \
                patch.object(watchdog, "unit_command", return_value=SimpleNamespace(returncode=0)) as command:
            errors = watchdog.cleanup(Path(temp), FOREGROUND)
            self.assertTrue(any(error["code"] == "termination_unverified" for error in errors))
            kills = [call.args[0] for call in command.call_args_list if call.args[0][0] == "kill"]
            self.assertEqual(len(kills), 2)
            self.assertTrue(all(args[-1] == FOREGROUND for args in kills))
            self.assertLessEqual(clock[0], watchdog.UNIT_CLEANUP_SECONDS)

    def test_systemctl_operations_have_a_finite_timeout_and_no_shell_expansion(self):
        with patch.object(watchdog.time, "monotonic", return_value=10), \
                patch.object(watchdog.subprocess, "run") as run:
            watchdog.unit_command(["stop", "--no-block", FOREGROUND], 11)
            self.assertEqual(run.call_args.kwargs["timeout"], 1)
            self.assertNotIn("shell", run.call_args.kwargs)
            with self.assertRaises(TimeoutError):
                watchdog.unit_command(["stop", FOREGROUND], 9)

    def test_supervisor_failure_and_cleanup_errors_cannot_return_success(self):
        with tempfile.TemporaryDirectory() as temp:
            child = Mock()
            child.poll.return_value = None
            child.wait.return_value = 0
            with patch.object(watchdog, "Watchdog") as watcher, \
                    patch.object(watchdog.subprocess, "Popen", return_value=child), \
                    patch.object(watchdog, "cleanup", return_value=[{"code": "verification_failed"}]):
                watcher.return_value.check.return_value = "Controller heartbeat stalled"
                watcher.return_value.outside_verified = True
                watcher.return_value.checks = 1
                code, value = watchdog.supervise(Path(temp), FOREGROUND, ["owned"], 300)
            self.assertEqual(code, 2)
            self.assertEqual(value["status"], "cleanup_failed")
            self.assertTrue((Path(temp) / "STOP").is_file())

    def test_unexpected_observer_failure_still_terminates_owned_units(self):
        with tempfile.TemporaryDirectory() as temp:
            child = Mock()
            child.poll.return_value = None
            child.wait.return_value = 2
            with patch.object(watchdog, "Watchdog") as watcher, \
                    patch.object(watchdog.subprocess, "Popen", return_value=child), \
                    patch.object(watchdog, "cleanup", return_value=[]) as cleanup:
                watcher.return_value.check.side_effect = RuntimeError("private exception body")
                watcher.return_value.outside_verified = False
                watcher.return_value.checks = 1
                code, value = watchdog.supervise(Path(temp), FOREGROUND, ["owned"], 300)
            cleanup.assert_called_once()
            self.assertEqual(code, 2)
            self.assertNotIn("private exception", json.dumps(value))

    def test_unreapable_launcher_still_produces_a_failed_cleanup_record(self):
        with tempfile.TemporaryDirectory() as temp:
            child = Mock()
            child.poll.return_value = None
            child.wait.side_effect = subprocess.TimeoutExpired(["owned"], 2)
            with patch.object(watchdog, "Watchdog") as watcher, \
                    patch.object(watchdog.subprocess, "Popen", return_value=child), \
                    patch.object(watchdog, "cleanup", return_value=[]):
                watcher.return_value.check.return_value = "Controller heartbeat stalled"
                watcher.return_value.outside_verified = True
                watcher.return_value.checks = 1
                code, value = watchdog.supervise(Path(temp), FOREGROUND, ["owned"], 300)
            self.assertEqual(code, 2)
            self.assertEqual(value["status"], "cleanup_failed")
            self.assertIn({"code": "launcher_unreaped"}, value["cleanup_errors"])
            self.assertTrue((Path(temp) / "watchdog.json").exists())

    def test_watchdog_failure_invalidates_capacity_and_is_bundled_without_heartbeats(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "results.json").write_text(json.dumps({"complete": True}))
            (root / "summary.json").write_text(json.dumps({"highest_tested_comfortable_budget": 2}))
            value = {"status": "stopped", "reason": "Controller heartbeat stalled"}
            watchdog.atomic_json(root / "watchdog.json", value)
            (root / "heartbeat.json").write_text("private process identities")
            runner.finalize_watchdog(root, value)
            report = json.loads((root / "results.json").read_text())
            self.assertFalse(report["complete"])
            self.assertIsNone(report["analysis"]["highest_tested_comfortable_budget"])
            with zipfile.ZipFile(root / "results.zip") as archive:
                self.assertIn("watchdog.json", archive.namelist())
                self.assertNotIn("heartbeat.json", archive.namelist())

    def test_zero_exit_without_completed_results_is_not_success(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            value = {"status": "complete", "reason": None}
            runner.finalize_watchdog(root, value)
            self.assertEqual(value["status"], "workload_failed")
            self.assertFalse(json.loads((root / "results.json").read_text())["complete"])

    def test_corrupt_results_are_preserved_locally_but_cannot_qualify_a_run(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "results.json").write_text('{"complete":tru')
            (root / "summary.json").write_text("[")
            value = {"status": "complete", "reason": None}
            runner.finalize_watchdog(root, value)
            self.assertEqual((root / "results.invalid.json").read_text(), '{"complete":tru')
            self.assertEqual((root / "summary.invalid.json").read_text(), "[")
            self.assertEqual(value["status"], "workload_failed")
            with zipfile.ZipFile(root / "results.zip") as archive:
                self.assertNotIn("results.invalid.json", archive.namelist())
