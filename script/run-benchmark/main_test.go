package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseCLI(t *testing.T) {
	opts, err := parseCLI([]string{"-o", "report.html", "--bench", "BenchX", "--benchtime=50ms", "--count", "5", "--compare-with", "#401", "./a", "./b"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.outFile != "report.html" || !opts.outSet || opts.bench != "BenchX" || opts.benchtime != "50ms" || opts.count != 5 || opts.compareWith != "#401" {
		t.Fatalf("opts = %+v", opts)
	}
	if !reflect.DeepEqual(opts.targets, []string{"./a", "./b"}) {
		t.Fatalf("targets = %v", opts.targets)
	}
}

func TestParseCLIErrors(t *testing.T) {
	cases := [][]string{
		{"--json"},
		{"--html"},
		{"--out="},
		{"--count", "0"},
		{"--benchtime"},
		{"--bogus"},
	}
	for _, args := range cases {
		if _, err := parseCLI(args); err == nil {
			t.Errorf("expected error for %v", args)
		}
	}
}

func TestBuildCompileArgsNoBenchFlags(t *testing.T) {
	target := Target{ModuleDir: "/repo/runtime/test/benchmark", PackageDir: "/repo/runtime/test/benchmark/trap_gating", PackageArg: "./trap_gating"}
	args := buildCompileArgs("/tmp/stats.json", "/tmp/bench.test", target)
	want := []string{
		"test",
		"--xgo-stats", "/tmp/stats.json",
		"--project-dir", "/repo/runtime/test/benchmark",
		"-c", "-o", "/tmp/bench.test",
		"./trap_gating",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("compile args = %v, want %v", args, want)
	}
	for _, banned := range []string{"-bench", "-benchmem", "-benchtime", "-count", "-run"} {
		for _, a := range args {
			if a == banned || strings.HasPrefix(a, banned+"=") {
				t.Fatalf("compile args must not contain %s: %v", banned, args)
			}
		}
	}
}

func TestBuildBenchmarkRunArgs(t *testing.T) {
	args := buildBenchmarkRunArgs(".", "50ms", 2)
	want := []string{"-test.run", "^$", "-test.bench", ".", "-test.benchmem", "-test.benchtime", "50ms", "-test.count", "2"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("run args = %v, want %v", args, want)
	}
}

func TestRenderReportFormatsAndEscaping(t *testing.T) {
	r := &Report{
		SchemaVersion: 1,
		Kind:          "xgo-benchmark-report",
		GeneratedAt:   "2026-12-26T00:00:00Z",
		Xgo:           XgoInfo{Version: "1.2.9", Revision: "abc", Number: 1},
		ToolBuildMs:   ToolBuildStats{Current: 100},
		Targets: []TargetReport{{
			Module: "example.com/m", Dir: `dir/<script>`, Package: "example.com/m/pkg", Kind: "internal", Status: "ok",
			PhasesMs: PhasesMs{Prepare: int64Ptr(10), Compile: int64Ptr(20), Run: int64Ptr(30), Total: int64Ptr(60)},
			XgoStats: &XgoRunStats{Kind: "xgo-run-stats", SchemaVersion: 1},
			Benchmarks: []BenchmarkReport{{
				Name: "BenchA", FullName: "BenchA-8", GOMAXPROCS: 8, SampleCount: 1,
				NsPerOp: 1.5, BytesPerOp: float64Ptr(0), AllocsPerOp: float64Ptr(0),
				Samples: []BenchmarkSample{{Iterations: 10, NsPerOp: 1.5, BytesPerOp: float64Ptr(0), AllocsPerOp: float64Ptr(0)}},
			}},
		}},
	}
	jsonData, err := renderReport(formatJSON, r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Report
	if err := json.Unmarshal(jsonData, &decoded); err != nil {
		t.Fatalf("json invalid: %v", err)
	}
	if len(decoded.Targets) != 1 || decoded.Targets[0].Benchmarks[0].SampleCount != 1 {
		t.Fatalf("decoded = %+v", decoded)
	}
	if strings.Contains(string(jsonData), "\x1b[") {
		t.Fatalf("JSON contains ANSI")
	}

	textData, err := renderReport(formatText, r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"xgo benchmark report", "TARGET dir/<script>", "BenchA", "XGO STATS"} {
		if !strings.Contains(string(textData), want) {
			t.Errorf("text missing %q", want)
		}
	}
	if strings.Contains(string(textData), "\x1b[") {
		t.Fatalf("text contains ANSI")
	}

	htmlData, err := renderReport(formatHTML, r)
	if err != nil {
		t.Fatal(err)
	}
	html := string(htmlData)
	if !strings.Contains(html, "<!doctype html>") || !strings.Contains(html, "<style>") {
		t.Fatalf("html missing doctype/style")
	}
	if strings.Contains(html, "<script>") && strings.Contains(html, "dir/<script>") {
		t.Fatalf("html did not escape target dir")
	}
	if strings.Contains(html, "http://") || strings.Contains(html, "https://") {
		t.Fatalf("html contains external URL")
	}
}

func TestRunZeroTargetsExitSemantics(t *testing.T) {
	dir := t.TempDir()
	// Simulate repo root with cmd/xgo/main.go but no runtime/test benchmarks.
	mustMkdir(t, filepath.Join(dir, "cmd", "xgo"))
	mustWrite(t, filepath.Join(dir, "cmd", "xgo", "main.go"), "package main\n")
	mustMkdir(t, filepath.Join(dir, "runtime", "test", "empty"))
	mustWrite(t, filepath.Join(dir, "runtime", "test", "empty", "go.mod"), "module example.com/empty\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(dir, "runtime", "test", "empty", "x_test.go"), "package empty\n")
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	err := run(nil, &stdout, &stderr)
	if err == nil {
		t.Fatalf("expected error for zero targets")
	}
	if !strings.Contains(err.Error(), "no benchmark targets") {
		t.Fatalf("unexpected err: %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout must stay empty on error: %q", stdout.String())
	}
}

func TestRunExplicitTargetWithoutBenchmark(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "cmd", "xgo"))
	mustWrite(t, filepath.Join(dir, "cmd", "xgo", "main.go"), "package main\n")
	pkgDir := filepath.Join(dir, "somepkg")
	mustMkdir(t, pkgDir)
	mustWrite(t, filepath.Join(pkgDir, "go.mod"), "module example.com/somepkg\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(pkgDir, "x.go"), "package somepkg\n")
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	err := run([]string{pkgDir}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "no benchmark functions found") {
		t.Fatalf("unexpected err: %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout must stay empty on error: %q", stdout.String())
	}
}

func TestCopyTargetTreeExcludesXgoGen(t *testing.T) {
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "go.mod"), "module example.com/m\n")
	mustWrite(t, filepath.Join(src, "a.go"), "package m\n")
	mustWrite(t, filepath.Join(src, ".xgo", "gen", "overlay.json"), "{}")
	mustMkdir(t, filepath.Join(src, ".git"))
	mustWrite(t, filepath.Join(src, ".git", "HEAD"), "x")
	dst := filepath.Join(t.TempDir(), "dst")
	if err := copyTargetTree(src, dst); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(dst, "go.mod")) || !fileExists(filepath.Join(dst, "a.go")) {
		t.Fatalf("target files not copied")
	}
	if fileExists(filepath.Join(dst, ".xgo", "gen", "overlay.json")) {
		t.Fatalf(".xgo/gen must be excluded")
	}
	if fileExists(filepath.Join(dst, ".git", "HEAD")) {
		t.Fatalf(".git must be excluded")
	}
}

func TestParsePRNumber(t *testing.T) {
	for _, in := range []string{"#401", "401"} {
		n, ok := parsePRNumber(in)
		if !ok || n != 401 {
			t.Errorf("parsePRNumber(%q) = %d,%v", in, n, ok)
		}
	}
	for _, in := range []string{"abc", "#", "0", "v1.2.9"} {
		if _, ok := parsePRNumber(in); ok {
			t.Errorf("parsePRNumber(%q) should fail", in)
		}
	}
}

func TestParseGitHubRemote(t *testing.T) {
	owner, repo, ok := parseGitHubRemote("https://github.com/xhd2015/xgo")
	if !ok || owner != "xhd2015" || repo != "xgo" {
		t.Fatalf("https remote = %s %s %v", owner, repo, ok)
	}
	owner, repo, ok = parseGitHubRemote("git@github.com:xhd2015/xgo.git")
	if !ok || owner != "xhd2015" || repo != "xgo" {
		t.Fatalf("ssh remote = %s %s %v", owner, repo, ok)
	}
	if _, _, ok := parseGitHubRemote("https://gitlab.com/a/b"); ok {
		t.Fatalf("non-github remote should fail")
	}
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
