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
