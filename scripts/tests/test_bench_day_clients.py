import contextlib
import io
import json
import os
from pathlib import Path
import sys
import subprocess
import tempfile
import time
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from benchday import clients


def office_connection():
    desktop = Mock()
    desktop.getComponents.return_value.createEnumeration.return_value.hasMoreElements.return_value = False
    doc = desktop.loadComponentFromURL.return_value
    uno = SimpleNamespace(createUnoStruct=lambda _: SimpleNamespace(), getConstantByName=lambda name: name)
    return desktop, uno, doc


class OfficeClientTests(unittest.TestCase):
    def test_action_closes_generated_document_and_checks_empty_desktop(self):
        desktop, uno, doc = office_connection()
        value = clients.office_action("/generated", connection=(desktop, uno))
        doc.close.assert_called_once_with(False)
        self.assertEqual(value["open_documents_after_close"], 0)
        self.assertEqual(desktop.getComponents.call_count, 2)
        props = desktop.loadComponentFromURL.call_args[0][3]
        self.assertTrue(any(p.Name == "MacroExecutionMode" and p.Value.endswith("NEVER_EXECUTE") for p in props))
        self.assertTrue(any(p.Name == "UpdateDocMode" and p.Value.endswith("NO_UPDATE") for p in props))

    def test_action_refuses_unclosed_documents_instead_of_hiding_accumulation(self):
        desktop, uno, _doc = office_connection()
        items = desktop.getComponents.return_value.createEnumeration.return_value
        items.hasMoreElements.side_effect = [True, False]
        with self.assertRaisesRegex(RuntimeError, "retained an open document"):
            clients.office_action("/generated", connection=(desktop, uno))
        desktop.loadComponentFromURL.assert_not_called()

    def test_failed_save_still_closes_and_close_veto_is_not_hidden_by_forced_disposal(self):
        desktop, uno, doc = office_connection()
        doc.storeAsURL.side_effect = ValueError("save failed")
        with self.assertRaises(clients.OfficeActionError) as failed:
            clients.office_action("/generated", connection=(desktop, uno))
        self.assertEqual(failed.exception.stage, "save")
        self.assertEqual(failed.exception.error_type, "ValueError")
        doc.close.assert_called_once_with(False)
        doc.close.side_effect = ValueError("close veto")
        with self.assertRaises(clients.OfficeActionError) as failed:
            clients.office_action("/generated", connection=(desktop, uno))
        self.assertEqual(failed.exception.stage, "save", "cleanup must not hide the primary failure")
        self.assertEqual(failed.exception.cleanup_error_type, "ValueError")
        doc.dispose.assert_not_called()

    def test_remote_cursor_is_released_before_its_model_closes(self):
        desktop, uno, _doc = office_connection()
        events = []
        class Cursor:
            def gotoEnd(self, _select):
                pass
            def __del__(self):
                events.append("cursor released")
        text = SimpleNamespace(createTextCursor=Cursor, insertString=lambda *_args: None)
        doc = SimpleNamespace(Text=text, storeAsURL=lambda *_: None,
                              close=lambda _: self.assertEqual(events, ["cursor released"]))
        desktop.loadComponentFromURL.return_value = doc
        clients.office_action("/generated", connection=(desktop, uno))

    def test_server_reuses_one_uno_bridge_for_repeated_actions(self):
        with tempfile.TemporaryDirectory() as temp:
            (Path(temp) / "session.json").write_text(json.dumps({"office_pipe": "private-pipe"}))
            requests = b'{"command":"ping"}\n{"command":"action"}\n{"command":"action"}\n'
            connection = object()
            output = io.StringIO()
            with patch.object(clients, "office_connect", return_value=connection) as connect, \
                    patch.object(clients, "office_action", return_value={"ok": True}) as action, \
                    patch.object(clients.sys, "stdin", SimpleNamespace(buffer=io.BytesIO(requests))), \
                    contextlib.redirect_stdout(output):
                self.assertEqual(clients.office_serve(temp), 0)
            connect.assert_called_once_with("private-pipe")
            self.assertEqual(action.call_count, 3)
            self.assertTrue(all(call.kwargs["connection"] is connection for call in action.call_args_list))
            self.assertEqual(len(output.getvalue().splitlines()), 3)

    def test_server_failure_stops_and_does_not_expose_document_or_path(self):
        with tempfile.TemporaryDirectory() as temp:
            (Path(temp) / "session.json").write_text(json.dumps({"office_pipe": "private-pipe"}))
            output = io.StringIO()
            with patch.object(clients, "office_connect", return_value=object()), \
                    patch.object(clients, "office_action", side_effect=ValueError("private document or path")), \
                    patch.object(clients.sys, "stdin", SimpleNamespace(buffer=io.BytesIO(b'{"command":"action"}\n'))), \
                    contextlib.redirect_stdout(output):
                self.assertEqual(clients.office_serve(temp), 2)
            self.assertEqual(json.loads(output.getvalue()),
                             {"error": "ValueError", "code": "uno_call_failed", "stage": "connect",
                              "action": 1, "cleanup_error_type": None})
            journal = [json.loads(line) for line in (Path(temp) / "office.jsonl").read_text().splitlines()]
            self.assertEqual(journal[-1]["error_type"], "ValueError")
            self.assertNotIn("private document", json.dumps(journal))

    def test_persistent_helper_reply_and_request_protocol(self):
        read_fd, write_fd = os.pipe()
        observer = clients.Office.__new__(clients.Office)
        observer.reply = b""
        source = os.fdopen(read_fd, "rb")
        observer.helper = SimpleNamespace(stdin=io.BytesIO(), stdout=source)
        try:
            os.write(write_fd, b'{"open_documents_after_close":0}\n')
            value = observer.action()
            self.assertEqual(value["open_documents_after_close"], 0)
            self.assertGreaterEqual(value["reply_received_at"], value["command_started_at"])
            self.assertEqual(json.loads(observer.helper.stdin.getvalue()), {"command": "action"})
        finally:
            source.close()
            os.close(write_fd)

    def test_helper_timeout_is_bounded(self):
        observer = clients.Office.__new__(clients.Office)
        observer.reply = b""
        observer.helper = SimpleNamespace(stdin=io.BytesIO(), stdout=Mock())
        observer.child = None
        observer.helper.poll = Mock(return_value=None)
        with patch.object(clients.select, "select", return_value=([], [], [])), \
                patch.object(clients, "observed_exit", return_value=None):
            with self.assertRaisesRegex(RuntimeError, "helper_timeout"):
                observer.action()
        self.assertEqual(observer.last_failure["code"], "helper_timeout")

    def test_write_failure_keeps_exit_evidence_without_document_or_path_text(self):
        observer = clients.Office.__new__(clients.Office)
        observer.reply = b""
        observer.child = None
        stream = Mock()
        stream.write.side_effect = BrokenPipeError("PRIVATE path or document")
        observer.helper = SimpleNamespace(stdin=stream, returncode=2)
        with self.assertRaisesRegex(RuntimeError, "helper_write_failed"):
            observer.action()
        self.assertEqual(observer.last_failure["helper_exit_code"], 2)
        self.assertEqual(observer.last_failure["error_type"], "BrokenPipeError")
        self.assertGreater(observer.last_failure["observed_at"], 0)
        self.assertNotIn("PRIVATE", json.dumps(observer.last_failure))

    def test_bad_json_and_oversized_replies_also_preserve_failure_evidence(self):
        for reply, code in ((b"PRIVATE not-json\n", "helper_invalid_json"),
                            (b"x" * 65536, "helper_reply_limit")):
            with self.subTest(code=code):
                observer = clients.Office.__new__(clients.Office)
                observer.reply = reply
                observer.child = None
                observer.helper = SimpleNamespace(stdin=io.BytesIO(), stdout=Mock(), returncode=2)
                with patch.object(clients.select, "select", return_value=([object()], [], [])), \
                        patch.object(clients.os, "read", return_value=b"x"), \
                        self.assertRaisesRegex(RuntimeError, code):
                    observer.action()
                self.assertEqual(observer.last_failure["code"], code)
                self.assertEqual(observer.last_failure["helper_exit_code"], 2)
                self.assertNotIn("PRIVATE", json.dumps(observer.last_failure))

    def test_read_error_is_not_misreported_as_a_uno_exception(self):
        observer = clients.Office.__new__(clients.Office)
        observer.reply = b""
        observer.child = None
        observer.helper = SimpleNamespace(stdin=io.BytesIO(), stdout=Mock(), returncode=2)
        with patch.object(clients.select, "select", side_effect=OSError("PRIVATE descriptor")), \
                self.assertRaisesRegex(RuntimeError, "helper_read_failed"):
            observer.action()
        self.assertEqual(observer.last_failure["error_type"], "OSError")
        self.assertNotIn("stage", observer.last_failure)
        self.assertNotIn("PRIVATE", json.dumps(observer.last_failure))

    def test_exit_observation_does_not_reap_the_owned_group_leader(self):
        child = subprocess.Popen([sys.executable, "-c", "raise SystemExit(7)"],
                                 stdout=subprocess.PIPE, start_new_session=True)
        try:
            child.stdout.read(1)
            deadline = time.monotonic() + 2
            while clients.observed_exit(child) is None:
                self.assertLess(time.monotonic(), deadline)
                time.sleep(.005)
            self.assertEqual(clients.observed_exit(child), 7)
            self.assertIsNone(child.returncode, "PID must stay reserved until both cleanup signals finish")
            clients.stop_group(child)
            self.assertEqual(child.returncode, 7)
        finally:
            child.stdout.close()
            child.wait(timeout=3)

    def test_group_cleanup_never_signals_after_reaping_and_waits_until_after_kill(self):
        with patch.object(clients.os, "killpg") as kill:
            with self.assertRaisesRegex(RuntimeError, "reaped"):
                clients.stop_group(SimpleNamespace(returncode=0, pid=123))
            kill.assert_not_called()
            with patch.object(clients, "observed_exit", side_effect=ChildProcessError), \
                    self.assertRaises(ChildProcessError):
                clients.stop_group(SimpleNamespace(returncode=None, pid=123))
            kill.assert_not_called()
        events = []
        child = SimpleNamespace(returncode=None, pid=123, wait=lambda **_: events.append("wait"))
        with patch.object(clients.os, "killpg", side_effect=lambda _pid, sig: events.append(sig)), \
                patch.object(clients, "observed_exit", return_value=0):
            clients.stop_group(child)
        self.assertEqual(events, [clients.signal.SIGTERM, clients.signal.SIGKILL, "wait"])

    def test_cleanup_stops_helper_and_app_even_if_one_fails(self):
        observer = clients.Office.__new__(clients.Office)
        observer.helper = SimpleNamespace(stdin=io.BytesIO(), stdout=io.BytesIO())
        observer.child = object()
        observer.log = io.StringIO()
        with patch.object(clients, "stop_group", side_effect=[OSError("test failure"), None]) as stop:
            with self.assertRaisesRegex(RuntimeError, "cleanup failed"):
                observer.close()
        self.assertEqual(stop.call_count, 2)
        self.assertIsNone(observer.helper)
        self.assertIsNone(observer.child)
        self.assertTrue(observer.log.closed)


class BrowserClientTests(unittest.TestCase):
    def test_browsing_stops_the_previous_video_before_changing_tab(self):
        browser = clients.Browser.__new__(clients.Browser)
        browser.tabs = ["video-tab", "article-tab"]
        events = []
        browser.rest = lambda: events.append("pause")
        browser.switch = lambda tab: events.append(tab)
        browser.navigate = lambda _url: 1
        browser.script = lambda *_a, **_kw: {"visible": "visible"}
        browser.call = lambda *_a, **_kw: {"element-6066-11e4-a52e-4f735466cecf": "notes"}
        browser.browse(SimpleNamespace(base="http://127.0.0.1/"), 1)
        self.assertEqual(events, ["pause", "article-tab"])

    def test_rest_targets_owned_video_tab_even_if_a_different_tab_is_selected(self):
        browser = clients.Browser.__new__(clients.Browser)
        browser.tabs = ["video-tab", "article-tab"]
        browser.switch = Mock()
        browser.script = Mock(return_value=True)
        browser.rest()
        browser.switch.assert_called_once_with("video-tab")
        self.assertIn("pause()", browser.script.call_args.args[0])

    def test_rest_refuses_to_claim_quiet_playback_without_confirmation(self):
        browser = clients.Browser.__new__(clients.Browser)
        browser.tabs = ["video-tab"]
        browser.switch = Mock()
        browser.script = Mock(return_value=False)
        with self.assertRaisesRegex(RuntimeError, "video paused"):
            browser.rest()

    def test_sandbox_disabling_environment_is_rejected_before_launch(self):
        with patch.dict(os.environ, {"MOZ_DISABLE_CONTENT_SANDBOX": "1"}), \
                patch.object(clients.subprocess, "Popen") as launch:
            with self.assertRaisesRegex(RuntimeError, "sandbox-disabling"):
                clients.Browser("not-created", None, 2, "driver", "firefox")
        launch.assert_not_called()

    def test_driver_and_browser_binaries_are_both_explicit_and_profile_is_private(self):
        with tempfile.TemporaryDirectory() as temp:
            def call(_self, method, path, *args, **kwargs):
                if path == "/session":
                    self.assertEqual(args[0]["capabilities"]["alwaysMatch"]["moz:firefoxOptions"],
                                     {"binary": "/owned/firefox"})
                    return {"sessionId": "test", "capabilities": {"browserVersion": "test", "moz:processID": 123}}
                if path == "/window" and method == "GET":
                    return "tab"
                if path == "/window/new":
                    return {"handle": "second-tab"}
                return {}
            with patch.object(clients.Browser, "call", call), patch.object(clients.subprocess, "Popen") as launch, \
                    patch.object(clients, "stop_group"):
                browser = clients.Browser(temp, SimpleNamespace(base="http://127.0.0.1/"), 2,
                                          "/owned/geckodriver", "/owned/firefox")
                self.assertEqual(launch.call_args[0][0][0], "/owned/geckodriver")
                self.assertIn(str(Path(temp) / "firefox-profiles"), launch.call_args[0][0])
                self.assertEqual(browser.browser_pid, 123)
                browser.close()
