package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCompareWithPRResolutionFakeGh(t *testing.T) {
	repo := initTestRepo(t)
	role := "current"
	shaA := commitFile(t, repo, "a.txt", "a", "initial")
	shaB := commitFile(t, repo, "a.txt", "b", "second")
	_ = shaA
	// point origin/HEAD PR ref at HEAD so git fallback could resolve; but fake gh wins.
	fakeBin := t.TempDir()
	gh := filepath.Join(fakeBin, "gh")
	mustWrite(t, gh, "#!/bin/sh\nprintf '{\"mergeCommit\":null,\"headRefOid\":\""+shaB+"\"}'\n")
	if err := os.Chmod(gh, 0755); err != nil {
		t.Fatal(err)
	}
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+oldPath)
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	cw, err := resolveCompareRef(repo, "#401")
	if err != nil {
		t.Fatal(err)
	}
	if cw.RequestedRef != "#401" || cw.ResolvedCommit != shaB || cw.ResolutionMethod != "pr-head" {
		t.Fatalf("compareWith = %+v (role=%s)", cw, role)
	}
}

func TestEnsureBaselineWorktreeReuseAndRebuild(t *testing.T) {
	repo := initTestRepo(t)
	sha := commitFile(t, repo, "a.txt", "a", "initial")
	dir, err := ensureBaselineWorktree(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := runGit(dir, "rev-parse", "HEAD"); got != sha {
		t.Fatalf("worktree HEAD = %s, want %s", got, sha)
	}
	// Corrupt HEAD HEAD expectation: reuse returns same path.
	dir2, err := ensureBaselineWorktree(repo, sha)
	if err != nil || dir2 != dir {
		t.Fatalf("reuse = %s, %v; want %s", dir2, err, dir)
	}
	// Make the worktree point somewhere else by committing in it, then reusing must rebuild.
	mustWrite(t, filepath.Join(dir, "extra.txt"), "x")
	if _, err := runGit(dir, "add", "extra.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "commit", "-m", "extra", "--no-gpg-sign"); err != nil {
		t.Fatal(err)
	}
	dir3, err := ensureBaselineWorktree(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	got, err := runGit(dir3, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got != sha {
		t.Fatalf("rebuilt HEAD = %s, want %s", got, sha)
	}
	if fileExists(filepath.Join(dir3, "extra.txt")) {
		t.Fatalf("rebuilt worktree still has extra file")
	}
}

func TestOverlayTargetToBaselineCopiesExcludingXgoGen(t *testing.T) {
	repo := initTestRepo(t)
	sha := commitFile(t, repo, "placeholder.txt", "x", "init")
	wt, err := ensureBaselineWorktree(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	modDir := filepath.Join(repo, "runtime", "test", "bench")
	mustMkdir(t, modDir)
	mustWrite(t, filepath.Join(modDir, "go.mod"), "module example.com/bench\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(modDir, "bench_test.go"), "package bench\n\nimport \"testing\"\n\nfunc BenchmarkA(b *testing.B) {}\n")
	mustWrite(t, filepath.Join(modDir, ".xgo", "gen", "overlay.json"), "{}")
	target := Target{Module: "example.com/bench", ModuleDir: modDir, ModuleRel: "runtime/test/bench", PackageDir: modDir, PackageRel: ".", PackageArg: ".", PackageImport: "example.com/bench", Kind: "internal"}
	bt, err := overlayTargetToBaseline(repo, wt, target)
	if err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(bt.PackageDir, "bench_test.go")) {
		t.Fatalf("benchmark file not overlaid")
	}
	if fileExists(filepath.Join(bt.PackageDir, ".xgo", "gen", "overlay.json")) {
		t.Fatalf(".xgo/gen must not be overlaid")
	}
}

func TestRenderCompareShowsUnavailableStatsAndNoZeroFake(t *testing.T) {
	r := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now",
		Xgo:         XgoInfo{Version: "1.2.9"},
		ToolBuildMs: ToolBuildStats{Current: 1, Baseline: int64Ptr(2)},
		CompareWith: &CompareWith{RequestedRef: "ref", ResolvedCommit: "abc", ResolutionMethod: "test"},
		Targets: []TargetReport{{
			Dir: "d", Package: "p", Status: "ok",
			PhasesMs:   PhasesMs{Prepare: int64Ptr(10), Compile: int64Ptr(20), Run: int64Ptr(30), Total: int64Ptr(60)},
			Benchmarks: []BenchmarkReport{{Name: "B", FullName: "B-1", GOMAXPROCS: 1, SampleCount: 1, NsPerOp: 1, Samples: []BenchmarkSample{{NsPerOp: 1}}}},
		}},
		Baseline: &BaselineReport{ResolvedCommit: "abc", Targets: []TargetReport{{
			Dir: "d", Package: "p", Status: "ok",
			PhasesMs:   PhasesMs{Run: int64Ptr(25), Total: int64Ptr(100)},
			Benchmarks: []BenchmarkReport{{Name: "B", FullName: "B-1", GOMAXPROCS: 1, SampleCount: 1, NsPerOp: 2, Samples: []BenchmarkSample{{NsPerOp: 2}}}},
		}}},
	}
	text := string(renderText(r))
	if !strings.Contains(text, "XGO STATS") || !strings.Contains(text, "unavailable") {
		t.Fatalf("missing unavailable stats note in text:\n%s", text)
	}
	if !strings.Contains(text, "prepare") || !strings.Contains(text, "current") || !strings.Contains(text, "baseline") {
		t.Fatalf("compare columns missing:\n%s", text)
	}
	htmlOut, err := renderHTML(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(htmlOut), "unavailable") {
		t.Fatalf("missing unavailable stats note in html")
	}
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := runGit(dir, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "config", "user.email", "test@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "config", "user.name", "Test"); err != nil {
		t.Fatal(err)
	}
	return dir
}

func commitFile(t *testing.T, repo string, rel string, content string, msg string) string {
	t.Helper()
	mustWrite(t, filepath.Join(repo, rel), content)
	if _, err := runGit(repo, "add", rel); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "commit", "-q", "-m", msg, "--no-gpg-sign"); err != nil {
		t.Fatal(err)
	}
	sha, err := runGit(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

func TestRunTrustedZeroTargetDoesNotBuildOrWriteStdout(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "cmd", "xgo"))
	mustWrite(t, filepath.Join(dir, "cmd", "xgo", "main.go"), "package main\n")
	mustMkdir(t, filepath.Join(dir, "runtime", "test"))
	var stdout, stderr strings.Builder
	old, _ := os.Getwd()
	defer os.Chdir(old)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"-o", filepath.Join(dir, "report.json")}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "no benchmark targets") {
		t.Fatalf("err = %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if fileExists(filepath.Join(dir, "report.json")) {
		t.Fatalf("report must not be written when no targets")
	}
}

func TestExecuteTargetCompileFailureStillReturnsReport(t *testing.T) {
	repo := initTestRepo(t)
	fakeXgo := filepath.Join(repo, "fake-xgo.sh")
	mustWrite(t, fakeXgo, "#!/bin/sh\necho compile failed >&2\nexit 2\n")
	if err := os.Chmod(fakeXgo, 0755); err != nil {
		t.Fatal(err)
	}
	targetDir := filepath.Join(repo, "runtime", "test", "bench")
	mustMkdir(t, targetDir)
	mustWrite(t, filepath.Join(targetDir, "go.mod"), "module example.com/bench\n")
	mustWrite(t, filepath.Join(targetDir, "bench_test.go"), "package bench\n")
	target := Target{Module: "example.com/bench", ModuleDir: targetDir, ModuleRel: "runtime/test/bench", PackageDir: targetDir, PackageRel: ".", PackageArg: ".", PackageImport: "example.com/bench", Kind: "internal"}
	tr := executeTarget(targetRunOptions{
		RepoRoot:          repo,
		TmpRoot:           filepath.Join(repo, "tmp", "benchmark"),
		RunLabel:          "current",
		RunIndex:          0,
		XgoBinary:         fakeXgo,
		XgoStatsSupported: true,
		Target:            target,
		BenchPattern:      ".",
		BenchTime:         "10ms",
		Count:             1,
	})
	if tr.Status != "error" {
		t.Fatalf("status = %q", tr.Status)
	}
	if !strings.Contains(tr.Error, "compile") || !strings.Contains(tr.Error, "compile failed") {
		t.Fatalf("error = %q", tr.Error)
	}
	if tr.Benchmarks == nil {
		t.Fatalf("benchmarks should be non-nil")
	}
}
