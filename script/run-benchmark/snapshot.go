package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const (
	snapshotSchemaVersion = 1
	snapshotKind          = "xgo-perf-baseline"
	snapshotVersionLatest = "latest"

	snapshotLatestRelPath   = "perf/latest.json"
	snapshotBaselineDirRel  = "perf/baseline"
	snapshotSelectionMedian = "median"
)

var defaultRecordProjects = []string{"gin", "chi", "echo", "cobra"}

const defaultRecordInternalTarget = "./script/run-benchmark/testdata/bench"

type SnapshotEnv struct {
	GoVersion string `json:"goVersion,omitempty"`
	GOOS      string `json:"goos,omitempty"`
	GOARCH    string `json:"goarch,omitempty"`
	CPUS      int    `json:"cpus,omitempty"`
}

type SnapshotProject struct {
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
}

// SnapshotStats keeps only deterministic instrumentation counters.
type SnapshotStats struct {
	Packages XgoPackageStats `json:"packages"`
	Files    XgoFileStats    `json:"files"`
	Overlay  XgoOverlayStats `json:"overlay"`
	Runtime  XgoRuntimeStats `json:"runtime"`
}

type SnapshotTarget struct {
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	Module        string            `json:"module,omitempty"`
	Dir           string            `json:"dir,omitempty"`
	Package       string            `json:"package,omitempty"`
	Mode          string            `json:"mode,omitempty"`
	Status        string            `json:"status,omitempty"`
	BuildOnly     bool              `json:"buildOnly,omitempty"`
	Private       bool              `json:"private,omitempty"`
	Error         string            `json:"error,omitempty"`
	Project       *SnapshotProject  `json:"project,omitempty"`
	Outcome       *TestOutcome      `json:"outcome,omitempty"`
	PhasesMs      PhasesMs          `json:"phasesMs"`
	BenchPhasesMs *PhasesMs         `json:"benchPhasesMs,omitempty"`
	Benchmarks    []BenchmarkReport `json:"benchmarks,omitempty"`
	Stats         *SnapshotStats    `json:"stats,omitempty"`
}

type PerfSnapshot struct {
	SchemaVersion int     `json:"schemaVersion"`
	Kind          string  `json:"kind"`
	Version       string  `json:"version"`
	CoreVersion   string  `json:"coreVersion,omitempty"`
	Xgo           XgoInfo `json:"xgo"`

	Commit        string `json:"commit"`
	CommitSubject string `json:"commitSubject,omitempty"`
	Dirty         bool   `json:"dirty"`
	Note          string `json:"note,omitempty"`

	ParentCommit   string `json:"parentCommit,omitempty"`
	ParentVersion  string `json:"parentVersion,omitempty"`
	ParentSnapshot string `json:"parentSnapshot,omitempty"`
	ParentDirty    bool   `json:"parentDirty,omitempty"`

	Env       SnapshotEnv `json:"env"`
	Runs      int         `json:"runs"`
	Selection string      `json:"selection"`

	Partial        bool           `json:"partial,omitempty"`
	FailedTargets  []string       `json:"failedTargets,omitempty"`
	SkippedTargets []string       `json:"skippedTargets,omitempty"`
	Summary        *CorpusSummary `json:"summary,omitempty"`

	Targets []SnapshotTarget `json:"targets"`
}

func snapshotStatsFromXgoStats(stats *XgoRunStats) *SnapshotStats {
	if stats == nil {
		return nil
	}
	return &SnapshotStats{
		Packages: stats.Packages,
		Files:    stats.Files,
		Overlay:  stats.Overlay,
		Runtime:  stats.Runtime,
	}
}

func (s *SnapshotStats) toXgoStats(env SnapshotEnv, xgo XgoInfo) *XgoRunStats {
	if s == nil {
		return nil
	}
	return &XgoRunStats{
		SchemaVersion: 1,
		Kind:          "xgo-run-stats",
		Xgo:           XgoStatsInfo{Version: xgo.Version, Revision: xgo.Revision, Number: xgo.Number},
		GoVersion:     env.GoVersion,
		GOOS:          env.GOOS,
		GOARCH:        env.GOARCH,
		Status:        "ok",
		Packages:      s.Packages,
		Files:         s.Files,
		Overlay:       s.Overlay,
		Runtime:       s.Runtime,
	}
}

func snapshotEnvFromReport(report *Report) SnapshotEnv {
	env := SnapshotEnv{CPUS: runtime.NumCPU()}
	for _, target := range report.Targets {
		if target.XgoStats == nil {
			continue
		}
		if env.GoVersion == "" {
			env.GoVersion = target.XgoStats.GoVersion
		}
		if env.GOOS == "" {
			env.GOOS = target.XgoStats.GOOS
		}
		if env.GOARCH == "" {
			env.GOARCH = target.XgoStats.GOARCH
		}
	}
	return env
}

type snapshotMeta struct {
	Version        string
	Commit         string
	CommitSubject  string
	Dirty          bool
	Note           string
	ParentCommit   string
	ParentVersion  string
	ParentSnapshot string
	ParentDirty    bool
}

func buildSnapshot(report *Report, meta snapshotMeta) *PerfSnapshot {
	snapshot := &PerfSnapshot{
		SchemaVersion:  snapshotSchemaVersion,
		Kind:           snapshotKind,
		Version:        meta.Version,
		Xgo:            report.Xgo,
		Commit:         meta.Commit,
		CommitSubject:  meta.CommitSubject,
		Dirty:          meta.Dirty,
		Note:           meta.Note,
		ParentCommit:   meta.ParentCommit,
		ParentVersion:  meta.ParentVersion,
		ParentSnapshot: meta.ParentSnapshot,
		ParentDirty:    meta.ParentDirty,
		Env:            snapshotEnvFromReport(report),
		Runs:           report.Runs,
		Selection:      snapshotSelectionMedian,
	}
	for _, target := range report.Targets {
		st := SnapshotTarget{
			Name:          target.Name,
			Kind:          target.Kind,
			Mode:          target.Mode,
			Status:        target.Status,
			BuildOnly:     target.BuildOnly,
			Private:       target.Private,
			Error:         target.Error,
			Module:        target.Module,
			Dir:           target.Dir,
			Package:       target.Package,
			Outcome:       target.Outcome,
			PhasesMs:      target.PhasesMs,
			BenchPhasesMs: target.BenchPhasesMs,
			Benchmarks:    target.Benchmarks,
			Stats:         snapshotStatsFromXgoStats(target.XgoStats),
		}
		if st.Name == "" {
			st.Name = snapshotTargetName(target)
		}
		if project := target.Project; project != nil {
			st.Project = &SnapshotProject{Repo: project.Repo, Ref: project.Ref}
		}
		snapshot.Targets = append(snapshot.Targets, st)
	}
	if summary := buildCorpusSummary(report.Targets); summary != nil {
		snapshot.Summary = summary
		if summary.Failed > 0 {
			snapshot.Partial = true
			snapshot.FailedTargets = append([]string(nil), summary.FailedModules...)
		}
		if len(summary.SkippedModules) > 0 {
			snapshot.SkippedTargets = append([]string(nil), summary.SkippedModules...)
		}
	}
	return snapshot
}

func snapshotTargetName(target TargetReport) string {
	if target.Kind == "project" && target.Name != "" {
		return "project/" + target.Name
	}
	return "internal/" + target.Dir
}

func (s *PerfSnapshot) baselineTargets() []TargetReport {
	targets := make([]TargetReport, 0, len(s.Targets))
	for _, st := range s.Targets {
		status := st.Status
		if status == "" {
			status = "ok"
		}
		tr := TargetReport{
			Name:          st.Name,
			Module:        st.Module,
			Dir:           st.Dir,
			Package:       st.Package,
			Kind:          st.Kind,
			Mode:          st.Mode,
			Status:        status,
			BuildOnly:     st.BuildOnly,
			Private:       st.Private,
			Error:         st.Error,
			PhasesMs:      st.PhasesMs,
			BenchPhasesMs: st.BenchPhasesMs,
			XgoStats:      st.Stats.toXgoStats(s.Env, s.Xgo),
			Outcome:       st.Outcome,
			Benchmarks:    st.Benchmarks,
		}
		if tr.Benchmarks == nil {
			tr.Benchmarks = []BenchmarkReport{}
		}
		targets = append(targets, tr)
	}
	return targets
}

func (s *PerfSnapshot) targetFor(current TargetReport) *SnapshotTarget {
	name := current.Name
	if name == "" {
		name = snapshotTargetName(current)
	}
	for i := range s.Targets {
		st := &s.Targets[i]
		if st.Name == name && (st.Kind == "" || st.Kind == current.Kind) {
			return st
		}
	}
	for i := range s.Targets {
		st := &s.Targets[i]
		if st.Kind == current.Kind && st.Dir == current.Dir && st.Package == current.Package {
			return st
		}
	}
	return nil
}

func writeSnapshot(path string, snapshot *PerfSnapshot) error {
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

func readSnapshot(path string) (*PerfSnapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snapshot PerfSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("parse baseline snapshot %s: %w", path, err)
	}
	if snapshot.Kind != snapshotKind {
		return nil, fmt.Errorf("baseline snapshot %s: kind = %q, want %q", path, snapshot.Kind, snapshotKind)
	}
	if snapshot.SchemaVersion != snapshotSchemaVersion {
		return nil, fmt.Errorf("baseline snapshot %s: schemaVersion = %d, want %d", path, snapshot.SchemaVersion, snapshotSchemaVersion)
	}
	if len(snapshot.Targets) == 0 {
		return nil, fmt.Errorf("baseline snapshot %s: no targets", path)
	}
	return &snapshot, nil
}

func snapshotLatestPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(snapshotLatestRelPath))
}

func snapshotBaselinePath(repoRoot string, version string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(snapshotBaselineDirRel), version+".json")
}

func resolveBaselineSnapshotPath(repoRoot string, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("--compare-baseline: requires a non-empty path")
	}
	if ref == snapshotVersionLatest {
		return snapshotLatestPath(repoRoot), nil
	}
	if filepath.IsAbs(ref) {
		return ref, nil
	}
	if _, err := os.Stat(ref); err == nil {
		return ref, nil
	}
	candidate := filepath.Join(repoRoot, filepath.FromSlash(ref))
	if _, err := os.Stat(candidate); err == nil {
		return candidate, nil
	}
	return "", fmt.Errorf("baseline snapshot %q not found", ref)
}

func workingTreeDirty(repoRoot string) bool {
	out, err := runGit(repoRoot, "status", "--porcelain")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		path := strings.TrimSpace(line[2:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = path[idx+4:]
		}
		if strings.HasPrefix(path, "perf/") {
			continue
		}
		return true
	}
	return false
}

func gitSnapshotMeta(repoRoot string) (commit string, subject string, dirty bool) {
	commit, _ = runGit(repoRoot, "rev-parse", "HEAD")
	subject, _ = runGit(repoRoot, "log", "-1", "--format=%s")
	return commit, subject, workingTreeDirty(repoRoot)
}

// recordLatestSnapshot writes perf/latest.json from the current report. When a
// previous latest.json exists it becomes the parent of the new snapshot.
func recordLatestSnapshot(repoRoot string, report *Report) (path string, parent *PerfSnapshot, err error) {
	latestPath := snapshotLatestPath(repoRoot)
	archiveDir := filepath.Join(repoRoot, filepath.FromSlash(snapshotBaselineDirRel))
	if hasPrivateTargetReports(report.Targets) {
		latestPath = filepath.Join(repoRoot, filepath.FromSlash(privateLatestRelPath))
		archiveDir = filepath.Join(repoRoot, filepath.FromSlash(privateBaselineDirRel))
	}
	if existing, readErr := readSnapshot(latestPath); readErr == nil {
		parent = existing
	} else if archived, _, archiveErr := latestArchivedSnapshotIn(archiveDir); archiveErr == nil {
		parent = archived
	}
	commit, subject, dirty := gitSnapshotMeta(repoRoot)
	meta := snapshotMeta{
		Version:       snapshotVersionLatest,
		Commit:        commit,
		CommitSubject: subject,
		Dirty:         dirty,
	}
	if parent != nil {
		meta.ParentCommit = parent.Commit
		meta.ParentDirty = parent.Dirty
		if parent.Version != "" && parent.Version != snapshotVersionLatest {
			meta.ParentVersion = parent.Version
			meta.ParentSnapshot = filepath.ToSlash(filepath.Join(snapshotBaselineDirRel, parent.Version+".json"))
		} else if parent.Version == snapshotVersionLatest {
			meta.ParentSnapshot = snapshotLatestRelPath
		}
	}
	snapshot := buildSnapshot(report, meta)
	if err := writeSnapshot(latestPath, snapshot); err != nil {
		return "", parent, err
	}
	return latestPath, parent, nil
}

// latestArchivedSnapshot returns the newest archived baseline snapshot, if any.
func latestArchivedSnapshot(repoRoot string) (*PerfSnapshot, string, error) {
	return latestArchivedSnapshotIn(filepath.Join(repoRoot, filepath.FromSlash(snapshotBaselineDirRel)))
}

func latestArchivedSnapshotIn(dir string) (*PerfSnapshot, string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, "", err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		names = append(names, strings.TrimSuffix(entry.Name(), ".json"))
	}
	if len(names) == 0 {
		return nil, "", fmt.Errorf("no archived baseline snapshots under %s", dir)
	}
	sortVersionNamesDesc(names)
	for _, name := range names {
		path := filepath.Join(dir, name+".json")
		snapshot, err := readSnapshot(path)
		if err != nil {
			continue
		}
		if snapshot.Version == "" {
			snapshot.Version = name
		}
		return snapshot, path, nil
	}
	return nil, "", fmt.Errorf("no readable baseline snapshots under %s", dir)
}

// sortVersionNamesDesc sorts version-like names descending: v1.10.0 before v1.9.0.
func sortVersionNamesDesc(names []string) {
	sort.Slice(names, func(i, j int) bool {
		a, b := versionParts(names[i]), versionParts(names[j])
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] > b[k]
			}
		}
		if len(a) != len(b) {
			return len(a) > len(b)
		}
		return names[i] > names[j]
	})
}

func versionParts(name string) []int {
	var parts []int
	for _, field := range strings.FieldsFunc(name, func(r rune) bool { return r == '.' || r == '-' || r == '_' }) {
		digits := strings.TrimLeft(field, "v")
		if n, err := strconv.Atoi(digits); err == nil {
			parts = append(parts, n)
		}
	}
	return parts
}

// finalizeLatest renames perf/latest.json to perf/baseline/<version>.json.
func finalizeLatest(repoRoot string, version string) (string, error) {
	version = strings.TrimSpace(version)
	if version == "" {
		return "", fmt.Errorf("--finalize-latest: requires a non-empty version")
	}
	if strings.ContainsAny(version, `/\`) || version == "." || version == ".." || strings.Contains(version, "..") {
		return "", fmt.Errorf("--finalize-latest: invalid version %q", version)
	}
	latestPath := snapshotLatestPath(repoRoot)
	destDir := filepath.Dir(snapshotBaselinePath(repoRoot, version))
	if _, statErr := os.Stat(latestPath); os.IsNotExist(statErr) {
		localLatest := filepath.Join(repoRoot, filepath.FromSlash(privateLatestRelPath))
		if _, localErr := os.Stat(localLatest); localErr == nil {
			latestPath = localLatest
			destDir = filepath.Join(repoRoot, filepath.FromSlash(privateBaselineDirRel))
		}
	}
	snapshot, err := readSnapshot(latestPath)
	if err != nil {
		return "", err
	}
	dest := snapshotBaselinePath(repoRoot, version)
	if destDir != filepath.Dir(dest) {
		dest = filepath.Join(destDir, version+".json")
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		return "", fmt.Errorf("baseline snapshot %s already exists", filepath.ToSlash(filepath.Join(snapshotBaselineDirRel, version+".json")))
	}
	snapshot.Version = version
	if err := writeSnapshot(dest, snapshot); err != nil {
		return "", err
	}
	if err := os.Remove(latestPath); err != nil {
		return "", err
	}
	return dest, nil
}

func warnSnapshotEnvMismatch(snapshot *PerfSnapshot, current SnapshotEnv, warnf func(format string, args ...interface{})) {
	if warnf == nil {
		return
	}
	var diffs []string
	if snapshot.Env.GoVersion != "" && current.GoVersion != "" && snapshot.Env.GoVersion != current.GoVersion {
		diffs = append(diffs, fmt.Sprintf("goVersion %s -> %s", snapshot.Env.GoVersion, current.GoVersion))
	}
	if snapshot.Env.GOOS != "" && current.GOOS != "" && snapshot.Env.GOOS != current.GOOS {
		diffs = append(diffs, fmt.Sprintf("goos %s -> %s", snapshot.Env.GOOS, current.GOOS))
	}
	if snapshot.Env.GOARCH != "" && current.GOARCH != "" && snapshot.Env.GOARCH != current.GOARCH {
		diffs = append(diffs, fmt.Sprintf("goarch %s -> %s", snapshot.Env.GOARCH, current.GOARCH))
	}
	if snapshot.Env.CPUS != 0 && current.CPUS != 0 && snapshot.Env.CPUS != current.CPUS {
		diffs = append(diffs, fmt.Sprintf("cpus %d -> %d", snapshot.Env.CPUS, current.CPUS))
	}
	if len(diffs) > 0 {
		warnf("baseline snapshot env differs (%s); phase/timing deltas are informational, stats deltas stay valid", strings.Join(diffs, ", "))
	}
	if snapshot.Dirty {
		warnf("baseline snapshot was recorded from a dirty worktree; comparison is informational")
	}
}

func warnSnapshotProjectMismatch(snapshot *PerfSnapshot, targets []Target, warnf func(format string, args ...interface{})) {
	if warnf == nil {
		return
	}
	for _, target := range targets {
		if target.Kind != "project" || target.Project == nil {
			continue
		}
		st := snapshot.targetFor(TargetReport{
			Name:    target.Name,
			Kind:    target.Kind,
			Dir:     target.ModuleRel,
			Package: target.PackageImport,
		})
		if st == nil || st.Project == nil || st.Project.Ref == "" {
			continue
		}
		if st.Project.Ref != target.Project.Ref {
			warnf("baseline snapshot project %s pinned at %s, current %s; code differs, deltas are not apples-to-apples",
				target.Name, shortSHA(st.Project.Ref), shortSHA(target.Project.Ref))
		}
	}
}
