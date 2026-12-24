# Keep development work out of the desktop's way

WhiteRose's development commands now distinguish **background jobs** from the
interactive terminal and browser. This is not a system-wide app throttler:
unrelated commands, existing processes and installed applications are unchanged.

## Local job budget

```sh
make check                         # one heavy group; two workers by default
make ui-test
make build DEV_JOBS=4               # explicit larger budget
scripts/dev-job -- go test ./...    # also use this for direct tools/agent jobs
scripts/dev-job -- cargo test --manifest-path compositor/Cargo.toml
```

`scripts/dev-job` holds a lock in Git's common directory, shared by every linked
worktree. Simultaneous terminal/agent invocations queue rather than multiplying
independent worker pools. Recursive Make calls reuse the active budget. Multiple
requested Make goals run in one group, with Make's own scheduling serialized.

The wrapper sets Cargo build/test, Go build/runtime and CMake/CTest worker counts.
Existing unrelated `GOFLAGS` are preserved. It runs only its child job at nice 10
and best-effort I/O priority 7. With a working systemd user manager it requests a
separate `background.slice` scope with:

| Property | Default |
| --- | --- |
| CPU quota | 200% (two logical CPUs' aggregate time, not pinned CPUs) |
| CPU weight | 25 |
| I/O weight | 25 |

CPU quotas can produce short bursts within the controller's period. Weights are
relative, not reserved CPU time; I/O weights depend on controller delegation and
the disk scheduler. Without a user manager, the wrapper explicitly reports a
fallback: serialization, tool worker counts and nice/ionice, **no hard CPU quota**.
Failure to start a requested scope fails the job; it never retries an already
executed command without limits.

Foreground jobs only: on completion/interruption the wrapper cleans up its own
scope/process group before releasing the lock. Do not use it to launch persistent
development servers that must outlive the command. Hard-killing the wrapper or
tools that deliberately escape their process group can defeat portable cleanup;
systemd scopes offer stronger descendant containment.

CI (`CI` set) and release/packaging targets retain their previous behavior.
Packaging's existing CPU/memory limits are unchanged. Explicit opt-outs:

```sh
make check DEV_MODE=off
scripts/dev-job --unrestricted -- command arg
```

Use these for controlled comparisons/dedicated machines, not routine parallel
agent work. Raw `go`, `cargo`, browser automation and other repositories do not
magically acquire this policy; use the wrapper for them. This checkout's
`AGENTS.md` tells coding agents to do that.

## Opt-in compositor timing

Set `WHITEROSE_FRAME_STATS=1` **when starting a test DRM session**. It does not
activate in an already running compositor. Do not restart the current desktop to
enable it while applications contain unsaved work. Nested/headless sessions do
not provide real display-flip statistics and explicitly answer `enabled:false`.
No user configuration or installed session launcher is modified.

Instrumentation does not change rendering, redraw coalescing, frame callbacks,
GPU priorities or application scheduling. Normal sessions allocate no histograms
and read no additional frame clocks. Enabled sessions keep bounded, cumulative
per-connector histograms (0.25 ms bins; overflow at 1024 ms) for:

- oldest coalesced redraw request → render start;
- render preparation → queue submission;
- queue submission → hardware page flip;
- redraw request → hardware page flip;
- hardware flip → event-loop dispatch (CPU scheduling delay).
- work eligibility → hardware flip;
- fixed-refresh excess delay beyond the declared request budget.

Hardware timestamps must use `CLOCK_MONOTONIC`. Missing, realtime or invalid
timestamps increment a separate counter, not fabricated flip samples. A
timestamp is taken immediately before the queue ioctl because a flip can occur
before the ioctl returns. These are **display-flip** times, not GPU execution
duration, optical latency or Firefox's decode times.

The late-frame counter counts each refresh budget exceeded beyond one full
refresh plus 1 ms tolerance from an eligible pending request to its flip. Work
arriving behind an already queued frame becomes eligible after that frame flips;
the existing frame's refresh is not counted as a missed deadline for new work.
It does not infer missed frames from a long gap between unrelated presentations:
idle screens, empty-damage attempts and low-frame-rate content are not failures.
VRR has no fixed-refresh deadline count. Mode/session/VRR resets change the
measurement epoch; disconnected screens' history is discarded.

New snapshots also contain `deadline_observed_us`, `eligible_to_flip`,
`deadline_lateness`, and `pending_lateness_ms_per_s`. The denominator is the
sum of **eligible pending work → valid hardware flip** durations at fixed
refresh; the numerator is excess beyond one full refresh plus the 1 ms
tolerance. It excludes unrelated idle wall time and predecessor flips.
Zero observed duration, missing metadata and VRR produce no normalized
deadline ratio, not an invented zero-latency result.

This is a **pending-work request-budget proxy**, not Apple's animation hitch
ratio, actual application VSync deadlines, GPU execution time, or optical
latency. Do not apply Apple's 5/10/25/50 ms/s guidance to it. The playback
runner derives per-phase ratios from differences of the underlying totals,
never by subtracting cumulative ratios or percentiles. Older compositor
snapshots report this extension as unavailable.

Aggregate p95/p99 diagnostics are logged no more than every five seconds on
presentation. They are cumulative since the measurement epoch and contain no
window titles or tab contents. Read-only IPC:

```json
{"cmd":"frame_stats"}
```

The reply is `{"event":"frame_stats","enabled":true,"outputs":[...]}` with
connector, epoch, refresh mode, counters and bounded cumulative histograms.
Only the requesting connection receives it. Reading does not reset counters,
enable instrumentation, schedule a frame or change the desktop.

## Reproducible local playback comparison

Prerequisites: Python 3, Firefox, a user-selected local `.webm`, `.mp4` or `.ogv`
clip, and an instrumented DRM test session for compositor metrics. `ffprobe` is
optional for codec/frame-rate metadata; nothing installs it. Choose a clip whose
codec and resolution are known to be supported by the GPU. Results from a fresh
profile are not automatically representative of a customized existing profile.

Run the benchmark **outside** `dev-job`; only the workload should be bounded:

```sh
scripts/bench-playback --clip /path/to/test.webm --monitor DP-1 \
  --seconds 30 -- go test ./...

# Explicitly consent to an unrestricted load phase, which may cause lag:
scripts/bench-playback --clip /path/to/test.webm --monitor DP-1 \
  --phases idle,unrestricted,bounded --allow-unrestricted \
  --seconds 30 -- make check FUZZTIME=10000x
```

The command repeats in each load phase. Its output is discarded: this comparison
isolates background work from terminal repainting. Completed job durations,
counts and the possibly interrupted last job are recorded, including that
phase's settling time. Compare these with playback quality, not just job speed.
Commands must be safe to repeat. Cancelling a load phase terminates **its own**
job; it never kills pre-existing browser/terminal processes.

The script opens a **new Firefox process and disposable profile** under the new
results directory. It serves only the chosen clip and test controls on a
token-protected loopback URL, with byte-range support. No external video, tab
contents, browser history, existing profile or Firefox preference is used or
changed. The profile is deleted after its browser exits.

Click **Start benchmark** in that window. Keep it visible, at the same size and
on the same monitor. Each phase restarts the same clip before settling. The
harness checks paused/hidden video, dimensions, window
position, decode errors, monitor changes and counter resets rather than
reporting an invalid comparison as success. It records:

- Firefox's total/dropped frames and waiting events;
- per-phase differences of compositor histograms, not lifetime percentiles;
- this benchmark browser's DRM video-engine activity, where readable;
- clip metadata, actual window/video geometry and workload durations.

Each load phase also records the wrapper's requested policy, distinguishing a
systemd CPU quota from the portable fallback (whose quota is `null`). I/O
weights remain best-effort and driver/controller-dependent.

The window shows **phase X of Y** and an **estimated time remaining** countdown.
The estimate includes warm-up, settling and all remaining measurement windows;
browser startup, waiting to acquire the shared budget and process cleanup can
add time. It pauses rather than silently counting down during an unbounded wait.
The terminal also prints the estimate before measurement starts.

Zero video-engine activity alone **does not prove software decoding**. Check
codec support and Firefox's media diagnostics independently before attributing
the result to the compositor. No Firefox acceleration preferences are forced.

By default the safe comparison is `idle,bounded`. Unrestricted load requires
the explicit flag above. `--video-only` deliberately omits compositor metrics
when no instrumented session exists; the report says `frame_stats:null`, never
invented zeros. Each phase defaults to 30 seconds, with five seconds' initial
warm-up and two seconds' settling per phase. Events crossing phase boundaries
are attributed to the phase in which they complete.
Repeated phase names are allowed for paired comparisons (for example,
`idle,unrestricted,bounded,idle,bounded,unrestricted,idle`).
`--auto-start` attempts muted playback automatically on this disposable local
test page; it changes no Firefox preferences, and manual Start remains available
if the browser blocks autoplay.

Results go to a new `build/playback/<run>/results.json`; `--output` can choose a
different **nonexistent** directory. On error/cancellation, a partial report is
marked `complete:false`. Hardware runs are an explicit manual regression
benchmark, not a hardware-independent timing gate in CI.
The report includes the selected clip path, workload command and inherited
worker flags; review those before sharing it. Reports are never uploaded.

## Private daemon profiling

`whiterosed serve` leaves profiling **off by default**. Explicit startup flags
enable one bounded CPU, heap, or runtime-trace capture; there is no HTTP debug
listener, live-attach endpoint, environment switch, or automatic upload.

Use a **separate test session** with its own HOME, XDG directories, session bus
and daemon socket, as the isolated UI harness does. Changing only the socket
does not isolate settings or accounts. Do not restart the installed desktop to
enable profiling. If a daemon already owns the selected socket, a profiling
request fails without attaching to it or creating output.

Within that prepared test session, using the checkout's built daemon:

```sh
# New private parent; reuse it later only if it still meets the permission rules.
mkdir -m 700 build/profile-captures
build/whiterosed serve --profile cpu --profile-duration 10s \
  --profile-output "$PWD/build/profile-captures/cpu-01"
```

`--profile` accepts `cpu`, `heap`, or `trace`. Duration defaults to ten seconds
and must be 1–30 seconds. Recording includes daemon startup. The timer requests
profiling stop automatically; the daemon continues running afterward. Buffer
draining, snapshot generation, and filesystem I/O can add time. SIGINT/SIGTERM
or daemon exit stops an unfinished capture and marks it incomplete.

The output directory must not already exist, even as a symlink. Its existing
parent must belong to the current user and not be group/world writable. New
directories are owner-only (`0700`), files are owner-only (`0600`), and pre-existing
output paths are never reused, overwritten or chmodded.

| Kind | Files | Meaning |
| --- | --- | --- |
| `cpu` | `cpu.pprof` | Sampled on-CPU Go stacks, not blocking or optical latency |
| `heap` | `heap-start.pprof`, `heap-end.pprof` | Beginning/end sampled Go allocation profiles, not whole-process PSS |
| `trace` | `runtime.trace` | Go scheduling/GC/runtime events, not GPU or KMS completion |

No GC is forced and `runtime.MemProfileRate` is unchanged. Heap data can reflect
the most recent completed GC rather than all frees at the instant of capture.
It does not attribute Firefox/LibreOffice memory or establish that Office's
retained-memory growth is fixed.

Each data file is capped at 32 MiB; a cap or I/O failure stops the diagnostic
and preserves partial evidence. `capture.json` starts incomplete and is
atomically finalized with state, fixed error codes, sampling configuration and
artifact sizes. Metadata is capped at 16 KiB. `elapsed_ns` uses Go's monotonic
clock and includes setup/flush work; UTC stamps are not cross-process clock
correlation. A process/kernel failure can leave the initial incomplete manifest.

Profile and trace contents may expose source paths, labels or other private
details even though metadata excludes settings, environment and command lines.
They are not added to benchmark result bundles. Keep them local unless reviewed
and explicitly selected for sharing. Diagnostic runs are not normal performance
baselines; repeat final measurements with profiling off.

## Payload-free daemon IPC counters

`whiterosed serve --ipc-stats-output NEW_DIR` enables fixed-size, cumulative
counters for that **new test daemon**. The default is off: no observer socket,
counter storage, periodic timer, or diagnostic clock reads. Use the separate
HOME/XDG/session-bus/socket setup described above; changing only the daemon
socket does not isolate personal settings or accounts. An already-running
daemon refuses the diagnostic request without creating output or attaching.

Within the prepared test session:

```sh
mkdir -m 700 build/ipc-captures
build/whiterosed serve --ipc-stats-output "$PWD/build/ipc-captures/session-01"

# From another terminal, read that daemon's counters, not its settings socket:
build/whiterosed ipc-stats "$PWD/build/ipc-captures/session-01"
```

The directory follows the profiling permission rules: a new `0700` directory
under an existing user-owned, non-shared-writable parent. Its observer socket
(`ipc-stats.sock`) and JSON file (`ipc-stats.json`) are `0600`. The Linux-only
observer sends one snapshot per connection, accepts no commands, and opens no
TCP/HTTP listener. Its connections and bytes are excluded from measured traffic.
It uses one bounded writer, not a goroutine per observer; idle or slow observers
have a one-second write deadline.

Request categories are only `settings`, `calendar`, `extension`, `unknown`,
and `invalid_json`. Message categories are only `settings_snapshot`,
`setting_change`, `system_state`, `clocks_snapshot`, `other_topic`, `event`,
`reply`, and `protocol_error`. Unknown operation/topic/event names cannot create
new labels. Counters contain no settings keys/values, arbitrary names, request
IDs, titles, document contents, raw errors, client identifiers or payloads.
Timing and byte totals can still reveal activity patterns; review before sharing.

| Field | Meaning |
| --- | --- |
| `read_bytes` | Bytes returned by application-socket reads, including delimiters, blanks and incomplete/oversized input |
| `requests[].messages/json_bytes/errors` | Nonblank scanned requests, bytes excluding LF/optional CR, and invalid/failed requests; oversized unscanned input is not a fabricated request |
| `read_errors` | Scanner failures, including size limits and non-EOF read errors; not necessarily peer faults |
| `publications/encoded_bytes` | Encoded lines produced once before fan-out, including LF; changed cached states count even without recipients |
| `recipient_attempts/queued_messages/queued_bytes` | Per-recipient enqueue attempts and successful enqueues, including cached replay; replay is not a new publication |
| `written_bytes/complete_writes` | Bytes accepted by socket writes, including partial writes, and full error-free line writes; not client consumption |
| `write_calls/write_errors/short_writes` | Write attempts, failures (including short writes), and writes returning a different byte count |
| `queue_full/rejected_closed` | Failed enqueue attempts due to a full queue versus an already-closed client |
| `connections` | Accepted/closed/active application connections and clients closed for queue overflow |
| `state_changes/topic_changes` | Changed, identical-suppressed and invalid-serialization snapshot attempts |

Queued bytes are cumulative traffic, **not current queue memory**; subtracting
written bytes includes discarded/unwritten lines and does not measure retained
memory. Queue capacity and the five-second application write deadline are not
raised. Replay uses the same nonblocking bounded queue as live events, and
short writes close the stream instead of counting as successful complete lines.
Repeated commands/events remain distinct; the application wire format is unchanged.

The schema-1 snapshot is capped at 64 KiB. Integer totals saturate rather than
wrap; `overflowed:true` invalidates normal delta analysis. Live snapshots use
monotonic `elapsed_ns` and a UTC `started_at`; do not merge their clocks with
other processes without explicit correlation. Individual operations can be
in flight across a read, so not every cross-counter equality is instantaneous.
Take deltas only within one daemon/window and normalize by elapsed differences,
not differences of previously normalized rates.

On normal exit or SIGINT/SIGTERM, the observer stops, freezes its counters, and
atomically writes `window_closed:true`. This ends an observation window; it
does not certify successful workload completion, drain clients, or require zero
active connections. The reader can then use the final file. A crash or failed
final write can leave the initial `window_closed:false` file, which the reader
rejects if no live observer is available. There is no periodic disk rewrite,
automatic upload, or automatic inclusion in benchmark bundles. Counter-enabled
runs are diagnostics, not evidence of a speedup or a reason to change the state
protocol; repeat ordinary performance measurements with diagnostics off.

## Private shell/render tracing

`scripts/trace-shell` provides capability probes, a synthetic QSG fixture, and
an actual WhiteRose shell session. The shell's diagnostic controller is
**off by default**, loaded only for the explicit startup opt-in used by the
session runner. The tool never attaches to an existing shell, reads its logs,
runs user-selected QML, or passes `--debug`.

```sh
scripts/dev-job -- scripts/trace-shell probe

mkdir -m 700 build/shell-traces
scripts/dev-job -- scripts/trace-shell fixture \
  --output "$PWD/build/shell-traces/qsg-01"

make build
scripts/dev-job --scope required -- scripts/trace-shell session \
  --output "$PWD/build/shell-traces/session-01"
```

`probe` runs bounded `--version`/`--help` commands against the selected trusted
QuickShell (`--qs PATH` overrides the default). It also looks for QML Profiler
on PATH and in the directory reported by `qtpaths6`/`qtpaths`. Finding a tool
does not prove its Qt build matches QuickShell or that its transport is safe.
GammaRay availability is reported for PATH only; nothing is installed.

The checked QuickShell 0.3.2 revision
`4f508be500dea6e5732cc3d50382a0048b17e7b1` exposes `--debug PORT`, but its
launch implementation calls Qt's TCP debug-server API without exposing a
host/service allowlist. It is **not enabled by this tool**. Do not assume
generic Qt debugger arguments pass through QuickShell, or that a loopback
listener authenticates local users. That TCP debugging path is not used.
The optional startup-only QML profiler below instead
uses a private Unix socket and a positive service allowlist. GammaRay is still
unavailable on the tested host; it is neither installed nor launched.

`fixture` runs only a generated two-second scene: initially static, then a
small animation, then quit. It uses a fresh private HOME/XDG/runtime directory,
no session/system bus, the offscreen platform and software renderer. No display,
installed shell, account, daemon or compositor is connected. A five-second
observer deadline requests termination; probing, startup, cleanup and I/O can
add time. It does not force software rendering in ordinary sessions.

The new capture directory follows the diagnostic-parent ownership rules and is
`0700`; `qsg.log` and `capture.json` are `0600`. Captured output has a hard 1 MiB
cap, with at most 1,024 read records and 256 KiB metadata. Auxiliary regular
files in the disposable fixture directory have a sampled guard: 1 MiB per
file, 2 MiB total, 64 files and 128 directory entries. Sampling may overshoot;
it is not a filesystem quota. No global `RLIMIT_FSIZE` is applied because it
also limits Qt's memory-backed JavaScript stack, not just diagnostic files.
Auxiliary QuickShell/cache files are not collected and are removed with the
owned temporary directory. Failure/cancellation keeps incomplete capture
evidence; no automatic retry, upload or benchmark bundling occurs. Raw QSG logs
are not the payload-free IPC schema: review paths and renderer details before
sharing them.

`complete:true` requires a clean fixture exit, all three fixture markers and
actual `qt.scenegraph.time.*` lines—not just `QSG_INFO` initialization output.
This establishes software-renderer diagnostic support, **not hardware timing,
live-shell behavior or a speedup**. Millisecond-rounded `0ms` values are not
zero-latency measurements. See Qt's [renderer diagnostics](https://doc.qt.io/qt-6/qtquick-visualcanvas-scenegraph-renderer.html#performance)
and [debugging safety guidance](https://doc.qt.io/qt-6/qtquick-debugging.html#qml-debugging-infrastructure).

### Actual shell session

`session` defaults to **headless/software**, using the real checkout's
compositor, daemon and `shell/shell.qml`, not the synthetic scene. It requires
the development wrapper's actual systemd cgroup, not just an environment flag.
Without that scope it refuses before starting UI. This keeps independently
drained process groups inside the wrapper's owned cleanup boundary.

The runner creates its own HOME, XDG/runtime directories, Wayland and daemon
sockets, and private D-Bus session bus. That bus has no service-activation
directories; system-bus access is unavailable. The ordinary application restart
supervisor is disabled for this one-shot session. It launches each process
once, disables application-scope escapes, and verifies scope/time-namespace
identity and owned termination. This is state isolation, **not a filesystem or
network security sandbox**, nor a representative full-service desktop.
Unavailable PipeWire/network/power services can emit errors; raw logs and
warning/error counts are retained, not discarded.

Ten fixed actions cover synchronization, quiet idle, launcher open/close,
quick-panel open/close, and daemon-owned stopwatch start/observation/reset.
The controller checks state acknowledgments and normal visible-clock
presentation updates. It does not synthesize host input or certify displayed
pixels. Only the new shell receives QSG logging flags and
`WHITEROSE_SHELL_TRACE=1`. Ordinary sessions have no `wr_trace` handler,
diagnostic timers, or marker logging.

Each producer (`bus`, `compositor`, `daemon`, `shell`) has a private `.log`
and `.json`. The existing 1 MiB hard output cap, 1,024 read-record cap and
256 KiB metadata cap apply **per producer**, including the optional profiler.
Logs stream to disk so interruptions preserve a prefix. Collection
requests stop at a 30-second session deadline; producer observers also have a
35-second deadline. Preflight, filesystem I/O and cleanup may extend elapsed
time. `capture.json` starts incomplete and contains the schema-2 session result,
binary/source fingerprints, boot/time-namespace identity, and action records.
Source fingerprints include the launcher view, command configuration and shared
search/parser library, plus the island and panel shape, so relevant view changes
are identifiable in new captures.
Fingerprinting warms file caches: this is not a cold-start benchmark.

Completion requires all actions and ordered markers, advancing clock readout,
actual QSG timing lines, consistent clock anchors, no recognized fatal/QML
runtime errors, expected process stops and verified cleanup. Early exit,
truncation, cancellation or a guard stop is incomplete. `cleanup_verified`
describes termination separately from workload/collection success; it does not
turn an early exit into a passing run. Read-only readiness/status queries can
repeat; state-changing actions never retry.

`--backend nested` explicitly requests a new nested window, using the host
Wayland socket only for that window. It preserves selected toolkit backend
settings and never falls back to DRM or changes the installed compositor.
Without a separate opt-in, Mesa's 2,097,160-byte cache index still exceeds the
ordinary 1 MiB auxiliary-file guard. After explicit review, this **single-file**
allowance is available:

```sh
scripts/dev-job --scope required -- scripts/trace-shell session \
  --backend nested --allow-mesa-cache-index \
  --output "$PWD/build/shell-traces/nested-01"
```

Only the owned, non-hardlinked regular file
`home/cache/mesa_shader_cache/index` can use that separate budget, capped at
**2,097,160 bytes** (Mesa 26.2's size field and fixed key table). All other
regular files retain the original 1 MiB/file and 2 MiB/total guards; all files
still count toward the original 64-file/128-entry guards. Actual combined usage
and the allowance are recorded, not subtracted from the reported disk usage.
This is not a general cache exemption or an application-policy change. It
neither disables shader caching nor changes the renderer. Different cache
layouts or increased usage can still stop capture.

Short nested QSG and combined QML-profiler captures passed on the tested Intel
OpenGL/Mesa host with this allowance. Earlier guard failures remain incomplete
and preserved. Headless results are separate. These checks do not qualify
physical presentation or sustained performance.

### Startup-only QML profiling

The optional helpers require CMake, Ninja, a C++ compiler, and matching Qt development
and private QmlDebug headers/libraries already installed. Build them explicitly;
they are not installed, packaged, or loaded by normal sessions:

```sh
scripts/dev-job -- cmake -S scripts/shell-profiler -B build/shell-profiler \
  -G Ninja -DCMAKE_BUILD_TYPE=Release
scripts/dev-job -- cmake --build build/shell-profiler --parallel 2

scripts/dev-job --scope required -- scripts/trace-shell session \
  --qml-profiler bindings --output "$PWD/build/shell-traces/qml-bindings-01"
```

This adds a collector and a startup library to **only the new diagnostic
shell**. The library is loaded at exec via `LD_PRELOAD`, not injected into a
running application, and removes its preload/connector environment before
QuickShell snapshots its child environment. It requires the private runtime
directory and owned Unix socket. QuickShell's compatibility check and the
helpers' exact build/runtime Qt versions must agree; rebuild after Qt updates.
The installed QuickShell executable is not modified.

Qt connects outward to the collector's private pathname socket; neither helper
opens a TCP listener. Only `CanvasFrameRate` and `EngineControl` services are
enabled—not the JavaScript debugger, inspector, preview or debug-message
services. The collector verifies service availability, excludes known debugger
services and checks Unix peer credentials; the controller requires the peer PID
to equal its owned shell. Before/after checks reject TCP listeners owned by the
new shell or collector. These checks are not a network sandbox or authentication
against root/other processes with the same user identity.

The recording window is explicitly **launcher open/close, actions 3–4**, after
shell readiness, including the ordinary closing pause. All ten actions still
run for the ordinary action/QSG capture. `bindings` (also the default when the
option has no value) requests binding, signal-handler and scenegraph events.
It does not request call-by-call JavaScript or allocation events. No allocation
sampling rate, producer flush interval, forced-GC or normal renderer setting
is changed. Profiling itself changes execution costs; do not use it as an
ordinary performance baseline.

`qml-profiler.log` is bounded **WhiteRose JSONL**, not a Qt Creator `.qtd` file.
It contains source locations, event-type definitions, selected events and an
explicit completion record. Nanoseconds/numeric event fields are decimal
strings to preserve integer precision. Qt's internal timestamps remain
unaligned with the parent clock, action markers and QSG text logs. Parent
start/stop-request anchors describe control operations, not exact recording
boundaries or presentation. Raw source paths still need privacy review.

The collector additionally caps types at 1,024, events at 8,192, individual
records and its output buffer at 16 KiB, and lifetime at 25 seconds. It batches
observer writes without dropping selected events or changing Qt's producer
flush interval. It shares the existing process/output/cleanup rules. Missing
completion, unexpected services, wrong peers, early exit or a cap stop makes
the whole session incomplete; no automatic retry occurs.

A short headless `bindings` smoke passed. The explicitly broader
`--qml-profiler javascript` preset adds function-call events. Earlier
full-session and launcher-only attempts hit the event bound and remain
preserved, not relabelled as passing binding profiles.

Source-location analysis identified the largest callback block as **PATH
command parsing**, not desktop-app enumeration. The parser now compacts its
split array in place instead of calling a filter function for every command
and allocating a second array. The inventory, initial scan, refresh policy and
search behavior are unchanged. One post-change headless `javascript` capture
completed the same launcher-only window with 7,924 events under the unchanged
8,192-event cap. Unloaded island views now also defer their centering binding
until active, while selected and fading-out views retain their positioning and
existing lifetime. A subsequent headless JavaScript capture completed at 6,750
events with the same recording window/features/caps. Other inventories/frame
counts can still stop collection. Fewer function-boundary events are not a
measured runtime speedup, and this does not qualify full-session JavaScript tracing.

Combined nested Intel/OpenGL captures also completed with the unchanged guards:
one `bindings` capture (2,166 events), then a post-centering-change `javascript`
capture (6,530 events). Each verified all ten ordinary actions, profiler
completion, private peer/services, no owned TCP listeners at pre/post checks,
and termination of all five owned groups. These are separate short collection
checks, not paired performance samples. The sampled auxiliary peak remained
127/128 entries; the profiler's Unix socket still counts. A pass here is not
permission to increase limits when another host or workload stops.

Optional compiled-helper lifecycle/default-off checks (not live shell tracing):

```sh
scripts/dev-job -- env WR_TEST_QML_PROFILE_HELPERS=1 \
  python3 -B -m unittest discover -s scripts/tests -p test_trace_shell.py
```

### Clock and marker contract

- `CLOCK_MONOTONIC` timestamps bracket the observer's pipe reads, with byte
  offsets into `qsg.log`. They **do not bracket log emission or frame execution**:
  output can wait in a pipe before a read begins.
- Synthetic-fixture markers 1/2/3 mean QML completion, animation-start request and quit
  request. Their IDs are scoped to this fixture; none means “first frame shown.”
- QSG durations use the tool's internal timing origin and remain uncorrelated.
  Parent/child time-namespace identifiers are recorded when available; matching
  identifiers alone do not synchronize tool clocks or establish causality.
- UTC creation time is metadata, not a timeline alignment anchor.

Real-shell action IDs are sequential integers, capped at 32, and scoped to
one session. The startup-only controller accepts a fixed action allowlist;
duplicates, out-of-order IDs and overlapping commands are rejected without
echoing arbitrary names. Matching IDs appear in controller records, QML
received/applied markers, and acknowledgments. Clock actions also retain the
native daemon request ID through the asynchronous reply callback.

Each action has a parent `CLOCK_MONOTONIC` request→state-acknowledgment bracket,
shell `Date.now()` receive/reply stamps (millisecond quantization), and parent
`CLOCK_REALTIME` samples bracketed by monotonic reads. The collector intersects
the coarse shell clock-offset envelopes and checks them against the parent
wall/monotonic anchors. Inconsistent anchors fail collection. Bounds remain
intervals, not invented point timestamps; control-process startup/polling adds
uncertainty. Use an integer-preserving JSON reader for nanosecond fields.

This correlates **control transactions**, not Qt render-thread execution.
`Date.now()` is a step-prone wall clock, not a native QML monotonic clock.
QSG's internal event origin is still uncalibrated; its output is not merged
with action timestamps, Go traces, IPC counters or compositor histograms.
No QSG frame is assigned to an action merely because its log line was read
near that marker.

CPU preparation, GPU completion, KMS presentation and optical change remain
distinct. Frame gaps during idle are not automatically missed deadlines.
These captures set no hardware performance gate and justify no speedup,
tail-latency, power or eight-hour-stability claim.

### Remaining qualification gates

- **Full-session JavaScript:** the supported profile window remains launcher
  actions 3–4. Earlier broader failures stay incomplete; do not rotate/drop
  events or raise caps to relabel them as successful full-session traces.
- **Office attribution:** see [the retention diagnostic](daily-use-benchmark.md#bounded-office-retention-pilot).
  Anonymous retained growth and the older generic failure remain unresolved.
  Short successful diagnostics do not establish that either is fixed. An
  experimental startup-only glibc snapshot probe now uses a PID-addressed Unix
  endpoint after readiness/containment checks, rather than filtering an early
  shared connection queue. Native protocol tests and one explicitly requested,
  AC-verified Office smoke passed (one warm-up, three repetitions, four
  snapshots, matching server identity and watchdog cleanup). Earlier startup
  identity and AC-precondition failures remain preserved. The smoke found
  substantial glibc-reported free-bin growth, not an attributed leak or
  reclaimable-PSS measurement. Longer retention, allocation/object attribution
  and the historical application failure remain open; do not bypass guards,
  accept another peer or automatically replay a stopped attempt.
- **Physical display:** requires an explicitly scheduled, separate throwaway
  DRM test login with work saved and an agreed exit/restore plan. Enable the
  existing frame-stat option at startup, not by restarting the person's running
  desktop. Record source/binary versions, connector, mode, scale and refresh;
  test fixed refresh and VRR separately. Verify valid monotonic hardware flips,
  epochs, missing timestamps and histogram overflow before interpreting results.
  Use controlled static/animation/native/XWayland cases; idle gaps are not
  automatically missed frames. Nested captures cannot satisfy this gate.
- **Sustained stability/power:** requires separate approval, declared duration,
  matched cache/power/thermal conditions and an unattended-safety review. Retain
  failed/censored runs, application identity and recovery data. Do not start an
  overnight study to compensate for unresolved short-run failures, force an
  unlocked desktop, tune kernel/power policy, or infer comparative power savings
  from diagnostic event counts.

GammaRay remains optional and absent on the tested host. Allocation-attribution
tools such as heaptrack/Valgrind are also absent; no package was installed, and
no running application was debugger-attached to work around that limitation.
These operational/tooling gates are not ordinary CI test failures.

## Validation

For a longer unattended mix of Firefox, generated LibreOffice documents, local
video and capped development work, see the
[daily-use capacity benchmark](daily-use-benchmark.md). It saves a results bundle
for later analysis and never attempts an unrestricted crash-point test.

`make script-check` runs the runner/benchmark tests without launching Firefox or
a real stress workload: lock sharing, serialization, cancellation, overrides,
CLI/environment policy, local range serving, playback validation, histogram
deltas and a simulated-browser orchestration smoke test.

Rust tests cover coalesced requests, idle gaps, VRR, missing metadata, overflow,
reset behavior and IPC disabled-by-default behavior. Actual KMS timing and
playback improvements still require the manual hardware run above; passing
headless tests alone is not evidence of smoother video.
