# Perf baseline snapshots

Recorded with `script/run-benchmark` so every version carries its own perf data.

## Files

- `perf/latest.json` — rolling snapshot of the latest measured state. Refreshed any time.
- `perf/baseline/<version>.json` — archived snapshot for a release tag (renamed from `latest.json`).
- `perf/baseline/pre401.json` — before-state of #401 (trap gating): upstream `c5783ea` plus the
  perf tooling from this PR cherry-picked, measured warm on linux/arm64. Compare against it with
  `--compare-baseline perf/baseline/pre401.json`.
- `perf/baseline/pre401-all.json` — same before-state covering the full runtime/test corpus plus
  the 4 predefined projects (gin/chi/echo/cobra) and their Benchmark ns/op suites.
- `perf/baseline/pre401-private-bb7089.json` — redacted before-state of a large private local
  project (origin-derived alias `private-bb7089`; no path/module/origin/benchmark names). Compare
  it locally with `--private-project-dir /path/to/repo` (default alias must resolve to
  `private-bb7089`) and `--compare-baseline perf/baseline/pre401-private-bb7089.json`.

Each snapshot stores:

- `commit` / `commitSubject` / `dirty` — source state that was measured (`perf/` changes are ignored when computing `dirty`).
- `note` — optional human note for derived baselines such as `pre401.json`.
- `parentCommit` / `parentVersion` / `parentSnapshot` — previous snapshot used as comparison baseline.
- `env` — go version, GOOS/GOARCH, CPU count (timing deltas are only comparable in the same env).
- `targets` — internal benchmark plus `gin`, `chi`, `echo`, `cobra`; phases, benchmark medians + samples,
  test outcome, and deterministic xgo stats (packages/files/bytes/edits/trap counts/overlay/runtime).

## Commands

```bash
# measure the default target set and write perf/latest.json
go run ./script/run-benchmark --record-latest --benchtime 100ms --count 3

# compare the current tree against a recorded snapshot (no baseline build)
go run ./script/run-benchmark \
  --project gin --project chi --project echo --project cobra \
  --compare-baseline latest -o perf-report.html \
  ./script/run-benchmark/testdata/bench

# archive the rolling snapshot for a release tag
go run ./script/run-benchmark --finalize-latest v1.2.9

# measure all runtime/test integration modules (tests + Benchmark ns/op)
go run ./script/run-benchmark --runtime-tests --benchtime 100ms --count 3 \
  -o runtime-tests.html

# record or compare against a recorded runtime-test corpus snapshot
go run ./script/run-benchmark --runtime-tests --record-latest
go run ./script/run-benchmark --runtime-tests \
  --compare-baseline perf/baseline/pre401-all.json -o corpus-report.html
```

`--runtime-tests` discovery reuses `script/run-test list --json`, so per-module
`test-config.txt` flags, args, env, skip, use-plain-go and build-only semantics
match CI. Modules that define `func Benchmark*` are also compiled and run with
`-test.bench`, producing ns/op/B/op/allocs/op rows alongside phases and stats.
`runtime/test/trap/trap_bench` is the benchmark corpus module (restored from
#405) covering unmocked calls, mocked calls and std time calls.

Corpus reports and snapshots include a summary: module counts
(total/ok/failed/skipped/plain/build-only), failure and skip lists, xgo/plain
phase sums, deterministic stats sums over xgo modules, max/median module
totals, and an intersection-only comparison with added/removed modules listed.
Module rows are sorted by total delta (regressions first). Snapshots with
failed targets are marked `partial: true` with `failedTargets` and per-target
`error` preserved.

`latest.json` tracks the previous snapshot through `parentCommit`; after
`--finalize-latest`, the next record links to the archived baseline instead.

## Private local projects

`--private-project-dir DIR[:NAME]` adds a local-only project target (never
committed, never published):

- `DIR` may be any local Go module; nothing is cloned or fetched.
- `NAME` is the display alias; when omitted it is derived from the local git
  origin as `private-<sha256(normalizedOrigin)[:6]>` (normalized to
  `host/owner/repo`, lowercased). Repos without origin fall back to `private`
  (`private`, `private-2`, ...) with a warning.
- Target names are `private/<NAME>`. Reports and snapshots never contain the
  path, origin URL, module path, commit/ref or original benchmark names;
  benchmarks are hashed to `bench-<hash8>` unless `--private-details` is passed.
- `--private-project-args` / `--private-project-flags` scope and configure the
  run (e.g. `./server/...` and `--trap-stdlib`); defaults are `./...`.
- Any snapshot containing private targets is written to `perf/local/latest.json`
  (gitignored); `--finalize-latest NAME` then archives under
  `perf/local/baseline/NAME.json`. Reports with private targets must be written
  outside the repository or under a gitignored path (e.g. `perf/local/reports/`),
  otherwise run-benchmark exits with an error.

```bash
# measure a private repo, deriving the display name from its git origin
go run ./script/run-benchmark --private-project-dir $X/eluc \
  --private-project-args='./server/...' --private-project-flags='--trap-stdlib' \
  --benchtime 100ms --count 1 -o perf/local/reports/eluc.html
```
