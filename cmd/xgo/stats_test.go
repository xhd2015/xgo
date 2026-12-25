package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseXgoStatsFlag(t *testing.T) {
	opts, err := parseOptions("test", []string{"--xgo-stats", "/tmp/out.json", "-count=1", "./..."})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if opts.xgoStats != "/tmp/out.json" {
		t.Fatalf("xgoStats = %q, want /tmp/out.json", opts.xgoStats)
	}
	if opts.xgoStatsNoCache {
		t.Fatalf("xgoStatsNoCache should default false")
	}
	if got, want := strings.Join(opts.remainArgs, " "), "-count=1 ./..."; got != want {
		t.Fatalf("remainArgs = %q, want %q", got, want)
	}

	opts, err = parseOptions("test", []string{"./..."})
	if err != nil {
		t.Fatalf("parseOptions without stats: %v", err)
	}
	if opts.xgoStats != "" {
		t.Fatalf("xgoStats = %q, want empty", opts.xgoStats)
	}
}

func TestParseXgoStatsFlagEmpty(t *testing.T) {
	_, err := parseOptions("test", []string{"--xgo-stats=", "./..."})
	if err == nil || !strings.Contains(err.Error(), "requires a non-empty file path") {
		t.Fatalf("expected non-empty path error, got %v", err)
	}
}

func TestXgoStatsNoCacheFlag(t *testing.T) {
	opts, err := parseOptions("test", []string{"--xgo-stats", "/tmp/out.txt", "--xgo-stats-no-cache", "./..."})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if !opts.xgoStatsNoCache {
		t.Fatalf("xgoStatsNoCache = false, want true")
	}
}

func TestStatsFormatFromPath(t *testing.T) {
	tests := []struct {
		path       string
		wantFormat statsFormat
		wantRec    bool
	}{
		{"/tmp/x.txt", statsFormatText, true},
		{"/tmp/x.json", statsFormatJSON, true},
		{"/tmp/x.JSON", statsFormatJSON, true},
		{"/tmp/x.html", statsFormatHTML, true},
		{"/tmp/x", statsFormatText, true},
		{"/tmp/x.log", statsFormatText, false},
	}
	for _, tt := range tests {
		got, ok := statsFormatFromPath(tt.path)
		if got != tt.wantFormat || ok != tt.wantRec {
			t.Errorf("statsFormatFromPath(%q) = (%v, %v), want (%v, %v)", tt.path, got, ok, tt.wantFormat, tt.wantRec)
		}
	}
}

func newTestStats(t *testing.T, path string, noCache bool) *xgoStats {
	t.Helper()
	s, err := startXgoStats(path, "test", []string{"--xgo-stats", path, "./..."}, noCache)
	if err != nil {
		t.Fatalf("startXgoStats: %v", err)
	}
	s.setContext("runtime/test/trap/trap_guard", "github.com/xhd2015/xgo/runtime/test/trap/trap_guard", "go1.24.11", "/usr/local/go")
	s.stats.Packages.Loaded = 42
	s.stats.Packages.TraversedMain = 18
	s.stats.Files.Rewritten = 63
	s.stats.Files.Edits = 412
	s.stats.PhasesMs.Setup = 100
	s.stats.PhasesMs.Instrument = 1600
	s.stats.PhasesMs.Finish = 80
	s.stats.PhasesMs.GoExec = 9000
	return s
}

func TestXgoStatsWriteFormats(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name string
		file string
		kind statsFormat
	}{
		{"text", "stats.txt", statsFormatText},
		{"noext", "stats", statsFormatText},
		{"json", "stats.json", statsFormatJSON},
		{"html", "stats.html", statsFormatHTML},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.file)
			s := newTestStats(t, path, true)
			s.stats.Caches = []cacheStats{{Name: "ambient-gocache", Path: "/tmp/gocache", Sampled: false}}
			if err := s.Stop(nil); err != nil {
				t.Fatalf("Stop: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile: %v", err)
			}
			switch tt.kind {
			case statsFormatJSON:
				var got runStats
				if err := json.Unmarshal(data, &got); err != nil {
					t.Fatalf("json.Unmarshal: %v\n%s", err, data)
				}
				if got.SchemaVersion != 1 || got.Kind != "xgo-run-stats" {
					t.Fatalf("bad schema/kind: %+v", got)
				}
				if got.Status != "ok" || got.Packages.Loaded != 42 || got.Files.Edits != 412 {
					t.Fatalf("unexpected stats: %+v", got)
				}
				if got.PhasesMs.Prepare != 1780 {
					t.Fatalf("prepare = %d, want 1780", got.PhasesMs.Prepare)
				}
			case statsFormatHTML:
				text := string(data)
				for _, want := range []string{"<!doctype html>", "<style>", "--xgo-stats debug report", "xgo runtime stats", "42", "412"} {
					if !strings.Contains(text, want) {
						t.Errorf("html missing %q", want)
					}
				}
				if strings.Contains(text, "<script") {
					t.Errorf("html must not contain script tags")
				}
			default:
				text := string(data)
				for _, want := range []string{"xgo runtime stats", "status: ok", "loaded", "412", "PHASES", "CACHES"} {
					if !strings.Contains(text, want) {
						t.Errorf("text missing %q\n%s", want, text)
					}
				}
				if strings.Contains(text, "\x1b[") {
					t.Errorf("plain text must not contain ANSI escapes")
				}
			}
		})
	}
}

func TestXgoStatsErrorStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	s := newTestStats(t, path, true)
	if err := s.Stop(errors.New("boom")); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var got runStats
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if got.Status != "error" || got.Error != "boom" {
		t.Fatalf("status/error = %q/%q, want error/boom", got.Status, got.Error)
	}
}

func TestXgoStatsHTMLTemplateEscapes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.html")
	s := newTestStats(t, path, true)
	s.stats.ProjectDir = `<script>alert(1)</script>`
	if err := s.Stop(nil); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	text := string(data)
	if strings.Contains(text, "<script>alert(1)</script>") {
		t.Fatalf("HTML did not escape template data")
	}
	if !strings.Contains(text, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("escaped script text missing")
	}
}

func TestXgoStatsPathValidation(t *testing.T) {
	_, err := startXgoStats(filepath.Join(t.TempDir(), "missing-dir", "stats.json"), "test", nil, true)
	if err == nil || !strings.Contains(err.Error(), "--xgo-stats") {
		t.Fatalf("expected --xgo-stats path error, got %v", err)
	}
}

func TestXgoStatsNoCacheSampling(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "f"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	statsPath := filepath.Join(dir, "stats.json")
	s := newTestStats(t, statsPath, false)
	s.registerCaches("", []cacheDirSpec{{Name: "test-cache", Path: cacheDir}})
	if err := s.Stop(nil); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	data, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	var got runStats
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, c := range got.Caches {
		if c.Name == "test-cache" {
			found = true
			if !c.Sampled || c.BeforeBytes != 5 || c.AfterBytes != 5 {
				t.Fatalf("cache stats = %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("test cache not found in %+v", got.Caches)
	}
}

func TestSnapshotCacheDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a", "b", "x"), []byte("123456"), 0644); err != nil {
		t.Fatal(err)
	}
	bytes, files, err := snapshotCacheDir(dir)
	if err != nil {
		t.Fatalf("snapshotCacheDir: %v", err)
	}
	if bytes != 6 || files != 1 {
		t.Fatalf("snapshot = (%d,%d), want (6,1)", bytes, files)
	}
	bytes, files, err = snapshotCacheDir(filepath.Join(dir, "missing"))
	if err != nil || bytes != 0 || files != 0 {
		t.Fatalf("missing snapshot = (%d,%d,%v), want (0,0,nil)", bytes, files, err)
	}
}
