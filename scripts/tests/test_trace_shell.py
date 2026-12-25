import importlib.machinery
import importlib.util
import json
import os
from pathlib import Path
import socket
import sys
import tempfile
import time
import unittest
from unittest.mock import patch
from types import SimpleNamespace


ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts/trace-shell"


def load():
    loader = importlib.machinery.SourceFileLoader("trace_shell", str(SCRIPT))
    spec = importlib.util.spec_from_loader(loader.name, loader)
    module = importlib.util.module_from_spec(spec)
    loader.exec_module(module)
    return module


class ShellTraceTests(unittest.TestCase):
    def test_session_requires_kernel_budget_scope_not_just_an_environment_claim(self):
        module = load()
        with patch.dict(os.environ, {"WHITEROSE_DEV_JOB_ACTIVE": "1"}), \
                patch.object(module, "cgroup", return_value="0::/ordinary.scope"):
            with self.assertRaisesRegex(ValueError, "scope required"):
                module.session_scope()
        with patch.dict(os.environ, {"WHITEROSE_DEV_JOB_ACTIVE": "1"}), \
                patch.object(module, "cgroup", return_value="0::/background.slice/whiterose-dev-123-test.scope"):
            self.assertIn("whiterose-dev-", module.session_scope())

    def test_session_environment_keeps_private_state_and_only_explicit_host_display(self):
        module = load()
        with module.isolation() as (root, base), socket.socket(socket.AF_UNIX) as host_socket:
            display = root / "host"
            host_socket.bind(str(display))
            env = module.session_environment(base, "nested", {
                "WAYLAND_DISPLAY": str(display), "QML_DEBUG_SERVER_PATH": "PRIVATE",
                "DBUS_SESSION_BUS_ADDRESS": "PRIVATE", "QSG_RHI_BACKEND": "opengl",
            })
            self.assertEqual(env["WAYLAND_DISPLAY"], str(display))
            self.assertEqual(env["HOME"], base["HOME"])
            self.assertNotIn("PRIVATE", env.values())
            self.assertEqual(env["QSG_RHI_BACKEND"], "opengl")
            self.assertNotIn("QT_QUICK_BACKEND", env)
            self.assertEqual(env["WHITEROSE_APP_SCOPES"], "0")
            self.assertEqual(module.session_environment(base, "headless", {})["QT_QUICK_BACKEND"], "software")
            with self.assertRaises(ValueError):
                module.session_environment(base, "nested", {})

    def test_clock_correlation_is_an_envelope_and_rejects_clock_steps(self):
        module = load()
        rows = [
            {"begin_ns": 1_000_000, "end_ns": 3_000_000,
             "shell": {"received_wall_ms": 1002, "replied_wall_ms": 1002}},
            {"begin_ns": 11_000_000, "end_ns": 13_000_000,
             "shell": {"received_wall_ms": 1012, "replied_wall_ms": 1012}},
        ]
        result = module.correlate(rows)
        self.assertEqual(result["shell_wall_minus_parent_monotonic_ns"], [999_000_000, 1_002_000_000])
        self.assertEqual(result["bound_width_ns"], 3_000_000)
        rows[1]["shell"]["received_wall_ms"] += 1000
        rows[1]["shell"]["replied_wall_ms"] += 1000
        with self.assertRaises(ValueError):
            module.correlate(rows)

    def test_parent_clock_anchors_must_intersect_shell_envelope(self):
        module = load()
        row = {"begin_ns": 1_000_000, "end_ns": 3_000_000,
               "shell": {"received_wall_ms": 1002, "replied_wall_ms": 1002},
               "parent_begin_anchor": {"wall_ns": 1_000_000_150, "monotonic_before_ns": 100,
                                       "monotonic_after_ns": 200}}
        self.assertEqual(module.correlate([row])["parent_wall_minus_monotonic_ns"], [999_999_950, 1_000_000_050])
        row["parent_begin_anchor"]["wall_ns"] += 100_000_000
        with self.assertRaises(ValueError):
            module.correlate([row])

    def test_action_markers_must_be_complete_ordered_and_unrepeated(self):
        module = load()
        rows = [{"id": 1, "action": "sync"}]
        lines = b'INFO qml: WR_SHELL_TRACE {"id":1,"action":"sync","phase":"received"}\n' \
                b'INFO qml: WR_SHELL_TRACE {"id":1,"action":"sync","phase":"applied"}\n'
        self.assertTrue(module.markers(lines, rows))
        self.assertFalse(module.markers(lines + lines, rows))
        self.assertFalse(module.markers(lines.splitlines()[0], rows))
        self.assertFalse(module.markers(b"WR_SHELL_TRACE not-json", rows))

    def test_raw_service_errors_remain_visible_and_qml_errors_are_fatal_to_collection(self):
        module = load()
        data = b" ERROR quickshell.network: private system service unavailable\n WARN scene: fixture warning\n"
        self.assertEqual(module.log_findings(data), {"warning_lines": 1, "error_lines": 1, "fatal_or_qml_errors": 0})
        self.assertEqual(module.log_findings(data + b" ERROR scene: broken component\n")["fatal_or_qml_errors"], 1)
        self.assertEqual(module.log_findings(b" WARN scene: TypeError: broken binding\n")["fatal_or_qml_errors"], 1)

    def test_live_capture_owns_cleanup_and_finish_is_idempotent(self):
        module = load()
        with tempfile.TemporaryDirectory() as temp, module.isolation() as (root, env):
            output = module.PrivateOutput(Path(temp) / "capture")
            try:
                live = module.LiveCapture("worker", [sys.executable, "-c", "import time; time.sleep(10)"], env, root, output)
                self.assertTrue(live.finish())
                self.assertTrue(live.finish())
                self.assertTrue(live.result["group_gone"])
            finally:
                output.close()

    def test_early_exit_is_preserved_and_never_qualified_as_a_normal_stop(self):
        module = load()
        with tempfile.TemporaryDirectory() as temp, module.isolation() as (root, env):
            path = Path(temp) / "capture"
            output = module.PrivateOutput(path)
            try:
                live = module.LiveCapture("worker", [sys.executable, "-c", "print('done')"], env, root, output)
                self.assertTrue(live.done.wait(timeout=5))
                self.assertTrue(live.finish(), "verified cleanup is separate from an unexpected early exit")
                self.assertFalse(live.result["expected_stop"])
                self.assertEqual((path / "worker.log").read_bytes(), b"done\n")
                self.assertEqual(live.result["reason"], "process_exit")
            finally:
                output.close()

    def test_environment_does_not_inherit_desktop_accounts_or_debugging(self):
        module = load()
        with patch.dict(os.environ, {
            "HOME": "/personal", "DBUS_SESSION_BUS_ADDRESS": "personal-bus",
            "QML_DEBUG_SERVER_PATH": "/personal/debug", "QT_LOGGING_RULES": "*=true",
            "QSG_RHI_BACKEND": "vulkan", "LD_PRELOAD": "private-library",
        }, clear=False), module.isolation() as (root, env):
            self.assertEqual(env["HOME"], str(root / "home"))
            self.assertNotIn("personal", env["DBUS_SESSION_BUS_ADDRESS"])
            for name in ("QML_DEBUG_SERVER_PATH", "QT_LOGGING_RULES", "LD_PRELOAD", "WAYLAND_DISPLAY", "DISPLAY", "QSG_RHI_BACKEND"):
                self.assertNotIn(name, env)
            self.assertEqual(env["QT_QPA_PLATFORM"], "offscreen")
            self.assertEqual(env["QT_QUICK_BACKEND"], "software")
            self.assertEqual((root / "run").stat().st_mode & 0o777, 0o700)

    def test_output_is_new_private_and_anchored(self):
        module = load()
        with tempfile.TemporaryDirectory() as temp:
            parent = Path(temp)
            path = parent / "capture"
            out = module.PrivateOutput(path)
            try:
                moved = parent / "moved"
                path.rename(moved)
                path.mkdir()
                out.write("keep", b"private")
                out.report({"complete": False})
                out.report({"complete": True})
                self.assertFalse((path / "keep").exists())
                self.assertEqual((moved / "keep").read_bytes(), b"private")
                self.assertEqual((moved / "keep").stat().st_mode & 0o777, 0o600)
                self.assertEqual(moved.stat().st_mode & 0o777, 0o700)
                self.assertTrue(json.loads((moved / "capture.json").read_text())["complete"])
                with self.assertRaises(FileExistsError):
                    out.write("keep", b"overwrite")
                with self.assertRaises(FileExistsError):
                    module.PrivateOutput(path)
            finally:
                out.close()

    def test_shared_parent_and_symlink_output_are_rejected(self):
        module = load()
        with tempfile.TemporaryDirectory() as temp:
            parent = Path(temp)
            parent.chmod(0o777)
            with self.assertRaises(ValueError):
                module.PrivateOutput(parent / "capture")
            parent.chmod(0o700)
            (parent / "link").symlink_to(parent, target_is_directory=True)
            with self.assertRaises(FileExistsError):
                module.PrivateOutput(parent / "link")

    def test_capture_limits_output_and_preserves_prefix(self):
        module = load()
        with module.isolation() as (root, env):
            result, data = module.capture(
                [sys.executable, "-c", "print('x'*4096)"], env, root, limit=128,
            )
        self.assertEqual(result["reason"], "output_limit")
        self.assertEqual(data, b"x" * 128)
        self.assertEqual(result["reads"][0]["bytes"], 128)
        self.assertLessEqual(result["reads"][0]["read_begin_ns"], result["reads"][0]["read_end_ns"])
        self.assertLessEqual(result["observer_begin_ns"], result["observer_end_ns"])

    def test_capture_timeout_and_cancellation_are_incomplete(self):
        module = load()
        with module.isolation() as (root, env):
            command = [sys.executable, "-c", "import time; time.sleep(10)"]
            result, _ = module.capture(command, env, root, timeout=0.05)
            self.assertEqual(result["reason"], "timeout")
            result, _ = module.capture(command, env, root, cancelled=lambda: True)
            self.assertEqual(result["reason"], "cancelled")

    def test_regular_artifact_guard_excludes_memfd_and_symlink_targets(self):
        module = load()
        with module.isolation() as (root, env):
            (root / "ignored").symlink_to("/proc", target_is_directory=True)
            result, _ = module.capture(
                [sys.executable, "-c",
                 "import os; fd=os.memfd_create('test-only'); os.ftruncate(fd, 4464640)"],
                env, root, artifact_tree=root,
            )
            self.assertEqual(result["reason"], "process_exit")
            self.assertEqual(result["returncode"], 0)
            self.assertEqual(result["sampled_auxiliary_peak"]["regular_bytes"], 0)
            (root / "oversized").write_bytes(b"x" * (module.MAX_OUTPUT + 1))
            result, _ = module.capture(
                [sys.executable, "-c", "import time; time.sleep(10)"],
                env, root, artifact_tree=root,
            )
            self.assertEqual(result["reason"], "auxiliary_limit")
            self.assertEqual(result["auxiliary_violation"]["relative_path"], "oversized")

    def test_probe_only_passes_help_and_version_never_debug(self):
        module = load()
        calls = []

        def fake(command, *_args, **_kwargs):
            calls.append(command)
            data = b"Quickshell test" if command[-1] == "--version" else b"--debug --log-rules"
            return {"reason": "process_exit", "returncode": 0}, data

        with patch.object(module, "capture", side_effect=fake), patch.object(module.shutil, "which", return_value=None):
            value = module.probe("/trusted/qs", {}, Path("."))
        self.assertEqual(calls, [["/trusted/qs", "--version"], ["/trusted/qs", "--help"]])
        self.assertTrue(value["qml_debug_flag_advertised"])
        self.assertFalse(value["qml_debug_started"])
        self.assertFalse(value["gammaray_on_path"])
        self.assertEqual(value["qsg_timing"], "unverified_by_probe")
        self.assertIsNone(value["qml_profiler"])

    def test_mesa_index_allowance_is_explicit_exact_and_separately_accounted(self):
        module = load()
        with module.isolation() as (root, _):
            index = root / module.MESA_INDEX_PATH
            index.parent.mkdir(parents=True)
            with index.open("wb") as stream:
                stream.truncate(module.MESA_INDEX_BYTES)
            self.assertTrue(module.artifact_usage(root)[1], "default guard must not change")
            usage, exceeded = module.artifact_usage(root, allow_mesa_index=True)
            self.assertFalse(exceeded)
            self.assertEqual(usage["mesa_index_bytes"], 2_097_160)
            self.assertEqual(usage["ordinary_regular_bytes"], 0)
            self.assertEqual(usage["regular_bytes"], 2_097_160)
            with index.open("ab") as stream:
                stream.write(b"x")
            violation = {}
            self.assertTrue(module.artifact_usage(root, violation, allow_mesa_index=True)[1])
            self.assertEqual(violation["relative_path"], module.MESA_INDEX_PATH)

    def test_mesa_allowance_does_not_expand_other_files_totals_or_counts(self):
        module = load()
        with module.isolation() as (root, _):
            for name in ("other-index", "ordinary"):
                file = root / name
                with file.open("wb") as stream:
                    stream.truncate(module.MAX_OUTPUT + 1)
                self.assertTrue(module.artifact_usage(root, allow_mesa_index=True)[1])
                file.unlink()
            for ident in range(3):
                with (root / str(ident)).open("wb") as stream:
                    stream.truncate(module.MAX_OUTPUT)
            self.assertTrue(module.artifact_usage(root, allow_mesa_index=True)[1])
        with module.isolation() as (root, _):
            for ident in range(65):
                (root / str(ident)).touch()
            self.assertTrue(module.artifact_usage(root, allow_mesa_index=True)[1])

    def test_mesa_allowance_rejects_hardlinks_and_never_follows_symlinks(self):
        module = load()
        with module.isolation() as (root, _):
            index = root / module.MESA_INDEX_PATH
            index.parent.mkdir(parents=True)
            with index.open("wb") as stream:
                stream.truncate(module.MESA_INDEX_BYTES)
            os.link(index, root / "alias")
            self.assertTrue(module.artifact_usage(root, allow_mesa_index=True)[1])
            (root / "alias").unlink()
            index.unlink()
            index.symlink_to("/proc/self/status")
            usage, exceeded = module.artifact_usage(root, allow_mesa_index=True)
            self.assertFalse(exceeded)
            self.assertEqual(usage["mesa_index_bytes"], 0)

    def test_profiler_requires_compatible_explicitly_built_helpers(self):
        module = load()
        with module.isolation() as (root, env):
            with self.assertRaisesRegex(ValueError, "optional"):
                module.profiler_preflight(root, "/trusted/qs", env, root, lambda: False)
            directory = root / "build/shell-profiler"
            directory.mkdir(parents=True)
            collector = directory / "wr-qml-profile-collector"
            collector.touch(mode=0o700)
            (directory / "libwr-qml-profile-startup.so").touch()
            version = b'{"qt_build":"6.10.2","qt_runtime":"6.10.2","schema":1}'
            with patch.object(module, "capture", return_value=({"reason": "process_exit", "returncode": 0}, version)) as capture:
                self.assertEqual(module.profiler_preflight(root, "/trusted/qs", env, root, lambda: False)[0], collector)
                self.assertEqual(capture.call_args_list[0].args[0], ["/trusted/qs", "--private-check-compat"])
            with patch.object(module, "capture", return_value=({"reason": "timeout", "returncode": -15}, b"")):
                with self.assertRaisesRegex(ValueError, "compatibility"):
                    module.profiler_preflight(root, "/trusted/qs", env, root, lambda: False)

    def test_profiler_verification_requires_peer_services_events_and_completion(self):
        module = load()
        rows = [
            {"kind": "connected", "peer_pid": 123, "transport": "unix", "services": module.PROFILE_SERVICES,
             "preset": "bindings", "features": "776"},
            {"kind": "trace_started", "time_ns": "1"},
            {"kind": "type", "id": 0},
            {"kind": "event", "type": 0, "time_ns": "9007199254740993"},
            {"kind": "complete", "events": 1, "types": 1, "time_ns": "9007199254740994"},
        ]

        def data(values):
            return ("\n".join(json.dumps(r) for r in values) + "\n").encode()

        result = module.verify_profile(data(rows), 123)
        self.assertEqual(result["events"], 1)
        self.assertEqual(result["clock"], "Qt_internal_unaligned")
        cases = [rows[:-1], rows[1:], [*rows, rows[-1]], rows[:3] + rows[4:]]
        for field, value in (("peer_pid", 999), ("services", [*module.PROFILE_SERVICES, "V8Debugger"]),
                             ("transport", "tcp"), ("features", "777"), ("preset", "javascript")):
            cases.append([{**rows[0], field: value}, *rows[1:]])
        cases.extend([rows[:3] + [{**rows[3], "type": 5}] + rows[4:],
                      rows[:3] + [{**rows[3], "time_ns": 1.2}] + rows[4:],
                      rows[:4] + [{**rows[-1], "events": 2}]])
        for values in cases:
            with self.subTest(values=values), self.assertRaisesRegex(ValueError, "incomplete_qml_profile"):
                module.verify_profile(data(values), 123)
        with self.assertRaises(ValueError):
            module.verify_profile(b"not JSON\n", 123)

    def test_profiler_state_reads_only_captured_controls_and_ignores_partial_tail(self):
        module = load()
        with module.isolation() as (root, _):
            output = module.PrivateOutput(root / "capture")
            try:
                with output.open("qml-profiler.log") as stream:
                    self.assertEqual(module.profiler_state(output), {})
                    stream.write(b'{"kind":"connected","peer_pid":123}\n{"kind":"event"}\n{"kind":"comple')
                    self.assertEqual(module.profiler_state(output)["peer_pid"], 123)
                    stream.write(b'te"}\n')
                    self.assertEqual(module.profiler_state(output)["kind"], "complete")
            finally:
                output.close()

    def test_owned_tcp_listener_audit_does_not_report_other_processes(self):
        module = load()
        with socket.socket(socket.AF_INET) as listener:
            listener.bind(("127.0.0.1", 0))
            listener.listen()
            self.assertGreaterEqual(module.owned_tcp_listeners(os.getpid()), 1)
        # No user sessions are attached or enumerated: only a new owned child.
        with module.isolation() as (root, env):
            child = module.spawn([sys.executable, "-c", "import time; time.sleep(10)"], env, root)
            try:
                self.assertEqual(module.owned_tcp_listeners(child.pid), 0)
            finally:
                module.capture([], env, root, child=child, cancelled=lambda: True)

    def test_session_failure_stops_processes_before_removing_private_state(self):
        module = load()
        seen = []
        roots = []

        def fake_live(name, _command, _env, root, _output, **_kwargs):
            roots.append(root)
            process = SimpleNamespace(
                name=name, scope="test", namespace="test", pid=os.getpid(),
                done=SimpleNamespace(is_set=lambda: True),
                result={"reason": "fixture_stop"},
            )

            def finish():
                seen.append(root.exists())
                process.result["group_gone"] = True
                return True

            process.finish = finish
            return process

        with tempfile.TemporaryDirectory() as temp, \
                patch.object(module, "session_scope", return_value="test"), \
                patch.object(module, "time_namespace", return_value="test"), \
                patch.object(module, "fingerprint", return_value={}), \
                patch.object(module, "probe", return_value={}), \
                patch.object(module.Path, "is_file", return_value=True), \
                patch.object(module.os, "access", return_value=True), \
                patch.object(module.shutil, "which", return_value="/fixture/bus"), \
                patch.object(module, "LiveCapture", side_effect=fake_live):
            path = Path(temp) / "capture"
            self.assertEqual(module.session("/fixture/qs", path, "headless"), 1)
            value = json.loads((path / "capture.json").read_text())
            self.assertEqual(value["reason"], "bus_fixture_stop")
            self.assertTrue(value["cleanup_verified"])
            self.assertFalse(value["processes_expected_stop"])
        self.assertEqual(seen, [True])
        self.assertFalse(roots[0].exists())

    @unittest.skipUnless(os.environ.get("WR_TEST_QML_PROFILE_HELPERS") == "1", "opt-in compiled helper check")
    def test_compiled_profiler_rejects_recording_before_a_verified_connection(self):
        module = load()
        collector = ROOT / "build/shell-profiler/wr-qml-profile-collector"
        self.assertTrue(collector.is_file(), "build the optional helpers explicitly")
        with tempfile.TemporaryDirectory() as temp, module.isolation() as (root, env):
            path = Path(temp) / "capture"
            output = module.PrivateOutput(path)
            try:
                live = module.LiveCapture("worker", [str(collector), env["XDG_RUNTIME_DIR"], "bindings"],
                                          env, root, output, control=True)
                try:
                    until = time.monotonic() + 2
                    while not (Path(env["XDG_RUNTIME_DIR"]) / "qml-profile").is_socket() and not live.done.is_set():
                        self.assertLess(time.monotonic(), until)
                        time.sleep(0.01)
                    live.child.stdin.write(b"\x01")
                    live.child.stdin.flush()
                    self.assertTrue(live.done.wait(timeout=3))
                finally:
                    self.assertTrue(live.finish())
                self.assertFalse(live.result["expected_stop"])
                self.assertEqual(live.result["returncode"], 1)
                self.assertIn(b"WR_QML_PROFILE_FAILED start_before_connection", (path / "worker.log").read_bytes())
            finally:
                output.close()

    @unittest.skipUnless(os.environ.get("WR_TEST_QML_PROFILE_HELPERS") == "1", "opt-in compiled helper check")
    def test_compiled_startup_helper_is_inert_without_the_trace_opt_in(self):
        module = load()
        startup = ROOT / "build/shell-profiler/libwr-qml-profile-startup.so"
        self.assertTrue(startup.is_file(), "build the optional helpers explicitly")
        with module.isolation() as (root, env):
            result, data = module.capture([module.executable("qs"), "--version"],
                                          dict(env, LD_PRELOAD=str(startup)), root)
        self.assertEqual((result["reason"], result["returncode"]), ("process_exit", 0))
        self.assertNotIn(b"WR_QML_PROFILE", data)
        self.assertNotIn(b"debugging is enabled", data)

    def test_profiler_discovery_checks_qt_tool_directory_without_starting_debugger(self):
        module = load()
        with tempfile.TemporaryDirectory() as temp:
            tool = Path(temp) / "qmlprofiler"
            tool.write_text("fixture: must never execute")
            tool.chmod(0o700)
            with patch.object(module.shutil, "which", side_effect=lambda name: "/trusted/qtpaths6" if name == "qtpaths6" else None), \
                    patch.object(module, "capture", return_value=({"reason": "process_exit", "returncode": 0}, str(tool.parent).encode())) as capture:
                self.assertEqual(module.qt_tool("qmlprofiler", {}, Path("."), lambda: False), str(tool))
                self.assertEqual(capture.call_args.args[0], ["/trusted/qtpaths6", "--query", "QT_INSTALL_BINS"])

    def test_probe_errors_do_not_look_supported(self):
        module = load()
        with patch.object(module, "capture", return_value=({"reason": "timeout", "returncode": -9}, b"")):
            with self.assertRaises(ValueError):
                module.probe("/trusted/qs", {}, Path("."))

    def test_fixture_requires_timing_not_just_initialization(self):
        module = load()
        data = b"QSG_INFO initialization\nWR_TRACE_MARKER 1\nWR_TRACE_MARKER 2\nWR_TRACE_MARKER 3\n"
        for timing in (b"", b" DEBUG qt.scenegraph.time.renderer: render 1ms\n"):
            with tempfile.TemporaryDirectory() as temp, \
                    patch.object(module, "probe", return_value={"qml_debug_started": False}), \
                    patch.object(module, "capture", return_value=({"reason": "process_exit", "returncode": 0, "reads": []}, data + timing)) as capture:
                path = Path(temp) / "capture"
                code = module.fixture("/trusted/qs", path)
                value = json.loads((path / "capture.json").read_text())
                self.assertEqual(value["complete"], bool(timing))
                self.assertEqual(code, 0 if timing else 1)
                self.assertFalse(value["cross_process_timeline_merged"])
                self.assertEqual(value["timestamp_endpoint"], "observer_read_not_emission")
                self.assertNotIn("--debug", capture.call_args.args[0])
                self.assertEqual(capture.call_args.args[1]["QSG_RENDER_TIMING"], "1")
                self.assertEqual((path / "qsg.log").read_bytes(), data + timing)

    def test_probe_failure_leaves_incomplete_manifest(self):
        module = load()
        with tempfile.TemporaryDirectory() as temp, patch.object(module, "probe", side_effect=ValueError("unsupported")):
            path = Path(temp) / "capture"
            with self.assertRaises(ValueError):
                module.fixture("/trusted/qs", path)
            self.assertFalse(json.loads((path / "capture.json").read_text())["complete"])

    def test_failed_or_cancelled_process_never_looks_complete(self):
        module = load()
        data = b"WR_TRACE_MARKER 1\nWR_TRACE_MARKER 2\nWR_TRACE_MARKER 3\nqt.scenegraph.time.renderer: 0ms\n"
        for reason, returncode in (("cancelled", 0), ("process_exit", -9), ("output_limit", 0)):
            with tempfile.TemporaryDirectory() as temp, \
                    patch.object(module, "probe", return_value={}), \
                    patch.object(module, "capture", return_value=({"reason": reason, "returncode": returncode}, data)):
                path = Path(temp) / "capture"
                self.assertEqual(module.fixture("/trusted/qs", path), 1)
                self.assertFalse(json.loads((path / "capture.json").read_text())["complete"])
                self.assertEqual((path / "qsg.log").read_bytes(), data)


if __name__ == "__main__":
    unittest.main()
