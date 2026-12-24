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
