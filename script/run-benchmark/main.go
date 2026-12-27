package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type cliOptions struct {
	outFile                 string
	outSet                  bool
	bench                   string
	benchtime               string
	count                   int
	compareWith             string
	compareBaseline         string
	recordLatest            bool
	finalizeLatest          string
	runtimeTests            bool
	runtimeTestFilter       string
	runtimeBench            bool
	runtimeBenchSet         bool
	runtimeBenchIncludeRace bool
	projectBench            bool
	privateProjectDirs      []string
	privateProjectArgs      string
	privateProjectFlags     string
	privateDetails          bool
	allowFailed             bool
	projects                []string
	targets                 []string
	help                    bool
}

const helpText = `Usage:
  go run ./script/run-benchmark [flags] [module-dir...]

Run benchmark packages via xgo test -c, then execute the compiled test binary
and write a benchmark report. With no -o, the plaintext report goes to stdout.
Child process output is captured and never mixed into stdout.

Flags:
  -o, --out FILE          write report; .json/.html/.txt by file suffix
  --bench PATTERN         benchmark pattern (default ".")
  --benchtime DURATION    go test -benchtime (default 1s)
  --count N               benchmark repetitions, median (default 3)
  --compare-with REF      compare with baseline tag, commit id, or PR (#401)
  --compare-baseline FILE use a recorded perf snapshot as baseline ("latest" = perf/latest.json)
  --record-latest         measure the default target set and write perf/latest.json
  --finalize-latest NAME  rename perf/latest.json to perf/baseline/NAME.json
  --runtime-tests         include all runtime/test integration modules
  --runtime-test-filter REGEX  only modules whose dir matches REGEX
  --runtime-bench[=BOOL]  run module Benchmark functions when present (default true)
  --project-bench[=BOOL]  run project Benchmark functions when present (default true)
  --private-project-dir DIR[:NAME]  repeatable; private local project (path never disclosed)
  --private-project-args ARGS       test args for private targets (default ./...)
  --private-project-flags FLAGS     extra xgo test flags for private targets
  --private-details       keep private benchmark names/module (local report only)
  --runtime-bench-include-race  also benchmark modules using -race
  --allow-failed          allow recording a snapshot when targets fail
  --project NAME          repeatable; predefined project: chi, cobra, echo, gin, pocketbase
  -h, --help              show this help

Baseline worktrees are cached under tmp/benchmark/baseline/<sha>
(git clean -xfd removes them).

Per-version perf snapshots:
  perf/latest.json        latest recorded baseline, refreshed any time
  perf/baseline/<tag>.json  archived snapshot (finalize-latest on release)
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func parseCLI(args []string) (*cliOptions, error) {
	opts := &cliOptions{bench: ".", benchtime: "1s", count: 3, runtimeBench: true, projectBench: true}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.targets = append(opts.targets, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			opts.targets = append(opts.targets, arg)
			continue
		}
		name, val, hasEq := arg, "", false
		if idx := strings.Index(arg, "="); idx > 0 {
			name = arg[:idx]
			val = arg[idx+1:]
			hasEq = true
		}
		nextValue := func() (string, error) {
			if hasEq {
				return val, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s requires value", arg)
			}
			i++
			return args[i], nil
		}
		switch name {
		case "-h", "--help":
			opts.help = true
		case "-o", "--out":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if v == "" {
				return nil, fmt.Errorf("--out: requires a non-empty file path")
			}
			opts.outFile = v
			opts.outSet = true
		case "--bench", "-bench":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if v == "" {
				return nil, fmt.Errorf("--bench: requires a non-empty pattern")
			}
			opts.bench = v
		case "--benchtime", "-benchtime":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if v == "" {
				return nil, fmt.Errorf("--benchtime: requires a non-empty duration")
			}
			opts.benchtime = v
		case "--count", "-count":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("--count: invalid positive integer %q", v)
			}
			opts.count = n
		case "--compare-with":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if v == "" {
				return nil, fmt.Errorf("--compare-with: requires a non-empty ref")
			}
			opts.compareWith = v
		case "--project":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("--project: requires a non-empty project name")
			}
			opts.projects = append(opts.projects, v)
		case "--compare-baseline":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("--compare-baseline: requires a non-empty file path")
			}
			opts.compareBaseline = v
		case "--record-latest":
			if hasEq {
				return nil, fmt.Errorf("--record-latest does not take a value")
			}
			opts.recordLatest = true
		case "--finalize-latest":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("--finalize-latest: requires a non-empty version")
			}
			opts.finalizeLatest = v
		case "--runtime-tests":
			if hasEq {
				return nil, fmt.Errorf("--runtime-tests does not take a value")
			}
			opts.runtimeTests = true
		case "--runtime-test-filter":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			opts.runtimeTestFilter = v
		case "--runtime-bench", "--runtime-bench=true", "--runtime-bench=false":
			if hasEq {
				val := arg[len("--runtime-bench="):]
				b, parseErr := strconv.ParseBool(val)
				if parseErr != nil {
					return nil, fmt.Errorf("--runtime-bench: invalid boolean %q", val)
				}
				opts.runtimeBench = b
			} else {
				opts.runtimeBench = true
			}
			opts.runtimeBenchSet = true
		case "--project-bench", "--project-bench=true", "--project-bench=false":
			if hasEq {
				val := arg[len("--project-bench="):]
				b, parseErr := strconv.ParseBool(val)
				if parseErr != nil {
					return nil, fmt.Errorf("--project-bench: invalid boolean %q", val)
				}
				opts.projectBench = b
			} else {
				opts.projectBench = true
			}
		case "--runtime-bench-include-race":
			if hasEq {
				return nil, fmt.Errorf("--runtime-bench-include-race does not take a value")
			}
			opts.runtimeBenchIncludeRace = true
		case "--private-project-dir":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("--private-project-dir: requires DIR[:NAME]")
			}
			opts.privateProjectDirs = append(opts.privateProjectDirs, v)
		case "--private-project-args":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			opts.privateProjectArgs = v
		case "--private-project-flags":
			v, err := nextValue()
			if err != nil {
				return nil, err
			}
			opts.privateProjectFlags = v
		case "--private-details":
			if hasEq {
				return nil, fmt.Errorf("--private-details does not take a value")
			}
			opts.privateDetails = true
		case "--allow-failed":
			if hasEq {
				return nil, fmt.Errorf("--allow-failed does not take a value")
			}
			opts.allowFailed = true
		default:
			return nil, fmt.Errorf("unknown flag: %s", arg)
		}
	}
	return opts, nil
}

func run(args []string, stdout io.Writer, stderr io.Writer) error {
	opts, err := parseCLI(args)
	if err != nil {
		return err
	}
	if opts.help {
		_, err := io.WriteString(stdout, helpText)
		return err
	}
	if opts.recordLatest && opts.compareWith != "" {
		return fmt.Errorf("--record-latest cannot be combined with --compare-with")
	}
	if opts.recordLatest && opts.compareBaseline != "" {
		return fmt.Errorf("--record-latest cannot be combined with --compare-baseline")
	}
	if opts.compareBaseline != "" && opts.compareWith != "" {
		return fmt.Errorf("--compare-baseline cannot be combined with --compare-with")
	}
	if opts.finalizeLatest != "" && (opts.recordLatest || opts.compareWith != "" || opts.compareBaseline != "") {
		return fmt.Errorf("--finalize-latest cannot be combined with other measurement flags")
	}

	format := formatText
	if opts.outSet {
		if info, statErr := os.Stat(opts.outFile); statErr == nil && info.IsDir() {
			return fmt.Errorf("--out: %s is a directory", opts.outFile)
		}
		var recognized bool
		format, recognized = formatFromPath(opts.outFile)
		if !recognized {
			fmt.Fprintf(stderr, "warning: unknown extension %q, using plain text\n", filepath.Ext(opts.outFile))
		}
	}

	repoRoot, err := os.Getwd()
	if err != nil {
		return err
	}
	if !fileExists(filepath.Join(repoRoot, "cmd", "xgo", "main.go")) {
		return fmt.Errorf("run-benchmark requires executing from xgo project root, current: %s", repoRoot)
	}

	if opts.finalizeLatest != "" {
		dest, err := finalizeLatest(repoRoot, opts.finalizeLatest)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stderr, "archived baseline snapshot: %s\n", dest); err != nil {
			return err
		}
		return nil
	}

	tmpRoot := filepath.Join(repoRoot, "tmp", "benchmark")
	if err := os.MkdirAll(tmpRoot, 0755); err != nil {
		return err
	}
	warnf := func(format string, args ...interface{}) {
		fmt.Fprintf(stderr, "warning: "+format+"\n", args...)
	}

	resolveOpts := *opts
	if opts.recordLatest {
		if len(resolveOpts.projects) == 0 && len(resolveOpts.targets) == 0 && !resolveOpts.runtimeTests && len(resolveOpts.privateProjectDirs) == 0 {
			resolveOpts.projects = append([]string(nil), defaultRecordProjects...)
			resolveOpts.targets = []string{defaultRecordInternalTarget}
		}
	}
	targets, err := resolveTargetsWithProjects(repoRoot, &resolveOpts, warnf)
	if err != nil {
		return err
	}
	if hasPrivateTarget(targets) && opts.outSet {
		if err := ensurePrivateReportPath(repoRoot, opts.outFile); err != nil {
			return err
		}
	}

	var baselineSnapshot *PerfSnapshot
	var baselineSnapshotPath string
	if opts.compareBaseline != "" {
		baselineRef := opts.compareBaseline
		if baselineRef == snapshotVersionLatest && hasPrivateTarget(targets) {
			localLatest := filepath.Join(repoRoot, filepath.FromSlash(privateLatestRelPath))
			if fileExists(localLatest) {
				baselineRef = localLatest
			}
		}
		baselineSnapshotPath, err = resolveBaselineSnapshotPath(repoRoot, baselineRef)
		if err != nil {
			return err
		}
		baselineSnapshot, err = readSnapshot(baselineSnapshotPath)
		if err != nil {
			return err
		}
	} else if opts.recordLatest {
		latestPath := snapshotLatestPath(repoRoot)
		if _, statErr := os.Stat(latestPath); statErr == nil {
			baselineSnapshotPath = latestPath
			baselineSnapshot, err = readSnapshot(latestPath)
			if err != nil {
				return err
			}
		}
	}

	currentBin := filepath.Join(tmpRoot, "bin", executableName("xgo-current"))
	currentBuildMs, err := buildXgoBinary(repoRoot, currentBin)
	if err != nil {
		return err
	}
	report := &Report{
		SchemaVersion: 1,
		Kind:          "xgo-benchmark-report",
		GeneratedAt:   time.Now().Format(time.RFC3339),
		Xgo:           xgoRevisionInfo(repoRoot, currentBin),
		ToolBuildMs:   ToolBuildStats{Current: currentBuildMs},
		Runs:          opts.count,
		Targets:       []TargetReport{},
	}
	if baselineSnapshot != nil {
		rel := baselineSnapshotPath
		if r, relErr := filepath.Rel(repoRoot, baselineSnapshotPath); relErr == nil && !strings.HasPrefix(r, "..") {
			rel = filepath.ToSlash(r)
		}
		report.CompareWith = &CompareWith{
			RequestedRef:     rel,
			ResolvedCommit:   baselineSnapshot.Commit,
			ResolutionMethod: "snapshot",
		}
		report.Snapshot = &SnapshotMeta{
			Path:           rel,
			Version:        baselineSnapshot.Version,
			Commit:         baselineSnapshot.Commit,
			Dirty:          baselineSnapshot.Dirty,
			ParentCommit:   baselineSnapshot.ParentCommit,
			ParentVersion:  baselineSnapshot.ParentVersion,
			ParentSnapshot: baselineSnapshot.ParentSnapshot,
		}
	}

	var baselineWorktree string
	var baselineBin string
	var baselineTargets []Target
	var baselineSupported bool
	if opts.compareWith != "" {
		cw, err := resolveCompareRef(repoRoot, opts.compareWith)
		if err != nil {
			return err
		}
		report.CompareWith = &cw
		baselineWorktree, err = ensureBaselineWorktree(repoRoot, cw.ResolvedCommit)
		if err != nil {
			return err
		}
		baselineBin = filepath.Join(tmpRoot, "bin", executableName("xgo-"+shortSHA(cw.ResolvedCommit)))
		baseBuildMs, err := buildXgoBinary(baselineWorktree, baselineBin)
		if err != nil {
			return err
		}
		report.ToolBuildMs.Baseline = &baseBuildMs
		baselineSupported = xgoSupportsStats(repoRoot, baselineBin)
		if !baselineSupported {
			warnf("baseline %s has no --xgo-stats; internal stats unavailable", shortSHA(cw.ResolvedCommit))
		}
		baselineTargets = make([]Target, len(targets))
		for i, target := range targets {
			if target.Kind == "project" {
				baselineTargets[i] = target
				continue
			}
			if target.Kind == "module" {
				bt := target
				moduleDir := filepath.Join(baselineWorktree, filepath.FromSlash(target.ModuleRel))
				bt.ModuleDir = moduleDir
				bt.PackageDir = moduleDir
				baselineTargets[i] = bt
				continue
			}
			bt, err := overlayTargetToBaseline(repoRoot, baselineWorktree, target)
			if err != nil {
				return err
			}
			baselineTargets[i] = bt
		}
	}

	for i, target := range targets {
		tr := executeTarget(targetRunOptions{
			RepoRoot:                repoRoot,
			TmpRoot:                 tmpRoot,
			RunLabel:                "current",
			RunIndex:                i,
			XgoBinary:               currentBin,
			XgoStatsSupported:       true,
			Target:                  target,
			BenchPattern:            opts.bench,
			BenchTime:               opts.benchtime,
			Count:                   opts.count,
			RuntimeBench:            opts.runtimeBench,
			RuntimeBenchIncludeRace: opts.runtimeBenchIncludeRace,
			ProjectBench:            opts.projectBench,
			PrivateDetails:          opts.privateDetails,
			Warn:                    warnf,
		})
		report.Targets = append(report.Targets, tr)
	}

	if baselineSnapshot != nil {
		baselineReport := &BaselineReport{
			ResolvedCommit: baselineSnapshot.Commit,
			Targets:        []TargetReport{},
		}
		for _, target := range report.Targets {
			st := baselineSnapshot.targetFor(target)
			if st == nil {
				continue
			}
			status := st.Status
			if status == "" {
				status = "ok"
			}
			baselineReport.Targets = append(baselineReport.Targets, TargetReport{
				Name:          st.Name,
				Module:        st.Module,
				Dir:           st.Dir,
				Package:       st.Package,
				Kind:          st.Kind,
				Mode:          st.Mode,
				Status:        status,
				BuildOnly:     st.BuildOnly,
				PhasesMs:      st.PhasesMs,
				BenchPhasesMs: st.BenchPhasesMs,
				XgoStats:      st.Stats.toXgoStats(baselineSnapshot.Env, baselineSnapshot.Xgo),
				Outcome:       st.Outcome,
				Benchmarks:    st.Benchmarks,
			})
		}
		report.Baseline = baselineReport
		warnSnapshotEnvMismatch(baselineSnapshot, snapshotEnvFromReport(report), warnf)
		warnSnapshotProjectMismatch(baselineSnapshot, targets, warnf)
	}

	if opts.recordLatest {
		for _, target := range report.Targets {
			if target.Status == "ok" || target.Status == "skipped" {
				continue
			}
			if opts.allowFailed {
				warnf("recording snapshot with failed target %s: %s", targetLabel(target), target.Error)
				continue
			}
			return fmt.Errorf("cannot record perf/latest.json: target %s failed: %s", targetLabel(target), target.Error)
		}
		latestPath, parent, err := recordLatestSnapshot(repoRoot, report)
		if err != nil {
			return fmt.Errorf("record perf snapshot: %w", err)
		}
		if parent != nil {
			fmt.Fprintf(stderr, "recorded perf snapshot: %s (parent %s)\n", latestPath, shortSHA(parent.Commit))
		} else {
			fmt.Fprintf(stderr, "recorded perf snapshot: %s (no parent snapshot)\n", latestPath)
		}
	}

	if baselineWorktree != "" {
		baselineReport := &BaselineReport{
			ResolvedCommit: report.CompareWith.ResolvedCommit,
			Targets:        []TargetReport{},
		}
		for i, target := range baselineTargets {
			tr := executeTarget(targetRunOptions{
				RepoRoot:                repoRoot,
				TmpRoot:                 tmpRoot,
				RunLabel:                "baseline",
				RunIndex:                i,
				XgoBinary:               baselineBin,
				XgoStatsSupported:       baselineSupported,
				Target:                  target,
				BenchPattern:            opts.bench,
				BenchTime:               opts.benchtime,
				Count:                   opts.count,
				RuntimeBench:            opts.runtimeBench,
				RuntimeBenchIncludeRace: opts.runtimeBenchIncludeRace,
				ProjectBench:            opts.projectBench,
				PrivateDetails:          opts.privateDetails,
				Warn:                    warnf,
			})
			baselineReport.Targets = append(baselineReport.Targets, tr)
		}
		report.Baseline = baselineReport
	}

	populateCorpusSummary(report)

	data, err := renderReport(format, report)
	if err != nil {
		return err
	}
	if opts.outSet {
		if err := writeFileAtomic(opts.outFile, data); err != nil {
			return fmt.Errorf("write %s: %w", opts.outFile, err)
		}
	} else {
		if _, err := stdout.Write(data); err != nil {
			return err
		}
	}

	failed := 0
	for _, t := range report.Targets {
		if t.Status != "ok" && t.Status != "skipped" {
			failed++
		}
	}
	if report.Baseline != nil {
		for _, t := range report.Baseline.Targets {
			if t.Status != "ok" && t.Status != "skipped" {
				failed++
			}
		}
	}
	if failed > 0 {
		outName := "stdout"
		if opts.outSet {
			outName = opts.outFile
		}
		fmt.Fprintf(stderr, "warning: %d target(s) failed; report written to %s\n", failed, outName)
	}
	if failed > 0 {
		return fmt.Errorf("%d target(s) failed", failed)
	}
	return nil
}

func renderReport(format outputFormat, report *Report) ([]byte, error) {
	switch format {
	case formatJSON:
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return nil, err
		}
		return append(data, '\n'), nil
	case formatHTML:
		return renderHTML(report)
	default:
		return renderText(report), nil
	}
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".run-benchmark-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func shortSHA(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

var _ = errors.New

func targetLabel(target TargetReport) string {
	if target.Name != "" {
		return target.Name
	}
	if target.Dir != "" {
		return target.Dir
	}
	return target.Package
}
