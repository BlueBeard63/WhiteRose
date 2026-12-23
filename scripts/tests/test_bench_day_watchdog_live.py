"""Explicit short fault smoke: private scopes with sleepers, no desktop apps."""
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile
import time
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import runner, watchdog

ROOT = Path(__file__).resolve().parents[2]

CONTROLLER = """
from pathlib import Path
import os, signal, subprocess, sys, time
from benchday.watchdog import Heartbeat
root, mode = Path(sys.argv[1]), sys.argv[2]
heartbeat = Heartbeat(root)
deadline = time.monotonic() + 60
heartbeat.publish(deadline)
if mode == "death":
    until = time.monotonic() + 1
    while time.monotonic() < until:
        heartbeat.publish(deadline)
        time.sleep(.1)
    os._exit(47)
time.sleep(60)  # Deliberately stop the health heartbeat, not a pressure test.
"""


@unittest.skipUnless(os.environ.get("WHITEROSE_LIVE_SCOPE_TEST") == "1",
                     "explicit owned-systemd-scope fault smoke, not an ordinary unit test")
class LiveWatchdogTests(unittest.TestCase):
    def exercise(self, mode):
        with tempfile.TemporaryDirectory(prefix="watchdog-", dir=ROOT / "build") as temp:
            root = Path(temp)
            foreground = "whiterose-day-" + secrets.token_hex(16) + ".scope"
            background = "whiterose-dev-" + secrets.token_hex(16) + ".scope"
            (root / "fixture-scope.json").write_text(json.dumps({"unit": background}))
            worker = subprocess.Popen(
                ["systemd-run", "--user", "--scope", "--quiet", "--collect", "--unit=" + background,
                 "--property=MemoryMax=64M", "--property=MemorySwapMax=0", "--property=TasksMax=16",
                 "--property=RuntimeMaxSec=30", "--", sys.executable, "-B", "-c",
                 "import pathlib,signal,sys,time;signal.signal(signal.SIGTERM,signal.SIG_IGN);"
                 "pathlib.Path(sys.argv[1]).touch();time.sleep(30)", str(root / "worker-ready")],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            )
            try:
                ready_by = time.monotonic() + 5
                while not (root / "worker-ready").exists():
                    self.assertLess(time.monotonic(), ready_by, "owned fake worker did not start")
                    time.sleep(.05)
                command = runner.scope_command(
                    foreground, 60,
                    ["env", "PYTHONPATH=" + str(ROOT / "scripts"), sys.executable, "-B", "-c",
                     CONTROLLER, str(root), mode],
                )
                code, value = watchdog.supervise(root, foreground, command, 60)
                self.assertEqual(code, 2, "faulted controllers must not pass qualification")
                self.assertTrue(value["outside_workload_cap_verified"])
                self.assertEqual(value["cleanup_errors"], [])
                if mode == "stall":
                    self.assertIn("heartbeat stalled", value["reason"])
                else:
                    self.assertEqual(value["launcher_exit_code"], 47)
                for unit in (foreground, background):
                    self.assertTrue(watchdog.empty_unit(unit, time.monotonic() + 3))
                worker.wait(timeout=3)
            finally:
                watchdog.cleanup(root, foreground)
                if worker.poll() is None:
                    worker.kill()
                    worker.wait(timeout=3)

    def test_stalled_controller_lease_stops_foreground_and_term_resistant_background(self):
        self.exercise("stall")

    def test_dead_controller_cannot_leave_a_term_resistant_background_worker(self):
        self.exercise("death")
