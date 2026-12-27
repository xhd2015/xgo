package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	privateLatestRelPath  = "perf/local/latest.json"
	privateBaselineDirRel = "perf/local/baseline"
)

var privateNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// parsePrivateProjectSpec parses "DIR" or "DIR:NAME".
// The whole spec is tried as an existing directory first so paths containing
// colons (e.g. Windows drive letters) still work without a name.
func parsePrivateProjectSpec(spec string) (dir string, name string, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", "", fmt.Errorf("--private-project-dir: requires DIR[:NAME]")
	}
	if info, statErr := os.Stat(spec); statErr == nil && info.IsDir() {
		return spec, "", nil
	}
	idx := strings.LastIndex(spec, ":")
	if idx <= 0 || idx == len(spec)-1 {
		return "", "", fmt.Errorf("--private-project-dir %q: directory does not exist (expected DIR or DIR:NAME)", spec)
	}
	dir = spec[:idx]
	name = spec[idx+1:]
	if !privateNameRE.MatchString(name) {
		return "", "", fmt.Errorf("--private-project-dir %q: invalid display name %q (use [A-Za-z0-9._-])", spec, name)
	}
	info, statErr := os.Stat(dir)
	if statErr != nil || !info.IsDir() {
		return "", "", fmt.Errorf("--private-project-dir %q: directory %s does not exist", spec, dir)
	}
	return dir, name, nil
}

// normalizeGitRemote normalizes ssh/https/scp-like git remote URLs to
// "host/owner/repo" (lowercase host, no scheme/user/port/.git/trailing slash).
func normalizeGitRemote(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
	}
	// strip user@ before host (ssh/scp style)
	if at := strings.Index(s, "@"); at >= 0 {
		if slash := strings.Index(s, "/"); slash < 0 || at < slash {
			s = s[at+1:]
		}
	}
	// scp style host:path -> host/path
	if !strings.Contains(s, "/") {
		if colon := strings.Index(s, ":"); colon >= 0 {
			s = s[:colon] + "/" + s[colon+1:]
		}
	} else if colon := strings.Index(s, ":"); colon >= 0 {
		if slash := strings.Index(s, "/"); colon < slash {
			s = s[:colon] + "/" + s[colon+1:]
		}
	}
	parts := strings.SplitN(s, "/", 2)
	host := strings.ToLower(parts[0])
	rest := ""
	if len(parts) == 2 {
		rest = "/" + strings.Trim(parts[1], "/")
	}
	return strings.ToLower(host + rest)
}

func privateNameFromRemote(remote string) string {
	norm := normalizeGitRemote(remote)
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return "private-" + hex.EncodeToString(sum[:])[:6]
}

func shortHash8(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:8]
}

// derivePrivateDisplayName returns a stable default name derived from the
// repository's git origin: private-<sha256(normalizedOrigin)[:6]>.
func derivePrivateDisplayName(dir string, warnf func(format string, args ...interface{})) (string, error) {
	origin, err := runGit(dir, "remote", "get-url", "origin")
	if err == nil && strings.TrimSpace(origin) != "" {
		if name := privateNameFromRemote(origin); name != "" {
			return name, nil
		}
	}
	if warnf != nil {
		warnf("--private-project-dir %s: no git origin; using fallback name", filepath.Base(dir))
	}
	return "", fmt.Errorf("no origin")
}

func splitPrivateArgs(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Fields(s)
}

// resolvePrivateTargets parses --private-project-dir specs into private
// project targets. Paths are never stored in target names or report fields.
func resolvePrivateTargets(repoRoot string, opts *cliOptions, warnf func(format string, args ...interface{})) ([]Target, error) {
	if len(opts.privateProjectDirs) == 0 {
		return nil, nil
	}
	args := splitPrivateArgs(opts.privateProjectArgs)
	if len(args) == 0 {
		args = []string{"./..."}
	}
	flags := splitPrivateArgs(opts.privateProjectFlags)
	usedNames := map[string]string{}
	type pending struct {
		dir      string
		name     string
		explicit bool
	}
	var items []pending
	for _, spec := range opts.privateProjectDirs {
		dir, name, err := parsePrivateProjectSpec(spec)
		if err != nil {
			return nil, err
		}
		absDir, err := filepath.Abs(dir)
		if err != nil {
			return nil, fmt.Errorf("--private-project-dir %q: %w", spec, err)
		}
		if !fileExists(filepath.Join(absDir, "go.mod")) {
			return nil, fmt.Errorf("--private-project-dir %q: go.mod not found in %s", spec, absDir)
		}
		explicit := name != ""
		if name == "" {
			derived, err := derivePrivateDisplayName(absDir, warnf)
			if err != nil {
				name = "private"
			} else {
				name = derived
			}
		}
		items = append(items, pending{dir: absDir, name: name, explicit: explicit})
	}
	var targets []Target
	for _, it := range items {
		name := it.name
		if prev, ok := usedNames[name]; ok {
			if prev == it.dir {
				if warnf != nil {
					warnf("--private-project-dir: duplicate directory for %s, ignoring duplicate", name)
				}
				continue
			}
			// different repository produced the same name: suffix deterministically
			for i := 2; ; i++ {
				candidate := fmt.Sprintf("%s-%d", name, i)
				if _, taken := usedNames[candidate]; !taken {
					if warnf != nil {
						warnf("--private-project-dir: name %s already used, using %s", name, candidate)
					}
					name = candidate
					break
				}
			}
		}
		usedNames[name] = it.dir
		targets = append(targets, Target{
			Name:          "private/" + name,
			Module:        "",
			ModuleDir:     it.dir,
			ModuleRel:     "private/" + name,
			PackageDir:    it.dir,
			PackageRel:    ".",
			PackageArg:    strings.Join(args, " "),
			PackageImport: strings.Join(args, " "),
			Kind:          "private",
			Args:          append([]string(nil), args...),
			Flags:         append([]string(nil), flags...),
		})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })
	return targets, nil
}

func hasPrivateTarget(targets []Target) bool {
	for _, t := range targets {
		if t.Kind == "private" {
			return true
		}
	}
	return false
}

func hasPrivateTargetReports(targets []TargetReport) bool {
	for _, t := range targets {
		if t.Kind == "private" || t.Private {
			return true
		}
	}
	return false
}

// ensurePrivateReportPath rejects writing reports with private targets into
// tracked repository paths. Reports must be inside a gitignored path or
// outside the repository.
func ensurePrivateReportPath(repoRoot string, outFile string) error {
	absOut, err := filepath.Abs(outFile)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(repoRoot, absOut)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return nil
	}
	rel = filepath.ToSlash(rel)
	if _, err := runGit(repoRoot, "check-ignore", "-q", rel); err == nil {
		return nil
	}
	return fmt.Errorf("report path %s is not gitignored; private project reports must be written under perf/local/ or outside the repository", rel)
}

func sanitizePrivateStats(stats *XgoRunStats, moduleDir string) {
	if stats == nil {
		return
	}
	stats.ProjectDir = ""
	stats.MainModule = ""
	stats.GOROOT = ""
	stats.Args = nil
	if moduleDir != "" {
		clean := moduleDir + string(filepath.Separator)
		for i := range stats.Caches {
			if strings.Contains(stats.Caches[i].Path, moduleDir) || strings.Contains(stats.Caches[i].Path, clean) {
				stats.Caches[i].Path = ""
			}
		}
	}
	for i := range stats.Caches {
		if stats.Caches[i].Name == "project-xgo-gen" {
			stats.Caches[i].Path = ""
		}
	}
}

func redactPrivateBenchmarks(benchmarks []BenchmarkReport) {
	for i := range benchmarks {
		orig := benchmarks[i].FullName
		if orig == "" {
			orig = benchmarks[i].Name
		}
		alias := "bench-" + shortHash8(orig)
		benchmarks[i].Name = alias
		benchmarks[i].FullName = alias
	}
	sort.Slice(benchmarks, func(i, j int) bool { return benchmarks[i].Name < benchmarks[j].Name })
}

func executePrivateTarget(opts targetRunOptions) TargetReport {
	target := opts.Target
	report := TargetReport{
		Name:       target.Name,
		Dir:        target.ModuleRel,
		Package:    strings.Join(target.Args, " "),
		Kind:       "private",
		Mode:       "xgo",
		Status:     "ok",
		Private:    true,
		Benchmarks: []BenchmarkReport{},
	}
	runDir := filepath.Join(opts.TmpRoot, "runs", opts.RunLabel, "private", strings.TrimPrefix(target.Name, "private/"))
	if strings.HasPrefix(target.Name, "private/") {
		runDir = filepath.Join(opts.TmpRoot, "runs", opts.RunLabel, "private", target.Name[len("private/"):])
	}
	if err := os.MkdirAll(runDir, 0755); err != nil {
		report.Status = "error"
		report.Error = fmt.Sprintf("create run dir: %v", err)
		return report
	}
	env := append(os.Environ(), target.Env...)
	statsPath := filepath.Join(runDir, "xgo-stats.json")
	args := []string{"test"}
	if opts.XgoStatsSupported {
		args = append(args, "--xgo-stats", statsPath, "--project-dir", target.ModuleDir)
	}
	args = append(args, target.Flags...)
	args = append(args, "-count=1")
	if !hasTimeoutFlag(target.Flags) {
		args = append(args, "-timeout=60s")
	}
	args = append(args, target.Args...)
	out, errOut, wallMs, runErr := runCommandWithEnv(opts.RepoRoot, env, opts.XgoBinary, args...)
	exitCode := commandExitCode(runErr)
	outcome := parseTestOutcome(string(out), exitCode)
	if runErr != nil && outcome.Status != "fail" {
		outcome.Status = "fail"
	}
	report.Outcome = &outcome
	if opts.XgoStatsSupported {
		if stats, err := readXgoStats(statsPath); err == nil {
			sanitizePrivateStats(stats, target.ModuleDir)
			report.XgoStats = stats
			report.PhasesMs.Prepare = int64Ptr(stats.PhasesMs.Prepare)
			report.PhasesMs.Exec = int64Ptr(stats.PhasesMs.GoExec)
			total := stats.PhasesMs.Prepare + stats.PhasesMs.GoExec
			report.PhasesMs.Total = int64Ptr(total)
		} else if opts.Warn != nil {
			opts.Warn("read xgo stats for private target %s: %v", target.Name, err)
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
	if opts.ProjectBench {
		if err := runBenchmarkPackages(opts, target.ModuleDir, target.Args, target.Flags, env, runDir, &report); err != nil {
			report.Status = "error"
			report.Error = err.Error()
			return report
		}
	}
	if opts.PrivateDetails {
		if modulePath, err := readModulePath(target.ModuleDir); err == nil {
			report.Module = modulePath
		}
	} else {
		redactPrivateBenchmarks(report.Benchmarks)
	}
	return report
}
