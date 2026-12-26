# Perf baseline snapshots

Recorded with `script/run-benchmark` so every version carries its own perf data.

## Files

- `perf/latest.json` — rolling snapshot of the latest measured state. Refreshed any time.
- `perf/baseline/<version>.json` — archived snapshot for a release tag (renamed from `latest.json`).
- `perf/baseline/pre401.json` — before-state of #401 (trap gating): upstream `c5783ea` plus the
  perf tooling from this PR cherry-picked, measured warm on linux/arm64. Compare against it with
  `--compare-baseline perf/baseline/pre401.json`.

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
```

`latest.json` tracks the previous snapshot through `parentCommit`; after
`--finalize-latest`, the next record links to the archived baseline instead.
