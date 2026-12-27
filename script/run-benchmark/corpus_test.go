package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRuntimeTestList(t *testing.T) {
	data := []byte(`[
  {"Dir":"","UsePlainGo":true,"Args":["./..."]},
  {"Dir":"runtime","UsePlainGo":true,"Args":["./core/..."]},
  {"Dir":"runtime/test","Args":["./bugs/...","./mock/..."],"Flags":["--trap-stdlib"],"Env":null},
  {"Dir":"./runtime/test/mock","Args":["./..."]},
  {"Dir":"runtime/test/build/env/windows","Args":null,"Env":["GOOS=windows"],"BuildOnly":true},
  {"Dir":"runtime/test/skipped","Args":["./..."],"Skip":"requires network","UsePlainGo":true}
]`)
	configs, err := parseRuntimeTestList(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 4 {
		t.Fatalf("configs = %d: %+v", len(configs), configs)
	}
	order := []string{"runtime/test", "runtime/test/build/env/windows", "runtime/test/mock", "runtime/test/skipped"}
	for i, want := range order {
		if configs[i].Dir != want {
			t.Errorf("configs[%d].Dir = %q, want %q", i, configs[i].Dir, want)
		}
	}
	if len(configs[0].Args) != 2 || configs[0].Flags[0] != "--trap-stdlib" {
		t.Errorf("runtime/test config = %+v", configs[0])
	}
	if configs[1].Args[0] != "./..." || configs[1].Env[0] != "GOOS=windows" || !configs[1].BuildOnly {
		t.Errorf("windows config = %+v", configs[1])
	}
	if configs[3].Skip != "requires network" || !configs[3].UsePlainGo {
		t.Errorf("skipped config = %+v", configs[3])
	}
	if _, err := parseRuntimeTestList([]byte("not json")); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestRuntimeTestTargetsAndFilter(t *testing.T) {
	repo := initTestRepo(t)
	mustMkdir(t, filepath.Join(repo, "runtime", "test", "mock"))
	mustWrite(t, filepath.Join(repo, "runtime", "test", "mock", "go.mod"), "module example.com/mock\n\ngo 1.18\n")
	mustMkdir(t, filepath.Join(repo, "runtime", "test", "trap"))
	mustWrite(t, filepath.Join(repo, "runtime", "test", "trap", "go.mod"), "module example.com/trap\n\ngo 1.18\n")

	orig := loadRuntimeTestListFunc
	loadRuntimeTestListFunc = func(repoRoot string) ([]runtimeTestConfig, error) {
		return []runtimeTestConfig{
			{Dir: "runtime/test/mock", Args: []string{"./..."}, Flags: []string{"--trap-stdlib"}},
			{Dir: "runtime/test/trap", Args: []string{"./..."}, Skip: "skip reason"},
		}, nil
	}
	defer func() { loadRuntimeTestListFunc = orig }()

	targets, err := runtimeTestTargets(repo, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %+v", targets)
	}
	if targets[0].Kind != "module" || targets[0].Name != "runtime/test/mock" || targets[0].Module != "example.com/mock" ||
		targets[0].Flags[0] != "--trap-stdlib" || targets[0].PlainGo {
		t.Fatalf("mock target = %+v", targets[0])
	}
	if targets[1].Skip != "skip reason" {
		t.Fatalf("trap target = %+v", targets[1])
	}

	filtered, err := runtimeTestTargets(repo, "mock$", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].Name != "runtime/test/mock" {
		t.Fatalf("filtered = %+v", filtered)
	}
	if _, err := runtimeTestTargets(repo, "(", nil); err == nil || !strings.Contains(err.Error(), "invalid regexp") {
		t.Fatalf("invalid filter error = %v", err)
	}
}

func TestFindBenchmarkPackages(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "go.mod"), "module example.com/m\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(dir, "svc.go"), "package m\n")
	mustWrite(t, filepath.Join(dir, "bench_test.go"), "package m\n\nfunc BenchmarkA(b *testing.B) {}\n")
	mustWrite(t, filepath.Join(dir, "sub", "sub_test.go"), "package sub\n\nfunc BenchmarkB(b *testing.B) {}\n")
	// nested module must be skipped
	mustWrite(t, filepath.Join(dir, "nested", "go.mod"), "module example.com/nested\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(dir, "nested", "x_test.go"), "package nested\n\nfunc BenchmarkC(b *testing.B) {}\n")
	// no benchmark
	mustWrite(t, filepath.Join(dir, "plain", "plain_test.go"), "package plain\n\nfunc TestX(t *testing.T) {}\n")

	pkgs, err := findBenchmarkPackages(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".", "sub"}
	if len(pkgs) != len(want) || pkgs[0] != want[0] || pkgs[1] != want[1] {
		t.Fatalf("packages = %v, want %v", pkgs, want)
	}
}

func TestExecuteModuleTargetWithBenchmark(t *testing.T) {
	repo := t.TempDir()
	modDir := filepath.Join(repo, "runtime", "test", "trap", "trap_bench")
	mustWrite(t, filepath.Join(modDir, "go.mod"), "module example.com/trap_bench\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(modDir, "svc.go"), "package trap_bench\n")
	mustWrite(t, filepath.Join(modDir, "bench_test.go"), "package trap_bench\n\nfunc BenchmarkFake(b *testing.B) {}\n")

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
{"schemaVersion":1,"kind":"xgo-run-stats","status":"ok","phasesMs":{"prepare":40,"goExec":60},"packages":{"loaded":5},"files":{"scanned":7,"rewritten":1,"edits":2,"trapFuncs":1},"overlay":{"entries":1},"caches":[]}
JSON
}
compile=0
for arg in "$@"; do
  if [ "$arg" = "-c" ]; then compile=1; fi
done
if [ "$compile" = "1" ]; then
  write_stats
  cat > "$out" <<'SH'
#!/bin/sh
echo "BenchmarkFake-10 100 120.5 ns/op"
echo "BenchmarkFake-10 100 118.5 ns/op"
SH
  chmod +x "$out"
  exit 0
fi
write_stats
echo "ok  	example.com/trap_bench	0.01s"
exit 0
`)
	if err := os.Chmod(fakeXgo, 0755); err != nil {
		t.Fatal(err)
	}
	target := Target{
		Name:      "runtime/test/trap/trap_bench",
		Module:    "example.com/trap_bench",
		ModuleDir: modDir,
		ModuleRel: "runtime/test/trap/trap_bench",
		Kind:      "module",
		Args:      []string{"./..."},
	}
	report := executeTarget(targetRunOptions{
		RepoRoot:          repo,
		TmpRoot:           filepath.Join(t.TempDir(), "tmp"),
		RunLabel:          "current",
		XgoBinary:         fakeXgo,
		XgoStatsSupported: true,
		Target:            target,
		BenchPattern:      ".",
		BenchTime:         "100ms",
		Count:             2,
		RuntimeBench:      true,
	})
	if report.Status != "ok" {
		t.Fatalf("status=%s error=%s", report.Status, report.Error)
	}
	if report.Kind != "module" || report.Mode != "xgo" {
		t.Fatalf("report = %+v", report)
	}
	if report.Outcome == nil || report.Outcome.PackagesOK != 1 {
		t.Fatalf("outcome = %+v", report.Outcome)
	}
	if report.XgoStats == nil || *report.PhasesMs.Prepare != 40 || *report.PhasesMs.Exec != 60 || *report.PhasesMs.Total != 100 {
		t.Fatalf("phases = %+v", report.PhasesMs)
	}
	if len(report.Benchmarks) != 1 {
		t.Fatalf("benchmarks = %+v", report.Benchmarks)
	}
	bench := report.Benchmarks[0]
	if bench.Name != "BenchmarkFake" || bench.SampleCount != 2 || bench.GOMAXPROCS != 10 {
		t.Fatalf("bench = %+v", bench)
	}
	if bench.NsPerOp < 118 || bench.NsPerOp > 121 {
		t.Fatalf("ns/op = %v", bench.NsPerOp)
	}
	if report.BenchPhasesMs == nil || report.BenchPhasesMs.Prepare == nil || *report.BenchPhasesMs.Prepare != 40 ||
		report.BenchPhasesMs.Compile == nil || *report.BenchPhasesMs.Compile != 60 ||
		report.BenchPhasesMs.Total == nil || *report.BenchPhasesMs.Total != 100+*report.BenchPhasesMs.Run {
		t.Fatalf("bench phases = %+v", report.BenchPhasesMs)
	}
}

func TestExecuteModuleTargetSkipPlainBuildOnly(t *testing.T) {
	repo := t.TempDir()
	modDir := filepath.Join(repo, "mod")
	mustWrite(t, filepath.Join(modDir, "go.mod"), "module example.com/mod\n\ngo 1.18\n")
	mustWrite(t, filepath.Join(modDir, "mod_test.go"), "package mod\n\nimport \"testing\"\n\nfunc TestOK(t *testing.T) {}\n")

	// skip: must not invoke xgo
	skipTarget := Target{Name: "runtime/test/skip", ModuleDir: modDir, ModuleRel: "runtime/test/skip", Kind: "module", Args: []string{"./..."}, Skip: "env required"}
	report := executeTarget(targetRunOptions{RepoRoot: repo, TmpRoot: t.TempDir(), RunLabel: "current", XgoBinary: "/nonexistent", Target: skipTarget})
	if report.Status != "skipped" || report.Error != "env required" {
		t.Fatalf("skip report = %+v", report)
	}

	// plain go module: invoked via go test without xgo stats
	plainTarget := Target{Name: "runtime/test/plain", ModuleDir: modDir, ModuleRel: "runtime/test/plain", Kind: "module", Args: []string{"./..."}, PlainGo: true}
	plain := executeTarget(targetRunOptions{RepoRoot: repo, TmpRoot: t.TempDir(), RunLabel: "current", XgoBinary: "/nonexistent", Target: plainTarget})
	if plain.Status != "ok" || plain.Mode != "plain" || plain.XgoStats != nil {
		t.Fatalf("plain report = %+v", plain)
	}
	if plain.Outcome == nil || plain.Outcome.Status != "ok" {
		t.Fatalf("plain outcome = %+v", plain.Outcome)
	}

	// build-only module uses -c -o <dir>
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
cat > "$stats" <<'JSON'
{"schemaVersion":1,"kind":"xgo-run-stats","status":"ok","phasesMs":{"prepare":10,"goExec":20},"packages":{"loaded":1},"files":{"scanned":1},"overlay":{},"caches":[]}
JSON
exit 0
`)
	if err := os.Chmod(fakeXgo, 0755); err != nil {
		t.Fatal(err)
	}
	buildTarget := Target{Name: "runtime/test/build", ModuleDir: modDir, ModuleRel: "runtime/test/build", Kind: "module", Args: []string{"./..."}, BuildOnly: true, Env: []string{"GOOS=windows"}}
	built := executeTarget(targetRunOptions{RepoRoot: repo, TmpRoot: t.TempDir(), RunLabel: "current", XgoBinary: fakeXgo, XgoStatsSupported: true, Target: buildTarget})
	if built.Status != "ok" || built.Outcome != nil {
		t.Fatalf("build-only report = %+v", built)
	}
	if built.XgoStats == nil || *built.PhasesMs.Total != 30 {
		t.Fatalf("build-only phases = %+v stats=%+v", built.PhasesMs, built.XgoStats)
	}
}

func TestModuleSnapshotRoundTrip(t *testing.T) {
	report := &Report{
		SchemaVersion: 1, Kind: "xgo-benchmark-report", GeneratedAt: "now",
		Xgo:         XgoInfo{Version: "1.2.9"},
		ToolBuildMs: ToolBuildStats{Current: 1},
		Runs:        2,
		Targets: []TargetReport{
			{
				Name: "runtime/test/trap/trap_bench", Kind: "module", Mode: "xgo", Status: "ok",
				Dir: "runtime/test/trap/trap_bench", Package: "./...",
				PhasesMs:      PhasesMs{Prepare: int64Ptr(10), Exec: int64Ptr(20), Total: int64Ptr(30)},
				BenchPhasesMs: &PhasesMs{Prepare: int64Ptr(5), Compile: int64Ptr(6), Run: int64Ptr(7), Total: int64Ptr(18)},
				XgoStats:      sampleCurrentStats(),
				Benchmarks: []BenchmarkReport{{
					Name: "BenchmarkFake", FullName: "BenchmarkFake-10", GOMAXPROCS: 10, SampleCount: 1,
					NsPerOp: 120.5, BytesPerOp: float64Ptr(0), AllocsPerOp: float64Ptr(0),
					Samples: []BenchmarkSample{{Iterations: 100, NsPerOp: 120.5}},
				}},
			},
			{Name: "runtime/test/skipped", Kind: "module", Mode: "plain", Status: "skipped", Dir: "runtime/test/skipped", Error: "env required", PhasesMs: PhasesMs{}},
		},
	}
	snapshot := buildSnapshot(report, snapshotMeta{Version: "latest", Commit: "c1"})
	if len(snapshot.Targets) != 2 {
		t.Fatalf("snapshot targets = %d", len(snapshot.Targets))
	}
	if snapshot.Targets[0].Mode != "xgo" || snapshot.Targets[0].BenchPhasesMs == nil || len(snapshot.Targets[0].Benchmarks) != 1 {
		t.Fatalf("module snapshot target = %+v", snapshot.Targets[0])
	}
	if snapshot.Targets[1].Status != "skipped" {
		t.Fatalf("skipped snapshot target = %+v", snapshot.Targets[1])
	}
	baseline := snapshot.baselineTargets()
	if len(baseline) != 2 {
		t.Fatalf("baseline = %+v", baseline)
	}
	if baseline[0].Kind != "module" || baseline[0].BenchPhasesMs == nil || baseline[0].Benchmarks[0].NsPerOp != 120.5 {
		t.Fatalf("baseline module = %+v", baseline[0])
	}
	if baseline[1].Status != "skipped" {
		t.Fatalf("baseline skipped status = %q", baseline[1].Status)
	}
	if found := snapshot.targetFor(report.Targets[0]); found == nil || found.Name != "runtime/test/trap/trap_bench" {
		t.Fatalf("targetFor = %+v", found)
	}
}

func TestParseCLIRuntimeTestFlags(t *testing.T) {
	opts, err := parseCLI([]string{"--runtime-tests", "--runtime-test-filter", "mock", "--runtime-bench=false", "--runtime-bench-include-race", "--allow-failed"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.runtimeTests || opts.runtimeTestFilter != "mock" || opts.runtimeBench || !opts.runtimeBenchIncludeRace || !opts.allowFailed {
		t.Fatalf("opts = %+v", opts)
	}
	opts, err = parseCLI([]string{"--runtime-tests"})
	if err != nil || !opts.runtimeBench {
		t.Fatalf("default runtimeBench opts = %+v err=%v", opts, err)
	}
	if _, err := parseCLI([]string{"--runtime-tests=true"}); err == nil {
		t.Fatal("expected error for --runtime-tests value")
	}
	if _, err := parseCLI([]string{"--runtime-bench=maybe"}); err == nil {
		t.Fatal("expected invalid bool error")
	}
	if _, err := parseCLI([]string{"--runtime-bench-include-race=true"}); err == nil {
		t.Fatal("expected error for --runtime-bench-include-race value")
	}
}

func TestParseCLIProjectBench(t *testing.T) {
	opts, err := parseCLI([]string{"--project", "gin"})
	if err != nil || !opts.projectBench {
		t.Fatalf("default projectBench off: %+v err=%v", opts, err)
	}
	opts, err = parseCLI([]string{"--project-bench=false"})
	if err != nil || opts.projectBench {
		t.Fatalf("--project-bench=false opts=%+v err=%v", opts, err)
	}
	if _, err := parseCLI([]string{"--project-bench=maybe"}); err == nil {
		t.Fatal("expected invalid bool error")
	}
}

func TestFilterBenchmarkNoiseLines(t *testing.T) {
	in := "BenchmarkCodeCheckoutHeads/git-10 \tInitialized empty Git repository in /tmp/x\n" +
		"BenchmarkCodeCheckoutHeads/git-10 100 1234.5 ns/op\n" +
		"PASS\n"
	out := filterBenchmarkNoiseLines(in)
	if strings.Contains(out, "Initialized empty") {
		t.Fatalf("noise kept: %q", out)
	}
	samples, err := parseBenchmarkOutput(out)
	if err != nil || len(samples) != 1 || samples[0].Name != "BenchmarkCodeCheckoutHeads/git" {
		t.Fatalf("samples=%+v err=%v", samples, err)
	}
}
