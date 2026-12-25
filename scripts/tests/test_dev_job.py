import importlib.machinery
import importlib.util
import contextlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts/dev-job"


def load():
    loader = importlib.machinery.SourceFileLoader("dev_job", str(SCRIPT))
    spec = importlib.util.spec_from_loader(loader.name, loader)
    mod = importlib.util.module_from_spec(spec)
    loader.exec_module(mod)
    return mod


def isolated_script(directory):
    root = Path(directory) / "repository"
    (root / "scripts").mkdir(parents=True)
    script = root / "scripts/dev-job"
    shutil.copyfile(SCRIPT, script)
    subprocess.run(["git", "init", "-q", str(root)], check=True)
    env = {k: v for k, v in os.environ.items() if k not in ("WHITEROSE_DEV_JOB_ACTIVE", "MAKEFLAGS")}
    return script, env


class DevJobTests(unittest.TestCase):
    def test_optional_unattended_caps_are_child_only_and_fail_closed(self):
        mod = load()
        with patch.object(mod.shutil, "which", return_value=None):
            command = mod.command_line(["example"], 2, True, "test.scope", 2048, 90)
        self.assertIn("--property=MemoryMax=2048M", command)
        self.assertIn("--property=MemorySwapMax=0", command)
        self.assertIn("--property=RuntimeMaxSec=90", command)
        with patch.dict(os.environ, {}, clear=True), contextlib.redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit) as failure:
                mod.main(["--memory-max-mib", "2048", "--dry-run", "--", "must-not-run"])
        self.assertEqual(failure.exception.code, 2)

    def test_scope_metadata_is_new_private_and_does_not_overwrite_existing_files(self):
        mod = load()
        with tempfile.TemporaryDirectory() as temp:
            script, env = isolated_script(temp)
            path = Path(temp) / "scope.json"
            with patch.dict(os.environ, env, clear=True), patch.object(mod, "ROOT", script.parent.parent), \
                    patch.object(mod, "manager_available", return_value=True), patch.object(mod, "run", return_value=0), \
                    contextlib.redirect_stderr(io.StringIO()):
                self.assertEqual(mod.main(["--scope", "required", "--status-file", str(path), "--", "test-only"]), 0)
                result = json.loads(path.read_text())
                self.assertTrue(result["unit"].startswith("whiterose-dev-"))
                self.assertEqual(result["jobs"], 2)
                self.assertEqual(path.stat().st_mode & 0o777, 0o600)
                with self.assertRaises(FileExistsError):
                    mod.main(["--scope", "required", "--status-file", str(path), "--", "test-only"])

    def test_limits_and_unrelated_go_flags(self):
        mod = load()
        with patch.dict(os.environ, {"GOFLAGS": "-mod=readonly -p 16", "GOMAXPROCS": "16"}):
            env = mod.job_environment(2)
        self.assertEqual(env["GOFLAGS"], "-mod=readonly -p=2")
        self.assertEqual(env["GOMAXPROCS"], "2")
        self.assertEqual(env["CARGO_BUILD_JOBS"], "2")
        self.assertEqual(env["CMAKE_BUILD_PARALLEL_LEVEL"], "2")

    def test_cgroup_and_priority_apply_to_job_not_terminal(self):
        mod = load()
        with patch.object(mod.shutil, "which", return_value="/bin/tool"):
            command = mod.command_line(["example", "a b"], 2, True, "test.scope")
        self.assertIn("--property=CPUQuota=200%", command)
        self.assertIn("--property=CPUWeight=25", command)
        self.assertIn("--property=IOWeight=25", command)
        self.assertEqual(command[-2:], ["example", "a b"])
        self.assertIn("nice", command)
        self.assertIn("ionice", command)

    def test_missing_prioritizers_and_manager_timeout_use_portable_fallback(self):
        mod = load()
        with patch.object(mod.shutil, "which", return_value=None):
            self.assertFalse(mod.manager_available())
            self.assertEqual(mod.command_line(["example", "a b"], 2, False, ""), ["example", "a b"])
        with patch.object(mod.shutil, "which", return_value="/bin/tool"), \
                patch.object(mod.subprocess, "run", side_effect=subprocess.TimeoutExpired("systemctl", 5)):
            self.assertFalse(mod.manager_available())

    def test_unrestricted_preserves_worker_environment_and_arguments(self):
        mod = load()
        with patch.dict(os.environ, {"GOFLAGS": "-p=8 -mod=readonly", "GOMAXPROCS": "8", "CARGO_BUILD_JOBS": "8"}):
            env = mod.job_environment(2, unrestricted=True)
        self.assertEqual(env["GOFLAGS"], "-p=8 -mod=readonly")
        self.assertEqual(env["GOMAXPROCS"], "8")
        self.assertEqual(env["CARGO_BUILD_JOBS"], "8")
        with tempfile.TemporaryDirectory() as temp:
            script, env = isolated_script(temp)
            out = subprocess.check_output(
                [sys.executable, str(script), "--scope", "never", "--", sys.executable, "-c",
                 "import sys,json; print(json.dumps(sys.argv[1:]))", "a b", "one;two", "--dash", ""],
                env=env, stderr=subprocess.DEVNULL,
            )
            self.assertEqual(json.loads(out), ["a b", "one;two", "--dash", ""])

    def test_required_scope_fails_before_executing_the_job(self):
        mod = load()
        with tempfile.TemporaryDirectory() as temp:
            script, env = isolated_script(temp)
            marker = Path(temp) / "must-not-exist"
            with patch.dict(os.environ, env, clear=True), patch.object(mod, "ROOT", script.parent.parent), \
                    patch.object(mod, "manager_available", return_value=False):
                with self.assertRaisesRegex(RuntimeError, "user manager"):
                    mod.main(["--scope", "required", "--", sys.executable, "-c",
                              f"from pathlib import Path; Path({str(marker)!r}).touch()"])
            self.assertFalse(marker.exists())

    def test_lock_shared_with_worktrees_and_serializes(self):
        # The common-dir lookup is independent of the caller's cwd.
        mod = load()
        with tempfile.TemporaryDirectory() as temp:
            script, env = isolated_script(temp)
            result = subprocess.check_output(
                [sys.executable, str(script), "--scope", "never", "--", sys.executable, "-c",
                 f"from pathlib import Path; import time; p=Path({temp!r})/'marks'; "
                 "p.open('a').write('start\\n'); time.sleep(.2); p.open('a').write('end\\n')"],
                cwd=temp, env=env, stderr=subprocess.DEVNULL,
            )
            self.assertEqual(result, b"")
            self.assertTrue(mod.common_dir().is_dir())
            command = [sys.executable, str(script), "--scope", "never", "--", sys.executable, "-c",
                       f"from pathlib import Path; import time; p=Path({temp!r})/'marks'; "
                       "p.open('a').write('start\\n'); time.sleep(.2); p.open('a').write('end\\n')"]
            children = [subprocess.Popen(command, cwd=temp, env=env, stderr=subprocess.DEVNULL) for _ in range(2)]
            for child in children:
                self.assertEqual(child.wait(timeout=10), 0)
            self.assertEqual((Path(temp) / "marks").read_text().splitlines(), ["start", "end"] * 3)

    def test_status_and_recursive_commands(self):
        result = subprocess.run(
            [sys.executable, str(SCRIPT), "--scope", "never", "--", sys.executable, str(SCRIPT),
             "--", sys.executable, "-c", "raise SystemExit(7)"],
            stderr=subprocess.DEVNULL, timeout=10,
        )
        self.assertEqual(result.returncode, 7)

    def test_worktrees_resolve_to_one_lock_namespace(self):
        mod = load()
        with tempfile.TemporaryDirectory() as temp:
            script, _ = isolated_script(temp)
            root = script.parent.parent
            subprocess.run(["git", "-C", str(root), "add", "."], check=True)
            subprocess.run(["git", "-C", str(root), "-c", "user.name=Test", "-c", "user.email=test@invalid",
                            "commit", "-qm", "fixture"], check=True)
            worktree = Path(temp) / "worktree"
            subprocess.run(["git", "-C", str(root), "worktree", "add", "-q", "--detach", str(worktree)], check=True)
            with patch.object(mod, "ROOT", root):
                first = mod.common_dir()
            with patch.object(mod, "ROOT", worktree):
                self.assertEqual(mod.common_dir(), first)

    def test_dry_run_and_explicit_override(self):
        command = [sys.executable, str(SCRIPT), "--unrestricted", "--dry-run", "--", "must-not-run"]
        value = json.loads(subprocess.check_output(command))
        self.assertTrue(value["unrestricted"])
        self.assertEqual(value["command"], ["must-not-run"])
        result = subprocess.run(
            [sys.executable, str(SCRIPT), "--scope", "never", "--", "must-not-run"],
            env={**os.environ, "MAKEFLAGS": "n"}, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0)

    def test_make_wrapping_ci_and_multiple_goals(self):
        env = {**os.environ, "CI": "", "WHITEROSE_DEV_WRAPPED": "",
               "MAKEFLAGS": "", "MAKEOVERRIDES": "", "MFLAGS": ""}
        out = subprocess.check_output(["make", "-n", "fmt", "vet"], cwd=ROOT, env=env, text=True)
        self.assertEqual(out.count('"command":'), 1)
        self.assertIn('"fmt", "vet"', out)
        out = subprocess.check_output(["make", "-n", "fmt"], cwd=ROOT, env={**env, "CI": "true"}, text=True)
        self.assertNotIn("scripts/dev-job", out)
        self.assertIn("gofmt", out)
        out = subprocess.check_output(
            ["make", "-n", "package-rpm", "VERSION=0-test"], cwd=ROOT, env=env, text=True,
        )
        self.assertNotIn("scripts/dev-job", out)

    def test_cancel_releases_budget_and_stops_children(self):
        with tempfile.TemporaryDirectory() as temp:
            mark = Path(temp) / "started"
            script, env = isolated_script(temp)
            process = subprocess.Popen(
                [sys.executable, str(script), "--scope", "never", "--", sys.executable, "-c",
                 "from pathlib import Path; import time,subprocess,sys; "
                 "child=subprocess.Popen([sys.executable,'-c','import time; time.sleep(60)']); "
                 f"p=Path({str(mark) + '.tmp'!r}); p.write_text(str(child.pid)); "
                 f"p.rename({str(mark)!r}); time.sleep(60)"],
                env=env, stderr=subprocess.DEVNULL,
            )
            try:
                deadline = time.monotonic() + 5
                while not mark.exists() and time.monotonic() < deadline:
                    time.sleep(.01)
                self.assertTrue(mark.exists())
                child_pid = int(mark.read_text())
                process.terminate()
                self.assertEqual(process.wait(timeout=6), 143)
                stat = Path(f"/proc/{child_pid}/stat")
                try:
                    child_state = stat.read_text().rsplit(") ", 1)[1]
                except FileNotFoundError:
                    child_state = ""
                self.assertTrue(not child_state or child_state.startswith("Z"),
                                "the job's descendant must not remain running after cancellation")
                followup = subprocess.run(
                    [sys.executable, str(script), "--scope", "never", "--", "true"],
                    env=env, stderr=subprocess.DEVNULL, timeout=5,
                )
                self.assertEqual(followup.returncode, 0)
            finally:
                if process.poll() is None:
                    process.kill()
                    process.wait()
