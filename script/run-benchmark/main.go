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
	outFile     string
	outSet      bool
	bench       string
	benchtime   string
	count       int
	compareWith string
	projects    []string
	targets     []string
	help        bool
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
  --project NAME          repeatable; predefined project: chi, cobra, echo, gin, pocketbase
  -h, --help              show this help

Baseline worktrees are cached under tmp/benchmark/baseline/<sha>
(git clean -xfd removes them).
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func parseCLI(args []string) (*cliOptions, error) {
	opts := &cliOptions{bench: ".", benchtime: "1s", count: 3}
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

	tmpRoot := filepath.Join(repoRoot, "tmp", "benchmark")
	if err := os.MkdirAll(tmpRoot, 0755); err != nil {
		return err
	}
	warnf := func(format string, args ...interface{}) {
		fmt.Fprintf(stderr, "warning: "+format+"\n", args...)
	}
	targets, err := resolveTargetsWithProjects(repoRoot, opts, warnf)
	if err != nil {
		return err
	}

	currentBin := filepath.Join(tmpRoot, "bin", "xgo-current")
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
		Targets:       []TargetReport{},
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
		baselineBin = filepath.Join(tmpRoot, "bin", "xgo-"+shortSHA(cw.ResolvedCommit))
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
			bt, err := overlayTargetToBaseline(repoRoot, baselineWorktree, target)
			if err != nil {
				return err
			}
			baselineTargets[i] = bt
		}
	}

	for i, target := range targets {
		tr := executeTarget(targetRunOptions{
			RepoRoot:          repoRoot,
			TmpRoot:           tmpRoot,
			RunLabel:          "current",
			RunIndex:          i,
			XgoBinary:         currentBin,
			XgoStatsSupported: true,
			Target:            target,
			BenchPattern:      opts.bench,
			BenchTime:         opts.benchtime,
			Count:             opts.count,
			Warn:              warnf,
		})
		report.Targets = append(report.Targets, tr)
	}

	if baselineWorktree != "" {
		baselineReport := &BaselineReport{
			ResolvedCommit: report.CompareWith.ResolvedCommit,
			Targets:        []TargetReport{},
		}
		for i, target := range baselineTargets {
			tr := executeTarget(targetRunOptions{
				RepoRoot:          repoRoot,
				TmpRoot:           tmpRoot,
				RunLabel:          "baseline",
				RunIndex:          i,
				XgoBinary:         baselineBin,
				XgoStatsSupported: baselineSupported,
				Target:            target,
				BenchPattern:      opts.bench,
				BenchTime:         opts.benchtime,
				Count:             opts.count,
				Warn:              warnf,
			})
			baselineReport.Targets = append(baselineReport.Targets, tr)
		}
		report.Baseline = baselineReport
	}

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
		if t.Status != "ok" {
			failed++
		}
	}
	if report.Baseline != nil {
		for _, t := range report.Baseline.Targets {
			if t.Status != "ok" {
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
