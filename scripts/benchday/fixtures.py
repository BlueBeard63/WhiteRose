"""Generated documents and loopback-only pages. Never serves arbitrary paths."""
import http.server
import json
from pathlib import Path
import re
import secrets
import threading
import time
from urllib.parse import urlparse
import zipfile


def writer_document(path):
    paragraphs = "".join(f"<text:p>Section {i}: A generated daily-use benchmark document. "
                         "This file contains no personal information, links or macros.</text:p>" for i in range(300))
    content = ('<?xml version="1.0" encoding="UTF-8"?>'
               '<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" '
               'xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" office:version="1.2">'
               f"<office:body><office:text>{paragraphs}</office:text></office:body></office:document-content>")
    manifest = ('<?xml version="1.0" encoding="UTF-8"?>'
                '<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2">'
                '<manifest:file-entry manifest:full-path="/" manifest:media-type="application/vnd.oasis.opendocument.text"/>'
                '<manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/></manifest:manifest>')
    with zipfile.ZipFile(path, "w") as document:
        document.writestr("mimetype", "application/vnd.oasis.opendocument.text", compress_type=zipfile.ZIP_STORED)
        document.writestr("content.xml", content, compress_type=zipfile.ZIP_DEFLATED)
        document.writestr("META-INF/manifest.xml", manifest, compress_type=zipfile.ZIP_DEFLATED)


class Pages:
    def __init__(self, output, clip, planned_seconds, keep_awake=False, hard_deadline=None, phase_estimate=None):
        self.output, self.clip = Path(output), Path(clip)
        self.token = secrets.token_urlsafe(24)
        self.keep_awake = keep_awake
        self.lock = threading.Lock()
        self.deadline = time.monotonic() + planned_seconds
        self.hard_deadline = hard_deadline or self.deadline
        self.phase_estimate = phase_estimate
        self.status = {"activity": "Starting", "phase": 0, "phases": 0}
        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), self.handler())
        self.server.daemon_threads = True
        self.base = f"http://127.0.0.1:{self.server.server_port}/{self.token}/"
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)

    def update(self, activity, phase, phases):
        with self.lock:
            if phase > 0 and phase != self.status["phase"] and self.phase_estimate:
                self.deadline = time.monotonic() + (phases - phase + 1) * self.phase_estimate
            self.status = {"activity": activity, "phase": phase, "phases": phases}
        (self.output / "status.json").write_text(json.dumps(self.state(), indent=2) + "\n")

    def state(self):
        with self.lock:
            return {**self.status, "estimated_remaining_seconds": max(0, int(self.deadline - time.monotonic())),
                    "hard_stop_remaining_seconds": max(0, int(self.hard_deadline - time.monotonic()))}

    def html(self, page):
        if page == "video":
            body = '<video id="video" controls muted loop playsinline src="clip" style="width:min(960px,100%)"></video>'
        else:
            rows = "".join(f"<section><h2>Item {i}</h2><p>Generated reading, notes and inbox content. "
                           "No real account or document is accessed.</p></section>" for i in range(150))
            body = f'<h1>Daily-use fixture: {page}</h1><label>Draft notes <textarea id="notes"></textarea></label>{rows}'
        return ("""<!doctype html><meta charset="utf-8"><title>WhiteRose daily-use benchmark</title>
<style>body{font:16px sans-serif;margin:24px;max-width:1000px}header{position:sticky;top:0;background:#fff;padding:12px;border:1px solid #bbb}
textarea{display:block;width:80%;height:90px}section{margin-block:24px}</style>
<header><div id="progress">Starting benchmark…</div><button id="stop">Stop benchmark</button></header>""" + body +
                "<script>const keepAwake=" + json.dumps(self.keep_awake) + ";</script>" + """
<script>
const base=location.pathname.slice(0,location.pathname.lastIndexOf("/")+1);
window.benchWakeLock=false;
const video=document.getElementById("video");
if(video){
 window.benchVideoEvents={waiting:0,stalled:0,seeking:0};
 for(const name of Object.keys(window.benchVideoEvents))
  video.addEventListener(name,()=>window.benchVideoEvents[name]++);
}
async function wake(){
 if(!keepAwake)return;
 try{window.benchWakeHandle=await navigator.wakeLock.request("screen");window.benchWakeLock=true;}
 catch(e){window.benchWakeLock=false;}
}
wake();document.addEventListener("visibilitychange",()=>{if(!document.hidden)wake()});
document.getElementById("stop").onclick=()=>fetch(base+"stop",{method:"POST"});
async function progress(){
 const s=await(await fetch(base+"status")).json();
 const clock=n=>{
  const seconds=String(n%60).padStart(2,"0");
  return n>=3600 ? `${Math.floor(n/3600)}:${String(Math.floor(n/60)%60).padStart(2,"0")}:${seconds}` :
                   `${Math.floor(n/60)}:${seconds}`;
 };
 const phase=s.phases?`Phase ${s.phase} of ${s.phases}`:`Phase ${s.phase}`;
 const label=`${phase} | ${s.activity} | Estimated time left: ${clock(s.estimated_remaining_seconds)} | Hard stop: ${clock(s.hard_stop_remaining_seconds)}`;
 const p=document.getElementById("progress");if(p.textContent!==label)p.textContent=label;
}
progress();setInterval(progress,1000);
</script>""").encode()

    def handler(self):
        pages = self
        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def route(self):
                prefix = "/" + pages.token + "/"
                path = urlparse(self.path).path
                return path[len(prefix):] if path.startswith(prefix) else None

            def reply(self, data, mime="application/json", code=200):
                data = data if isinstance(data, bytes) else json.dumps(data).encode()
                self.send_response(code)
                self.send_header("Content-Type", mime)
                self.send_header("Cache-Control", "no-store")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                try:
                    self.wfile.write(data)
                except (BrokenPipeError, ConnectionResetError):
                    pass

            def do_GET(self):
                route = self.route()
                if route in ("article", "inbox", "notes", "video"):
                    self.reply(pages.html(route), "text/html; charset=utf-8")
                elif route == "status":
                    self.reply(pages.state())
                elif route == "clip":
                    size = pages.clip.stat().st_size
                    start, end = 0, size - 1
                    requested = self.headers.get("Range")
                    if requested:
                        match = re.fullmatch(r"bytes=(\d+)-(\d*)", requested)
                        if not match:
                            self.reply({"error": "unsupported range"}, code=416)
                            return
                        start = int(match[1])
                        end = min(int(match[2]) if match[2] else end, end)
                    if not 0 <= start <= end < size:
                        self.reply({"error": "invalid range"}, code=416)
                        return
                    self.send_response(206 if requested else 200)
                    self.send_header("Content-Type", "video/mp4")
                    self.send_header("Accept-Ranges", "bytes")
                    self.send_header("Content-Length", str(end - start + 1))
                    if requested:
                        self.send_header("Content-Range", f"bytes {start}-{end}/{size}")
                    self.end_headers()
                    try:
                        with pages.clip.open("rb") as clip:
                            clip.seek(start)
                            left = end - start + 1
                            while left:
                                data = clip.read(min(left, 65536))
                                if not data:
                                    break
                                self.wfile.write(data)
                                left -= len(data)
                    except (BrokenPipeError, ConnectionResetError):
                        pass
                else:
                    self.reply({"error": "not found"}, code=404)

            def do_POST(self):
                if self.route() == "stop" and self.headers.get("Content-Length", "0") == "0":
                    (pages.output / "STOP").touch()
                    self.reply({"stopping": True})
                else:
                    self.reply({"error": "not found"}, code=404)
        return Handler

    def start(self):
        self.thread.start()

    def close(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=2)
