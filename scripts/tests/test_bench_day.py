import contextlib
import io
import json
import os
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
import urllib.request
import zipfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import fixtures, health, runner, statistics


def arguments(**values):
    return SimpleNamespace(budgets="1,2", batches=3, phase_seconds=60, max_minutes=30, tabs=3, smoke=False, **values)


def sample(**values):
    return {"at": 1, "temperature_c": 60, "ac_power": True, "available_kib": 8 * 1024**2,
            "total_kib": 16 * 1024**2, "disk_free_bytes": 20 * 1024**3, "swap_out_pages": 0,
            "pressure_us": {"memory_full": 0}, **values}


def health_checker():
    observer = health.Health.__new__(health.Health)
    observer.hot, observer.reserve_kib = 0, 4 * 1024**2
    observer.memory_pressure_seconds = 0.0
    return observer


class DayBenchmarkTests(unittest.TestCase):
    def test_recorded_26ms_pressure_spike_does_not_abort_and_clears_on_recovery(self):
        observer = health_checker()
        first = sample(at=0, pressure_us={"memory_full": 1071243})
        last = sample(at=1.001898324, pressure_us={"memory_full": 1097165})
        self.assertIsNone(observer.check(last, first))
        self.assertAlmostEqual(last["memory_pressure"]["stall_ms"], 25.922)
        self.assertAlmostEqual(last["memory_pressure"]["full_percent"], 2.58728849)
        self.assertLess(last["memory_pressure"]["above_limit_seconds"], 5)
        healthy = sample(at=2.003, pressure_us={"memory_full": 1097165})
        self.assertIsNone(observer.check(healthy, last))
        self.assertEqual(healthy["memory_pressure"]["above_limit_seconds"], 0)

    def test_sustained_memory_pressure_still_stops_after_five_seconds(self):
        observer = health_checker()
        previous = sample(at=0)
        reason = None
        for second in range(1, 6):
            current = sample(at=second, pressure_us={"memory_full": second * 20000})
            reason = observer.check(current, previous)
            if second < 5:
                self.assertIsNone(reason)
            previous = current
        self.assertIn("5.00 consecutive seconds", reason)
        self.assertIn("20.00 ms stalled in 1.00 s", reason)
        self.assertEqual(current["memory_pressure"]["above_limit_seconds"], 5)

    def test_pressure_confirmation_uses_elapsed_time_not_a_sample_count(self):
        observer = health_checker()
        previous = sample(at=0)
        for index, at in enumerate((.5, 2, 3, 5)):
            current = sample(at=at, pressure_us={"memory_full": int(at * 20000)})
            reason = observer.check(current, previous)
            self.assertEqual(reason is not None, index == 3)
            previous = current
        observer = health_checker()
        previous = sample(at=0)
        for index in range(1, 11):
            current = sample(at=index / 10, pressure_us={"memory_full": index * 2000})
            self.assertIsNone(observer.check(current, previous))
            previous = current
        self.assertAlmostEqual(observer.memory_pressure_seconds, 1)

    def test_separate_pressure_bursts_do_not_accumulate_across_recovery(self):
        observer = health_checker()
        previous = sample(at=0)
        total = 0
        for second in range(1, 31):
            # Four elevated seconds, one healthy second; never five in a row.
            total += 20000 if second % 5 else 0
            current = sample(at=second, pressure_us={"memory_full": total})
            self.assertIsNone(observer.check(current, previous))
            previous = current

    def test_pressure_at_the_limit_resets_confirmation(self):
        observer = health_checker()
        previous = sample(at=0)
        for second in range(1, 5):
            current = sample(at=second, pressure_us={"memory_full": second * 20000})
            self.assertIsNone(observer.check(current, previous))
            previous = current
        current = sample(at=5, pressure_us={"memory_full": 90000})
        self.assertIsNone(observer.check(current, previous))
        self.assertEqual(current["memory_pressure"]["full_percent"], 1)
        self.assertEqual(observer.memory_pressure_seconds, 0)

    def test_pressure_confirmation_is_recorded_in_health_journal_and_plan(self):
        with tempfile.TemporaryDirectory() as temp:
            observer = health.Health(temp, lambda _: None, 60)
            observer.journal = (Path(temp) / "health.jsonl").open("w")
            first = sample(at=0)
            self.assertIsNone(observer.check(first))
            observer.record(first)
            last = sample(at=1, pressure_us={"memory_full": 20000})
            self.assertIsNone(observer.check(last, first))
            observer.record(last)
            observer.stop()
            rows = [json.loads(line) for line in (Path(temp) / "health.jsonl").read_text().splitlines()]
            self.assertIsNone(rows[0]["memory_pressure"]["full_percent"])
            self.assertEqual(rows[1]["memory_pressure"]["full_percent"], 2)
            self.assertEqual(rows[1]["memory_pressure"]["above_limit_seconds"], 1)
            self.assertEqual(rows[1]["memory_pressure"]["required_seconds"], 5)
        value = runner.plan(arguments(), {"logical_cpus": 16})
        self.assertEqual(value["limits"]["memory_full_stall_limit_percent"], 1)
        self.assertEqual(value["limits"]["memory_full_stall_sustain_seconds"], 5)

    def test_bad_pressure_timing_and_counter_resets_fail_closed(self):
        observer = health_checker()
        self.assertIn("timestamps", observer.check(sample(at=1), sample(at=1)))
        self.assertIn("sample gap", observer.check(sample(at=6), sample(at=0)))
        self.assertIn("backwards", observer.check(sample(at=2), sample(at=1, pressure_us={"memory_full": 10})))

    def test_missing_pressure_counter_stops_monitor_instead_of_silently_losing_guard(self):
        observer = health_checker()
        observer.done = SimpleNamespace(wait=Mock(return_value=False))
        observer.lock = threading.Lock()
        observer.samples = [sample(at=0)]
        observer.pending = None
        observer.read = Mock(return_value=sample(at=1, pressure_us={}))
        observer.abort = Mock()
        observer.watch()
        observer.abort.assert_called_once()
        self.assertIn("Health monitoring failed", observer.abort.call_args[0][0])
        self.assertEqual(len(observer.samples), 1)

    def test_immediate_guards_do_not_wait_for_pressure_confirmation(self):
        previous = sample(at=0)
        cases = (
            ({"temperature_c": 90}, "90 C"),
            ({"available_kib": 3 * 1024**2}, "Available memory"),
            ({"ac_power": False}, "AC power"),
            ({"swap_out_pages": 4096}, "swap"),
            ({"disk_free_bytes": 4 * 1024**3}, "Free space"),
        )
        for values, expected in cases:
            with self.subTest(values=values):
                observer = health_checker()
                current = sample(at=1, pressure_us={"memory_full": 20000}, **values)
                self.assertIn(expected, observer.check(current, previous))

    def test_background_cleanup_must_be_verified_before_claiming_quiet_rest(self):
        with tempfile.TemporaryDirectory() as temp:
            folder = Path(temp)
            runner.verify_background_stopped(folder / "collected")
            with self.assertRaisesRegex(RuntimeError, "existing scope"):
                runner.verify_background_stopped(folder)
            (folder / "pids.current").write_text("0\n")
            runner.verify_background_stopped(folder)
            (folder / "pids.current").write_text("1\n")
            with self.assertRaisesRegex(RuntimeError, "false quiet rest"):
                runner.verify_background_stopped(folder)

    def test_overnight_is_explicit_eight_hour_paced_mode_not_a_larger_day_limit(self):
        args = arguments(action="overnight", hours=8)
        value = runner.plan(args, {"logical_cpus": 16})
        self.assertEqual(value["mode"], "overnight")
        self.assertEqual(value["max_seconds"], 28800)
        self.assertEqual(value["rest_seconds"], 180)
        self.assertEqual(value["phase_count"], 0)
        self.assertEqual(value["budgets"], [1, 2])
        self.assertEqual(runner.math_minutes(28800), "8:00:00")
        for hours in (0, .1, 9, float("nan")):
            args.hours = hours
            with self.assertRaises(ValueError):
                runner.plan(args, {"logical_cpus": 16})
        args.hours, args.budgets = 8, "1,2,3"
        with self.assertRaises(ValueError):
            runner.plan(args, {"logical_cpus": 16})
        args = arguments()
        args.max_minutes = 480
        with self.assertRaises(ValueError):
            runner.plan(args, {"logical_cpus": 16})
        args = arguments(action="overnight", hours=8)
        args.smoke = True
        self.assertEqual(runner.plan(args, {"logical_cpus": 16})["max_seconds"], 300)

    def test_overnight_scheduling_rests_with_no_job_and_only_reduces_budgets(self):
        settings = runner.plan(arguments(action="overnight", hours=8), {"logical_cpus": 16})
        settings["max_seconds"] = 700
        report = {"phases": [], "pairs": [], "complete": False}
        clock = [0.0]
        running = [False]
        budgets = []
        observer = SimpleNamespace(deadline=700, reason=None)
        browser = SimpleNamespace(rest=Mock())
        pages = SimpleNamespace(update=Mock())
        def activity(_root, _settings, _pages, _health, _browser, _office, budget, number, batch, _signature):
            running[0] = bool(budget)
            budgets.append(budget)
            clock[0] += 10
            running[0] = False
            return {"phase": number, "batch": batch, "budget": budget, "navigation_p95_ms": 100,
                    "scroll_p95_ms": 500 if budget == 2 else 35, "document_open_median_ms": 600,
                    "video_drop_percent": .1}
        def quiet(seconds, _health):
            self.assertFalse(running[0], "rest must never contain a background job")
            clock[0] += seconds
        with patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                patch.object(runner, "activity_phase", side_effect=activity), \
                patch.object(runner, "cooldown", side_effect=lambda *_: clock.__setitem__(0, clock[0] + 5)), \
                patch.object(runner, "pause", side_effect=quiet), patch.object(runner, "save_report"):
            runner.run_overnight(Path("unused"), settings, report, pages, observer, browser, None, [None], lambda _: None)
        self.assertTrue(report["complete"])
        self.assertTrue(report["duration_reached"])
        self.assertEqual(report["retired_budgets"][0]["budgets"], [2])
        self.assertEqual(budgets[:4], [0, 1, 0, 2])
        self.assertTrue(all(value <= 1 for value in budgets[4:]))
        self.assertTrue(all(rest["seconds"] == 180 for rest in report["rests"]))
        self.assertEqual(clock[0], 690)
        self.assertGreater(browser.rest.call_count, 1)

    def test_overnight_summary_uses_all_completed_pairs_not_an_exact_three_pair_count(self):
        value = {"navigation_p95_ms": 100, "scroll_p95_ms": 35, "document_open_median_ms": 600,
                 "video_drop_percent": .1}
        rows = [{"budget": 2, "loaded": value, "baseline": value, "failures": []} for _ in range(6)]
        result = statistics.summarize(rows, [2], None, minimum=3)
        self.assertEqual(result["highest_tested_comfortable_budget"], 2)
        self.assertEqual(result["levels"][0]["paired_differences"]["scroll_p95_ms"]["pairs"], 6)
        self.assertIn("scroll_p95_ms", result["levels"][0]["descriptive_time_trends"])

    def test_full_health_journal_preserves_samples_and_extrema_without_app_data(self):
        with tempfile.TemporaryDirectory() as temp:
            observer = health.Health(temp, lambda _: None, 60)
            observer.journal = (Path(temp) / "health.jsonl").open("w")
            observer.record(sample())
            observer.record(sample(temperature_c=70, available_kib=7 * 1024**2))
            observer.stop()
            rows = [json.loads(line) for line in (Path(temp) / "health.jsonl").read_text().splitlines()]
            self.assertEqual(len(rows), 2)
            self.assertEqual(observer.extrema["max_temperature_c"], 70)
            self.assertEqual(observer.extrema["min_available_kib"], 7 * 1024**2)
            self.assertFalse(any("windows" in row or "tabs" in row for row in rows))
            checker = health_checker()
            self.assertIn("suspended", checker.check(sample(at=2, boottime=20), sample(at=1, boottime=1)))

    def test_long_run_cleanup_is_newest_first_with_a_total_time_budget(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for index in range(1, 21):
                folder = root / f"phase-{index:03d}"
                folder.mkdir()
                (folder / "scope.json").write_text(json.dumps({"unit": f"whiterose-dev-{index:032x}.scope"}))
            clock = [0.0]
            stopped = []
            def stop(command, **kwargs):
                stopped.append(command[-1])
                self.assertLessEqual(kwargs["timeout"], 2)
                clock[0] += 2
            with patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                    patch.object(runner.subprocess, "run", side_effect=stop):
                runner.stop_owned_scopes(root)
            self.assertEqual(stopped[0], f"whiterose-dev-{20:032x}.scope")
            self.assertEqual(len(stopped), 5)
            self.assertEqual(clock[0], 10)

    def test_page_stop_is_local_and_keeps_partial_results_directory(self):
        with tempfile.TemporaryDirectory() as temp:
            clip = Path(temp) / "clip.mp4"
            clip.write_bytes(b"fixture")
            pages = fixtures.Pages(temp, clip, 100)
            pages.start()
            try:
                with urllib.request.urlopen(pages.base + "status") as response:
                    self.assertIn("hard_stop_remaining_seconds", json.load(response))
                request = urllib.request.Request(pages.base + "stop", method="POST", data=b"")
                with urllib.request.urlopen(request) as response:
                    self.assertTrue(json.load(response)["stopping"])
                self.assertTrue((Path(temp) / "STOP").is_file())
                self.assertTrue(clip.is_file())
            finally:
                pages.close()

    @unittest.skipUnless(shutil.which("node"), "Node is required to syntax-check generated pages")
    def test_generated_page_has_live_countdown_hard_deadline_and_no_default_wake_lock(self):
        with tempfile.TemporaryDirectory() as temp:
            clip = Path(temp) / "clip.mp4"
            clip.write_bytes(b"fixture")
            pages = fixtures.Pages(temp, clip, 100, phase_estimate=20)
            try:
                html = pages.html("article").decode()
                self.assertIn("const keepAwake=false", html)
                self.assertIn("Hard stop:", html)
                source = "\n".join(part.split("</script>", 1)[0] for part in html.split("<script>")[1:])
                subprocess.run(["node", "--check"], input=source, text=True, check=True, timeout=5)
                pages.update("Reading", 2, 3)
                value = pages.state()
                self.assertEqual(value["phase"], 2)
                self.assertLessEqual(value["estimated_remaining_seconds"], 40)
            finally:
                pages.server.server_close()

    def test_session_lock_observer_discards_window_data_and_never_unlocks(self):
        with tempfile.TemporaryDirectory() as temp:
            path = str(Path(temp) / "ipc")
            listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            listener.bind(path)
            listener.listen()
            observer = SimpleNamespace(done=threading.Event(), unlocked=threading.Event(), displays=[], abort=Mock())
            def reply():
                connection, _ = listener.accept()
                with connection:
                    for value in (
                        {"event": "windows", "windows": [{"title": "do-not-retain"}]},
                        {"event": "outputs", "outputs": [{"connector": "DP-1", "model": "Test", "id": "not-retained"}]},
                        {"event": "lock", "locked": False}, {"event": "lock", "locked": True},
                    ):
                        connection.sendall((json.dumps(value, separators=(",", ":")) + "\n").encode())
            thread = threading.Thread(target=reply)
            thread.start()
            try:
                with patch.dict(os.environ, {"WHITEROSE_SOCKET": path}):
                    health.Health.lock_state(observer)
                self.assertTrue(observer.unlocked.is_set())
                observer.abort.assert_called_once()
                self.assertIn("without unlocking", observer.abort.call_args[0][0])
                self.assertEqual(observer.displays[0]["connector"], "DP-1")
                self.assertNotIn("id", observer.displays[0])
            finally:
                thread.join(timeout=3)
                listener.close()

    def test_plan_has_fixed_bounds_and_no_unrestricted_mode(self):
        args = arguments()
        plan = runner.plan(args, {"logical_cpus": 16})
        self.assertEqual(plan["phase_count"], 12)
        self.assertEqual(plan["estimated_seconds"], 1020)
        self.assertEqual(plan["background_memory_max_mib"], 2048)
        for budgets in ("0,1", "1,5", "2,1", "2,2", "unrestricted"):
            args.budgets = budgets
            with self.assertRaises(ValueError):
                runner.plan(args, {"logical_cpus": 16})
        args.budgets = "1,2,3,4"
        args.max_minutes = 45
        self.assertEqual(runner.plan(args, {"logical_cpus": 16})["budgets"], [1, 2, 3, 4])
        with self.assertRaises(ValueError):
            runner.plan(args, {"logical_cpus": 8})

    def test_smoke_is_short_and_cannot_estimate_capacity(self):
        args = arguments()
        args.smoke = True
        plan = runner.plan(args, {"logical_cpus": 16})
        self.assertEqual(plan["budgets"], [1])
        self.assertEqual(plan["batches"], 1)
        self.assertEqual(plan["phase_count"], 2)
        self.assertLess(plan["estimated_seconds"], 120)
        self.assertEqual(plan["max_seconds"], 300)

    def test_bootstrap_uses_batch_pairs_and_flags_small_samples(self):
        self.assertIsNone(statistics.paired_interval([1, 2])["ci95"])
        value = statistics.paired_interval([3, 3, 3], draws=100)
        self.assertEqual(value["ci95"], [3, 3])
        self.assertEqual(value["pairs"], 3)
        self.assertEqual(statistics.paired_interval([1, 2, 4], draws=100),
                         statistics.paired_interval([1, 2, 4], draws=100))

    def test_quality_and_capacity_require_all_repeated_pairs(self):
        baseline = {"navigation_p95_ms": 100, "scroll_p95_ms": 35, "document_open_median_ms": 600,
                    "video_drop_percent": .1}
        self.assertEqual(statistics.quality(baseline, baseline), [])
        self.assertTrue(statistics.quality({**baseline, "video_drop_percent": 5}, baseline))
        pair = {"budget": 2, "baseline": baseline, "loaded": baseline, "failures": []}
        self.assertIsNone(statistics.summarize([pair], [2], 3)["highest_tested_comfortable_budget"])
        result = statistics.summarize([pair] * 3, [2], 3)
        self.assertEqual(result["highest_tested_comfortable_budget"], 2)
        self.assertEqual(result["levels"][0]["paired_differences"]["scroll_p95_ms"]["pairs"], 3)
        self.assertIsNone(statistics.summarize([pair], [2], 1)["highest_tested_comfortable_budget"])

    def test_health_stops_before_thermal_memory_disk_power_or_swap_limits(self):
        observer = health_checker()
        self.assertIsNone(observer.check(sample()))
        for values in ({"temperature_c": None}, {"temperature_c": 90}, {"ac_power": False},
                       {"available_kib": 3 * 1024**2}, {"disk_free_bytes": 4 * 1024**3}):
            self.assertIsNotNone(observer.check(sample(**values)))
        observer.hot = 0
        self.assertIsNone(observer.check(sample(temperature_c=85)))
        self.assertIsNone(observer.check(sample(temperature_c=85)))
        self.assertIn("three", observer.check(sample(temperature_c=85)))
        self.assertIn("swap", observer.check(sample(swap_out_pages=4096), sample()))
        self.assertIsNone(observer.check(sample(at=2, pressure_us={"memory_full": 20000}), sample()))

    def test_scope_has_hard_memory_lifetime_and_task_limits_not_foreground_cpu_quota(self):
        command = runner.scope_command("test.scope", 60, ["example"])
        self.assertIn("--property=MemoryMax=4G", command)
        self.assertIn("--property=MemorySwapMax=0", command)
        self.assertIn("--property=RuntimeMaxSec=90", command)
        self.assertIn("--property=TasksMax=512", command)
        self.assertFalse(any("CPUQuota" in arg for arg in command))

    def test_generated_writer_file_has_no_external_links_or_macros(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "fixture.odt"
            fixtures.writer_document(path)
            with zipfile.ZipFile(path) as document:
                self.assertEqual(document.namelist()[0], "mimetype")
                self.assertEqual(document.read("mimetype"), b"application/vnd.oasis.opendocument.text")
                content = document.read("content.xml")
                self.assertEqual(content.count(b"<text:p>"), 300)
                self.assertNotIn(b"xlink:", content)
                self.assertNotIn(b"script:", content)

    def test_result_bundle_excludes_profiles_and_unrelated_files(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            for name in ("results.json", "plan.json", "summary.json", "phases.csv", "progress.log", "cookies.sqlite"):
                (root / name).write_text("test")
            (root / "firefox-profile").mkdir()
            (root / "firefox-profile/history.sqlite").write_text("must not be shared")
            runner.bundle(root)
            with zipfile.ZipFile(root / "results.zip") as archive:
                self.assertEqual(set(archive.namelist()),
                                 {"results.json", "plan.json", "summary.json", "phases.csv", "progress.log"})

    def test_failed_activity_saves_partial_measurement_without_passing_it(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            browser = SimpleNamespace(browse=Mock(side_effect=RuntimeError("test activity failure")), rest=Mock())
            settings = {"batches": 3, "phase_count": 12, "phase_seconds": 60}
            observer = SimpleNamespace(snapshot=lambda _since: {})
            pages = SimpleNamespace(update=lambda *_: None)
            with self.assertRaisesRegex(RuntimeError, "test activity"):
                runner.activity_phase(root, settings, pages, observer, browser, None, 0, 1, 1, [None])
            value = json.loads((root / "phase-001/measurements.json").read_text())
            self.assertFalse(value["complete"])
            self.assertEqual(value["events"], [])
            self.assertEqual(value["incomplete_event"]["stage"], "browse")
            self.assertFalse(value["incomplete_event"]["complete"])
            browser.rest.assert_called_once()
            report = {"phases": [], "pairs": []}
            runner.save_report(root, report, {"budgets": [1], "batches": 3})
            self.assertEqual(len(report["phases"]), 1)
            self.assertFalse(report["phases"][0]["complete"])

    def video_phase(self, root, *, moved=False, reset=False, rest_error=False):
        clock = [0.0]
        first = {"total": 70, "dropped": 2, "geometry": [0, 0, 1920, 1080], "width": 1920, "height": 1080,
                 "events": {"waiting": 1, "stalled": 0, "seeking": 1}}
        last = {**first, "total": 250, "dropped": 4}
        if moved:
            last["geometry"] = [10, 0, 1920, 1080]
        if reset:
            last["total"] = 5
        browser = SimpleNamespace(
            browse=Mock(return_value={"navigation_ms": 100, "scroll_ms": 20, "typing_command_ms": 30}),
            video_start=Mock(return_value={"total": 10, "dropped": 1, "command_ms": 15}),
            video_sample=Mock(side_effect=[first, last]), rest=Mock(),
        )
        if rest_error:
            browser.rest.side_effect = RuntimeError("owned pause failed")
        office = SimpleNamespace(action=Mock(return_value={"open_ms": 300, "action": 1}))
        settings = {"phase_count": 2, "phase_seconds": 1, "smoke": True,
                    "video": {"settle_seconds": 1, "sample_seconds": 3}}
        observer = SimpleNamespace(snapshot=lambda _: {})
        pages = SimpleNamespace(update=Mock())
        with patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                patch.object(runner, "pause", side_effect=lambda seconds, *_: clock.__setitem__(0, clock[0] + seconds)):
            return runner.activity_phase(root, settings, pages, observer, browser, office, 0, 1, 1, [None]), browser

    def test_successful_phase_separates_settling_drops_and_pauses_before_cooldown(self):
        with tempfile.TemporaryDirectory() as temp:
            value, browser = self.video_phase(Path(temp))
            self.assertTrue(value["complete"])
            self.assertNotIn("incomplete_event", value)
            event = value["events"][0]
            self.assertEqual(event["video_settling_frames"], 60)
            self.assertEqual(event["video_settling_dropped_frames"], 1)
            self.assertEqual(event["video_frames"], 180)
            self.assertEqual(event["dropped_frames"], 2)
            self.assertAlmostEqual(value["video_drop_percent"], 2 / 180 * 100)
            self.assertEqual(event["video_counter_end"]["events"]["waiting"], 1)
            browser.rest.assert_called_once()

    def test_invalid_video_measurements_retain_evidence_without_becoming_a_passing_event(self):
        for option, message in (("moved", "resized or moved"), ("reset", "reset video")):
            with self.subTest(option=option), tempfile.TemporaryDirectory() as temp:
                root = Path(temp)
                with self.assertRaisesRegex(RuntimeError, message):
                    self.video_phase(root, **{option: True})
                value = json.loads((root / "phase-001/measurements.json").read_text())
                self.assertFalse(value["complete"])
                self.assertEqual(value["events"], [])
                event = value["incomplete_event"]
                self.assertEqual(event["stage"], "video_measure")
                self.assertIn("video_counter_start", event)
                self.assertIn("video_counter_end", event)

    def test_pause_failure_invalidates_an_otherwise_completed_phase(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            with self.assertRaisesRegex(RuntimeError, "owned pause failed"):
                self.video_phase(root, rest_error=True)
            value = json.loads((root / "phase-001/measurements.json").read_text())
            self.assertFalse(value["complete"])
            self.assertEqual(len(value["events"]), 1)
            self.assertIn("cleanup_error", value)

    def test_stop_requires_an_owned_run_and_only_creates_stop_marker(self):
        with tempfile.TemporaryDirectory() as temp:
            with contextlib.redirect_stderr(io.StringIO()):
                self.assertEqual(runner.main(["stop", temp]), 2)
            self.assertFalse((Path(temp) / "STOP").exists())
            (Path(temp) / runner.MARKER).touch()
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(runner.main(["stop", temp]), 0)
            self.assertTrue((Path(temp) / "STOP").is_file())
