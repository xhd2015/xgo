package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type targetRunOptions struct {
	RepoRoot                string
	TmpRoot                 string
	RunLabel                string
	RunIndex                int
	XgoBinary               string
	XgoStatsSupported       bool
	Target                  Target
	BenchPattern            string
	BenchTime               string
	Count                   int
	RuntimeBench            bool
	RuntimeBenchIncludeRace bool
	ProjectBench            bool
	PrivateDetails          bool
	Warn                    func(format string, args ...interface{})
}

func buildCompileArgs(xgoStatsPath string, binPath string, target Target) []string {
	args := []string{"test"}
	if xgoStatsPath != "" {
		args = append(args, "--xgo-stats", xgoStatsPath)
	}
	args = append(args,
		"--project-dir", target.ModuleDir,
		"-c", "-o", binPath,
		target.PackageArg,
	)
	return args
}

func buildBenchmarkRunArgs(pattern string, benchTime string, count int) []string {
	return []string{
		"-test.run", "^$",
		"-test.bench", pattern,
		"-test.benchmem",
		"-test.benchtime", benchTime,
		"-test.count", strconv.Itoa(count),
	}
}

func commandExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}

func executeTarget(opts targetRunOptions) TargetReport {
	if opts.Target.Kind == "project" {
		return executeProjectTarget(opts)
	}
	if opts.Target.Kind == "module" {
		return executeModuleTarget(opts)
	}
	if opts.Target.Kind == "private" {
		return executePrivateTarget(opts)
	}
	report := TargetReport{
		Name:       opts.Target.Name,
		Module:     opts.Target.Module,
		Dir:        opts.Target.ModuleRel,
		Package:    opts.Target.PackageImport,
		Kind:       opts.Target.Kind,
		Status:     "ok",
		Benchmarks: []BenchmarkReport{},
	}
	runDir := filepath.Join(opts.TmpRoot, "runs", opts.RunLabel, fmt.Sprintf("%04d", opts.RunIndex+1))
	if err := os.MkdirAll(runDir, 0755); err != nil {
		report.Status = "error"
		report.Error = fmt.Sprintf("create run dir: %v", err)
		return report
	}
	statsPath := filepath.Join(runDir, "xgo-stats.json")
	binPath := filepath.Join(runDir, executableName("bench.test"))
	xgoStatsArg := ""
	if opts.XgoStatsSupported {
		xgoStatsArg = statsPath
	}

	compileArgs := buildCompileArgs(xgoStatsArg, binPath, opts.Target)
	compileOut, compileErrOut, compileWallMs, compileErr := runCommand(opts.RepoRoot, opts.XgoBinary, compileArgs...)
	if compileErr != nil {
		report.Status = "error"
		report.Error = commandError("compile", compileErr, compileErrOut, compileOut)
		report.PhasesMs.Compile = int64Ptr(compileWallMs)
		report.PhasesMs.Total = int64Ptr(compileWallMs)
		if opts.XgoStatsSupported {
			if stats, err := readXgoStats(statsPath); err == nil {
				report.XgoStats = stats
				report.PhasesMs.Prepare = int64Ptr(stats.PhasesMs.Prepare)
				report.PhasesMs.Compile = int64Ptr(stats.PhasesMs.GoExec)
			}
		}
		return report
	}

	if xgoStatsArg != "" {
		stats, err := readXgoStats(statsPath)
		if err != nil {
			if opts.Warn != nil {
				opts.Warn("read xgo stats for %s: %v", opts.Target.PackageImport, err)
			}
		} else {
			report.XgoStats = stats
			report.PhasesMs.Prepare = int64Ptr(stats.PhasesMs.Prepare)
			report.PhasesMs.Compile = int64Ptr(stats.PhasesMs.GoExec)
		}
	}

	runArgs := buildBenchmarkRunArgs(opts.BenchPattern, opts.BenchTime, opts.Count)
	benchOut, benchErrOut, runMs, runErr := runCommand(opts.Target.PackageDir, binPath, runArgs...)
	report.PhasesMs.Run = int64Ptr(runMs)
	if runErr != nil {
		report.Status = "error"
		report.Error = commandError("benchmark", runErr, benchErrOut, benchOut)
		report.PhasesMs.Total = totalPhaseMs(report.PhasesMs, compileWallMs)
		return report
	}
	samples, err := parseBenchmarkOutput(string(benchOut))
	if err != nil {
		report.Status = "error"
		report.Error = fmt.Sprintf("parse benchmark output: %v", err)
		report.PhasesMs.Total = totalPhaseMs(report.PhasesMs, compileWallMs)
		return report
	}
	report.Benchmarks = aggregateBenchmarks(samples)
	report.PhasesMs.Total = totalPhaseMs(report.PhasesMs, compileWallMs)
	return report
}

func executeProjectTarget(opts targetRunOptions) TargetReport {
	p := opts.Target.Project
	report := TargetReport{
		Name:       opts.Target.Name,
		Module:     opts.Target.Module,
		Project:    &SnapshotProject{Repo: p.Repo, Ref: p.Ref},
		Dir:        "projects/" + opts.Target.Name,
		Package:    strings.Join(p.Args, " "),
		Kind:       "project",
		Status:     "ok",
		Benchmarks: []BenchmarkReport{},
	}
	runDir := filepath.Join(opts.TmpRoot, "runs", opts.RunLabel, fmt.Sprintf("%04d", opts.RunIndex+1))
	if err := os.MkdirAll(runDir, 0755); err != nil {
		report.Status = "error"
		report.Error = fmt.Sprintf("create run dir: %v", err)
		return report
	}
	worktreeDir, err := ensureProjectWorktree(opts.TmpRoot, opts.RunLabel, *p)
	if err != nil {
		report.Status = "error"
		report.Error = fmt.Sprintf("prepare project: %v", err)
		return report
	}
	if modulePath, err := readModulePath(worktreeDir); err == nil && modulePath != "" {
		report.Module = modulePath
	}
	statsPath := filepath.Join(runDir, "xgo-stats.json")
	xgoStatsArg := ""
	if opts.XgoStatsSupported {
		xgoStatsArg = statsPath
	}
	args := projectTestArgs(xgoStatsArg, worktreeDir, *p)
	out, errOut, wallMs, runErr := runCommand(opts.RepoRoot, opts.XgoBinary, args...)
	exitCode := commandExitCode(runErr)
	outcome := parseTestOutcome(string(out), exitCode)
	if runErr != nil && outcome.Status != "fail" {
		outcome.Status = "fail"
	}
	report.Outcome = &outcome

	if xgoStatsArg != "" {
		if stats, err := readXgoStats(statsPath); err != nil {
			if opts.Warn != nil {
				opts.Warn("read xgo stats for project %s: %v", p.Name, err)
			}
		} else {
			report.XgoStats = stats
			report.PhasesMs.Prepare = int64Ptr(stats.PhasesMs.Prepare)
			report.PhasesMs.Exec = int64Ptr(stats.PhasesMs.GoExec)
			total := stats.PhasesMs.Prepare + stats.PhasesMs.GoExec
			report.PhasesMs.Total = int64Ptr(total)
		}
	}
	if report.PhasesMs.Total == nil {
		report.PhasesMs.Total = int64Ptr(wallMs)
	}
	if runErr != nil {
		report.Status = "error"
		report.Error = commandError("test", runErr, errOut, out)
		return report
	}
	if outcome.Status != "ok" {
		report.Status = "error"
		report.Error = fmt.Sprintf("test failed: %d package(s) failed", outcome.PackagesFailed)
		return report
	}
	if opts.ProjectBench && (!flagsContainRace(p.Flags) || opts.RuntimeBenchIncludeRace) {
		if err := runBenchmarkPackages(opts, worktreeDir, p.Args, p.Flags, os.Environ(), runDir, &report); err != nil {
			report.Status = "error"
			report.Error = err.Error()
		}
	}
	return report
}

func totalPhaseMs(phases PhasesMs, compileWallMs int64) *int64 {
	if phases.Prepare != nil && phases.Compile != nil && phases.Run != nil {
		v := *phases.Prepare + *phases.Compile + *phases.Run
		return int64Ptr(v)
	}
	if phases.Run != nil {
		v := compileWallMs + *phases.Run
		return int64Ptr(v)
	}
	return int64Ptr(compileWallMs)
}

func buildXgoBinary(srcDir string, outPath string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return 0, err
	}
	stdout, stderr, ms, err := runCommand(srcDir, "go", "build", "-o", outPath, "./cmd/xgo")
	if err != nil {
		return ms, fmt.Errorf("%s", commandError("build xgo", err, stderr, stdout))
	}
	return ms, nil
}

func xgoSupportsStats(repoRoot string, xgoBin string) bool {
	out, errOut, _, err := runCommand(repoRoot, xgoBin, "help")
	if err != nil {
		return false
	}
	return strings.Contains(string(out)+string(errOut), "--xgo-stats")
}

func xgoRevisionInfo(repoRoot string, xgoBin string) XgoInfo {
	var info XgoInfo
	versionOut, _, _, err := runCommand(repoRoot, xgoBin, "version")
	if err == nil {
		info.Version = strings.TrimSpace(string(versionOut))
	}
	revOut, _, _, err := runCommand(repoRoot, xgoBin, "revision")
	if err == nil {
		fields := strings.Fields(strings.TrimSpace(string(revOut)))
		if len(fields) > 0 && info.Version == "" {
			info.Version = fields[0]
		}
		if len(fields) > 1 {
			info.Revision = fields[1]
		}
		if len(fields) > 2 && strings.HasPrefix(fields[2], "BUILD_") {
			if n, err := strconv.Atoi(strings.TrimPrefix(fields[2], "BUILD_")); err == nil {
				info.Number = n
			}
		}
	}
	return info
}
