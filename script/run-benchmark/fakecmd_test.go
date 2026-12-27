package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// fakeCommandBinary is the compiled cross-platform fake command helper. It is
// copied (and renamed) by tests to impersonate xgo, benchmark binaries or gh.
var fakeCommandBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "run-benchmark-fakecmd-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out := filepath.Join(dir, executableName("fakecmd"))
	cmd := exec.Command("go", "build", "-o", out, "./testdata/fakecmd")
	if output, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(dir)
		fmt.Fprintf(os.Stderr, "build fakecmd: %v\n%s\n", err, output)
		os.Exit(1)
	}
	fakeCommandBinary = out
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// writeFakeCommand copies the fake helper into dir under base (with the
// platform executable suffix) and returns the resulting path.
func writeFakeCommand(t *testing.T, dir, base string) string {
	t.Helper()
	if fakeCommandBinary == "" {
		t.Fatal("fake command binary was not built")
	}
	dst := filepath.Join(dir, executableName(base))
	data, err := os.ReadFile(fakeCommandBinary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}

func writeFakeConfigFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

type fakeXgoOptions struct {
	StatsFile   string
	Stdout      string
	Stderr      string
	Exit        int
	BenchStdout string
	BenchStderr string
	BenchExit   int
}

// useFakeXgo configures the behavior of fake-xgo helper binaries for the test.
func useFakeXgo(t *testing.T, opts fakeXgoOptions) {
	t.Helper()
	set := func(env, content string) {
		if content == "" {
			t.Setenv(env, "")
			return
		}
		t.Setenv(env, writeFakeConfigFile(t, env+".txt", content))
	}
	set("FAKE_XGO_STATS_FILE", opts.StatsFile)
	set("FAKE_XGO_STDOUT_FILE", opts.Stdout)
	set("FAKE_XGO_STDERR_FILE", opts.Stderr)
	if opts.Exit != 0 {
		t.Setenv("FAKE_XGO_EXIT", fmt.Sprintf("%d", opts.Exit))
	} else {
		t.Setenv("FAKE_XGO_EXIT", "")
	}
	set("FAKE_BENCH_STDOUT_FILE", opts.BenchStdout)
	set("FAKE_BENCH_STDERR_FILE", opts.BenchStderr)
	if opts.BenchExit != 0 {
		t.Setenv("FAKE_BENCH_EXIT", fmt.Sprintf("%d", opts.BenchExit))
	} else {
		t.Setenv("FAKE_BENCH_EXIT", "")
	}
}

func useFakeGH(t *testing.T, stdout string, exit int) {
	t.Helper()
	if stdout == "" {
		t.Setenv("FAKE_GH_STDOUT_FILE", "")
	} else {
		t.Setenv("FAKE_GH_STDOUT_FILE", writeFakeConfigFile(t, "gh-stdout.txt", stdout))
	}
	t.Setenv("FAKE_GH_STDERR_FILE", "")
	if exit != 0 {
		t.Setenv("FAKE_GH_EXIT", fmt.Sprintf("%d", exit))
	} else {
		t.Setenv("FAKE_GH_EXIT", "")
	}
}
