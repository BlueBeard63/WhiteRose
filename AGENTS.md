# Local development workload

- Work in the existing checkout on a task branch unless the user requests a worktree.
- Ordinary local `make check`, `make build`, `make ui-test` and their component targets use `scripts/dev-job` automatically.
- Wrap other heavy local build/test/browser-automation commands in `scripts/dev-job -- COMMAND ...`.
- Hardware benchmark controllers (`scripts/bench-playback`, `scripts/bench-day run` / `overnight`) deliberately run outside `dev-job`; only their background workloads acquire that budget. Do not start a long hardware study unless requested; use plan/unit tests and an explicit short smoke check during development.
- This budget is shared across this repository's worktrees. Do not bypass it to parallelize heavy tool calls; parallelize lightweight reads instead.
- Default to two workers. Use `DEV_JOBS=N` / `scripts/dev-job --jobs N` only when explicitly appropriate.
- `DEV_MODE=off` and `scripts/dev-job --unrestricted` deliberately bypass protection; do not use them for routine local work.
- CI and release/packaging recipes retain their existing execution policy.
- Run `make check` before committing. Do not push, tag, publish or install unless requested.
- See `docs/development-performance.md` for limitations and the opt-in playback benchmark.
