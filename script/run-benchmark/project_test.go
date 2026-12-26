package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseProjectCatalog(t *testing.T) {
	catalog, err := loadProjectCatalog()
	if err != nil {
		t.Fatalf("loadProjectCatalog: %v", err)
	}
	if len(catalog) < 2 {
		t.Fatalf("catalog = %d projects", len(catalog))
	}
	names := make([]string, 0, len(catalog))
	for _, p := range catalog {
		names = append(names, p.Name)
		if p.Repo == "" || p.Ref == "" || len(p.Args) == 0 {
			t.Fatalf("invalid project %+v", p)
		}
	}
	for _, want := range []string{"chi", "cobra", "echo", "gin", "pocketbase"} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Errorf("catalog missing %q: %v", want, names)
		}
	}

	data, _ := json.Marshal([]Project{{Name: "a", Repo: "r", Ref: "s"}, {Name: "a", Repo: "r2", Ref: "s2"}})
	if _, err := parseProjectCatalog(data); err == nil || !strings.Contains(err.Error(), "duplicate project") {
		t.Fatalf("duplicate catalog error = %v", err)
	}
	data, _ = json.Marshal([]Project{{Name: "a", Repo: "", Ref: "s"}})
	if _, err := parseProjectCatalog(data); err == nil || !strings.Contains(err.Error(), "empty repo") {
		t.Fatalf("empty repo error = %v", err)
	}
}

func TestSelectProjects(t *testing.T) {
	catalog := []Project{
		{Name: "gin", Repo: "r1", Ref: "s1", Args: []string{"./..."}},
		{Name: "chi", Repo: "r2", Ref: "s2", Args: []string{"./..."}},
	}
	var warnings []string
	warnf := func(format string, args ...interface{}) { warnings = append(warnings, format) }
	got, err := selectProjects(catalog, []string{"gin", "chi", "gin"}, warnf)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "gin" || got[1].Name != "chi" {
		t.Fatalf("selected = %+v", got)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v", warnings)
	}
	if _, err := selectProjects(catalog, []string{"fiber"}, warnf); err == nil || !strings.Contains(err.Error(), "available: chi, gin") {
		t.Fatalf("unknown project error = %v", err)
	}
}

func TestParseCLIProjects(t *testing.T) {
	opts, err := parseCLI([]string{"--project", "gin", "--project=chi", "./runtime/test/benchmark"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opts.projects, []string{"gin", "chi"}) {
		t.Fatalf("projects = %v", opts.projects)
	}
	if !reflect.DeepEqual(opts.targets, []string{"./runtime/test/benchmark"}) {
		t.Fatalf("targets = %v", opts.targets)
	}
	if _, err := parseCLI([]string{"--project="}); err == nil {
		t.Fatal("expected error for empty --project")
	}
}

func TestProjectTargets(t *testing.T) {
	projects := []Project{{Name: "gin", Repo: "r", Ref: "s", Args: []string{"-count=1", "./..."}, Flags: []string{"-v"}}}
	targets := projectTargets(projects)
	if len(targets) != 1 {
		t.Fatalf("targets = %+v", targets)
	}
	tg := targets[0]
	if tg.Kind != "project" || tg.Name != "gin" || tg.Project == nil || tg.ModuleRel != "projects/gin" {
		t.Fatalf("target = %+v", tg)
	}
	args := projectTestArgs("/tmp/stats.json", "/tmp/src", *tg.Project)
	want := []string{"test", "--xgo-stats", "/tmp/stats.json", "--project-dir", "/tmp/src", "-v", "-count=1", "./..."}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("project args = %v, want %v", args, want)
	}
}

func TestEnsureProjectWorktree(t *testing.T) {
	repo := initTestRepo(t)
	sha := commitFile(t, repo, "go.mod", "module example.com/proj\n\ngo 1.18\n", "init")
	tmpRoot := t.TempDir()
	p := Project{Name: "proj", Repo: repo, Ref: sha, Args: []string{"./..."}}
	wd, err := ensureProjectWorktree(tmpRoot, "current", p)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := runGit(wd, "rev-parse", "HEAD"); err != nil || got != sha {
		t.Fatalf("worktree HEAD = %q, %v; want %s", got, err, sha)
	}
	// Recreate per run should remove stale artifacts.
	mustWrite(t, filepath.Join(wd, ".xgo", "gen", "stale"), "x")
	wd2, err := ensureProjectWorktree(tmpRoot, "current", p)
	if err != nil {
		t.Fatal(err)
	}
	if wd2 != wd {
		t.Fatalf("worktree path changed: %s vs %s", wd2, wd)
	}
	if fileExists(filepath.Join(wd2, ".xgo", "gen", "stale")) {
		t.Fatal("stale .xgo/gen survived worktree recreation")
	}
	wdBase, err := ensureProjectWorktree(tmpRoot, "baseline", p)
	if err != nil {
		t.Fatal(err)
	}
	if wdBase == wd {
		t.Fatal("baseline and current must use separate worktrees")
	}
}

func TestExecuteProjectTarget(t *testing.T) {
	repo := initTestRepo(t)
	sha := commitFile(t, repo, "go.mod", "module example.com/proj\n\ngo 1.18\n", "init")
	fakeXgo := filepath.Join(t.TempDir(), "fake-xgo")
	mustWrite(t, fakeXgo, `#!/bin/sh
stats=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "--xgo-stats" ]; then stats="$arg"; fi
  prev="$arg"
done
if [ -n "$stats" ]; then
cat > "$stats" <<'JSON'
{"schemaVersion":1,"kind":"xgo-run-stats","status":"ok","phasesMs":{"setup":10,"instrument":20,"finish":5,"prepare":35,"goExec":100,"total":135,"statsOverhead":1},"packages":{"loaded":3},"files":{"scanned":4,"rewritten":2,"edits":5,"trapFuncs":2},"overlay":{"entries":2},"caches":[]}
JSON
fi
echo "ok  example.com/proj 0.1s"
echo "?   example.com/proj/none [no test files]"
exit 0
`)
	if err := os.Chmod(fakeXgo, 0755); err != nil {
		t.Fatal(err)
	}
	p := Project{Name: "proj", Repo: repo, Ref: sha, Args: []string{"./..."}, Flags: []string{"-count=1"}}
	target := projectTargets([]Project{p})[0]
	report := executeTarget(targetRunOptions{
		RepoRoot:          repo,
		TmpRoot:           filepath.Join(t.TempDir(), "tmp"),
		RunLabel:          "current",
		RunIndex:          0,
		XgoBinary:         fakeXgo,
		XgoStatsSupported: true,
		Target:            target,
		BenchPattern:      ".",
		BenchTime:         "1s",
		Count:             1,
	})
	if report.Status != "ok" {
		t.Fatalf("status=%s error=%s", report.Status, report.Error)
	}
	if report.Kind != "project" || report.Name != "proj" || report.Module != "example.com/proj" {
		t.Fatalf("report fields = %+v", report)
	}
	if report.Outcome == nil || report.Outcome.Status != "ok" || report.Outcome.ExitCode != 0 || report.Outcome.PackagesOK != 2 || report.Outcome.PackagesFailed != 0 {
		t.Fatalf("outcome = %+v", report.Outcome)
	}
	if report.XgoStats == nil || *report.PhasesMs.Prepare != 35 || *report.PhasesMs.Exec != 100 || *report.PhasesMs.Total != 135 {
		t.Fatalf("phases = %+v stats=%+v", report.PhasesMs, report.XgoStats)
	}
	if len(report.Benchmarks) != 0 {
		t.Fatalf("project benchmarks = %+v", report.Benchmarks)
	}
}

func TestExecuteProjectTargetFailure(t *testing.T) {
	repo := initTestRepo(t)
	sha := commitFile(t, repo, "go.mod", "module example.com/proj\n\ngo 1.18\n", "init")
	fakeXgo := filepath.Join(t.TempDir(), "fake-xgo")
	mustWrite(t, fakeXgo, `#!/bin/sh
echo "FAIL	example.com/proj [build failed]"
exit 1
`)
	if err := os.Chmod(fakeXgo, 0755); err != nil {
		t.Fatal(err)
	}
	p := Project{Name: "proj", Repo: repo, Ref: sha, Args: []string{"./..."}}
	target := projectTargets([]Project{p})[0]
	report := executeTarget(targetRunOptions{
		RepoRoot: repo, TmpRoot: filepath.Join(t.TempDir(), "tmp"),
		RunLabel: "current", XgoBinary: fakeXgo, XgoStatsSupported: false, Target: target,
	})
	if report.Status != "error" || report.Error == "" {
		t.Fatalf("report = %+v", report)
	}
	if report.Outcome == nil || report.Outcome.Status != "fail" || report.Outcome.ExitCode != 1 || report.Outcome.PackagesFailed != 1 {
		t.Fatalf("outcome = %+v", report.Outcome)
	}
}

func TestRenderProjectReport(t *testing.T) {
	r := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now",
		Xgo:         XgoInfo{Version: "1.2.9"},
		ToolBuildMs: ToolBuildStats{Current: 1},
		Targets: []TargetReport{{
			Name: "gin", Kind: "project", Module: "github.com/gin-gonic/gin", Dir: "projects/gin", Package: "./...", Status: "ok",
			PhasesMs: PhasesMs{Prepare: int64Ptr(10), Exec: int64Ptr(20), Total: int64Ptr(30)},
			Outcome:  &TestOutcome{ExitCode: 0, Status: "ok", PackagesOK: 12, PackagesFailed: 0},
			XgoStats: sampleCurrentStats(),
		}},
	}
	text := string(renderText(r))
	for _, want := range []string{"TARGET gin project (projects/gin, ./...)", "OUTCOME", "exec", "packagesOK=12"} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q", want)
		}
	}
	html, err := renderHTML(r)
	if err != nil {
		t.Fatal(err)
	}
	htext := string(html)
	for _, want := range []string{"gin · projects/gin", "outcome current", "packagesOK=12", "exec"} {
		if !strings.Contains(htext, want) {
			t.Errorf("html missing %q", want)
		}
	}
	jsonData, err := renderReport(formatJSON, r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Report
	if err := json.Unmarshal(jsonData, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Targets[0].Name != "gin" || decoded.Targets[0].Kind != "project" || decoded.Targets[0].Outcome == nil || *decoded.Targets[0].PhasesMs.Exec != 20 {
		t.Fatalf("decoded target = %+v", decoded.Targets[0])
	}
}
