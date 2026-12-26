package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func moduleTarget(name string, prepare, exec int64, mode, status string, edits int) TargetReport {
	stats := &XgoRunStats{}
	stats.Files.Scanned = 10
	stats.Files.Edits = edits
	stats.Files.TrapFuncs = 2
	stats.Packages.Loaded = 5
	stats.Files.OriginalBytes = 100
	stats.Files.RewrittenBytes = 200
	t := TargetReport{
		Name: name, Kind: "module", Mode: mode, Status: status,
		Dir: name, PhasesMs: PhasesMs{Prepare: int64Ptr(prepare), Exec: int64Ptr(exec), Total: int64Ptr(prepare + exec)},
	}
	if status != "skipped" {
		t.XgoStats = stats
	}
	return t
}

func TestBuildCorpusSummary(t *testing.T) {
	targets := []TargetReport{
		moduleTarget("m/ok", 100, 200, "xgo", "ok", 3),
		moduleTarget("m/ok2", 300, 400, "xgo", "ok", 5),
		moduleTarget("m/fail", 500, 600, "xgo", "error", 7),
		moduleTarget("m/skip", 0, 0, "xgo", "skipped", 0),
		moduleTarget("m/plain", 50, 60, "plain", "ok", 0),
	}
	summary := buildCorpusSummary(targets)
	if summary == nil {
		t.Fatal("expected summary")
	}
	if summary.ModulesTotal != 5 || summary.OK != 3 || summary.Failed != 1 || summary.Skipped != 1 || summary.Plain != 1 {
		t.Fatalf("counts = %+v", summary)
	}
	if len(summary.FailedModules) != 1 || summary.FailedModules[0] != "m/fail" {
		t.Fatalf("failed modules = %v", summary.FailedModules)
	}
	if len(summary.SkippedModules) != 1 || summary.SkippedModules[0] != "m/skip" {
		t.Fatalf("skipped modules = %v", summary.SkippedModules)
	}
	if summary.Xgo.Modules != 4 {
		t.Fatalf("xgo modules = %d", summary.Xgo.Modules)
	}
	if summary.Xgo.Prepare == nil || *summary.Xgo.Prepare != 900 {
		t.Fatalf("xgo prepare = %v", summary.Xgo.Prepare)
	}
	if summary.PlainMode.Modules != 1 || *summary.PlainMode.Total != 110 {
		t.Fatalf("plain summary = %+v", summary.PlainMode)
	}
	if summary.Stats == nil || summary.Stats.Files.Edits != 15 || summary.Stats.Packages.Loaded != 15 {
		t.Fatalf("stats = %+v", summary.Stats)
	}
	if summary.Xgo.MaxTotalMs == nil || *summary.Xgo.MaxTotalMs != 1100 {
		t.Fatalf("max total = %v", summary.Xgo.MaxTotalMs)
	}
	if summary.Xgo.MedianTotalMs == nil || *summary.Xgo.MedianTotalMs != 700 {
		t.Fatalf("median total = %v", summary.Xgo.MedianTotalMs)
	}
	if buildCorpusSummary([]TargetReport{{Kind: "internal", Name: "x"}}) != nil {
		t.Fatal("summary should be nil without module targets")
	}
}

func TestPopulateCorpusSummaryIntersection(t *testing.T) {
	cur := []TargetReport{
		moduleTarget("m/regress", 200, 300, "xgo", "ok", 20), // delta +100 total
		moduleTarget("m/improve", 50, 60, "xgo", "ok", 4),    // delta -90
		moduleTarget("m/added", 10, 20, "xgo", "ok", 1),
	}
	base := []TargetReport{
		moduleTarget("m/regress", 100, 200, "xgo", "ok", 10),
		moduleTarget("m/improve", 100, 100, "xgo", "ok", 5),
		moduleTarget("m/removed", 30, 30, "xgo", "ok", 3),
	}
	report := &Report{Targets: cur, Baseline: &BaselineReport{Targets: base}}
	populateCorpusSummary(report)
	comp := report.CorpusSummary
	if comp == nil {
		t.Fatal("missing corpus summary")
	}
	if comp.IntersectionModules != 2 {
		t.Fatalf("intersection = %d", comp.IntersectionModules)
	}
	if len(comp.AddedModules) != 1 || comp.AddedModules[0] != "m/added" {
		t.Fatalf("added = %v", comp.AddedModules)
	}
	if len(comp.RemovedModules) != 1 || comp.RemovedModules[0] != "m/removed" {
		t.Fatalf("removed = %v", comp.RemovedModules)
	}
	// phases only sum intersection
	if comp.PhasesMs.Total.Current != 610 || comp.PhasesMs.Total.Baseline != 500 || comp.PhasesMs.Total.Delta != 110 {
		t.Fatalf("phases = %+v", comp.PhasesMs)
	}
	// stats only sum intersection (regress+improve)
	if comp.StatsCurrent == nil || comp.StatsCurrent.Files.Edits != 24 {
		t.Fatalf("stats current = %+v", comp.StatsCurrent)
	}
	if comp.StatsBaseline == nil || comp.StatsBaseline.Files.Edits != 15 {
		t.Fatalf("stats baseline = %+v", comp.StatsBaseline)
	}
	if comp.Current.ModulesTotal != 3 || comp.Baseline.ModulesTotal != 3 {
		t.Fatalf("summaries = %+v / %+v", comp.Current, comp.Baseline)
	}
	if len(report.CorpusModules) != 4 {
		t.Fatalf("module rows = %d", len(report.CorpusModules))
	}
	if report.CorpusModules[0].Name != "m/regress" || report.CorpusModules[1].Name != "m/improve" {
		t.Fatalf("rows not sorted by delta: %+v", report.CorpusModules[:2])
	}
}

func TestSnapshotSummaryPartialAndError(t *testing.T) {
	report := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now",
		Xgo: XgoInfo{Version: "1.2.9"}, ToolBuildMs: ToolBuildStats{Current: 1},
		Targets: []TargetReport{
			moduleTarget("m/ok", 10, 20, "xgo", "ok", 1),
			func() TargetReport {
				tg := moduleTarget("m/fail", 30, 40, "xgo", "error", 2)
				tg.Error = "go: unknown GOEXPERIMENT coverageredesign"
				return tg
			}(),
			moduleTarget("m/skip", 0, 0, "xgo", "skipped", 0),
		},
	}
	snapshot := buildSnapshot(report, snapshotMeta{Version: "latest", Commit: "c1"})
	if snapshot.Summary == nil || snapshot.Summary.ModulesTotal != 3 || snapshot.Summary.Failed != 1 {
		t.Fatalf("summary = %+v", snapshot.Summary)
	}
	if !snapshot.Partial {
		t.Fatal("partial flag should be set when a target failed")
	}
	if len(snapshot.FailedTargets) != 1 || snapshot.FailedTargets[0] != "m/fail" {
		t.Fatalf("failed targets = %v", snapshot.FailedTargets)
	}
	if len(snapshot.SkippedTargets) != 1 || snapshot.SkippedTargets[0] != "m/skip" {
		t.Fatalf("skipped targets = %v", snapshot.SkippedTargets)
	}
	var failed *SnapshotTarget
	for i := range snapshot.Targets {
		if snapshot.Targets[i].Name == "m/fail" {
			failed = &snapshot.Targets[i]
		}
	}
	if failed == nil || failed.Error == "" {
		t.Fatalf("failed snapshot target error lost: %+v", failed)
	}
	baseline := snapshot.baselineTargets()
	var baseFailed *TargetReport
	for i := range baseline {
		if baseline[i].Name == "m/fail" {
			baseFailed = &baseline[i]
		}
	}
	if baseFailed == nil || baseFailed.Error == "" || baseFailed.Status != "error" {
		t.Fatalf("baseline failed target = %+v", baseFailed)
	}
	// JSON includes summary/partial/failedTargets and no data loss on reload
	path := t.TempDir() + "/snap.json"
	if err := writeSnapshot(path, snapshot); err != nil {
		t.Fatal(err)
	}
	loaded, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Summary == nil || !loaded.Partial || len(loaded.FailedTargets) != 1 {
		t.Fatalf("reloaded snapshot = %+v", loaded)
	}
	populateCorpusSummary(report)
	data, _ := json.Marshal(report)
	if !strings.Contains(string(data), "corpusSummary") {
		t.Fatalf("report json missing corpusSummary after populate: %s", data[:200])
	}
}

func TestRenderCorpusSummaryTextAndHTML(t *testing.T) {
	cur := []TargetReport{
		moduleTarget("m/regress", 200, 300, "xgo", "ok", 20),
		moduleTarget("m/improve", 50, 60, "xgo", "ok", 4),
		moduleTarget("m/added", 10, 20, "xgo", "ok", 1),
	}
	base := []TargetReport{
		moduleTarget("m/regress", 100, 200, "xgo", "ok", 10),
		moduleTarget("m/improve", 100, 100, "xgo", "ok", 5),
		moduleTarget("m/removed", 30, 30, "xgo", "ok", 3),
	}
	cur[1].Benchmarks = []BenchmarkReport{{Name: "BenchmarkX", GOMAXPROCS: 10, NsPerOp: 2, BytesPerOp: float64Ptr(0), AllocsPerOp: float64Ptr(0)}}
	base[1].Benchmarks = []BenchmarkReport{{Name: "BenchmarkX", GOMAXPROCS: 10, NsPerOp: 150, BytesPerOp: float64Ptr(64), AllocsPerOp: float64Ptr(5)}}
	report := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now",
		Xgo: XgoInfo{Version: "1.2.9"}, ToolBuildMs: ToolBuildStats{Current: 1},
		Targets: cur, Baseline: &BaselineReport{ResolvedCommit: "base", Targets: base},
	}
	populateCorpusSummary(report)
	text := string(renderText(report))
	for _, want := range []string{
		"TARGET runtime/test/... (runtime test corpus)",
		"modules current: total=3",
		"modules baseline: total=3",
		"intersection: 2 modules; added: 1; removed: 1",
		"added modules: m/added",
		"removed modules: m/removed",
		"phases (xgo intersection modules)",
		"stats (xgo intersection modules)",
		"files.edits",
		"modules sorted by total delta",
		"benchmarks (ns/op, B/op, allocs/op)",
		"m/improve::BenchmarkX",
		"-98.67%",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q", want)
		}
	}
	htmlOut, err := renderHTML(report)
	if err != nil {
		t.Fatal(err)
	}
	htext := string(htmlOut)
	for _, want := range []string{
		"runtime test corpus summary",
		"modules current",
		"added modules:",
		"removed modules:",
		"corpus phases (xgo intersection modules)",
		"corpus xgo stats (xgo intersection modules)",
		"modules sorted by total delta (regressions first)",
		"corpus benchmarks (ns/op)",
		"m/improve::BenchmarkX",
		"m/regress",
	} {
		if !strings.Contains(htext, want) {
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
	if decoded.CorpusSummary == nil || decoded.CorpusSummary.IntersectionModules != 2 ||
		len(decoded.CorpusModules) != 4 {
		t.Fatalf("decoded corpus summary = %+v rows=%d", decoded.CorpusSummary, len(decoded.CorpusModules))
	}
}
