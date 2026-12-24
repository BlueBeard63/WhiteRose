"""Control only freshly created Firefox and LibreOffice instances."""
import contextlib
import json
import os
from pathlib import Path
import select
import signal
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

from .stages import OfficeStages


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def observed_exit(child):
    """Read an owned child's exit status without releasing its PID/group ID."""
    if child is None:
        return None
    if child.returncode is not None:
        return child.returncode
    status = os.waitid(os.P_PID, child.pid, os.WEXITED | os.WNOHANG | os.WNOWAIT)
    if status is None:
        return None
    return -status.si_status if status.si_code in (os.CLD_KILLED, os.CLD_DUMPED) else status.si_status


def stop_group(child):
    if child is None:
        return
    if child.returncode is not None:
        # Never signal a potentially recycled group after a caller reaped it.
        raise RuntimeError("Owned process leader was reaped before group cleanup")
    observed_exit(child)  # WNOWAIT also verifies this is still our child before signalling.
    with contextlib.suppress(ProcessLookupError):
        os.killpg(child.pid, signal.SIGTERM)
    deadline = time.monotonic() + 3
    while observed_exit(child) is None and time.monotonic() < deadline:
        time.sleep(.01)
    # Keep the leader reserved through BOTH signals, including an early exit.
    with contextlib.suppress(ProcessLookupError):
        os.killpg(child.pid, signal.SIGKILL)
    child.wait(timeout=5)


class Browser:
    def __init__(self, output, pages, tabs, geckodriver, firefox):
        if any(name == "MOZ_SANDBOX_DISABLE" or (name.startswith("MOZ_DISABLE_") and name.endswith("_SANDBOX"))
               for name in os.environ):
            raise RuntimeError("Refusing browser launch with sandbox-disabling environment settings")
        self.child = None
        self.session = None
        self.tabs = []
        self.base = f"http://127.0.0.1:{free_port()}"
        profiles = Path(output) / "firefox-profiles"
        profiles.mkdir(mode=0o700)
        self.log = (Path(output) / "geckodriver.log").open("w")
        self.child = subprocess.Popen(
            [geckodriver, "--host", "127.0.0.1", "--port", self.base.rsplit(":", 1)[1],
             "--profile-root", str(profiles)], stdout=self.log, stderr=self.log, start_new_session=True,
        )
        try:
            deadline = time.monotonic() + 15
            while True:
                try:
                    self.call("GET", "/status", session=False)
                    break
                except (OSError, RuntimeError):
                    if time.monotonic() >= deadline or observed_exit(self.child) is not None:
                        raise RuntimeError("geckodriver did not start; see the local driver log")
                    time.sleep(.2)
            value = self.call("POST", "/session", {"capabilities": {"alwaysMatch": {
                "browserName": "firefox", "pageLoadStrategy": "eager",
                "moz:firefoxOptions": {"binary": firefox},
            }}}, session=False)
            self.session = value["sessionId"]
            capabilities = value.get("capabilities", {})
            self.version = capabilities.get("browserVersion")
            self.browser_pid = capabilities.get("moz:processID")
            self.call("POST", "/timeouts", {"implicit": 0, "pageLoad": 15000, "script": 15000})
            self.tabs.append(self.call("GET", "/window"))
            for _ in range(tabs - 1):
                self.tabs.append(self.call("POST", "/window/new", {"type": "tab"})["handle"])
            for index, tab in enumerate(self.tabs):
                self.switch(tab)
                self.navigate(pages.base + ("article", "inbox", "notes")[index % 3])
            with (Path(output) / "geckodriver.log").open("rb") as log:
                startup = log.read(8192)
            self.host_limitations = (
                ["Firefox reported user-namespace creation denied by the host; no host policy was changed"]
                if b"Sandbox: CanCreateUserNamespace()" in startup and b"EPERM" in startup else []
            )
        except BaseException:
            self.close()
            raise

    def call(self, method, path, value=None, session=True, timeout=25):
        prefix = "/session/" + self.session if session else ""
        data = json.dumps(value or {}).encode() if method == "POST" else None
        request = urllib.request.Request(self.base + prefix + path, data=data, method=method,
                                         headers={"Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(request, timeout=timeout) as response:
                result = json.load(response).get("value")
        except urllib.error.HTTPError as exc:
            exc.close()
            raise RuntimeError(f"WebDriver {method} {path} failed (HTTP {exc.code})") from None
        if isinstance(result, dict) and result.get("error"):
            raise RuntimeError(f"WebDriver error: {result['error']}")
        return result

    def switch(self, handle):
        self.call("POST", "/window", {"handle": handle})

    def navigate(self, url):
        began = time.monotonic()
        self.call("POST", "/url", {"url": url})
        return (time.monotonic() - began) * 1000

    def script(self, source, asynchronous=False):
        return self.call("POST", "/execute/" + ("async" if asynchronous else "sync"), {"script": source, "args": []})

    def browse(self, pages, cycle):
        # A previous video must not become an unmeasured background workload
        # when switching to another owned tab or opening Writer.
        self.rest()
        self.switch(self.tabs[cycle % len(self.tabs)])
        navigation = self.navigate(pages.base + ("article", "inbox", "notes")[cycle % 3])
        began = time.monotonic()
        value = self.script("""
const done=arguments[arguments.length-1];
window.scrollTo(0,Math.min(1200,document.body.scrollHeight));
requestAnimationFrame(()=>requestAnimationFrame(()=>done({visible:document.visibilityState})));
""", asynchronous=True)
        scroll = (time.monotonic() - began) * 1000
        if value.get("visible") != "visible":
            raise RuntimeError("The benchmark browser is hidden; foreground measurements are invalid")
        element = self.call("POST", "/element", {"using": "css selector", "value": "#notes"})
        identifier = element["element-6066-11e4-a52e-4f735466cecf"]
        began = time.monotonic()
        self.call("POST", f"/element/{identifier}/value", {"text": "A generated benchmark note. " * 4})
        return {"navigation_ms": navigation, "scroll_ms": scroll, "typing_command_ms": (time.monotonic() - began) * 1000}

    def video_start(self, pages):
        began = time.monotonic()
        self.switch(self.tabs[0])
        self.navigate(pages.base + "video")
        result = self.script("""
const done=arguments[arguments.length-1],v=document.getElementById("video");
v.muted=true;v.currentTime=0;v.play().then(()=>{
 const q=v.getVideoPlaybackQuality();
 done({ok:true,total:q.totalVideoFrames,dropped:q.droppedVideoFrames});
}).catch(()=>done({ok:false}));
""", asynchronous=True)
        if not result.get("ok"):
            raise RuntimeError("The local video could not start")
        result["command_ms"] = (time.monotonic() - began) * 1000
        return result

    def video_sample(self):
        sent = time.monotonic()
        result = self.script("""
const v=document.getElementById("video"),q=v.getVideoPlaybackQuality(),r=v.getBoundingClientRect();
return {total:q.totalVideoFrames,dropped:q.droppedVideoFrames,paused:v.paused,ready:v.readyState,
visible:document.visibilityState,width:v.videoWidth,height:v.videoHeight,
events:window.benchVideoEvents??null,media_error:v.error?.code??null,
geometry:[screenX,screenY,innerWidth,innerHeight,devicePixelRatio,r.width,r.height]};
""")
        result["observer_sent_at"] = sent
        result["observer_received_at"] = time.monotonic()
        if result["paused"] or result["ready"] < 2 or result["visible"] != "visible" or result["media_error"]:
            raise RuntimeError("The benchmark video must be ready, playing and visible")
        return result

    def rest(self):
        """Leave the opt-in page wake lock alone, but stop media/foreground work."""
        self.switch(self.tabs[0])
        if self.script('const v=document.getElementById("video");if(v)v.pause();return !v||v.paused') is not True:
            raise RuntimeError("Cannot verify that the owned benchmark video paused")

    def close(self):
        if self.session is not None:
            with contextlib.suppress(OSError, RuntimeError):
                self.call("DELETE", "", timeout=3)
            self.session = None
        stop_group(self.child)
        self.child = None
        if hasattr(self, "log"):
            self.log.close()


def office_connect(pipe):
    import uno
    local = uno.getComponentContext()
    resolver = local.ServiceManager.createInstanceWithContext("com.sun.star.bridge.UnoUrlResolver", local)
    context = resolver.resolve(f"uno:pipe,name={pipe};urp;StarOffice.ComponentContext")
    return context.ServiceManager.createInstanceWithContext("com.sun.star.frame.Desktop", context), uno


class OfficeLifecycleError(RuntimeError):
    def __init__(self, code, message):
        super().__init__(message)
        self.code = code


class OfficeActionError(RuntimeError):
    def __init__(self, stage, error):
        self.stage = stage
        self.code = getattr(error, "code", "uno_call_failed")
        self.error_type = type(error).__name__
        self.cleanup_error_type = None
        super().__init__(f"Private Office action failed at {stage} ({self.error_type})")


def office_document_count(desktop):
    items = desktop.getComponents().createEnumeration()
    count = 0
    while items.hasMoreElements():
        items.nextElement()
        count += 1
        if count > 32:
            raise OfficeLifecycleError("document_accumulation", "Unexpected generated-document accumulation")
    return count


def office_action(root, ping=False, connection=None, progress=None):
    root = Path(root)
    if connection is None:
        config = json.loads((root / "session.json").read_text())
        connection = office_connect(config["office_pipe"])
    desktop, uno = connection
    def step(stage, function):
        if progress is not None:
            progress(stage)
        try:
            return function()
        except Exception as exc:
            raise OfficeActionError(stage, exc) from None
    before = step("inventory_before", lambda: office_document_count(desktop))
    if before:
        raise OfficeLifecycleError("document_retained_before_action",
                                   "The private office instance retained an open document between actions")
    if ping:
        return {"ready": True, "open_documents": before}
    def property_value(name, value):
        item = uno.createUnoStruct("com.sun.star.beans.PropertyValue")
        item.Name, item.Value = name, value
        return item
    source = root / "fixture.odt"
    began = time.monotonic()
    doc = step("open", lambda: desktop.loadComponentFromURL(source.as_uri(), "_blank", 0, (
        property_value("Hidden", False),
        property_value("MacroExecutionMode", uno.getConstantByName("com.sun.star.document.MacroExecMode.NEVER_EXECUTE")),
        property_value("UpdateDocMode", uno.getConstantByName("com.sun.star.document.UpdateDocMode.NO_UPDATE")),
    )))
    if doc is None:
        raise OfficeLifecycleError("document_open_failed", "LibreOffice could not open the generated Writer document")
    cursor = None
    failure = None
    try:
        opened = time.monotonic()
        def edit():
            nonlocal cursor
            cursor = doc.Text.createTextCursor()
            cursor.gotoEnd(False)
            doc.Text.insertString(cursor, "\nA generated daily-use benchmark edit.", False)
        step("edit", edit)
        edited = time.monotonic()
        step("save", lambda: doc.storeAsURL((root / "edited-fixture.odt").as_uri(), (
            property_value("Overwrite", True), property_value("FilterName", "writer8"),
        )))
        result = {"open_ms": (opened - began) * 1000, "edit_ms": (edited - opened) * 1000,
                  "save_ms": (time.monotonic() - edited) * 1000}
    except OfficeActionError as exc:
        failure = exc
    finally:
        # Release the remote text cursor before closing its owning model.
        # Neither cursor nor model is kept in a long-lived diagnostic container.
        cursor = None
        # Retain close responsibility; a veto is a failed action, not success.
        try:
            step("close", lambda: doc.close(False))
        except OfficeActionError as exc:
            if failure is None:
                failure = exc
            else:
                failure.cleanup_error_type = exc.error_type
        doc = None
    if failure is not None:
        raise failure
    after = step("inventory_after", lambda: office_document_count(desktop))
    if after:
        raise OfficeLifecycleError("document_not_closed", "The generated Writer document did not close")
    result["open_documents_after_close"] = after
    return result


def office_serve(root):
    with OfficeStages(root) as journal:
        return _office_serve(root, journal)


def _office_serve(root, journal):
    """One UNO bridge for the whole run, not a new remote bridge per action."""
    pipe = json.loads((Path(root) / "session.json").read_text())["office_pipe"]
    deadline = time.monotonic() + 20
    journal.record("connect")
    while True:
        try:
            connection = office_connect(pipe)
            break
        except Exception:
            if time.monotonic() >= deadline:
                raise RuntimeError("The isolated LibreOffice instance did not start") from None
            time.sleep(.2)
    while True:
        line = sys.stdin.buffer.readline(4097)
        if not line:
            return 0
        if len(line) > 4096 or not line.endswith(b"\n"):
            raise RuntimeError("Office helper request exceeded its limit")
        try:
            command = json.loads(line)["command"]
            if command not in ("ping", "action"):
                raise ValueError("Unknown office helper command")
            if command == "action":
                journal.action += 1
            value = office_action(root, ping=command == "ping", connection=connection, progress=journal.record)
        except Exception as exc:
            # Do not place document contents or local paths in the protocol.
            error_type = getattr(exc, "error_type", type(exc).__name__)
            stage = getattr(exc, "stage", journal.stage)
            code = getattr(exc, "code", "uno_call_failed")
            value = {"error": error_type, "code": code, "stage": stage, "action": journal.action,
                     "cleanup_error_type": getattr(exc, "cleanup_error_type", None)}
            journal.record(stage, error_type=error_type, code=code)
            print(json.dumps(value), flush=True)
            return 2
        journal.record("complete")
        value["action"] = journal.action
        print(json.dumps(value), flush=True)


class Office:
    def __init__(self, root, script, pipe, allocator=None):
        self.root, self.script = Path(root), str(script)
        self.child = self.helper = None
        self.allocator = allocator
        self.reply = b""
        self.last_failure = None
        self.log = (self.root / "libreoffice.log").open("w")
        try:
            self.child = subprocess.Popen(
                ["libreoffice", f"-env:UserInstallation={(self.root / 'office-profile').as_uri()}",
                 "--norestore", "--nodefault", "--nofirststartwizard", "--nologo",
                 f"--pidfile={self.root / 'soffice.pid'}",
                 f"--accept=pipe,name={pipe};urp;StarOffice.ComponentContext"],
                stdout=self.log, stderr=self.log, start_new_session=True,
                env=allocator.environment() if allocator is not None else None,
            )
            self.helper = subprocess.Popen(
                [sys.executable, "-B", self.script, "_office", str(self.root), "--serve"],
                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=self.log, start_new_session=True,
            )
            self.action(ping=True)
            self.server_pid = int((self.root / "soffice.pid").read_text().strip())
            if self.server_pid <= 0:
                raise RuntimeError("LibreOffice did not report a valid server process ID")
            if allocator is not None:
                allocator.accept_server(self.server_pid)
        except BaseException:
            self.close()
            raise

    def action(self, ping=False):
        began = time.monotonic()
        try:
            self.helper.stdin.write(json.dumps({"command": "ping" if ping else "action"}).encode() + b"\n")
            self.helper.stdin.flush()
        except (OSError, ValueError) as exc:
            self.failure("helper_write_failed", type(exc).__name__)
        deadline = time.monotonic() + 25
        while b"\n" not in self.reply:
            remaining = deadline - time.monotonic()
            try:
                ready = remaining > 0 and select.select([self.helper.stdout], [], [], remaining)[0]
            except (OSError, ValueError) as exc:
                self.failure("helper_read_failed", type(exc).__name__)
            if not ready:
                self.failure("helper_timeout")
            try:
                data = os.read(self.helper.stdout.fileno(), 4096)
            except (OSError, ValueError) as exc:
                self.failure("helper_read_failed", type(exc).__name__)
            if not data:
                self.failure("helper_eof")
            self.reply += data
            if len(self.reply) > 65536:
                self.failure("helper_reply_limit")
        line, self.reply = self.reply.split(b"\n", 1)
        try:
            value = json.loads(line)
        except (ValueError, UnicodeDecodeError) as exc:
            self.failure("helper_invalid_json", type(exc).__name__)
        if not isinstance(value, dict) or "error" in value:
            self.failure(value.get("code", "helper_bad_reply") if isinstance(value, dict) else "helper_bad_reply",
                         value.get("error") if isinstance(value, dict) else None,
                         value if isinstance(value, dict) else None)
        value["command_started_at"] = began
        value["reply_received_at"] = time.monotonic()
        return value

    def failure(self, code, error_type=None, detail=None):
        self.last_failure = {"code": code, "error_type": error_type,
                             "observed_at": time.monotonic(),
                             "launcher_exit_code": observed_exit(self.child),
                             "helper_exit_code": observed_exit(self.helper)}
        if detail is not None:
            self.last_failure.update({key: detail.get(key) for key in ("stage", "action", "cleanup_error_type")})
        raise RuntimeError(f"The isolated LibreOffice action failed ({code}; {error_type or 'no exception type'}); "
                           "no user documents were opened")

    def close(self):
        errors = []
        for name in ("helper", "child"):
            try:
                stop_group(getattr(self, name, None))
            except (OSError, RuntimeError, subprocess.SubprocessError) as exc:
                errors.append(type(exc).__name__)
            finally:
                child = getattr(self, name, None)
                if name == "helper" and child is not None:
                    for stream in (child.stdin, child.stdout):
                        if stream is not None:
                            with contextlib.suppress(OSError):
                                stream.close()
                setattr(self, name, None)
        self.log.close()
        if errors:
            raise RuntimeError("Office cleanup failed: " + ", ".join(errors))
