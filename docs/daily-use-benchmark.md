# Unattended daily-use capacity test

This measures the **highest tested comfortable development-job budget** while
real Firefox and LibreOffice perform a fixed activity mix. It does **not** seek
the laptop's crash point or establish an absolute maximum for every application.
It is not a burn-in, RAM-filling, GPU-stress or disk-endurance test.

No test can guarantee protection from faulty hardware, blocked ventilation or
power problems. Use a healthy laptop on AC power, on a hard ventilated surface,
with its lid open. Save your work first. The conservative limits below reduce
risk; they are not a warranty that hardware can never fail.

## Preview, then leave it running

From the WhiteRose checkout:

```sh
# No applications or workload are started:
scripts/bench-day plan

# About 17 minutes plus slow actions/extra cooldown; hard limit 30 minutes:
scripts/bench-day run
```

If you already have the local clip from the earlier playback comparison, reuse
it instead of encoding another copy:

```sh
scripts/bench-day run --clip build/playback/laptop-policy-comparison-v1/fixture-1080p60-h264.mp4
```

Selected fixtures must be local MP4 files no larger than 64 MiB, containing
H.264 at no more than 1920×1080 and 60 fps. The selected path is kept in the
private run inputs, not included in the shared result bundle.

The default tests budgets **1 and 2**, with three paired batches at each budget,
three browser tabs, and 60-second activity windows. Each pair contains an idle
control and a loaded condition; their order alternates. A single normal Go
race-test group runs in the background through `scripts/dev-job`. There are no
unrestricted phases.

Run this **outside** `dev-job`: foreground applications must not inherit the
background CPU budget. It requires the physical WhiteRose Wayland session,
not a nested/headless compositor. No source changes are installed, and the
desktop is not restarted.

The terminal prints the output directory and estimated/hard duration. The
generated pages show phase, activity, an estimated countdown and a separate
hard-stop countdown, plus **Stop benchmark**. Slow actions and extra cooldown
can add time to the estimate; the hard lifetime limit remains in force.
The activity time limit allows up to 30 additional seconds for scope cleanup.

Avoid starting other heavy work or interacting with the test windows during a
controlled run. The harness switches **its own** browser tabs and opens/closes
**its own** Writer document, so it can take focus. Other applications are left
alone, but this is not intended to run while you are doing important interactive
work.

### Desktop locking and leaving the laptop unattended

Normal lock/sleep policy is not changed. If the desktop locks, testing stops
instead of unlocking it or treating hidden rendering as foreground performance.

In a private, secure place, this opt-in asks the benchmark pages for a temporary
browser screen wake lock:

```sh
scripts/bench-day run --keep-awake
```

**It can keep the desktop awake and unlocked while the run is active.** It is
released when the test browser closes; no persistent setting is changed. If
the browser cannot provide the requested wake lock, the run refuses to proceed.
Do not use this option where somebody else could access the unlocked laptop.

## What it actually exercises

- Real Firefox with an isolated temporary automation profile: several local
  reading/inbox/notes pages, tab changes, scrolling and WebDriver typing.
- Real LibreOffice with a separate profile and randomly named local UNO pipe:
  open a generated 300-paragraph Writer document, insert a note, save a generated
  copy, and close it. External document updates and macros are disabled.
- A generated, local 1080p60 H.264 clip, with browser frame/drop counters.
- Real WhiteRose Go daemon race tests in a separately capped background scope.
- Read-only system CPU/I/O/memory pressure, available memory, swap-out,
  temperature, AC-power status, and Wayland sync response measurements.

These are reproducible **local fixtures**, not your browser accounts, existing
tabs, private documents, Gmail, arbitrary public sites, conferencing apps or a
recording of your real activity. Firefox may still perform its own normal
background networking; the harness does not change browser networking
preferences. WebDriver scroll/typing timings include automation overhead and
are not physical input-to-photon latency. Wayland sync is an event-loop response
proxy, not hardware page-flip timing.

Browser navigation and document open/save times are recorded separately.
Background-job durations and incomplete final jobs are also recorded: a budget
that protects interaction may make jobs considerably slower.

## Safety boundaries

The unattended preset requires at least 12 GiB of RAM, working thermal sensors,
AC power, compositor lock-state monitoring and a systemd user manager. It fails
closed if required measurements or limits cannot be verified. It installs
nothing and does not use a portable unbounded fallback.

| Boundary | Action |
| --- | --- |
| CPU package at 90°C | Stop |
| CPU package at least 85°C for three samples | Stop |
| Available memory below 4 GiB **or** 25% of RAM | Stop |
| Free storage below 5 GiB | Stop |
| Significant new swap-out | Stop immediately |
| Memory full-stall pressure above 1% for at least 5 consecutive seconds | Stop |
| AC disconnected, session locks, or monitoring fails | Stop |
| Wayland sync stalls for over 2 seconds | Stop |
| CPU cannot cool below 70°C within the cooldown allowance | Stop |
| Hard time limit reached | Stop |

Private foreground scope: **4 GiB memory maximum**, 3 GiB memory-high threshold,
no swap, 512 tasks, and a hard lifetime. It does not impose a foreground CPU
quota. Background scope: **2 GiB maximum**, no swap, 256 tasks, a hard lifetime,
the selected CPU quota/worker limit, nice 10 and requested low I/O priority.
Those memory caps intentionally bound what this test can conclude.
The controller also verifies the registered app launchers and Firefox's reported
process ID remain in that capped scope. A package launcher (including some Snap
configurations) can move itself into a separate scope; the benchmark now refuses
that configuration rather than claiming the foreground memory cap applies.
It does not bypass the package sandbox or change unrelated application scopes.

Memory “full-stall” pressure measures **time stalled**, not the percentage of
RAM in use. The pressure guard requires consecutive elevated sample intervals
covering at least five seconds; any interval at or below 1% resets confirmation.
A brief isolated spike is recorded but does not end the study. Confirmation uses
actual elapsed time, not a count of samples, and continues across activity/rest
boundaries. Invalid timestamps or backwards pressure counters stop the run.
Temperature, available-memory, swap, power and responsiveness cutoffs remain
immediate (apart from the separately declared sustained-temperature rule).
Each health sample records the pressure percentage, interval/stall duration and
confirmed elevated duration; new plans record both pressure thresholds.

Every worker has a finite scope lifetime, including if the controller fails.
Cleanup targets only UUID-named scopes/process groups created by this run.
An outer supervisor runs outside the foreground application's memory cap. It
requires an identity-checked health-thread heartbeat within five seconds,
detects controller death/scope escape, and enforces the activity deadline.
Normal controller cleanup has at most 30 seconds; the supervisor then has a
separate ten-second budget to stop and verify owned units, escalating when
needed. Missing monitoring or unverifiable cleanup invalidates qualification.
This protects against loss of the inner monitor; it is not a second independent
temperature sampler or a guarantee against host/kernel failure.
No overclocking, voltage changes, real-time priority, cooling changes, global
swap/cache manipulation or unrestricted stress workload is used.

## More batches or higher budgets

Start with the default. For a more informative follow-up, explicitly test up to
four workers on this 16-logical-CPU laptop:

```sh
scripts/bench-day plan --budgets 1,2,3,4 --batches 5 --max-minutes 60
scripts/bench-day run --budgets 1,2,3,4 --batches 5 --max-minutes 60
```

That plan estimates roughly 54 minutes, with a 60-minute hard stop. Add
`--keep-awake` only if the security trade-off above is acceptable.

Budgets are capped at four and at one quarter of logical CPUs. Tabs are capped
at six; batches at ten; individual planned activity windows at three minutes;
and the normal capacity run at one hour. There is no “disable safety” switch.

## Eight-hour overnight soak

Use a **separate overnight preset**, not a larger normal stress-test limit:

```sh
# Preview only; starts no apps:
scripts/bench-day plan --overnight --hours 8

# In a secure location: temporary keep-awake can leave the desktop unlocked.
scripts/bench-day overnight --hours 8 --keep-awake \
  --clip build/playback/laptop-policy-comparison-v1/fixture-1080p60-h264.mp4
```

Leave its terminal open; the chat does not need to remain active. Put the laptop
on a hard, ventilated surface, connected to AC, with the lid open—not on bedding
or covered. Do not leave a machine with known thermal or battery faults running
unattended. Hardware faults can never be ruled out by a software benchmark.

This is an **up-to-eight-hour stability study**, not eight hours of continuous
stress. It repeats:

1. A short idle-control/loaded activity pair using the same local apps.
2. Cleanup of that pair's background job and a cooldown check.
3. At least **three quiet minutes**, with video paused and no test job running.

The default alternates one- and two-worker budgets; overnight mode never uses
more than two, never automatically raises its configured ceiling, and caps
activity windows at 60 seconds. If a budget fails the comfort checks, that
budget and any higher configured budget are retired. The run can continue only
at a lower configured budget; if none remain, it stops. A poor idle control or
any safety failure stops the study rather than adding load or automatically
restarting after a fault.

`--rest-minutes 5` increases quiet time; rests cannot be reduced below three
minutes. `--hours` accepts 0.5–8. The normal `run` command still cannot exceed one
hour. Phase counts are duration-dependent, so the overnight display shows the
current phase plus the remaining overall time rather than an invented exact
phase count. Early stopping is intentional and produces a partial result bundle.

The temporary wake lock is held by a visible benchmark page across quiet breaks
only when you explicitly use `--keep-awake`. It can keep the desktop **unlocked
for the whole study**. Normal locking remains enabled without that option; a
lock stops the test. The harness never unlocks the session. System suspension
also invalidates and stops the measurements rather than silently extending
the study after resume.

The same temperature, memory-reserve, swap, disk-space, process and memory caps
apply throughout active phases **and** quiet breaks. Individual background
workers still have short finite lifetimes; no eight-hour background compile is
left running. The foreground test applications retain their private 4 GiB
memory ceiling and overall scope lifetime.

For long-run detail, `health.jsonl` preserves timestamped samples throughout the
study: temperature, pressure, available RAM, foreground/background cgroup memory
and active/rest context. In-memory observation rings remain bounded; the raw
journal is capped at 64 MiB and is included in the allowlisted `results.zip`.
`health_extrema` retains whole-run peaks/minima. Cgroup memory includes cache;
growth is not, by itself, proof of a memory leak.

`memory.jsonl` adds a breakdown every ten seconds, on elevated global memory
pressure, and at shutdown. It records only benchmark-owned cgroups and processes:

- `memory.stat` anonymous/file/shared memory, kernel/slab categories, and
  cumulative reclaim counters;
- configured memory-high/maximum, current/peak/swap usage, `memory.events` and
  `memory.events.local` (including high-limit, OOM and kill counts);
- each test cgroup's own memory PSI stall totals;
- aggregate RSS, **PSS** (proportional shared-page accounting), private memory
  and swap for the browser tree, office tree, controller/helpers and unattributed
  owned processes, plus thread and open-file-descriptor counts (never descriptor
  targets). Background processes are measured separately. Task-controller
  current/peak/maximum and limit-hit counters are also retained.

Summed RSS double-counts shared pages; use PSS for process comparisons.
`memory.stat` categories overlap (for example, shared memory is included in
`file`), so do not sum them all. Cgroup usage also includes file cache and kernel
allocations; it need not equal process PSS. Missing/denied measurements and
process exits are explicit, not silently counted as zero. App attribution uses
registered launcher ancestry; reparented/unidentified processes appear as
`other`, not a guessed application. No command lines, process names, window
titles, URLs, document contents or unrelated process listings are collected.
Collection time is recorded; process scanning has a 250 ms cooperative budget
and explicit truncation/count limits. These diagnostics do not change memory
limits, reclaim policy, application preferences or the safety guards.
The separate diagnostic journal is capped at 32 MiB, allowlisted in
`results.zip`, and referenced from `results.json`.

Statistics use all valid paired batches, with at least three per budget needed
for a recommendation. With six or more, the summary also compares first- and
last-third measurements descriptively. This can reveal performance drift, but
serial correlation, OS maintenance, other apps, cache state and ambient
temperature still limit causal conclusions. More hours are useful evidence,
not proof that every real workload will be comfortable.

A short wiring check for this scheduler is `scripts/bench-day overnight --smoke`;
it runs one pair and a short rest with a five-minute ceiling, not eight hours.

The runner ramps from smaller to larger budgets. Any failed comfort pair stops
further escalation; two consecutive failed pairs also end the current level
early. It does not keep increasing load until the laptop becomes unusable.

## Statistics and interpretation

Each phase reports navigation and scroll p95, document-open median, typing
command timings, dropped-frame percentage, health data, and completed job
durations. Raw repeated activity records remain available.

Comfort checks compare a loaded condition with its paired baseline:

- local navigation p95: no more than max(1500 ms, twice baseline);
- scroll response p95: no more than max(150 ms, twice baseline);
- Writer opening median: no more than max(3000 ms, twice baseline);
- video drops: no more than max(1%, baseline plus one percentage point).

These are declared benchmark criteria, not universal usability standards. A
poor idle control invalidates the capacity conclusion instead of making an
overloaded system look acceptable.

Python calculates exploratory 95% bootstrap intervals by resampling **paired
batches**, not by pretending individual frames or UI actions are independent
experiments. Fewer than three batches gets no confidence interval or capacity
recommendation. Three to five batches is still a small sample; intervals do not
prove a budget is always safe or responsive. Background activity, temperature,
cache state and the activity mix limit generalization.
With few activity cycles, phase p95/p99 values are close to observed maxima,
not precise tail estimates. Inspect event counts and repeat batches rather than
reading more precision into those percentiles.

“Comfortable in test” requires every requested batch at that level to complete
within the declared criteria, with at least three batches. Untested, interrupted
or skipped levels are never reported as passing. A short `--smoke` run tests
wiring only and cannot establish capacity.

## Stop and bring back the results

Press Ctrl+C, use **Stop benchmark** on a generated page, or run:

```sh
scripts/bench-day stop build/day-bench/YOUR-RUN
scripts/bench-day report build/day-bench/YOUR-RUN
```

Results are saved after each phase. On stopping or failure, partial measurements
are retained and marked incomplete. The output directory contains:

- `results.json`: detailed measurements, hardware model/spec, plan, failures
  and analysis;
- `summary.json`: per-budget conclusions and batch-level confidence intervals;
- `phases.csv`: compact phase metrics;
- `progress.log`: phase/batch progress and stop reason;
- `health.jsonl`: the full timestamped health stream, including quiet breaks;
- `memory.jsonl`: bounded owned-cgroup and per-application memory breakdowns;
- `office.jsonl`: bounded generated-document lifecycle stages and action IDs,
  without document contents, exception messages or profile paths;
- `watchdog.json`: independent supervision and owned-unit cleanup outcome;
- `results.zip`: an allowlisted bundle of those results and the plan.

**Send back `results.zip` when finished.** It deliberately excludes browser
profiles, cookies/history databases, generated document contents and app logs.
It does include your CPU model, RAM, kernel/browser versions, timings and
benchmark cgroup paths; review it before sharing. Nothing is uploaded
automatically. Test profiles and generated fixtures remain inside the private
run directory for inspection; the harness does not delete unrelated files.

## Dependencies and validation

Python 3.11+, Python UNO, native Firefox/geckodriver, LibreOffice, ffmpeg with libx264,
Go, and systemd user scopes are required. Missing dependencies are reported;
the harness never installs them.

`make script-check` exercises plan bounds, stop conditions, generated documents,
scope containment policy, partial results, bundle privacy and batch statistics
without launching desktop apps. A short, explicit application wiring check is:

```sh
scripts/bench-day run --smoke
```

Smoke mode has a five-minute hard ceiling and is usually much shorter. It still
uses all safety checks and never produces a capacity recommendation.

## Bounded Office retention pilot

Measure the repeat/recover workflow separately from job-capacity and video
tests:

```sh
scripts/bench-day plan --workload office-retention --iterations 50 --max-minutes 5
scripts/bench-day run --workload office-retention --smoke
scripts/bench-day run --workload office-retention --iterations 50 --max-minutes 5
```

This mode starts **one visible private Office instance**, no Firefox/video and
no background job. It requires no browser setup. The same foreground 3 GiB
high / 4 GiB maximum / no-swap / 512-task contract, global safety guards, lock
monitor and owned cleanup apply. Run outside `dev-job`. Normal locking remains
enabled; a browser wake lock is not available in this mode.

The normal pilot has four declared observations:

1. A five-second cold **app-session** baseline, not a cold-boot measurement.
2. Three warm-up actions and five idle seconds.
3. The fixed number of open/edit/save/verified-close repetitions, with a
   half-second pause between actions.
4. Fifteen idle recovery seconds with the **same Office process still alive**.

`--iterations` is bounded to 1–100; `--max-minutes` still applies and this
preset cannot exceed ten minutes. Smoke uses one warm-up action, three
repetitions and short idle windows. It is not an overnight mode, pressure
generator or search for a failure point. STOP/Ctrl+C work as usual.

`results.json` contains `retention.checkpoints` and `retention.summary`.
Reported retained PSS growth is **recovered minus warm**, not recovered minus
cold startup. Sampled peak PSS and recovered descriptor/thread counts are
separate; partial/unavailable samples are not zero. Input-fixture identity is
checked before and after repetitions. Results are descriptive: no leak or
comfortable-worker-budget verdict is generated.

New summaries also expose `office_memory_checkpoints` and
`office_recovered_minus_warm`: anonymous/file/shared PSS, private bytes,
processes, descriptors and threads. PSS components break down total PSS;
private bytes overlap those views and must not be added to total PSS.
`scope_events_warm_to_recovered` reports counter differences for high/max/OOM
events. Missing counters, resets or partial process samples—including a process
vanishing during collection—remain unavailable, not zero. Zero sampled OOM
deltas do not retrospectively rule out an application failure outside that
window. Anonymous growth alone cannot distinguish live objects, allocator
retention and caches.

Office cursors are released before closing their owning models. The 8 MiB
`office.jsonl` journal records CLOCK_MONOTONIC stages and action IDs; parent
command intervals permit correlation with health samples. A save error keeps
its original stage even when cleanup also fails. Full exception bodies stay
out of the shared bundle. Failure never triggers an automatic Office restart.

Broken request pipes, read errors, invalid JSON and oversized replies now retain
`office_failure` evidence too, rather than bypassing the failure reporter.
`observed_at` is the parent's monotonic observation time; exit statuses are
non-reaping observations, not causes inferred from cleanup signals. A later
bounded `memory_observation` reuses the existing read-only observer and journal
budget; it is not the instant of the UNO exception. Observation failures keep
their type without suppressing the original failure or app cleanup. No extra
UNO action, forced GC, reconnect or application recycling is performed.

Application/helper group leaders stay unreaped through TERM and KILL, so cleanup
cannot signal a recycled process-group ID. Already-reaped leaders cause an
explicit cleanup error instead of an unsafe signal; the independent supervisor
still verifies and, when needed, stops only its owned scopes.

One fixed 20-repetition diagnostic on the tested host completed with no sampled
cap events and verified watchdog cleanup, but retained roughly 115 MiB PSS above
its warm baseline after recovery, predominantly anonymous. This does not explain
the earlier generic application failure or establish a leak fix/long-run pass.
Successful short diagnostics are not permission to restart a failed study or
extend it to overnight operation.

### Optional glibc allocator snapshots

**Experimental; short wiring verified, longer retention work unqualified.**
The original shared startup-connection attempt failed peer identity before any
document action or snapshot; it remains preserved. The first PID-addressed
smoke attempt stopped at the AC power precondition before launching Office.
After an explicit user request with power connected, a fresh smoke check passed
one warm-up, three repetitions, all four allocator snapshots, peer/source/
lifecycle checks and independent watchdog cleanup. Both earlier stops remain
unchanged. Do not weaken health/peer checks or retry a stopped study
automatically.

For an explicitly requested wiring check, on verified AC power, build the
checkout-local probe and preview/run a separate fresh smoke diagnostic:

```sh
scripts/bench-day prepare-office-allocator
scripts/bench-day plan --workload office-retention --office-allocator --smoke
scripts/bench-day run --workload office-retention --office-allocator --smoke
```

This requires Linux/glibc, an existing C compiler/headers and native
`soffice.bin`. Preparation uses `dev-job`, downloads nothing and installs
nothing. Runs never build the probe implicitly, and reject changed source or
binary hashes. The option is **off by default**, unavailable to daily-mix or
overnight workloads, and does not relax any ordinary health/resource/time
guard. Existing `LD_PRELOAD`, `LD_AUDIT`, `MALLOC_*` or `GLIBC_TUNABLES` settings
are rejected, not removed or replaced.

The library is loaded only for the new private Office launch. At startup, the
selected executable binds a Unix endpoint named with a random run prefix and
its own PID, clears its diagnostic environment before descendants launch, and
starts one observer thread. After existing UNO readiness and launcher/server
cgroup-containment checks, the controller connects **once** to the reported
server PID's endpoint. Both peers verify PID/UID; the controller also checks the
executable. An earlier native initialization process has a different endpoint:
there is no shared queue to skip/filter or reconnection to a replacement.
The observer accepts only one connection, even if its credentials fail.

No profile preinitialization, preference changes or controller-initiated app
recycling are performed. Native initialization before the cold checkpoint is
outside the measured lifetime; the same ready server must survive all four
checkpoints. The existing process-start/containment guard and single connection
fail closed on replacement. There is no TCP listener, allocation interposition,
stack tracing, running-process injection, forced GC, `malloc_trim`, `mallopt`,
or extra UNO action.

Exactly four ordered `malloc_info(3)` snapshots follow the existing
cold/warm/repeated/recovered process-memory checkpoints. Parent connection and
snapshot deadlines remain two seconds, with a 64 KiB XML limit;
header/schema/node limits also fail closed. At startup only, the observer waits
up to the existing 25-second Office-readiness ceiling for its single client.
An opted-in diagnostic failure stops the run, retains a bounded error witness
and never retries or falls back to an ordinary run.

`results.json` and `summary.json` expose `office_allocator`: transport
`pid-addressed-unix-v2`, verified peer, C/binary/compiler and Python-harness
source provenance, monotonic request/collection/receipt
intervals, checkpoint counters and recovered-minus-warm deltas. The four
`allocator-*.xml` files remain local, created exclusively rather than replacing
evidence; hashes and parsed numeric counters enter the ordinary allowlisted
bundle, not raw XML. The observer adds a thread, stream and fixed buffer, so
keep these runs separate from ordinary memory/performance measurements and
from the original shared-connection protocol. A precondition stop before probe
creation has no allocator report or snapshots; those fields are unavailable,
not a passing integration check.

The tested smoke retained about 83 MiB process-tree PSS above its one-action
warm baseline after two recovery seconds. Separately, server glibc arena
virtual bytes grew by 81,911,808; reported free-bin bytes grew by 69,458,242
(about 85% of that **virtual arena growth**, not of PSS). The
not-reported-free remainder grew by 12,453,566 and glibc mmap allocation bytes
were unchanged. This records substantial allocator-reported free space, not
object reachability, leak size or reclaimable resident bytes. Do not subtract
free-bin counters from PSS, pool this short protocol with longer pilots, or
call the old application failure explained. Its four XML snapshots peaked at
49,536/65,536 bytes; a longer capture may still stop at the unchanged limit.

Interpret the fields narrowly:

- `arena_system_bytes`: virtual bytes obtained for glibc arenas.
- `arena_reported_free_bytes`: top-level reported free-bin sizes, not a
  resident/reclaimable-page total; per-arena totals are not added again.
- `arena_not_reported_free_bytes`: the difference, **not live-object bytes**.
  It includes allocator metadata, thread caches and application-held caches.
- `malloc_mmap_bytes`: glibc's separately mapped allocation total, not all
  anonymous mappings.

`arena_rest_free_bytes` and `arena_fastbin_free_bytes` retain the separate
categories. glibc 2.43 removed fastbins; an absent fastbin category stays null,
not a fabricated zero. Free-bin reporting does not expose thread caches.
Arenas are traversed sequentially rather than atomically, and these virtual
server-only bytes cannot be subtracted from process-tree PSS to calculate
leak size or reclaimable residency. Object/stack attribution still needs
separately approved tooling.

After preparation, the explicit native protocol tests use fresh owned Python
children, not Office or personal documents:

```sh
WHITEROSE_TEST_OFFICE_ALLOCATOR=1 make shell-check
```

## Daily-mix measurement protocol 2

Protocol 2 explicitly pauses the owned video before browsing/Office work and
at phase cleanup, so a hidden previous video is not an accidental extra
workload. Cooldown does not continue unmeasured playback.

Each activity retains start/end monotonic times, Office action IDs, video
start-command duration, one-second settling-window frame/drop counts, and the
raw measurement start/end counters with observer command brackets. Media
waiting/stalled/seeking events are retained. Settling drops remain visible
separately; the original measured-window comfort thresholds are unchanged.
None of these observer timestamps is a physical presentation timestamp.
An interrupted or invalid activity keeps its stage and any collected raw
counters in `incomplete_event`; it is excluded from completed-event summaries.
Failure to confirm paused playback invalidates the phase rather than claiming
a quiet cooldown.

Do not pool protocol-1 and protocol-2 activity results as identical treatments.

## Browser setup and Office retention

Runs and plans **never download tools**. They prefer a previously prepared,
checkout-local pair; otherwise they require a native Firefox/geckodriver pair
on PATH. Known Snap launchers are rejected before starting applications:
their package-created scopes can sit outside this benchmark's cap.
An explicit pair can be selected with `--firefox /native/firefox --geckodriver
/native/geckodriver`; both paths are required. Runtime PID/cgroup checks still
apply, regardless of the chosen binaries.

With approval to download test-only tools, the explicit setup command is:

```sh
scripts/bench-day prepare-tools
```

It uses the shared development budget automatically and writes only below
`build/bench-tools/`: no system package installation, desktop integration,
personal browser/profile changes, or automatic replacement of existing tools.
Preparation currently targets Linux x86_64 and requires Python's safe tar data
filter (Python 3.12+, or a supported security backport). Binary preparation
requires at least 8 GiB free space; the source-build option requires 12 GiB.
Firefox's archive is checked against Mozilla's signed SHA512 manifest, using a
private GPG keyring and the pinned Mozilla release primary fingerprint.
Binary geckodriver releases additionally require their release signature and
GitHub asset checksum. Verification failures—including revoked signing keys—stop
setup before that binary is extracted or executed. Archives use bounded,
filtered extraction. The selected executable hashes and source provenance are
recorded; a changed selected executable is rejected on the next run.

On 23 December 2026 the selected geckodriver 0.37.1 binary was signed by a
subkey now marked compromised/revoked. It was rejected, **not** accepted by
ignoring GPG warnings. The separately approved alternative was:

```sh
scripts/bench-day prepare-tools --build-driver
```

This explicitly builds Mozilla's published geckodriver source package from
crates.io with its registry checksum, `Cargo.lock`, `--locked` and two workers.
It uses a private Cargo cache and records this distinct source-build provenance;
it is not claimed to verify the rejected binary's signature. It requires
already installed Cargo and GPG, and has a finite build scope. No automatic
source-build fallback happens after a binary verification failure.

The browser uses a fresh automation profile and no sandbox-disabling options;
known sandbox-disabling environment settings are rejected. Host restrictions
can still affect available sandbox layers. This host reports user-namespace
creation denied; that limitation is recorded, not “fixed” with weaker kernel,
AppArmor, or browser settings. A native test build does not reproduce Snap's
additional package confinement.

LibreOffice now keeps **one UNO helper/connection throughout the run**, rather
than starting a new remote bridge for every edit. Each action verifies the
private desktop has no leftover open document, opens the unchanged fixture,
edits/saves it, closes it while retaining close responsibility, and verifies an
empty document inventory again. A close veto or leftover document invalidates
the action. The actual Office server PID is also checked for containment.
Office is **not recycled** between phases to hide retained memory.

One initial 20-action diagnostic ended at roughly 607 MiB Office PSS with
short-lived helpers versus 359 MiB with the persistent helper. This is
unrandomized diagnostic evidence, not a leak classification or an eight-hour
stability guarantee. Continue to inspect `memory.jsonl`, including recovery
periods, and keep the existing safety limits.

Further checks completed 50 actions with no leftover documents and roughly
380–390 MiB Office PSS after warm-up, stable descriptor counts and no task-limit
hits. However, an earlier 100-action attempt stopped after 65 successes with an
Office application error. Its cause remains unresolved, so this is **not yet
an eight-hour stability qualification**. Helper failures now retain safe error
codes/types and process exit status instead of losing the diagnostic detail.
The native-browser capacity smoke passed; a separate overnight smoke stopped
on its unchanged dropped-video-frame criterion (1.39% loaded versus 0.28%
control). Both outcomes are retained; neither limit relaxation nor app recycling
was used to turn failures into passes.

The automation protocol and browser version/packaging changed. Establish new
paired baselines; do not pool previous Snap/bridge-churn results with the new
setup as if they were identical treatments.
