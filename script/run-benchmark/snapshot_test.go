package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exampleSnapshotReport() *Report {
	internal := TargetReport{
		Name:     "internal/script/run-benchmark/testdata/bench",
		Kind:     "internal",
		Module:   "example.com/bench",
		Dir:      "script/run-benchmark/testdata/bench",
		Package:  "example.com/bench",
		Status:   "ok",
		PhasesMs: PhasesMs{Prepare: int64Ptr(207), Compile: int64Ptr(160), Run: int64Ptr(384), Total: int64Ptr(751)},
		Outcome:  &TestOutcome{ExitCode: 0, Status: "ok", PackagesOK: 1},
		XgoStats: sampleCurrentStats(),
		Benchmarks: []BenchmarkReport{{
			Name: "BenchmarkAddOne", FullName: "BenchmarkAddOne-10", SampleCount: 2,
			NsPerOp: 1.9, BytesPerOp: float64Ptr(0), AllocsPerOp: float64Ptr(0),
			Samples: []BenchmarkSample{{Iterations: 10, NsPerOp: 1.89}, {Iterations: 10, NsPerOp: 1.91}},
		}},
	}
	project := TargetReport{
		Name:     "gin",
		Kind:     "project",
		Module:   "github.com/gin-gonic/gin",
		Project:  &SnapshotProject{Repo: "https://github.com/gin-gonic/gin", Ref: "8dd20118ba9a9dfa18ebba99e33d6a59b0090436"},
		Dir:      "projects/gin",
		Package:  "./...",
		Status:   "ok",
		PhasesMs: PhasesMs{Prepare: int64Ptr(2010), Exec: int64Ptr(2980), Total: int64Ptr(4980)},
		Outcome:  &TestOutcome{ExitCode: 0, Status: "ok", PackagesOK: 7},
		XgoStats: sampleCurrentStats(),
	}
	return &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "2026-12-26T15:00:00+08:00",
		Xgo:         XgoInfo{Version: "1.2.9", Revision: "abc+1", Number: 676},
		ToolBuildMs: ToolBuildStats{Current: 1000},
		Runs:        3,
		Targets:     []TargetReport{internal, project},
	}
}

func TestBuildSnapshotRoundTrip(t *testing.T) {
	report := exampleSnapshotReport()
	report.Targets[0].XgoStats.GoVersion = "go1.25.14"
	report.Targets[0].XgoStats.GOOS = "linux"
	report.Targets[0].XgoStats.GOARCH = "arm64"
	snapshot := buildSnapshot(report, snapshotMeta{Version: "latest", Commit: "abc123", CommitSubject: "subject"})
	if snapshot.Kind != snapshotKind || snapshot.Selection != snapshotSelectionMedian {
		t.Fatalf("snapshot metadata = %+v", snapshot)
	}
	if snapshot.Env.GoVersion != "go1.25.14" || snapshot.Env.GOOS != "linux" || snapshot.Env.GOARCH != "arm64" {
		t.Fatalf("env = %+v", snapshot.Env)
	}
	if len(snapshot.Targets) != 2 {
		t.Fatalf("targets = %d", len(snapshot.Targets))
	}
	if snapshot.Targets[1].Project == nil || snapshot.Targets[1].Project.Ref == "" {
		t.Fatalf("project ref missing: %+v", snapshot.Targets[1])
	}

	path := filepath.Join(t.TempDir(), "latest.json")
	if err := writeSnapshot(path, snapshot); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"generatedAt", "projectDir", "goroot", "args", "toolBuildMs", "absolute"} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("snapshot contains volatile field %q", forbidden)
		}
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Error("snapshot should end with newline")
	}
	loaded, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Commit != "abc123" || loaded.Xgo.Number != 676 || len(loaded.Targets) != 2 {
		t.Fatalf("loaded = %+v", loaded)
	}
	baseline := loaded.baselineTargets()
	if len(baseline) != 2 {
		t.Fatalf("baseline targets = %+v", baseline)
	}
	if baseline[0].XgoStats == nil || baseline[0].XgoStats.Files.Scanned == 0 || baseline[0].XgoStats.Packages.Loaded == 0 {
		t.Fatalf("baseline stats = %+v", baseline[0].XgoStats)
	}
	if len(baseline[0].Benchmarks) != 1 || baseline[0].Benchmarks[0].NsPerOp != 1.9 {
		t.Fatalf("baseline benchmarks = %+v", baseline[0].Benchmarks)
	}
}

func TestReadSnapshotErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	mustWrite(t, bad, "{not json")
	if _, err := readSnapshot(bad); err == nil {
		t.Fatal("expected parse error")
	}
	mustWrite(t, bad, `{"schemaVersion":1,"kind":"other","targets":[{}]}`)
	if _, err := readSnapshot(bad); err == nil || !strings.Contains(err.Error(), "kind") {
		t.Fatalf("kind error = %v", err)
	}
	mustWrite(t, bad, `{"schemaVersion":1,"kind":"xgo-perf-baseline","targets":[]}`)
	if _, err := readSnapshot(bad); err == nil || !strings.Contains(err.Error(), "no targets") {
		t.Fatalf("empty targets error = %v", err)
	}
	if _, err := readSnapshot(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected missing file error")
	}
}

func TestRecordLatestSnapshotChain(t *testing.T) {
	repo := initTestRepo(t)
	sha1 := commitFile(t, repo, "README.md", "a\n", "first")
	report := exampleSnapshotReport()
	path, parent, err := recordLatestSnapshot(repo, report)
	if err != nil {
		t.Fatal(err)
	}
	if parent != nil {
		t.Fatalf("unexpected parent: %+v", parent)
	}
	if path != snapshotLatestPath(repo) {
		t.Fatalf("path = %s", path)
	}
	snap, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Commit != sha1 || snap.Dirty || snap.ParentCommit != "" || snap.Version != "latest" {
		t.Fatalf("first snapshot = %+v", snap)
	}

	// commit the recorded snapshot so the tree is clean again
	if _, err := runGit(repo, "add", "perf/latest.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "commit", "-q", "-m", "record", "--no-gpg-sign"); err != nil {
		t.Fatal(err)
	}
	sha2, _ := runGit(repo, "rev-parse", "HEAD")

	path, parent, err = recordLatestSnapshot(repo, report)
	if err != nil {
		t.Fatal(err)
	}
	if parent == nil || parent.Commit != sha1 {
		t.Fatalf("parent = %+v", parent)
	}
	snap, err = readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Commit != sha2 || snap.Dirty || snap.ParentCommit != sha1 || snap.ParentSnapshot != "perf/latest.json" {
		t.Fatalf("second snapshot = %+v", snap)
	}

	dest, err := finalizeLatest(repo, "v1.2.9")
	if err != nil {
		t.Fatal(err)
	}
	if dest != snapshotBaselinePath(repo, "v1.2.9") {
		t.Fatalf("dest = %s", dest)
	}
	if _, err := os.Stat(snapshotLatestPath(repo)); !os.IsNotExist(err) {
		t.Fatalf("latest.json should be removed, err=%v", err)
	}
	archived, err := readSnapshot(dest)
	if err != nil {
		t.Fatal(err)
	}
	if archived.Version != "v1.2.9" {
		t.Fatalf("archived version = %q", archived.Version)
	}
	// next record links to the archived release
	path, parent, err = recordLatestSnapshot(repo, report)
	if err != nil {
		t.Fatal(err)
	}
	if parent == nil || parent.Version != "v1.2.9" {
		t.Fatalf("parent after release = %+v", parent)
	}
	snap, err = readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if snap.ParentCommit != sha2 || snap.ParentVersion != "v1.2.9" ||
		snap.ParentSnapshot != "perf/baseline/v1.2.9.json" {
		t.Fatalf("post-release snapshot = %+v", snap)
	}
	// latest.json exists again, so finalizing the same version must fail.
	if _, err := finalizeLatest(repo, "v1.2.9"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate finalize error = %v", err)
	}
}

func TestLatestArchivedSnapshotOrder(t *testing.T) {
	repo := initTestRepo(t)
	for _, version := range []string{"v1.9.0", "v1.10.0", "v1.2.9"} {
		report := exampleSnapshotReport()
		snapshot := buildSnapshot(report, snapshotMeta{Version: version, Commit: version})
		if err := writeSnapshot(snapshotBaselinePath(repo, version), snapshot); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, path, err := latestArchivedSnapshot(repo)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Version != "v1.10.0" || !strings.HasSuffix(path, "v1.10.0.json") {
		t.Fatalf("latest archived = %+v (%s)", snapshot, path)
	}
}

func TestFinalizeLatestErrors(t *testing.T) {
	repo := initTestRepo(t)
	if _, err := finalizeLatest(repo, ""); err == nil {
		t.Fatal("expected empty version error")
	}
	if _, err := finalizeLatest(repo, "../escape"); err == nil {
		t.Fatal("expected invalid version error")
	}
	if _, err := finalizeLatest(repo, "v1.2.9"); err == nil {
		t.Fatal("expected missing latest error")
	}
}

func TestWorkingTreeDirtyIgnoresPerf(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "README.md", "a\n", "first")
	if workingTreeDirty(repo) {
		t.Fatal("clean repo reported dirty")
	}
	mustWrite(t, filepath.Join(repo, "perf", "latest.json"), "{}\n")
	if workingTreeDirty(repo) {
		t.Fatal("perf-only change should not count as dirty")
	}
	mustWrite(t, filepath.Join(repo, "README.md"), "b\n")
	if !workingTreeDirty(repo) {
		t.Fatal("source change should be dirty")
	}
}

func TestCompareBaselineSnapshotRender(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "README.md", "a\n", "first")
	parentReport := exampleSnapshotReport()
	parentReport.Targets[0].XgoStats.Packages.Loaded = 999
	parentReport.Targets[0].PhasesMs = PhasesMs{Prepare: int64Ptr(400), Compile: int64Ptr(200), Run: int64Ptr(400), Total: int64Ptr(1000)}
	if _, _, err := recordLatestSnapshot(repo, parentReport); err != nil {
		t.Fatal(err)
	}
	snapshot, err := readSnapshot(snapshotLatestPath(repo))
	if err != nil {
		t.Fatal(err)
	}

	current := exampleSnapshotReport()
	report := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now",
		Xgo:         current.Xgo,
		ToolBuildMs: ToolBuildStats{Current: 1},
		Runs:        3,
		Targets:     current.Targets,
		CompareWith: &CompareWith{RequestedRef: "perf/latest.json", ResolvedCommit: snapshot.Commit, ResolutionMethod: "snapshot"},
		Snapshot: &SnapshotMeta{
			Path: "perf/latest.json", Version: snapshot.Version, Commit: snapshot.Commit,
			Dirty: snapshot.Dirty, ParentCommit: snapshot.ParentCommit,
		},
		Baseline: &BaselineReport{ResolvedCommit: snapshot.Commit, Targets: snapshot.baselineTargets()},
	}
	report.Baseline.Targets[0].XgoStats.Files.OriginalBytes = 2048

	textOut := string(renderText(report))
	for _, want := range []string{
		"compareWith: perf/latest.json -> " + snapshot.Commit + " (snapshot)",
		"snapshot: perf/latest.json version=latest commit=" + snapshot.Commit,
		"TARGET script/run-benchmark/testdata/bench",
		"XGO STATS COMPARISON",
	} {
		if !strings.Contains(textOut, want) {
			t.Errorf("text missing %q\n%s", want, textOut)
		}
	}
	htmlOut, err := renderHTML(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"snapshot <code>perf/latest.json</code>", "compare with <code>perf/latest.json</code>"} {
		if !strings.Contains(string(htmlOut), want) {
			t.Errorf("html missing %q", want)
		}
	}
	jsonData, err := renderReport(formatJSON, report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Report
	if err := json.Unmarshal(jsonData, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Snapshot == nil || decoded.Snapshot.Version != "latest" || decoded.Snapshot.Commit == "" {
		t.Fatalf("decoded snapshot = %+v", decoded.Snapshot)
	}
}

func TestSnapshotWarnings(t *testing.T) {
	var warnings []string
	warnf := func(format string, args ...interface{}) { warnings = append(warnings, format) }
	snapshot := &PerfSnapshot{
		Env:   SnapshotEnv{GoVersion: "go1.25.0", GOOS: "linux", GOARCH: "amd64", CPUS: 4},
		Dirty: true,
		Targets: []SnapshotTarget{{
			Name:    "gin",
			Kind:    "project",
			Project: &SnapshotProject{Repo: "r", Ref: "aaaaaaaaaaaaaaaa"},
		}},
	}
	warnSnapshotEnvMismatch(snapshot, SnapshotEnv{GoVersion: "go1.25.14", GOOS: "linux", GOARCH: "arm64", CPUS: 10}, warnf)
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v", warnings)
	}
	if !strings.Contains(warnings[0], "env differs") || !strings.Contains(warnings[1], "dirty") {
		t.Fatalf("warnings = %v", warnings)
	}
	warnings = nil
	warnSnapshotProjectMismatch(snapshot, []Target{
		{Name: "gin", Kind: "project", ModuleRel: "projects/gin", PackageImport: "./...",
			Project: &Project{Name: "gin", Repo: "r", Ref: "bbbbbbbbbbbbbbbb"}},
	}, warnf)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "pinned at") {
		t.Fatalf("project warning = %v", warnings)
	}
}

func TestParseCLISnapshotFlags(t *testing.T) {
	opts, err := parseCLI([]string{"--record-latest"})
	if err != nil || !opts.recordLatest {
		t.Fatalf("record-latest opts=%+v err=%v", opts, err)
	}
	opts, err = parseCLI([]string{"--record-latest=yes"})
	if err == nil {
		t.Fatal("expected error for --record-latest value")
	}
	opts, err = parseCLI([]string{"--compare-baseline", "latest"})
	if err != nil || opts.compareBaseline != "latest" {
		t.Fatalf("compare-baseline opts=%+v err=%v", opts, err)
	}
	opts, err = parseCLI([]string{"--finalize-latest", "v1.2.9"})
	if err != nil || opts.finalizeLatest != "v1.2.9" {
		t.Fatalf("finalize-latest opts=%+v err=%v", opts, err)
	}
	if _, err := parseCLI([]string{"--compare-baseline="}); err == nil {
		t.Fatal("expected empty compare-baseline error")
	}

	if err := run([]string{"--record-latest", "--compare-with", "abc"}, io.Discard, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("record+compare-with error = %v", err)
	}
	if err := run([]string{"--compare-baseline", "latest", "--compare-with", "abc"}, io.Discard, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("compare-baseline+compare-with error = %v", err)
	}
	if err := run([]string{"--finalize-latest", "v1.2.9", "--record-latest"}, io.Discard, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("finalize+record error = %v", err)
	}
}

func TestResolveBaselineSnapshotPath(t *testing.T) {
	repo := initTestRepo(t)
	if path, err := resolveBaselineSnapshotPath(repo, "latest"); err != nil || path != snapshotLatestPath(repo) {
		t.Fatalf("latest path = %q, %v", path, err)
	}
	mustWrite(t, filepath.Join(repo, "perf", "baseline", "v1.2.9.json"), "{}\n")
	if path, err := resolveBaselineSnapshotPath(repo, "perf/baseline/v1.2.9.json"); err != nil || !strings.HasSuffix(path, "v1.2.9.json") {
		t.Fatalf("rel path = %q, %v", path, err)
	}
	if _, err := resolveBaselineSnapshotPath(repo, ""); err == nil {
		t.Fatal("expected empty ref error")
	}
	if _, err := resolveBaselineSnapshotPath(repo, "perf/baseline/nope.json"); err == nil {
		t.Fatal("expected not found error")
	}
}
