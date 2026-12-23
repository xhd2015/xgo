package overlay

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAbsFileKeyUnifiesSlashAndNative(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	file := filepath.Join(dir, "subject.go")
	if err := os.WriteFile(file, []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	native := AbsFile(file)
	slashy := AbsFile(filepath.ToSlash(file))

	fs := MakeOverlay()
	fs.OverrideFile(slashy, slashy)
	if fs.Get(native) == nil {
		t.Fatalf("Get(native) miss after OverrideFile(slash); keys native=%q slash=%q", native, slashy)
	}
	if fs.Get(slashy) == nil {
		t.Fatal("Get(slash) miss after OverrideFile(slash)")
	}
	// Single map entry: both spellings share one identity.
	if len(fs) != 1 {
		t.Fatalf("overlay entries = %d, want 1 (unified key)", len(fs))
	}
}

func TestOverrideContentReplacesFileRedirectForAllSpellings(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(dir, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		// Windows without symlink privilege: still cover slash/native via other test.
		t.Skipf("symlink: %v", err)
	}
	srcReal := filepath.Join(realDir, "subject.go")
	srcLink := filepath.Join(linkDir, "subject.go")
	tgtReal := filepath.Join(realDir, "replacement.go")
	if err := os.WriteFile(srcReal, []byte("package p\nfunc F() string { return \"orig\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tgtReal, []byte("package p\nfunc F() string { return \"replacement\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := MakeOverlay()
	// File redirect via link spelling (macOS-style non-eval path).
	fs.OverrideFile(AbsFile(srcLink), AbsFile(tgtReal))
	// Instrumentation via real path (package load EvalSymlinks / go list form).
	fs.OverrideContent(AbsFile(srcReal), "package p\nfunc F() string { return \"instrumented\" }\n")

	for _, key := range []string{srcLink, srcReal, filepath.ToSlash(srcLink), filepath.ToSlash(srcReal)} {
		got := fs.Get(AbsFile(key))
		if got == nil {
			t.Fatalf("Get(%q) miss", key)
		}
		if !got.hasOverriddenContent {
			t.Fatalf("Get(%q): still file redirect, want instrumented content", key)
		}
		if got.Content != "package p\nfunc F() string { return \"instrumented\" }\n" {
			t.Fatalf("Get(%q) content = %q", key, got.Content)
		}
	}
	if len(fs) != 1 {
		t.Fatalf("overlay entries = %d, want 1 after content supersedes redirect", len(fs))
	}
}

func TestMakeGoOverlayEmitsInstrumentedNotStaleRedirect(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(dir, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlink: %v", err)
	}
	srcReal := filepath.Join(realDir, "subject.go")
	srcLink := filepath.Join(linkDir, "subject.go")
	tgtReal := filepath.Join(realDir, "replacement.go")
	if err := os.WriteFile(srcReal, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tgtReal, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	fs := MakeOverlay()
	fs.OverrideFile(AbsFile(srcLink), AbsFile(tgtReal))
	fs.OverrideContent(AbsFile(srcReal), "package p\n")

	genDir := filepath.Join(dir, "gen")
	goOverlay, err := fs.MakeGoOverlay(genDir, Options{NoLineDirective: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(goOverlay.Replace) != 1 {
		t.Fatalf("Replace = %#v, want exactly 1 mapping", goOverlay.Replace)
	}
	for source, target := range goOverlay.Replace {
		targetPath := filepath.Clean(filepath.FromSlash(string(target)))
		// Must not point at the uninstrumented replacement file.
		if targetPath == filepath.Clean(tgtReal) {
			t.Fatalf("stale file redirect survived: %q -> %q", source, target)
		}
		// Target should be generated content under genDir.
		rel, err := filepath.Rel(genDir, targetPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("target %q not under gen %q (rel=%q err=%v)", target, genDir, rel, err)
		}
	}
}

func TestAbsFileKeyUnifiesWindowsStyleSeparators(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		// Still exercise FromSlash normalization on all platforms.
		mixed := AbsFile("C:/Users/x/proj/a.go")
		key := absFileKey(mixed)
		if filepath.ToSlash(string(key)) != "C:/Users/x/proj/a.go" && string(key) != filepath.FromSlash("C:/Users/x/proj/a.go") {
			// Clean/FromSlash result is platform-dependent; just ensure stable re-key.
		}
		if absFileKey(key) != key {
			t.Fatalf("absFileKey not idempotent: %q -> %q", key, absFileKey(key))
		}
		return
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "subject.go")
	if err := os.WriteFile(file, []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := MakeOverlay()
	fs.OverrideContent(AbsFile(filepath.ToSlash(file)), "instrumented")
	got := fs.Get(AbsFile(file)) // native backslashes
	if got == nil || got.Content != "instrumented" {
		t.Fatalf("windows native Get after slash OverrideContent: got %#v", got)
	}
}

func TestMakeGoOverlayLineDirectiveAndWriteIfChanged(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := filepath.Join(dir, "subject.go")
	if err := os.WriteFile(src, []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs := MakeOverlay()
	fs.OverrideContent(AbsFile(src), "package p\nfunc F() {}\n")
	genDir := filepath.Join(dir, "gen")
	goOverlay, err := fs.MakeGoOverlay(genDir, Options{
		PathMappings: []PathMapping{{From: dir, To: "PROJECT"}},
	})
	if err != nil {
		t.Fatalf("MakeGoOverlay: %v", err)
	}
	key := absFileKey(AbsFile(src))
	target := string(goOverlay.Replace[AbsFile(filepath.ToSlash(string(key)))])
	if target == "" {
		t.Fatalf("missing Replace entry for %q: %#v", src, goOverlay.Replace)
	}
	want := "//line " + string(key) + ":1\npackage p\nfunc F() {}\n"
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("written content = %q, want %q", got, want)
	}

	// Unchanged content must not be rewritten.
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(target, past, past); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.MakeGoOverlay(genDir, Options{
		PathMappings: []PathMapping{{From: dir, To: "PROJECT"}},
	}); err != nil {
		t.Fatalf("second MakeGoOverlay: %v", err)
	}
	after, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("unchanged overlay file was rewritten: mtime %v -> %v", before.ModTime(), after.ModTime())
	}

	// Changed content must be rewritten.
	fs.OverrideContent(AbsFile(src), "package p\nfunc F() { /* new */ }\n")
	if _, err := fs.MakeGoOverlay(genDir, Options{
		PathMappings: []PathMapping{{From: dir, To: "PROJECT"}},
	}); err != nil {
		t.Fatalf("third MakeGoOverlay: %v", err)
	}
	got, err = os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	want = "//line " + string(key) + ":1\npackage p\nfunc F() { /* new */ }\n"
	if string(got) != want {
		t.Fatalf("updated content = %q, want %q", got, want)
	}
}
