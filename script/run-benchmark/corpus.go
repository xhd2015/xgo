package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// runtimeTestConfig mirrors script/run-test's TestConfig JSON (list --json).
type runtimeTestConfig struct {
	Dir             string
	UsePlainGo      bool
	UsePrebuiltXgo  bool
	BuildOnly       bool
	Go              string
	GoMax           string
	Args            []string
	Flags           []string
	VendorIfMissing bool
	Env             []string
	Skip            string
}

func parseRuntimeTestList(data []byte) ([]runtimeTestConfig, error) {
	var configs []runtimeTestConfig
	if err := json.Unmarshal(data, &configs); err != nil {
		return nil, fmt.Errorf("parse runtime test list: %w", err)
	}
	var out []runtimeTestConfig
	for _, cfg := range configs {
		dir := filepath.ToSlash(strings.TrimSpace(cfg.Dir))
		dir = strings.TrimPrefix(dir, "./")
		dir = filepath.ToSlash(filepath.Clean(dir))
		if dir != "runtime/test" && !strings.HasPrefix(dir, "runtime/test/") {
			continue
		}
		if len(cfg.Args) == 0 {
			cfg.Args = []string{"./..."}
		}
		cfg.Dir = dir
		out = append(out, cfg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dir < out[j].Dir })
	return out, nil
}

var loadRuntimeTestListFunc = loadRuntimeTestList

func loadRuntimeTestList(repoRoot string) ([]runtimeTestConfig, error) {
	out, errOut, _, err := runCommandWithEnv(repoRoot, sanitizedGitEnv(os.Environ()),
		"go", "run", "./script/run-test", "list", "--json")
	if err != nil {
		msg := strings.TrimSpace(string(errOut))
		if msg == "" {
			msg = strings.TrimSpace(string(out))
		}
		if msg != "" {
			return nil, fmt.Errorf("run-test list --json: %s: %w", msg, err)
		}
		return nil, fmt.Errorf("run-test list --json: %w", err)
	}
	return parseRuntimeTestList(out)
}

func runtimeTestTargets(repoRoot string, filter string, warnf func(format string, args ...interface{})) ([]Target, error) {
	configs, err := loadRuntimeTestListFunc(repoRoot)
	if err != nil {
		return nil, err
	}
	var re *regexp.Regexp
	if strings.TrimSpace(filter) != "" {
		re, err = regexp.Compile(filter)
		if err != nil {
			return nil, fmt.Errorf("--runtime-test-filter: invalid regexp %q: %w", filter, err)
		}
	}
	var targets []Target
	for _, cfg := range configs {
		if re != nil && !re.MatchString(cfg.Dir) {
			continue
		}
		moduleDir := filepath.Join(repoRoot, filepath.FromSlash(cfg.Dir))
		info, statErr := os.Stat(moduleDir)
		if statErr != nil || !info.IsDir() {
			if warnf != nil {
				warnf("runtime test module %s not found, skipping", cfg.Dir)
			}
			continue
		}
		modulePath, _ := readModulePath(moduleDir)
		displayArgs := strings.Join(cfg.Args, " ")
		targets = append(targets, Target{
			Name:          cfg.Dir,
			Module:        modulePath,
			ModuleDir:     moduleDir,
			ModuleRel:     cfg.Dir,
			PackageDir:    moduleDir,
			PackageRel:    ".",
			PackageArg:    displayArgs,
			PackageImport: displayArgs,
			Kind:          "module",
			Args:          append([]string(nil), cfg.Args...),
			Flags:         append([]string(nil), cfg.Flags...),
			Env:           append([]string(nil), cfg.Env...),
			PlainGo:       cfg.UsePlainGo,
			BuildOnly:     cfg.BuildOnly,
			Skip:          cfg.Skip,
		})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].ModuleRel < targets[j].ModuleRel })
	return targets, nil
}

func flagsContainRace(flags []string) bool {
	for _, f := range flags {
		if f == "-race" || f == "--race" {
			return true
		}
	}
	return false
}

// findBenchmarkPackages returns module-relative package dirs that define Benchmark functions.
func findBenchmarkPackages(moduleDir string) ([]string, error) {
	found := make(map[string]bool)
	err := filepath.WalkDir(moduleDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == moduleDir {
				return nil
			}
			if d.Name() == "go.mod" || fileExists(filepath.Join(path, "go.mod")) {
				return filepath.SkipDir
			}
			switch d.Name() {
			case ".git", "vendor", "tmp", ".xgo", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if benchmarkFuncRE.Match(data) {
			rel, relErr := filepath.Rel(moduleDir, filepath.Dir(path))
			if relErr != nil {
				return relErr
			}
			found[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(found))
	for dir := range found {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	return dirs, nil
}

func findBenchmarkPackagesScoped(moduleDir string, args []string) ([]string, error) {
	if len(args) == 0 {
		return findBenchmarkPackages(moduleDir)
	}
	found := map[string]bool{}
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		if arg == "" || strings.HasPrefix(arg, "-") {
			continue
		}
		pattern := strings.TrimPrefix(filepath.ToSlash(arg), "./")
		if pattern == "." || pattern == "" {
			ok, err := dirHasBenchmark(moduleDir)
			if err != nil {
				return nil, err
			}
			if ok {
				found["."] = true
			}
			continue
		}
		if strings.HasSuffix(pattern, "/...") || pattern == "..." {
			rootRel := strings.TrimSuffix(pattern, "/...")
			if rootRel == "..." {
				rootRel = ""
			}
			rootDir := filepath.Join(moduleDir, filepath.FromSlash(rootRel))
			sub, err := findBenchmarkPackages(rootDir)
			if err != nil {
				return nil, err
			}
			for _, rel := range sub {
				joined := rel
				if rootRel != "" {
					if rel == "." {
						joined = rootRel
					} else {
						joined = rootRel + "/" + rel
					}
				}
				found[joined] = true
			}
			continue
		}
		dir := filepath.Join(moduleDir, filepath.FromSlash(pattern))
		ok, err := dirHasBenchmark(dir)
		if err != nil {
			return nil, err
		}
		if ok {
			found[pattern] = true
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	dirs := make([]string, 0, len(found))
	for dir := range found {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	return dirs, nil
}

func executeModuleTarget(opts targetRunOptions) TargetReport {
	target := opts.Target
	report := TargetReport{
		Name:       target.Name,
		Module:     target.Module,
		Dir:        target.ModuleRel,
		Package:    strings.Join(target.Args, " "),
		Kind:       "module",
		Mode:       "xgo",
		Status:     "ok",
		BuildOnly:  target.BuildOnly,
		Benchmarks: []BenchmarkReport{},
	}
	if target.Skip != "" {
		report.Status = "skipped"
		report.Error = target.Skip
		return report
	}
	if target.PlainGo {
		report.Mode = "plain"
	}
	runDir := filepath.Join(opts.TmpRoot, "runs", opts.RunLabel, fmt.Sprintf("%04d", opts.RunIndex+1))
	if err := os.MkdirAll(runDir, 0755); err != nil {
		report.Status = "error"
		report.Error = fmt.Sprintf("create run dir: %v", err)
		return report
	}
	env := append(os.Environ(), target.Env...)
	statsPath := filepath.Join(runDir, "xgo-stats.json")
	args := []string{"test"}
	if !target.PlainGo && opts.XgoStatsSupported {
		args = append(args, "--xgo-stats", statsPath, "--project-dir", target.ModuleDir)
	}
	args = append(args, target.Flags...)
	if target.BuildOnly {
		buildOut := filepath.Join(runDir, "buildout")
		if err := os.MkdirAll(buildOut, 0755); err != nil {
			report.Status = "error"
			report.Error = fmt.Sprintf("create build dir: %v", err)
			return report
		}
		args = append(args, "-c", "-o", buildOut)
	} else {
		args = append(args, "-count=1")
		if !hasTimeoutFlag(target.Flags) {
			args = append(args, "-timeout=60s")
		}
		args = append(args, target.Args...)
	}
	bin := opts.XgoBinary
	execDir := opts.RepoRoot
	if target.PlainGo {
		bin = "go"
		execDir = target.ModuleDir
	}
	out, errOut, wallMs, runErr := runCommandWithEnv(execDir, env, bin, args...)
	exitCode := commandExitCode(runErr)
	if !target.BuildOnly {
		outcome := parseTestOutcome(string(out), exitCode)
		if runErr != nil && outcome.Status != "fail" {
			outcome.Status = "fail"
		}
		report.Outcome = &outcome
	}

	if !target.PlainGo && opts.XgoStatsSupported && statsPath != "" {
		if stats, err := readXgoStats(statsPath); err == nil {
			report.XgoStats = stats
			report.PhasesMs.Prepare = int64Ptr(stats.PhasesMs.Prepare)
			report.PhasesMs.Exec = int64Ptr(stats.PhasesMs.GoExec)
			total := stats.PhasesMs.Prepare + stats.PhasesMs.GoExec
			report.PhasesMs.Total = int64Ptr(total)
		} else if opts.Warn != nil {
			opts.Warn("read xgo stats for %s: %v", target.Name, err)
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
	if !target.BuildOnly && report.Outcome != nil && report.Outcome.Status != "ok" {
		report.Status = "error"
		report.Error = fmt.Sprintf("test failed: %d package(s) failed", report.Outcome.PackagesFailed)
		return report
	}

	if !target.PlainGo && !target.BuildOnly && opts.RuntimeBench &&
		(!flagsContainRace(target.Flags) || opts.RuntimeBenchIncludeRace) {
		if err := runModuleBenchmarks(opts, target, runDir, env, &report); err != nil {
			report.Status = "error"
			report.Error = err.Error()
		}
	}
	return report
}

func hasTimeoutFlag(flags []string) bool {
	for _, f := range flags {
		if f == "-timeout" || f == "--timeout" || strings.HasPrefix(f, "-timeout=") || strings.HasPrefix(f, "--timeout=") {
			return true
		}
	}
	return false
}

func runModuleBenchmarks(opts targetRunOptions, target Target, runDir string, env []string, report *TargetReport) error {
	return runBenchmarkPackages(opts, target.ModuleDir, target.Args, target.Flags, env, runDir, report)
}

func runBenchmarkPackages(opts targetRunOptions, moduleDir string, args []string, flags []string, env []string, runDir string, report *TargetReport) error {
	pkgs, err := findBenchmarkPackagesScoped(moduleDir, args)
	if err != nil {
		return fmt.Errorf("find benchmark packages: %w", err)
	}
	if len(pkgs) == 0 {
		return nil
	}
	benchRoot := filepath.Join(runDir, "bench")
	if err := os.MkdirAll(benchRoot, 0755); err != nil {
		return fmt.Errorf("create bench dir: %w", err)
	}
	totals := PhasesMs{}
	for idx, rel := range pkgs {
		pkgDir := filepath.Join(moduleDir, filepath.FromSlash(rel))
		pkgArg := "."
		if rel != "." {
			pkgArg = "./" + rel
		}
		pkgWork := filepath.Join(benchRoot, fmt.Sprintf("%02d", idx+1))
		if err := os.MkdirAll(pkgWork, 0755); err != nil {
			return err
		}
		statsPath := filepath.Join(pkgWork, "xgo-stats.json")
		binPath := filepath.Join(pkgWork, executableName("bench.test"))
		compileArgs := []string{"test", "--xgo-stats", statsPath, "--project-dir", moduleDir}
		compileArgs = append(compileArgs, flags...)
		compileArgs = append(compileArgs, "-c", "-o", binPath, pkgArg)
		cOut, cErrOut, cWall, cErr := runCommandWithEnv(opts.RepoRoot, env, opts.XgoBinary, compileArgs...)
		if cErr != nil {
			return fmt.Errorf("bench compile %s: %s", pkgArg, commandError("compile", cErr, cErrOut, cOut))
		}
		if stats, statErr := readXgoStats(statsPath); statErr == nil {
			prep := stats.PhasesMs.Prepare
			totals.Prepare = sumInt64Ptr(totals.Prepare, prep)
			totals.Compile = sumInt64Ptr(totals.Compile, stats.PhasesMs.GoExec)
		} else {
			totals.Compile = sumInt64Ptr(totals.Compile, cWall)
		}
		runArgs := buildBenchmarkRunArgs(opts.BenchPattern, opts.BenchTime, opts.Count)
		bOut, bErrOut, bWall, bErr := runCommandWithEnv(pkgDir, env, binPath, runArgs...)
		if bErr != nil {
			return fmt.Errorf("bench run %s: %s", pkgArg, commandError("benchmark", bErr, bErrOut, bOut))
		}
		totals.Run = sumInt64Ptr(totals.Run, bWall)
		raw, parseErr := parseBenchmarkOutput(filterBenchmarkNoiseLines(string(bOut)))
		if parseErr != nil {
			return fmt.Errorf("parse benchmark output for %s: %w", pkgArg, parseErr)
		}
		agg := aggregateBenchmarks(raw)
		for i := range agg {
			if rel != "." {
				agg[i].Name = rel + "::" + agg[i].Name
				agg[i].FullName = rel + "::" + agg[i].FullName
			}
		}
		report.Benchmarks = append(report.Benchmarks, agg...)
	}
	sort.Slice(report.Benchmarks, func(i, j int) bool { return report.Benchmarks[i].Name < report.Benchmarks[j].Name })
	total := int64(0)
	for _, p := range []*int64{totals.Prepare, totals.Compile, totals.Run} {
		if p != nil {
			total += *p
		}
	}
	totals.Total = int64Ptr(total)
	report.BenchPhasesMs = &totals
	return nil
}

// filterBenchmarkNoiseLines drops benchmark-name lines that have no ns/op
// metric, e.g. subprocess stdout written between the benchmark name and its
// result line. Valid result lines always contain "ns/op".
func filterBenchmarkNoiseLines(output string) string {
	lines := strings.Split(output, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Benchmark") && !strings.Contains(trimmed, "ns/op") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func sumInt64Ptr(dst *int64, v int64) *int64 {
	var cur int64
	if dst != nil {
		cur = *dst
	}
	return int64Ptr(cur + v)
}
