import copy
import contextlib
import importlib.machinery
import importlib.util
import io
import json
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import threading
import unittest
import urllib.error
import urllib.request
from types import SimpleNamespace
from unittest.mock import patch

SCRIPT = Path(__file__).resolve().parents[1] / "bench-playback"


def load():
    loader = importlib.machinery.SourceFileLoader("bench_playback", str(SCRIPT))
    spec = importlib.util.spec_from_loader(loader.name, loader)
    mod = importlib.util.module_from_spec(spec)
    loader.exec_module(mod)
    return mod


class PlaybackTests(unittest.TestCase):
    @unittest.skipUnless(shutil.which("node"), "Node is required to exercise the benchmark page")
    def test_page_shows_phase_and_countdown_without_repainting_unchanged_ticks(self):
        mod = load()
        source = mod.PAGE.decode().split("<script>", 1)[1].split("</script>", 1)[0]
        check = r"""
const assert=require("node:assert/strict"),vm=require("node:vm");
let state={id:0,phase:"bounded: measuring",progress:{phase_number:8,phase_count:10,remaining_seconds:37,waiting:false}};
let tick,writes=0,text="";
const status={get textContent(){return text},set textContent(v){text=v;writes++}};
const video={addEventListener(){}},button={};
const document={getElementById:id=>({video,status,start:button})[id],addEventListener(){}};
vm.runInNewContext(JSON.parse(require("node:fs").readFileSync(0,"utf8")),{
 document,location:{search:""},URLSearchParams,
 setInterval:fn=>{tick=fn},fetch:async()=>({json:async()=>state})
});
(async()=>{
 await tick();
 assert.match(text,/Phase 8 of 10/);
 assert.match(text,/Estimated time remaining: 0:37/);
 await tick();
 assert.equal(writes,1,"unchanged polling ticks must not mutate the DOM");
 state.progress.remaining_seconds=36;
 await tick();
 assert.match(text,/0:36/);
 assert.equal(writes,2);
 state.progress.waiting=true;
 await tick();
 assert.match(text,/excluding startup, waiting and cleanup/);
})().catch(error=>{console.error(error);process.exitCode=1});
"""
        subprocess.run(["node", "-e", check], input=json.dumps(source), text=True, check=True, timeout=5)

    def test_countdown_tracks_warmup_and_each_phase_without_advancing_commands(self):
        mod = load()
        session = mod.Session(Path("unused.webm"))
        with patch.object(mod.time, "monotonic", return_value=10):
            session.set_progress("Warming up", duration=5, remaining_after=500, number=0, total=10)
        with patch.object(mod.time, "monotonic", return_value=12.2):
            state = session.state()
        self.assertEqual(state["progress"], {
            "phase_number": 0, "phase_count": 10, "remaining_seconds": 503, "waiting": False,
        })
        self.assertEqual(state["id"], 0)
        with patch.object(mod.time, "monotonic", return_value=20):
            session.set_progress("bounded: measuring", duration=45, remaining_after=0, number=10, total=10)
        with patch.object(mod.time, "monotonic", return_value=100):
            self.assertEqual(session.state()["progress"]["remaining_seconds"], 0)
        session.set_progress("bounded: waiting for budget", duration=None, remaining_after=50, number=3, total=10)
        with patch.object(mod.time, "monotonic", return_value=10_000):
            self.assertEqual(session.state()["progress"]["remaining_seconds"], 50)
            self.assertTrue(session.state()["progress"]["waiting"])
        self.assertEqual(mod.format_duration(515), "8:35")
        self.assertEqual(mod.format_duration(59.1), "1:00")
        self.assertEqual(mod.format_duration(-1), "0:00")

    def test_phase_histograms_are_deltas_not_lifetime_percentiles(self):
        mod = load()
        first = {"count": 2, "total_us": 500, "max_us": 400, "bucket_us": 250, "buckets": [1, 1, 0, 0]}
        last = {"count": 5, "total_us": 2500, "max_us": 900, "bucket_us": 250, "buckets": [1, 2, 1, 1]}
        result = mod.histogram_delta(first, last)
        self.assertEqual(result["samples"], 3)
        self.assertEqual(result["mean_ms"], 2 / 3)
        self.assertEqual(result["overflow_samples"], 1)
        self.assertIsNone(result["p99_ms_upper"])
        with self.assertRaises(RuntimeError):
            mod.histogram_delta(last, first)

    def test_hotplug_and_mode_changes_invalidate_comparisons(self):
        mod = load()
        histogram = {"count": 0, "total_us": 0, "bucket_us": 250, "buckets": [0, 0]}
        report = {"output": "DP-1", "epoch_us": 1, "refresh_millihz": 60000, "variable_refresh": False,
                  **{k: 0 for k in ("presented", "late_frames", "missed_refresh_intervals",
                                   "missing_flip_timestamps", "render_failures")},
                  **{k: copy.deepcopy(histogram) for k in mod.METRICS}}
        self.assertIn("DP-1", mod.frame_delta([report], [report]))
        for key, value in (("epoch_us", 2), ("refresh_millihz", 120000), ("variable_refresh", True)):
            with self.assertRaises(RuntimeError):
                mod.frame_delta([report], [{**report, key: value}])
        with self.assertRaises(RuntimeError):
            mod.frame_delta([report], [])

    def test_pending_deadline_ratio_uses_phase_totals_and_missing_support_is_not_zero(self):
        mod = load()
        histogram = {"count": 0, "total_us": 0, "bucket_us": 250, "buckets": [0, 0]}
        before = {"output": "DP-1", "epoch_us": 1, "refresh_millihz": 60000, "variable_refresh": False,
                  **{k: 0 for k in ("presented", "late_frames", "missed_refresh_intervals",
                                   "missing_flip_timestamps", "render_failures")},
                  **{k: copy.deepcopy(histogram) for k in mod.METRICS}}
        self.assertIsNone(mod.frame_delta([before], [before])["DP-1"]["pending_deadlines"])
        before.update({"deadline_observed_us": 200,
                       "deadline_lateness": {**histogram, "count": 1, "total_us": 50, "buckets": [1, 0]},
                       "eligible_to_flip": {**histogram, "count": 1, "total_us": 200, "buckets": [1, 0]}})
        after = copy.deepcopy(before)
        after["deadline_observed_us"] = 300
        after["deadline_lateness"].update(count=2, total_us=70, buckets=[2, 0])
        after["eligible_to_flip"].update(count=2, total_us=300, buckets=[2, 0])
        value = mod.frame_delta([before], [after])["DP-1"]["pending_deadlines"]
        self.assertEqual(value["excess_us"], 20)
        self.assertEqual(value["observed_us"], 100)
        self.assertEqual(value["lateness_ms_per_pending_second"], 200)
        with self.assertRaisesRegex(RuntimeError, "deadline counters"):
            mod.frame_delta([after], [before])

    def test_token_protected_server_serves_only_clip_and_byte_ranges(self):
        mod = load()
        with tempfile.TemporaryDirectory() as temp:
            clip = Path(temp) / "clip.webm"
            clip.write_bytes(b"0123456789")
            session = mod.Session(clip)
            server = mod.http.server.ThreadingHTTPServer(("127.0.0.1", 0), mod.handler_for(session))
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            base = f"http://127.0.0.1:{server.server_port}/{session.token}/"
            try:
                request = urllib.request.Request(base + "clip", headers={"Range": "bytes=3-5"})
                with urllib.request.urlopen(request) as response:
                    self.assertEqual(response.status, 206)
                    self.assertEqual(response.read(), b"345")
                with self.assertRaises(urllib.error.HTTPError) as failure:
                    urllib.request.urlopen(base + "../etc/passwd")
                failure.exception.close()
                mod.post(base + "start", {})
                self.assertTrue(session.started)
                session.set_progress("idle: measuring", duration=1, remaining_after=0, number=2, total=2)
                with urllib.request.urlopen(base + "state") as response:
                    state = json.load(response)
                self.assertEqual(state["progress"]["phase_number"], 2)
                self.assertEqual(state["progress"]["phase_count"], 2)
                mod.post(base + "load", {"event": "complete", "seconds": .25})
                self.assertEqual(session.completed_jobs, 1)
                self.assertEqual(session.job_seconds, .25)
            finally:
                server.shutdown()
                server.server_close()

    def test_paused_or_hidden_video_is_not_a_successful_sample(self):
        mod = load()
        session = mod.Session(Path("not-opened.webm"))
        value = {"total": 100, "dropped": 1, "corrupted": 0, "rate": 1, "width": 1920, "height": 1080,
                 "paused": True, "ready": 4, "visible": "visible"}
        def respond():
            with session.condition:
                session.condition.wait_for(lambda: session.command["id"] != 0, timeout=.1)
                session.sample = {**value, "id": session.command["id"]}
                session.condition.notify_all()
        # measure() waits release the condition lock; respond to that request.
        thread = threading.Thread(target=respond)
        thread.start()
        with self.assertRaises(RuntimeError):
            session.measure()
        thread.join()

    def test_ipc_explicitly_reports_disabled_instead_of_fake_timing(self):
        mod = load()
        with tempfile.TemporaryDirectory() as temp:
            path = str(Path(temp) / "ipc")
            listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            listener.bind(path)
            listener.listen()
            def reply():
                connection, _ = listener.accept()
                with connection:
                    connection.recv(1024)
                    connection.sendall(b'{"event":"frame_stats","enabled":false,"outputs":[]}\n')
            thread = threading.Thread(target=reply)
            thread.start()
            try:
                with self.assertRaisesRegex(RuntimeError, "disabled"):
                    mod.frame_snapshot(path)
            finally:
                thread.join()
                listener.close()

    def test_orchestrator_smoke_without_launching_a_browser_or_real_workload(self):
        mod = load()
        launches = []
        progress = []
        @contextlib.contextmanager
        def browser_context(_firefox, _out, url):
            done = threading.Event()
            browser = SimpleNamespace(pid=-1, poll=lambda: 0 if done.is_set() else None)
            def browser_loop():
                mod.post(url + "start", {})
                seen, total = 0, 0
                while not done.wait(.005):
                    with urllib.request.urlopen(url + "state") as response:
                        command = json.load(response)
                    progress.append(command.get("progress"))
                    if command["id"] == seen:
                        continue
                    seen = command["id"]
                    if command["op"] == "prepare":
                        mod.post(url + "sample", {"id": seen, "prepared": True})
                        continue
                    if command["op"] != "sample":
                        continue
                    total += 30
                    mod.post(url + "sample", {
                        "id": seen, "total": total, "dropped": 0, "corrupted": 0,
                        "paused": False, "ready": 4, "visible": "visible", "rate": 1,
                        "width": 640, "height": 360, "waiting": 0, "errors": 0, "interruptions": 0,
                        "current_time": 2,
                        "geometry": [0, 0, 1280, 800, 1], "user_agent": "test-only",
                    })
            thread = threading.Thread(target=browser_loop)
            thread.start()
            try:
                yield browser
            finally:
                done.set()
                thread.join(timeout=5)

        class FakeLoad:
            def __init__(self, command, **_):
                launches.append(command)
                self.code = None
                mod.post(command[-2] + "load", {"event": "ready"})
            def poll(self):
                return self.code
            def terminate(self):
                self.code = 0
            def kill(self):
                self.code = 0
            def wait(self, **_):
                return self.code

        with tempfile.TemporaryDirectory() as temp:
            clip = Path(temp) / "clip.webm"
            clip.write_bytes(b"test clip; no real decoder")
            args = SimpleNamespace(
                clip=clip, output=str(Path(temp) / "results"), phases="idle,bounded,idle",
                video_only=True, allow_unrestricted=False, command=["never-executed"],
                jobs=2, monitor="test", firefox="never-launched", warmup=.01, settle=.01, seconds=.02,
            )
            import os
            env = {k: v for k, v in os.environ.items() if k != "WHITEROSE_DEV_JOB_ACTIVE"}
            with patch.dict(os.environ, env, clear=True), patch.object(mod, "dedicated_browser", browser_context), \
                    patch.object(mod, "decode_snapshot", return_value={}), \
                    patch.object(mod, "clip_metadata", return_value={"available": False}), \
                    patch.object(mod.subprocess, "Popen", FakeLoad), contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(mod.run_benchmark(args), 0)
            result = json.loads((Path(args.output) / "results.json").read_text())
            self.assertTrue(result["complete"])
            self.assertEqual([p["phase"] for p in result["phases"]], ["idle", "bounded", "idle"])
            self.assertTrue(all(p["dropped_frames"] == 0 for p in result["phases"]))
            self.assertTrue(all(p["frame_stats"] is None for p in result["phases"]))
            self.assertEqual(len(launches), 1)
            self.assertEqual(launches[0][2:4], ["--jobs", "2"])
            self.assertTrue(all(p and p["phase_count"] == 3 for p in progress))
            self.assertTrue(any(p["phase_number"] == 3 for p in progress))
            self.assertAlmostEqual(result["estimated_seconds_excluding_startup_waits_cleanup"], .1)
