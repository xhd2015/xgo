package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func sampleCurrentStats() *XgoRunStats {
	return &XgoRunStats{
		SchemaVersion: 1,
		Kind:          "xgo-run-stats",
		Packages:      XgoPackageStats{Loaded: 16, Main: 1, TraversedMain: 1, AllowInstrument: 8},
		Files:         XgoFileStats{Scanned: 16, Parsed: 16, Rewritten: 2, WithEdits: 2, Edits: 13, Inserts: 13, OriginalBytes: 1024, RewrittenBytes: 2048, TrapFuncs: 2},
		Overlay:       XgoOverlayStats{Entries: 2, Replacements: 2, CompilerExtraPkgs: 1, CompilerExtraFiles: 2},
		Runtime:       XgoRuntimeStats{RuntimeLinked: true, RuntimePackages: 8},
	}
}

func sampleBaselineStats() *XgoRunStats {
	return &XgoRunStats{
		SchemaVersion: 1,
		Kind:          "xgo-run-stats",
		Packages:      XgoPackageStats{Loaded: 191, Main: 1, TraversedMain: 1, AllowInstrument: 119},
		Files:         XgoFileStats{Scanned: 191, Parsed: 191, Rewritten: 2, WithEdits: 2, Edits: 13, Inserts: 13, OriginalBytes: 4096, RewrittenBytes: 4096, TrapFuncs: 2},
		Overlay:       XgoOverlayStats{Entries: 2, Replacements: 2, CompilerExtraPkgs: 1, CompilerExtraFiles: 2},
		Runtime:       XgoRuntimeStats{RuntimeLinked: true, RuntimePackages: 8},
	}
}

func comparisonByKey(rows []statsComparisonRow, key string) *statsComparisonRow {
	for i := range rows {
		if rows[i].Key == key {
			return &rows[i]
		}
	}
	return nil
}

func TestBuildStatsComparison(t *testing.T) {
	rows := buildStatsComparison(sampleCurrentStats(), sampleBaselineStats())
	if len(rows) == 0 {
		t.Fatal("no comparison rows")
	}
	scanned := comparisonByKey(rows, "files.scanned")
	if scanned == nil {
		t.Fatal("files.scanned row missing")
	}
	if scanned.Current != "16" || scanned.Baseline != "191" || scanned.Delta != "-175 (-91.6%)" {
		t.Fatalf("files.scanned row = %+v", scanned)
	}
	orig := comparisonByKey(rows, "files.originalBytes")
	if orig == nil {
		t.Fatal("files.originalBytes row missing")
	}
	if orig.Current != "1.00 KiB" || orig.Baseline != "4.00 KiB" || orig.Delta != "-3.00 KiB (-75.0%)" {
		t.Fatalf("files.originalBytes row = %+v", orig)
	}
	if got := comparisonByKey(rows, "files.trapFuncs"); got == nil || got.Delta != "0" {
		t.Fatalf("files.trapFuncs row = %+v", got)
	}
	if got := comparisonByKey(rows, "runtime.linked"); got == nil || got.Delta != "0" {
		t.Fatalf("runtime.linked row = %+v", got)
	}
}

func TestBuildStatsComparisonMissingBaseline(t *testing.T) {
	rows := buildStatsComparison(sampleCurrentStats(), nil)
	if len(rows) == 0 {
		t.Fatal("no comparison rows")
	}
	for _, row := range rows {
		if row.Baseline != "—" || row.Delta != "—" {
			t.Fatalf("row = %+v, want unavailable baseline", row)
		}
	}
}

func compareReport() *Report {
	currentStats := sampleCurrentStats()
	baselineStats := sampleBaselineStats()
	return &Report{
		SchemaVersion: 1,
		Kind:          "xgo-benchmark-report",
		GeneratedAt:   "2026-12-26T00:00:00Z",
		Xgo:           XgoInfo{Version: "1.2.9"},
		ToolBuildMs:   ToolBuildStats{Current: 100},
		Targets: []TargetReport{{
			Dir: "target", Package: "example.com/target", Status: "ok",
			PhasesMs: PhasesMs{Prepare: int64Ptr(100), Compile: int64Ptr(200), Run: int64Ptr(300), Total: int64Ptr(600)},
			XgoStats: currentStats,
		}},
		Baseline: &BaselineReport{
			ResolvedCommit: "base",
			Targets: []TargetReport{{
				Dir: "target", Package: "example.com/target", Status: "ok",
				PhasesMs: PhasesMs{Prepare: int64Ptr(500), Compile: int64Ptr(200), Run: int64Ptr(300), Total: int64Ptr(1000)},
				XgoStats: baselineStats,
			}},
		},
	}
}

func TestRenderTextStatsComparison(t *testing.T) {
	text := string(renderText(compareReport()))
	for _, want := range []string{
		"XGO STATS COMPARISON",
		"files.scanned",
		"16",
		"191",
		"-175 (-91.6%)",
		"files.trapFuncs",
		"files.originalBytes",
		"-3.00 KiB (-75.0%)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q", want)
		}
	}
}

func TestRenderHTMLStatsComparison(t *testing.T) {
	html, err := renderHTML(compareReport())
	if err != nil {
		t.Fatal(err)
	}
	text := string(html)
	for _, want := range []string{
		"xgo internal stats comparison",
		"files.scanned",
		"-175 (-91.6%)",
		"files.originalBytes",
		"-3.00 KiB (-75.0%)",
		"files.trapFuncs",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("html missing %q", want)
		}
	}
	if strings.Contains(text, "http://") || strings.Contains(text, "https://") {
		t.Fatalf("html contains external URL")
	}
}

func TestRenderHTMLStatsComparisonUnavailable(t *testing.T) {
	r := compareReport()
	r.Baseline.Targets[0].XgoStats = nil
	html, err := renderHTML(r)
	if err != nil {
		t.Fatal(err)
	}
	text := string(html)
	if !strings.Contains(text, "xgo internal stats comparison") {
		t.Fatalf("comparison section missing")
	}
	if !strings.Contains(text, "—") {
		t.Fatalf("missing unavailable marker")
	}
}

func TestRenderJSONKeepsRawStats(t *testing.T) {
	data, err := renderReport(formatJSON, compareReport())
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Targets) != 1 || report.Targets[0].XgoStats == nil {
		t.Fatalf("current xgoStats missing")
	}
	if report.Baseline == nil || report.Baseline.Targets[0].XgoStats == nil {
		t.Fatalf("baseline xgoStats missing")
	}
	if report.Targets[0].XgoStats.Files.Scanned != 16 || report.Baseline.Targets[0].XgoStats.Files.Scanned != 191 {
		t.Fatalf("raw stats values changed")
	}
}
