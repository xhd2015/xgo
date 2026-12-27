# Benchmark data in pull requests

Any PR that changes xgo's compile, instrumentation, trap/runtime or cache path must
ship **before/after benchmark data** and a **baseline comparison**. Docs-only,
test-only and non-runtime changes may skip it and say `no benchmark: <reason>`.

## Targets and baselines

Default public matrix (same as `perf/baseline/pre401-all.json`):

- internal `script/run-benchmark/testdata/bench` (`BenchmarkAddOne`)
- runtime-test corpus (`--runtime-tests`, all `runtime/test` modules + `trap_bench`)
- predefined projects `gin` / `chi` / `echo` / `cobra` with their own Benchmark suites

Private local projects are optional (`--private-project-dir DIR[:NAME]`).

| Case | Baseline |
| --- | --- |
| Regular PR vs pre-#401 | `perf/baseline/pre401-all.json` |
| Private project | `perf/baseline/pre401-private-bb7089.json` |
| Previous version / rolling | `perf/latest.json` or `--compare-with <ref>` |

Rules: compare only the intersection of target sets and list added/removed modules;
degrade timing deltas to informational when env differs; never fake missing data as 0.
Snapshot fields and flags are documented in `perf/README.md` and `--help`.

## Commands

```bash
# 1) produce the before/after report (public matrix)
go run ./script/run-benchmark \
  --runtime-tests --project gin --project chi --project echo --project cobra \
  --compare-baseline perf/baseline/pre401-all.json --allow-failed \
  --benchtime 100ms --count 3 -o /tmp/bench.html ./script/run-benchmark/testdata/bench

# 2) record this PR's own data (committed with the PR)
go run ./script/run-benchmark --record-latest --benchtime 100ms --count 3

# 3) private project: local only, never committed
go run ./script/run-benchmark --private-project-dir $X/eluc \
  --private-project-args='./server' --private-project-flags='--trap-stdlib -run=^$' \
  --compare-baseline perf/baseline/pre401-private-bb7089.json \
  -o perf/local/reports/pr.html
```

Warm the caches once before recording or comparing; phase timings are directional only.

## What to commit

- `perf/latest.json` from `--record-latest` (carries `commit`/`parentCommit` chain).
- On release: `--finalize-latest <version>` archives `perf/baseline/<version>.json`.
- Never commit `perf/local/`, private paths or origin details; HTML reports stay local
  or are pasted into the PR comment.

## PR description / comment

Lead with the verdict, then changes and trade-offs:

```markdown
## Verdict: OK | NOT OK
**One-sentence conclusion**

### Improvements
### Regressions / trade-offs
### Caveats
### Details (collapsible tables)
```

Required rows in every PR: `BenchmarkAddOne` ns/op; corpus `packages.loaded`,
`files.scanned`, `files.edits`, `files.rewrittenBytes`, `files.trapFuncs` and phases;
gin/chi/echo/cobra benchmark median (improved/total); private redacted summary
(`private-bb7089`, `bench-<hash8>` only); added/removed modules.

## Reading the numbers

- Trust: benchmark ns/op and deterministic stats (packages/files/edits/bytes/traps).
- Directional only: phases (warm-cache and run-order sensitive).
- Express benchmark changes as median % plus improved/total counts.

## Caveats / failure modes

- `runtime/test/build/env/nocoverageredisign` fails on go1.25.14; use `--allow-failed`
  which records `partial` + `failedTargets` instead of hiding it.
- Private projects: skip tests with `-run=^$` if needed; never leak path/module/origin.
- Linux/Windows phase numbers are not comparable; only stats and ns/op are.
- Stacked PRs run the core check set (check-build, check-merge, fast Go, windows).

## Checklist (copy into the PR)

- [ ] Baseline selected; target sets intersected, added/removed listed
- [ ] Standard matrix command run; report archived (local or PR comment)
- [ ] `perf/latest.json` refreshed and committed
- [ ] PR starts with Verdict / Improvements / Regressions / Caveats
- [ ] Private projects fully redacted, only in `perf/local/`
