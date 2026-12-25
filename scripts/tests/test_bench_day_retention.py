import json
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import retention, runner, stages


def arguments(**values):
    return SimpleNamespace(**{"budgets": "1,2", "batches": 3, "phase_seconds": 60, "max_minutes": 10,
                              "tabs": 3, "smoke": False, "workload": "office-retention", **values})


def memory_row(pss, **processes):
    return {"foreground": {"processes": {"roles": {"office": {
        "pss_bytes": pss, "open_fds": 44, "threads": 25}}, **processes}}}


class RetentionTests(unittest.TestCase):
    def test_plan_is_short_has_no_background_jobs_and_keeps_original_caps(self):
        value = runner.plan(arguments(), {"logical_cpus": 16})
        self.assertEqual(value["mode"], "retention")
        self.assertEqual(value["budgets"], [])
        self.assertEqual(value["iterations"], 50)
        self.assertEqual(value["max_seconds"], 600)
        self.assertEqual(value["foreground_memory_high_mib"], 3072)
        self.assertEqual(value["foreground_memory_max_mib"], 4096)
        smoke = runner.plan(arguments(smoke=True), {"logical_cpus": 16})
        self.assertEqual(smoke["iterations"], 3)
        self.assertEqual(smoke["warmup_iterations"], 1)
        self.assertEqual(smoke["max_seconds"], 300)

    def test_retention_does_not_silently_enable_video_wake_locks_or_long_runs(self):
        for values in ({"iterations": 0}, {"iterations": 101}, {"action": "overnight", "hours": 8},
                       {"keep_awake": True}, {"clip": "/not-opened.mp4"}, {"firefox": "/not-launched"}):
            with self.subTest(values=values), self.assertRaises(ValueError):
                runner.plan(arguments(**values), {"logical_cpus": 16})

    def test_summary_excludes_cold_start_and_keeps_missing_or_partial_data_unavailable(self):
        points = dict(zip(("cold", "warm", "repeated", "recovered"),
                          [memory_row(x) for x in (100, 300, 350, 320)]))
        value = retention.summarize(points, [*points.values(), memory_row(999, truncated=True)])
        self.assertEqual(value["retained_growth_from_warm_bytes"], 20)
        self.assertEqual(value["sampled_office_peak_pss_bytes"], 350)
        self.assertEqual(value["recovered_open_fds"], 44)
        points["recovered"] = memory_row(320, unreadable=1)
        value = retention.summarize(points, [])
        self.assertIsNone(value["retained_growth_from_warm_bytes"])
        self.assertIsNone(value["sampled_office_peak_pss_bytes"])
        for fields in ({"identity_changed": 1}, {"vanished": 1}, {"errors": ["cgroup.procs:PermissionError"]}):
            with self.subTest(fields=fields):
                points["recovered"] = memory_row(320, **fields)
                self.assertIsNone(retention.summarize(points, [])["retained_growth_from_warm_bytes"])

    def test_breakdown_separates_anonymous_file_and_scope_events_without_a_leak_verdict(self):
        points = {"warm": memory_row(300), "recovered": memory_row(360)}
        for name, anon, file, high in (("warm", 200, 100, 2), ("recovered", 270, 90, 3)):
            group = points[name]["foreground"]
            group["processes"]["roles"]["office"].update(pss_anon_bytes=anon, pss_file_bytes=file)
            group["events"] = {"high": high, "oom": 0, "oom_kill": 0}
        result = retention.summarize(points, [])
        self.assertEqual(result["office_recovered_minus_warm"]["pss_anon_bytes"], 70)
        self.assertEqual(result["office_recovered_minus_warm"]["pss_file_bytes"], -10)
        self.assertIsNone(result["office_recovered_minus_warm"]["private_bytes"])
        self.assertEqual(result["scope_events_warm_to_recovered"]["high"], 1)
        self.assertEqual(result["scope_events_warm_to_recovered"]["oom"], 0)
        self.assertIsNone(result["scope_events_warm_to_recovered"]["max"])
        points["recovered"]["foreground"]["events"]["high"] = 1
        self.assertIsNone(retention.summarize(points, [])["scope_events_warm_to_recovered"]["high"])

    def test_failure_observation_is_bounded_existing_telemetry_not_a_new_uno_action(self):
        office = SimpleNamespace(last_failure={"code": "helper_eof"}, action=Mock())
        health = SimpleNamespace(checkpoint_memory=Mock(return_value={"at": 5, "foreground": {}}))
        runner.observe_office_failure(health, office)
        self.assertEqual(office.last_failure["memory_observation"]["at"], 5)
        office.action.assert_not_called()
        health.checkpoint_memory.side_effect = OSError("PRIVATE path")
        runner.observe_office_failure(health, office)
        self.assertEqual(office.last_failure["memory_observation_error"], "OSError")
        self.assertNotIn("PRIVATE", json.dumps(office.last_failure))

    def test_same_office_survives_warmup_repetition_and_recovery_without_a_capacity_verdict(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "fixture.odt").write_bytes(b"fixed")
            rows = [memory_row(n) for n in (100, 300, 350, 320)]
            (root / "memory.jsonl").write_text("".join(json.dumps(row) + "\n" for row in rows))
            observer = SimpleNamespace(context={}, checkpoint_memory=Mock(side_effect=rows))
            settings = runner.plan(arguments(smoke=True), {"logical_cpus": 16})
            office = SimpleNamespace(action=Mock(return_value={"open_documents_after_close": 0}), close=Mock())
            report = {"complete": False}
            pauses = []
            retention.run(root, settings, report, observer, office, lambda seconds, _: pauses.append(seconds), lambda _: None)
            self.assertTrue(report["complete"])
            self.assertEqual(report["qualification"]["status"], "diagnostic_only")
            self.assertIsNone(report["qualification"]["capacity_recommendation"])
            self.assertEqual(len(report["retention"]["actions"]), 3)
            self.assertEqual(office.action.call_count, 4)
            office.close.assert_not_called()
            self.assertEqual(report["retention"]["summary"]["retained_growth_from_warm_bytes"], 20)
            self.assertIn(settings["recovery_seconds"], pauses)

    def test_failed_repetition_preserves_partial_actions_and_never_claims_recovery(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "fixture.odt").write_bytes(b"fixed")
            observer = SimpleNamespace(context={}, checkpoint_memory=Mock(return_value=memory_row(100)))
            settings = runner.plan(arguments(smoke=True), {"logical_cpus": 16})
            office = SimpleNamespace(action=Mock(side_effect=[{}, {}, RuntimeError("owned Office failure")]))
            report = {"complete": False}
            with self.assertRaisesRegex(RuntimeError, "owned Office failure"):
                retention.run(root, settings, report, observer, office, lambda *_: None, lambda _: None)
            self.assertFalse(report["complete"])
            self.assertEqual(len(report["retention"]["actions"]), 1)
            self.assertNotIn("recovered", report["retention"]["checkpoints"])
            self.assertIsNone(report["retention"]["summary"]["retained_growth_from_warm_bytes"])

    def test_opt_in_allocator_observations_follow_memory_checkpoints_without_extra_actions(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "fixture.odt").write_bytes(b"fixed")
            events = []
            observer = SimpleNamespace(context={}, checkpoint_memory=lambda: events.append("memory") or memory_row(100))
            office = SimpleNamespace(action=Mock(return_value={}),
                                     allocator=SimpleNamespace(snapshot=lambda name: events.append(name)))
            settings = runner.plan(arguments(smoke=True, office_allocator=True), {"logical_cpus": 16})
            report = {"complete": False}
            retention.run(root, settings, report, observer, office, lambda *_: None, lambda _: None)
            self.assertTrue(report["complete"])
            self.assertEqual(office.action.call_count, 4)
            self.assertEqual(events, ["memory", "cold", "memory", "warm",
                                      "memory", "repeated", "memory", "recovered"])
            office.action.reset_mock()
            office.allocator.snapshot = Mock(side_effect=RuntimeError("probe failed"))
            report = {"complete": False}
            with self.assertRaisesRegex(RuntimeError, "probe failed"):
                retention.run(root, settings, report, observer, office, lambda *_: None, lambda _: None)
            office.action.assert_not_called()
            self.assertFalse(report["complete"])
            self.assertNotIn("recovered", report["retention"]["checkpoints"])

    def test_journal_is_bounded_and_never_accepts_arbitrary_stage_text(self):
        with tempfile.TemporaryDirectory() as temp:
            with stages.OfficeStages(temp) as journal:
                journal.record("open")
                with self.assertRaisesRegex(ValueError, "Unknown"):
                    journal.record("private contents")
                with patch.object(stages, "MAX_BYTES", 1), self.assertRaisesRegex(RuntimeError, "8 MiB"):
                    journal.record("close")
            rows = [json.loads(line) for line in (Path(temp) / "office.jsonl").read_text().splitlines()]
            self.assertEqual([row["stage"] for row in rows], ["open"])
