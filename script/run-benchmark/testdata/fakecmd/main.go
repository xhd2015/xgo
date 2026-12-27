// Command fakecmd is a test helper used by script/run-benchmark tests as a
// stand-in for external executables. It behaves according to the base name it
// was copied to:
//
//   - fake-xgo* : impersonates xgo (writes --xgo-stats, copies itself to -o)
//   - bench*    : impersonates a compiled benchmark test binary
//   - gh*       : impersonates the gh CLI
//
// Output, exit status and stats JSON are read from files named by env vars so
// the same binary works on Windows without shell scripts.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	base := strings.ToLower(filepath.Base(os.Args[0]))
	switch {
	case strings.HasPrefix(base, "gh"):
		runGH()
	case strings.HasPrefix(base, "bench"):
		runBench()
	default:
		runXgo()
	}
}

func envFile(name string) string {
	path := strings.TrimSpace(os.Getenv(name))
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func envExit(name string) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

func runXgo() {
	args := os.Args[1:]
	var statsPath, outPath string
	compile := false
	prev := ""
	for _, arg := range args {
		switch prev {
		case "--xgo-stats":
			statsPath = arg
		case "-o":
			outPath = arg
		}
		if arg == "-c" {
			compile = true
		}
		prev = arg
	}
	if statsPath != "" {
		if data := envFile("FAKE_XGO_STATS_FILE"); data != "" {
			_ = os.WriteFile(statsPath, []byte(data), 0o644)
		}
	}
	if compile && outPath != "" {
		if info, err := os.Stat(outPath); err == nil && info.IsDir() {
			outPath = filepath.Join(outPath, executableNameForTest("bench.test"))
		}
		if self, err := os.Executable(); err == nil {
			_ = copyExecutable(self, outPath)
		}
	}
	fmt.Print(envFile("FAKE_XGO_STDOUT_FILE"))
	fmt.Fprint(os.Stderr, envFile("FAKE_XGO_STDERR_FILE"))
	os.Exit(envExit("FAKE_XGO_EXIT"))
}

func runBench() {
	fmt.Print(envFile("FAKE_BENCH_STDOUT_FILE"))
	fmt.Fprint(os.Stderr, envFile("FAKE_BENCH_STDERR_FILE"))
	os.Exit(envExit("FAKE_BENCH_EXIT"))
}

func runGH() {
	fmt.Print(envFile("FAKE_GH_STDOUT_FILE"))
	fmt.Fprint(os.Stderr, envFile("FAKE_GH_STDERR_FILE"))
	os.Exit(envExit("FAKE_GH_EXIT"))
}

func executableNameForTest(base string) string {
	if strings.HasSuffix(strings.ToLower(os.Args[0]), ".exe") && !strings.HasSuffix(strings.ToLower(base), ".exe") {
		return base + ".exe"
	}
	return base
}

func copyExecutable(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
