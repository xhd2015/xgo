package load

import (
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadPackagesStats(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/loadstats\n\ngo 1.18\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package loadstats\n\nfunc A() int { return 1 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	large := "package loadstats\n\n" + strings.Repeat("// large file padding\n", 40)
	if err := os.WriteFile(filepath.Join(dir, "big.go"), []byte(large), 0644); err != nil {
		t.Fatal(err)
	}

	pkgs, err := LoadPackages([]string{"./..."}, LoadOptions{
		Dir:             dir,
		MaxFileSize:     200,
		FilterErrorFile: true,
		Goroot:          runtime.GOROOT(),
		Fset:            token.NewFileSet(),
	})
	if err != nil {
		t.Fatalf("LoadPackages: %v", err)
	}
	stats := pkgs.Stats
	if stats.Packages < 1 {
		t.Fatalf("Packages = %d, want >= 1", stats.Packages)
	}
	if stats.Files < 2 {
		t.Fatalf("Files = %d, want >= 2", stats.Files)
	}
	if stats.FilesParsed < 1 {
		t.Fatalf("FilesParsed = %d, want >= 1", stats.FilesParsed)
	}
	if stats.FilesTooLarge != 1 {
		t.Fatalf("FilesTooLarge = %d, want 1", stats.FilesTooLarge)
	}
	if stats.FilesError != 0 {
		t.Fatalf("FilesError = %d, want 0", stats.FilesError)
	}
	if stats.GoListMs < 0 || stats.ReadParseMs < 0 {
		t.Fatalf("negative timing: %+v", stats)
	}
}
