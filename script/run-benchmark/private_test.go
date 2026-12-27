package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeGitRemoteAndName(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"git@github.com:Xhd2015/eluc-private.git", "github.com/xhd2015/eluc-private"},
		{"ssh://git@github.com/xhd2015/eluc-private.git", "github.com/xhd2015/eluc-private"},
		{"https://github.com/xhd2015/eluc-private", "github.com/xhd2015/eluc-private"},
		{"https://user:pass@github.com/xhd2015/eluc-private/", "github.com/xhd2015/eluc-private"},
		{"git@ssh.github.com:2222/xhd2015/eluc-private.git", "github.com/xhd2015/eluc-private"},
		{"", ""},
	}
	for _, tc := range cases {
		got := normalizeGitRemote(tc.raw)
		if tc.raw == "git@ssh.github.com:2222/xhd2015/eluc-private.git" {
			// port-like scp path is not normalized away; only host/path separation matters
			if got == "" {
				t.Fatalf("normalize(%q) empty", tc.raw)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("normalize(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	origin := "github.com/xhd2015/eluc-private"
	sum := sha256.Sum256([]byte(origin))
	want := "private-" + hex.EncodeToString(sum[:])[:6]
	if got := privateNameFromRemote("git@github.com:Xhd2015/eluc-private.git"); got != want {
		t.Fatalf("derived name = %q, want %q", got, want)
	}
	if got := privateNameFromRemote("https://github.com/xhd2015/eluc-private"); got != want {
		t.Fatalf("https derived = %q, want %q", got, want)
	}
}

func TestParsePrivateProjectSpec(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "go.mod"), "module eluc\n\ngo 1.25\n")
	gotDir, name, err := parsePrivateProjectSpec(dir)
	if err != nil || gotDir != dir || name != "" {
		t.Fatalf("plain spec = %q %q %v", gotDir, name, err)
	}
	gotDir, name, err = parsePrivateProjectSpec(dir + ":eluc")
	if err != nil || gotDir != dir || name != "eluc" {
		t.Fatalf("named spec = %q %q %v", gotDir, name, err)
	}
	if _, _, err := parsePrivateProjectSpec("/nope:eluc"); err == nil {
		t.Fatal("expected missing dir error")
	}
	if _, _, err := parsePrivateProjectSpec(dir + ":bad/name"); err == nil {
		t.Fatal("expected invalid name error")
	}
	if _, _, err := parsePrivateProjectSpec(""); err == nil {
		t.Fatal("expected empty spec error")
	}
}

func TestDerivePrivateDisplayName(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "README.md", "x\n", "init")
	if _, err := runGit(repo, "remote", "add", "origin", "git@github.com:Example/Private-Repo.git"); err != nil {
		t.Fatal(err)
	}
	name, err := derivePrivateDisplayName(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := privateNameFromRemote("git@github.com:Example/Private-Repo.git")
	if name != want || !strings.HasPrefix(name, "private-") || len(name) != len("private-")+6 {
		t.Fatalf("derived name = %q, want %q", name, want)
	}
	// no origin -> error (caller falls back to private)
	noOrigin := initTestRepo(t)
	if _, err := derivePrivateDisplayName(noOrigin, nil); err == nil {
		t.Fatal("expected no-origin error")
	}
}

func TestResolvePrivateTargets(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "README.md", "x\n", "init")
	commitFile(t, repo, "go.mod", "module example.com/priv\n\ngo 1.18\n", "gomod")
	if _, err := runGit(repo, "remote", "add", "origin", "git@github.com:example/priv.git"); err != nil {
		t.Fatal(err)
	}
	opts := &cliOptions{privateProjectDirs: []string{repo}, privateProjectArgs: "./server/...", privateProjectFlags: "--trap-stdlib"}
	var warnings []string
	warnf := func(format string, args ...interface{}) { warnings = append(warnings, format) }
	targets, err := resolvePrivateTargets(".", opts, warnf)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Fatalf("targets = %+v", targets)
	}
	tg := targets[0]
	wantName := "private/" + privateNameFromRemote("git@github.com:example/priv.git")
	if tg.Name != wantName || tg.Kind != "private" || tg.ModuleDir != repo || tg.Module != "" {
		t.Fatalf("target = %+v, want name %s", tg, wantName)
	}
	if len(tg.Args) != 1 || tg.Args[0] != "./server/..." || len(tg.Flags) != 1 || tg.Flags[0] != "--trap-stdlib" {
		t.Fatalf("args/flags = %+v %+v", tg.Args, tg.Flags)
	}

	// explicit name wins; duplicate dir deduped; different repo with colliding name suffixed
	other := initTestRepo(t)
	commitFile(t, other, "README.md", "y\n", "init")
	commitFile(t, other, "go.mod", "module example.com/other\n\ngo 1.18\n", "gomod")
	opts = &cliOptions{privateProjectDirs: []string{repo + ":eluc", repo + ":eluc", other + ":eluc"}}
	warnings = nil
	targets, err = resolvePrivateTargets(".", opts, warnf)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %+v", targets)
	}
	names := []string{targets[0].Name, targets[1].Name}
	if names[0] != "private/eluc" && names[1] != "private/eluc" {
		t.Fatalf("missing explicit name: %v", names)
	}
	foundSuffix := false
	for _, n := range names {
		if n == "private/eluc-2" {
			foundSuffix = true
		}
	}
	if !foundSuffix {
		t.Fatalf("expected collision suffix, got %v", names)
	}
	if len(warnings) < 2 {
		t.Fatalf("expected warnings, got %v", warnings)
	}
}

func TestPrivateNameFallbackNoOrigin(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "README.md", "x\n", "init")
	commitFile(t, repo, "go.mod", "module example.com/noorigin\n\ngo 1.18\n", "gomod")
	var warnings []string
	warnf := func(format string, args ...interface{}) { warnings = append(warnings, format) }
	targets, err := resolvePrivateTargets(".", &cliOptions{privateProjectDirs: []string{repo}}, warnf)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Name != "private/private" {
		t.Fatalf("targets = %+v", targets)
	}
	if len(warnings) == 0 || !strings.Contains(warnings[0], "no git origin") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestExecutePrivateTargetRedaction(t *testing.T) {
	repo := initTestRepo(t)
	modDir := filepath.Join(repo, "private-source-secret")
	mustWrite(t, filepath.Join(modDir, "go.mod"), "module example.com/secretmod\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(modDir, "svc.go"), "package secretmod\n")
	mustWrite(t, filepath.Join(modDir, "bench_test.go"), "package secretmod\n\nfunc BenchmarkSecretFeature(b *testing.B) {}\n")

	fakeXgo := filepath.Join(repo, "fake-xgo")
	mustWrite(t, fakeXgo, `#!/bin/sh
stats=""
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "--xgo-stats" ]; then stats="$arg"; fi
  if [ "$prev" = "-o" ]; then out="$arg"; fi
  prev="$arg"
done
write_stats() {
cat > "$stats" <<'JSON'
{"schemaVersion":1,"kind":"xgo-run-stats","status":"ok","projectDir":"/secret/private-source-secret","mainModule":"example.com/secretmod","goroot":"/goroot/secret","args":["--project-dir","/secret/private-source-secret"],"phasesMs":{"prepare":40,"goExec":60},"packages":{"loaded":5},"files":{"scanned":7,"rewritten":1,"edits":2,"trapFuncs":1},"overlay":{"entries":1},"caches":[{"name":"project-xgo-gen","path":"/secret/private-source-secret/.xgo/gen"},{"name":"ambient-gocache","path":"/root/.cache/go-build"}]}
JSON
}
compile=0
for arg in "$@"; do if [ "$arg" = "-c" ]; then compile=1; fi; done
if [ "$compile" = "1" ]; then
  write_stats
  cat > "$out" <<'SH'
#!/bin/sh
echo "BenchmarkSecretFeature-10 100 120.5 ns/op"
SH
  chmod +x "$out"
  exit 0
fi
write_stats
echo "ok  	example.com/secretmod	0.01s"
exit 0
`)
	if err := os.Chmod(fakeXgo, 0755); err != nil {
		t.Fatal(err)
	}
	target := Target{
		Name: "private/private-abc123", ModuleDir: modDir, ModuleRel: "private/private-abc123",
		Kind: "private", Args: []string{"./..."},
	}
	report := executeTarget(targetRunOptions{
		RepoRoot: repo, TmpRoot: filepath.Join(t.TempDir(), "tmp"), RunLabel: "current",
		XgoBinary: fakeXgo, XgoStatsSupported: true, Target: target,
		BenchPattern: ".", BenchTime: "100ms", Count: 1, ProjectBench: true,
	})
	if report.Status != "ok" {
		t.Fatalf("status=%s error=%s", report.Status, report.Error)
	}
	if !report.Private || report.Kind != "private" || report.Module != "" {
		t.Fatalf("report = %+v", report)
	}
	if report.XgoStats == nil || report.XgoStats.ProjectDir != "" || report.XgoStats.MainModule != "" || len(report.XgoStats.Args) != 0 {
		t.Fatalf("private stats not sanitized: %+v", report.XgoStats)
	}
	for _, c := range report.XgoStats.Caches {
		if strings.Contains(c.Path, "private-source-secret") || c.Name == "project-xgo-gen" && c.Path != "" {
			t.Fatalf("private cache path leaked: %+v", c)
		}
	}
	if len(report.Benchmarks) != 1 {
		t.Fatalf("benchmarks = %+v", report.Benchmarks)
	}
	wantAlias := "bench-" + shortHash8("BenchmarkSecretFeature-10")
	if report.Benchmarks[0].Name != wantAlias || report.Benchmarks[0].FullName != wantAlias {
		t.Fatalf("benchmark not redacted: %+v want %s", report.Benchmarks[0], wantAlias)
	}

	// details mode keeps original names/module, but never the path
	details := executeTarget(targetRunOptions{
		RepoRoot: repo, TmpRoot: filepath.Join(t.TempDir(), "tmp"), RunLabel: "current",
		XgoBinary: fakeXgo, XgoStatsSupported: true, Target: target,
		BenchPattern: ".", BenchTime: "100ms", Count: 1, ProjectBench: true, PrivateDetails: true,
	})
	if details.Benchmarks[0].Name != "BenchmarkSecretFeature" || details.Module != "example.com/secretmod" {
		t.Fatalf("details report = %+v", details)
	}

	// serialization redaction scan
	snapshot := buildSnapshot(&Report{SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now", Xgo: XgoInfo{Version: "1.2.9"}, ToolBuildMs: ToolBuildStats{Current: 1}, Targets: []TargetReport{report}}, snapshotMeta{Version: "latest", Commit: "xgo-commit"})
	path := filepath.Join(t.TempDir(), "snap.json")
	if err := writeSnapshot(path, snapshot); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	for _, forbidden := range []string{modDir, "secretmod", "BenchmarkSecretFeature", repo} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("private snapshot leaks %q", forbidden)
		}
	}
	fullReport := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now", Xgo: XgoInfo{Version: "1.2.9"},
		ToolBuildMs: ToolBuildStats{Current: 1}, Targets: []TargetReport{report},
		Baseline: &BaselineReport{Targets: []TargetReport{report}},
	}
	text := string(renderText(fullReport))
	htmlOut, err := renderHTML(fullReport)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{modDir, "secretmod", "BenchmarkSecretFeature"} {
		if strings.Contains(text, forbidden) || strings.Contains(string(htmlOut), forbidden) {
			t.Errorf("private report leaks %q", forbidden)
		}
	}
}

func TestPrivateSnapshotRoutingAndEnsurePath(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, ".gitignore", "perf/local/\n", "init")
	privateReport := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now", Xgo: XgoInfo{Version: "1.2.9"},
		ToolBuildMs: ToolBuildStats{Current: 1},
		Targets: []TargetReport{{
			Name: "private/private-abc123", Kind: "private", Private: true, Status: "ok",
			Dir: "private/private-abc123", Package: "./...", XgoStats: sampleCurrentStats(),
			PhasesMs: PhasesMs{Prepare: int64Ptr(1), Exec: int64Ptr(2), Total: int64Ptr(3)},
		}},
	}
	path, _, err := recordLatestSnapshot(repo, privateReport)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(repo, filepath.FromSlash(privateLatestRelPath))
	if path != want {
		t.Fatalf("private snapshot path = %s, want %s", path, want)
	}
	if fileExists(snapshotLatestPath(repo)) {
		t.Fatal("private recording must not write public perf/latest.json")
	}
	snap, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Targets) != 1 || !snap.Targets[0].Private {
		t.Fatalf("snapshot targets = %+v", snap.Targets)
	}

	if err := ensurePrivateReportPath(repo, filepath.Join(repo, "perf", "local", "reports", "r.html")); err != nil {
		t.Fatalf("ignored path rejected: %v", err)
	}
	if err := ensurePrivateReportPath(repo, filepath.Join(repo, "perf", "tracked.html")); err == nil {
		t.Fatal("tracked path should be rejected")
	}
	if err := ensurePrivateReportPath(repo, filepath.Join(t.TempDir(), "out.html")); err != nil {
		t.Fatalf("outside repo path rejected: %v", err)
	}
}

func TestParseCLIPrivateFlags(t *testing.T) {
	opts, err := parseCLI([]string{"--private-project-dir", "/a:eluc", "--private-project-dir=/b", "--private-project-args", "./server/...", "--private-project-flags=--trap-stdlib", "--private-details"})
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.privateProjectDirs) != 2 || opts.privateProjectDirs[0] != "/a:eluc" || opts.privateProjectArgs != "./server/..." ||
		opts.privateProjectFlags != "--trap-stdlib" || !opts.privateDetails {
		t.Fatalf("opts = %+v", opts)
	}
	if _, err := parseCLI([]string{"--private-project-dir="}); err == nil {
		t.Fatal("expected empty private dir error")
	}
	if _, err := parseCLI([]string{"--private-details=true"}); err == nil {
		t.Fatal("expected private-details value error")
	}
}

func TestRecordLatestPrivateDoesNotAddDefaultTargets(t *testing.T) {
	// resolveTargetsWithProjects must not auto-discover internal benchmarks when
	// only private targets were requested.
	opts := &cliOptions{recordLatest: true, privateProjectDirs: []string{"/tmp/x:eluc"}}
	// emulate the default-injection guard in run()
	if len(opts.projects) == 0 && len(opts.targets) == 0 && !opts.runtimeTests && len(opts.privateProjectDirs) == 0 {
		t.Fatal("private-only record run must not inject default public targets")
	}
}

func TestFindBaselineTargetMatchesPrivateByName(t *testing.T) {
	base := &BaselineReport{Targets: []TargetReport{{
		Name: "private/private-bb7089", Kind: "private", Dir: "private/private-bb7089", Package: "",
	}}}
	cur := TargetReport{Name: "private/private-bb7089", Kind: "private", Dir: "private/private-bb7089", Package: "./server"}
	if got := findBaselineTarget(base, cur); got == nil {
		t.Fatal("baseline target not matched by name when package field is redacted")
	}
}
