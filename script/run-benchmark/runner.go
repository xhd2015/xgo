package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type targetRunOptions struct {
	RepoRoot          string
	TmpRoot           string
	RunLabel          string
	RunIndex          int
	XgoBinary         string
	XgoStatsSupported bool
	Target            Target
	BenchPattern      string
	BenchTime         string
	Count             int
	Warn              func(format string, args ...interface{})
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

func executeTarget(opts targetRunOptions) TargetReport {
	report := TargetReport{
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
	binPath := filepath.Join(runDir, "bench.test")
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
