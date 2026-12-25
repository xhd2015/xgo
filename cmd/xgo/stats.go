package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xhd2015/xgo/support/osinfo"
)

type statsFormat string

const (
	statsFormatText statsFormat = "text"
	statsFormatJSON statsFormat = "json"
	statsFormatHTML statsFormat = "html"
)

func statsFormatFromPath(path string) (statsFormat, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".json":
		return statsFormatJSON, true
	case ".html":
		return statsFormatHTML, true
	case ".txt", "":
		return statsFormatText, true
	default:
		return statsFormatText, false
	}
}

type xgoStatsInfo struct {
	Version  string `json:"version"`
	Revision string `json:"revision"`
	Number   int    `json:"number"`
}

type phaseStatsMs struct {
	Setup         int64 `json:"setup"`
	Instrument    int64 `json:"instrument"`
	Finish        int64 `json:"finish"`
	Prepare       int64 `json:"prepare"`
	GoExec        int64 `json:"goExec"`
	Total         int64 `json:"total"`
	StatsOverhead int64 `json:"statsOverhead"`
}

type instrumentPhaseStatsMs struct {
	RuntimeLink     int64 `json:"runtimeLink"`
	LoadPackages    int64 `json:"loadPackages"`
	CollectDecls    int64 `json:"collectDecls"`
	Traverse        int64 `json:"traverse"`
	InstrumentVars  int64 `json:"instrumentVars"`
	InstrumentFuncs int64 `json:"instrumentFuncs"`
	RegisterFunctab int64 `json:"registerFunctab"`
	ApplyEdits      int64 `json:"applyEdits"`
}

type runtimeStats struct {
	RuntimeLinked         bool `json:"runtimeLinked"`
	RuntimePackages       int  `json:"runtimePackages"`
	HasTrapInterceptorRef bool `json:"hasTrapInterceptorRef"`
	NeedTrapAll           bool `json:"needTrapAll"`
}

type packageStats struct {
	Loaded          int `json:"loaded"`
	Main            int `json:"main"`
	Initial         int `json:"initial"`
	DepOnly         int `json:"depOnly"`
	Xgo             int `json:"xgo"`
	AllowInstrument int `json:"allowInstrument"`
	TraversedMain   int `json:"traversedMain"`
	ExtraMain       int `json:"extraMain"`
	ExtraPkgs       int `json:"extraPkgs"`
	RecordedPkgs    int `json:"recordedPkgs"`
	ModeNone        int `json:"modeNone"`
	ModeExported    int `json:"modeExported"`
	ModeAll         int `json:"modeAll"`
}

type fileStats struct {
	Scanned          int   `json:"scanned"`
	Parsed           int   `json:"parsed"`
	ParseErrors      int   `json:"parseErrors"`
	TooLarge         int   `json:"tooLarge"`
	TestFilesSkipped int   `json:"testFilesSkipped"`
	WithEdits        int   `json:"withEdits"`
	Rewritten        int   `json:"rewritten"`
	Edits            int   `json:"edits"`
	Inserts          int   `json:"inserts"`
	Replaces         int   `json:"replaces"`
	Deletes          int   `json:"deletes"`
	OriginalBytes    int64 `json:"originalBytes"`
	RewrittenBytes   int64 `json:"rewrittenBytes"`
	TrapFuncs        int   `json:"trapFuncs"`
	TrapVars         int   `json:"trapVars"`
	ExtraFiles       int   `json:"extraFiles"`
	ExtraFuncs       int   `json:"extraFuncs"`
	ExtraInterfaces  int   `json:"extraInterfaces"`
}

type overlayStats struct {
	Entries            int `json:"entries"`
	Replacements       int `json:"replacements"`
	CompilerExtraPkgs  int `json:"compilerExtraPkgs"`
	CompilerExtraFiles int `json:"compilerExtraFiles"`
}

type cacheStats struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Sampled     bool   `json:"sampled"`
	BeforeBytes int64  `json:"beforeBytes"`
	AfterBytes  int64  `json:"afterBytes"`
	DeltaBytes  int64  `json:"deltaBytes"`
	BeforeFiles int64  `json:"beforeFiles"`
	AfterFiles  int64  `json:"afterFiles"`
	DeltaFiles  int64  `json:"deltaFiles"`
	Error       string `json:"error,omitempty"`
}

type runStats struct {
	SchemaVersion    int                    `json:"schemaVersion"`
	Kind             string                 `json:"kind"`
	GeneratedAt      string                 `json:"generatedAt"`
	Xgo              xgoStatsInfo           `json:"xgo"`
	Command          string                 `json:"command"`
	Args             []string               `json:"args"`
	ProjectDir       string                 `json:"projectDir"`
	MainModule       string                 `json:"mainModule"`
	GoVersion        string                 `json:"goVersion"`
	GOROOT           string                 `json:"goroot"`
	GOOS             string                 `json:"goos"`
	GOARCH           string                 `json:"goarch"`
	Status           string                 `json:"status"`
	Error            string                 `json:"error"`
	PhasesMs         phaseStatsMs           `json:"phasesMs"`
	InstrumentPhases instrumentPhaseStatsMs `json:"instrumentPhasesMs"`
	Runtime          runtimeStats           `json:"runtime"`
	Packages         packageStats           `json:"packages"`
	Files            fileStats              `json:"files"`
	Overlay          overlayStats           `json:"overlay"`
	Caches           []cacheStats           `json:"caches"`
}

type instrumentStats struct {
	Phases   instrumentPhaseStatsMs
	Runtime  runtimeStats
	Packages packageStats
	Files    fileStats
	Overlay  overlayStats
}

type cacheDirSpec struct {
	Name       string
	Path       string
	SkipSample bool
}

type cacheSnapshot struct {
	Bytes int64
	Files int64
	Err   error
}

type xgoStats struct {
	path      string
	format    statsFormat
	noCache   bool
	startedAt time.Time
	stats     runStats

	cacheSpecs  []cacheDirSpec
	cacheBefore map[string]cacheSnapshot
	overhead    time.Duration

	activePhase string
	activeStart time.Time
}

func startXgoStats(path string, cmd string, args []string, noCache bool) (*xgoStats, error) {
	if path == "" {
		return nil, nil
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("--xgo-stats: resolve path: %w", err)
	}
	format, recognized := statsFormatFromPath(absPath)
	if !recognized {
		fmt.Fprintf(os.Stderr, "warning: --xgo-stats: unknown extension %q, using plain text\n", filepath.Ext(absPath))
	}
	if err := validateStatsOutputPath(absPath); err != nil {
		return nil, err
	}
	s := &xgoStats{
		path:        absPath,
		format:      format,
		noCache:     noCache,
		startedAt:   time.Now(),
		cacheBefore: make(map[string]cacheSnapshot),
	}
	s.stats = runStats{
		SchemaVersion: 1,
		Kind:          "xgo-run-stats",
		Xgo: xgoStatsInfo{
			Version:  VERSION,
			Revision: REVISION,
			Number:   NUMBER,
		},
		Command: cmd,
		Args:    append([]string(nil), args...),
		GOOS:    runtime.GOOS,
		GOARCH:  runtime.GOARCH,
		Status:  "ok",
	}
	return s, nil
}

func validateStatsOutputPath(absPath string) error {
	if info, err := os.Stat(absPath); err == nil {
		if info.IsDir() {
			return fmt.Errorf("--xgo-stats: %s is a directory", absPath)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("--xgo-stats: stat %s: %w", absPath, err)
	}
	dir := filepath.Dir(absPath)
	if info, err := os.Stat(dir); err != nil {
		return fmt.Errorf("--xgo-stats: create %s: %w", absPath, err)
	} else if !info.IsDir() {
		return fmt.Errorf("--xgo-stats: %s is not a directory", dir)
	}
	f, err := os.CreateTemp(dir, ".xgo-stats-validate-*")
	if err != nil {
		return fmt.Errorf("--xgo-stats: create %s: %w", absPath, err)
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return nil
}

func (s *xgoStats) setContext(projectDir string, mainModule string, goVersion string, goroot string) {
	if s == nil {
		return
	}
	if projectDir == "" {
		projectDir = "."
	}
	s.stats.ProjectDir = projectDir
	s.stats.MainModule = mainModule
	s.stats.GoVersion = goVersion
	s.stats.GOROOT = goroot
}

func (s *xgoStats) startPhase(name string) {
	if s == nil {
		return
	}
	if s.activePhase != "" {
		s.endPhase(s.activePhase)
	}
	s.activePhase = name
	s.activeStart = time.Now()
}

func (s *xgoStats) endPhase(name string) {
	if s == nil || s.activePhase != name {
		return
	}
	s.addPhase(name, time.Since(s.activeStart))
	s.activePhase = ""
}

func (s *xgoStats) addPhase(name string, d time.Duration) {
	ms := d.Milliseconds()
	switch name {
	case "setup":
		s.stats.PhasesMs.Setup = ms
	case "instrument":
		s.stats.PhasesMs.Instrument = ms
	case "finish":
		s.stats.PhasesMs.Finish = ms
	case "goExec":
		s.stats.PhasesMs.GoExec = ms
	}
}

func (s *xgoStats) mergeInstrumentStats(st *instrumentStats) {
	if s == nil || st == nil {
		return
	}
	s.stats.InstrumentPhases = st.Phases
	s.stats.Runtime = st.Runtime
	s.stats.Packages = st.Packages
	s.stats.Files = st.Files
	s.stats.Overlay.CompilerExtraPkgs = st.Overlay.CompilerExtraPkgs
	s.stats.Overlay.CompilerExtraFiles = st.Overlay.CompilerExtraFiles
}

func (s *xgoStats) setOverlayEntries(n int) {
	if s != nil {
		s.stats.Overlay.Entries = n
	}
}

func (s *xgoStats) setOverlayReplacements(n int) {
	if s != nil {
		s.stats.Overlay.Replacements = n
	}
}

func (s *xgoStats) registerCaches(goroot string, dirs []cacheDirSpec) {
	if s == nil {
		return
	}
	begin := time.Now()
	var specs []cacheDirSpec
	if goroot != "" {
		gocache, gomodcache := resolveGoEnvCaches(goroot)
		if gocache != "" {
			specs = append(specs, cacheDirSpec{Name: "ambient-gocache", Path: gocache})
		}
		if gomodcache != "" {
			specs = append(specs, cacheDirSpec{Name: "gomodcache", Path: gomodcache, SkipSample: true})
		}
	}
	specs = append(specs, dirs...)
	s.cacheSpecs = specs
	if !s.noCache {
		for _, spec := range specs {
			if spec.SkipSample {
				continue
			}
			bytes, files, err := snapshotCacheDir(spec.Path)
			s.cacheBefore[spec.Name] = cacheSnapshot{Bytes: bytes, Files: files, Err: err}
		}
	}
	s.overhead += time.Since(begin)
}

func resolveGoEnvCaches(goroot string) (gocache string, gomodcache string) {
	goBin := "go"
	if goroot != "" {
		candidate := filepath.Join(goroot, "bin", "go"+osinfo.EXE_SUFFIX)
		if _, err := os.Stat(candidate); err == nil {
			goBin = candidate
		}
	}
	out, err := exec.Command(goBin, "env", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		return "", ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 0 {
		gocache = strings.TrimSpace(lines[0])
	}
	if len(lines) > 1 {
		gomodcache = strings.TrimSpace(lines[1])
	}
	return gocache, gomodcache
}

func snapshotCacheDir(path string) (int64, int64, error) {
	if path == "" {
		return 0, 0, nil
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	var totalBytes int64
	var totalFiles int64
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		totalBytes += info.Size()
		totalFiles++
		return nil
	})
	return totalBytes, totalFiles, err
}

func (s *xgoStats) finalizeCaches() {
	if s == nil {
		return
	}
	begin := time.Now()
	defer func() {
		s.overhead += time.Since(begin)
	}()
	s.stats.Caches = make([]cacheStats, 0, len(s.cacheSpecs))
	for _, spec := range s.cacheSpecs {
		c := cacheStats{
			Name:    spec.Name,
			Path:    spec.Path,
			Sampled: !s.noCache && !spec.SkipSample,
		}
		if c.Sampled {
			before := s.cacheBefore[spec.Name]
			afterBytes, afterFiles, afterErr := snapshotCacheDir(spec.Path)
			c.BeforeBytes = before.Bytes
			c.BeforeFiles = before.Files
			c.AfterBytes = afterBytes
			c.AfterFiles = afterFiles
			c.DeltaBytes = afterBytes - before.Bytes
			c.DeltaFiles = afterFiles - before.Files
			if before.Err != nil {
				c.Error = before.Err.Error()
			} else if afterErr != nil {
				c.Error = afterErr.Error()
			}
		}
		s.stats.Caches = append(s.stats.Caches, c)
	}
}

func (s *xgoStats) Stop(retErr error) error {
	if s == nil {
		return nil
	}
	if s.activePhase != "" {
		s.endPhase(s.activePhase)
	}
	s.finalizeCaches()
	if retErr != nil {
		s.stats.Status = "error"
		s.stats.Error = retErr.Error()
	} else {
		s.stats.Status = "ok"
		s.stats.Error = ""
	}
	s.stats.GeneratedAt = time.Now().Format(time.RFC3339)
	s.stats.PhasesMs.Prepare = s.stats.PhasesMs.Setup + s.stats.PhasesMs.Instrument + s.stats.PhasesMs.Finish
	s.stats.PhasesMs.StatsOverhead = s.overhead.Milliseconds()
	s.stats.PhasesMs.Total = time.Since(s.startedAt).Milliseconds()
	data, err := renderXgoStats(s.format, &s.stats)
	if err != nil {
		return fmt.Errorf("--xgo-stats: render: %w", err)
	}
	if err := writeStatsFileAtomic(s.path, data); err != nil {
		return fmt.Errorf("--xgo-stats: write %s: %w", s.path, err)
	}
	return nil
}

func writeStatsFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".xgo-stats-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func renderXgoStats(format statsFormat, s *runStats) ([]byte, error) {
	switch format {
	case statsFormatJSON:
		data, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			return nil, err
		}
		data = append(data, '\n')
		return data, nil
	case statsFormatHTML:
		return renderXgoStatsHTML(s)
	default:
		return renderXgoStatsText(s), nil
	}
}

func renderXgoStatsText(s *runStats) []byte {
	var b bytes.Buffer
	fmt.Fprintln(&b, "xgo runtime stats")
	fmt.Fprintf(&b, "generated: %s\n", s.GeneratedAt)
	fmt.Fprintf(&b, "command: %s\n", s.Command)
	fmt.Fprintf(&b, "go: %s %s/%s\n", s.GoVersion, s.GOOS, s.GOARCH)
	fmt.Fprintf(&b, "xgo: v%s %s BUILD_%d\n", s.Xgo.Version, s.Xgo.Revision, s.Xgo.Number)
	fmt.Fprintf(&b, "status: %s\n", s.Status)
	if s.Error != "" {
		fmt.Fprintf(&b, "error: %s\n", s.Error)
	}
	if s.ProjectDir != "" {
		fmt.Fprintf(&b, "projectDir: %s\n", s.ProjectDir)
	}
	if s.MainModule != "" {
		fmt.Fprintf(&b, "mainModule: %s\n", s.MainModule)
	}
	if s.GOROOT != "" {
		fmt.Fprintf(&b, "goroot: %s\n", s.GOROOT)
	}
	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "PHASES")
	fmt.Fprintf(&b, "  setup        %s\n", formatMS(s.PhasesMs.Setup))
	fmt.Fprintf(&b, "  instrument   %s\n", formatMS(s.PhasesMs.Instrument))
	fmt.Fprintf(&b, "  finish       %s\n", formatMS(s.PhasesMs.Finish))
	fmt.Fprintf(&b, "  prepare      %s\n", formatMS(s.PhasesMs.Prepare))
	fmt.Fprintf(&b, "  goExec       %s\n", formatMS(s.PhasesMs.GoExec))
	fmt.Fprintf(&b, "  total        %s\n", formatMS(s.PhasesMs.Total))
	fmt.Fprintf(&b, "  statsOverhead %s\n", formatMS(s.PhasesMs.StatsOverhead))
	fmt.Fprintln(&b)

	fmt.Fprintln(&b, "INSTRUMENT PHASES")
	fmt.Fprintf(&b, "  runtimeLink     %s\n", formatMS(s.InstrumentPhases.RuntimeLink))
	fmt.Fprintf(&b, "  loadPackages    %s\n", formatMS(s.InstrumentPhases.LoadPackages))
	fmt.Fprintf(&b, "  collectDecls    %s\n", formatMS(s.InstrumentPhases.CollectDecls))
	fmt.Fprintf(&b, "  traverse        %s\n", formatMS(s.InstrumentPhases.Traverse))
	fmt.Fprintf(&b, "  instrumentVars  %s\n", formatMS(s.InstrumentPhases.InstrumentVars))
	fmt.Fprintf(&b, "  instrumentFuncs %s\n", formatMS(s.InstrumentPhases.InstrumentFuncs))
	fmt.Fprintf(&b, "  registerFunctab %s\n", formatMS(s.InstrumentPhases.RegisterFunctab))
	fmt.Fprintf(&b, "  applyEdits      %s\n", formatMS(s.InstrumentPhases.ApplyEdits))
	fmt.Fprintln(&b)

	fmt.Fprintln(&b, "RUNTIME")
	fmt.Fprintf(&b, "  runtimeLinked          %v\n", s.Runtime.RuntimeLinked)
	fmt.Fprintf(&b, "  runtimePackages        %d\n", s.Runtime.RuntimePackages)
	fmt.Fprintf(&b, "  hasTrapInterceptorRef  %v\n", s.Runtime.HasTrapInterceptorRef)
	fmt.Fprintf(&b, "  needTrapAll            %v\n", s.Runtime.NeedTrapAll)
	fmt.Fprintln(&b)

	fmt.Fprintln(&b, "PACKAGES")
	fmt.Fprintf(&b, "  loaded           %d\n", s.Packages.Loaded)
	fmt.Fprintf(&b, "  main             %d\n", s.Packages.Main)
	fmt.Fprintf(&b, "  initial          %d\n", s.Packages.Initial)
	fmt.Fprintf(&b, "  depOnly          %d\n", s.Packages.DepOnly)
	fmt.Fprintf(&b, "  xgo              %d\n", s.Packages.Xgo)
	fmt.Fprintf(&b, "  allowInstrument  %d\n", s.Packages.AllowInstrument)
	fmt.Fprintf(&b, "  traversedMain    %d\n", s.Packages.TraversedMain)
	fmt.Fprintf(&b, "  extraMain        %d\n", s.Packages.ExtraMain)
	fmt.Fprintf(&b, "  extraPkgs        %d\n", s.Packages.ExtraPkgs)
	fmt.Fprintf(&b, "  recordedPkgs     %d\n", s.Packages.RecordedPkgs)
	fmt.Fprintf(&b, "  modeNone         %d\n", s.Packages.ModeNone)
	fmt.Fprintf(&b, "  modeExported     %d\n", s.Packages.ModeExported)
	fmt.Fprintf(&b, "  modeAll          %d\n", s.Packages.ModeAll)
	fmt.Fprintln(&b)

	fmt.Fprintln(&b, "FILES")
	fmt.Fprintf(&b, "  scanned           %d\n", s.Files.Scanned)
	fmt.Fprintf(&b, "  parsed            %d\n", s.Files.Parsed)
	fmt.Fprintf(&b, "  parseErrors       %d\n", s.Files.ParseErrors)
	fmt.Fprintf(&b, "  tooLarge          %d\n", s.Files.TooLarge)
	fmt.Fprintf(&b, "  testFilesSkipped  %d\n", s.Files.TestFilesSkipped)
	fmt.Fprintf(&b, "  withEdits         %d\n", s.Files.WithEdits)
	fmt.Fprintf(&b, "  rewritten         %d\n", s.Files.Rewritten)
	fmt.Fprintf(&b, "  edits             %d\n", s.Files.Edits)
	fmt.Fprintf(&b, "  inserts           %d\n", s.Files.Inserts)
	fmt.Fprintf(&b, "  replaces          %d\n", s.Files.Replaces)
	fmt.Fprintf(&b, "  deletes           %d\n", s.Files.Deletes)
	fmt.Fprintf(&b, "  originalBytes     %s\n", formatBytes(s.Files.OriginalBytes))
	fmt.Fprintf(&b, "  rewrittenBytes    %s\n", formatBytes(s.Files.RewrittenBytes))
	fmt.Fprintf(&b, "  trapFuncs         %d\n", s.Files.TrapFuncs)
	fmt.Fprintf(&b, "  trapVars          %d\n", s.Files.TrapVars)
	fmt.Fprintf(&b, "  extraFiles        %d\n", s.Files.ExtraFiles)
	fmt.Fprintf(&b, "  extraFuncs        %d\n", s.Files.ExtraFuncs)
	fmt.Fprintf(&b, "  extraInterfaces   %d\n", s.Files.ExtraInterfaces)
	fmt.Fprintln(&b)

	fmt.Fprintln(&b, "OVERLAY")
	fmt.Fprintf(&b, "  entries             %d\n", s.Overlay.Entries)
	fmt.Fprintf(&b, "  replacements        %d\n", s.Overlay.Replacements)
	fmt.Fprintf(&b, "  compilerExtraPkgs   %d\n", s.Overlay.CompilerExtraPkgs)
	fmt.Fprintf(&b, "  compilerExtraFiles  %d\n", s.Overlay.CompilerExtraFiles)
	fmt.Fprintln(&b)

	fmt.Fprintln(&b, "CACHES")
	if len(s.Caches) == 0 {
		fmt.Fprintln(&b, "  (none)")
	} else {
		for _, c := range s.Caches {
			if !c.Sampled {
				fmt.Fprintf(&b, "  %-24s %s (not sampled)\n", c.Name, c.Path)
				continue
			}
			line := fmt.Sprintf("  %-24s before=%s after=%s delta=%s files: %d -> %d (%+d)",
				c.Name, formatBytes(c.BeforeBytes), formatBytes(c.AfterBytes), formatDeltaBytes(c.DeltaBytes),
				c.BeforeFiles, c.AfterFiles, c.DeltaFiles)
			if c.Error != "" {
				line += " error=" + c.Error
			}
			fmt.Fprintln(&b, line)
			fmt.Fprintf(&b, "  %-24s path=%s\n", "", c.Path)
		}
	}
	return b.Bytes()
}

func formatMS(ms int64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.2fs", float64(ms)/1000)
	}
	return fmt.Sprintf("%dms", ms)
}

func formatBytes(n int64) string {
	if n == 0 {
		return "0 B"
	}
	const unit = 1024
	neg := n < 0
	if neg {
		n = -n
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	v := float64(n)
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	prefix := ""
	if neg {
		prefix = "-"
	}
	if i == 0 {
		return fmt.Sprintf("%s%d %s", prefix, n, units[i])
	}
	return fmt.Sprintf("%s%.2f %s", prefix, v, units[i])
}

func formatDeltaBytes(n int64) string {
	if n == 0 {
		return "0"
	}
	if n > 0 {
		return "+" + formatBytes(n)
	}
	return formatBytes(n)
}

func formatStatsDurationMS(ms int64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.2fs", float64(ms)/1000)
	}
	return fmt.Sprintf("%d ms", ms)
}

const statsHTMLTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>xgo runtime stats</title>
<style>
:root{--bg:#f5f6f8;--panel:#fff;--text:#111827;--muted:#6b7280;--line:#e5e7eb;--soft:#f3f4f6;--accent:#0f766e;--accent-soft:#e6f4f1;--good:#047857;--good-soft:#dff5ea;--warn:#92400e;--warn-soft:#fef3c7;--code-bg:#f0f2f5}
@media(prefers-color-scheme:dark){:root{--bg:#0b0f14;--panel:#121821;--text:#e8edf3;--muted:#8b98a9;--line:#263140;--soft:#1a2330;--accent:#5eead4;--accent-soft:#10302c;--good:#6ee7b7;--good-soft:#113226;--warn:#fcd34d;--warn-soft:#382b10;--code-bg:#1b2431}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}body{margin:0;background:var(--bg);color:var(--text);font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif}code,.num{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,"Liberation Mono",monospace}code{font-size:.86em;background:var(--code-bg);padding:.12em .38em;border-radius:5px;overflow-wrap:anywhere}.wrap{width:100%;max-width:1080px;margin:0 auto;padding:20px 14px 44px}.topline{display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin-bottom:14px}.brand{display:inline-flex;align-items:center;justify-content:center;padding:3px 9px;border-radius:7px;background:var(--accent);color:var(--panel);font-weight:700;font-size:13px;letter-spacing:.02em}.crib{color:var(--muted);font-size:12.5px;font-weight:600;letter-spacing:.04em;text-transform:uppercase}.pill{display:inline-block;padding:2px 8px;border-radius:999px;font-size:11.5px;font-weight:650;background:var(--accent-soft);color:var(--accent)}h1{margin:0 0 6px;font-size:clamp(22px,5vw,30px);line-height:1.2;letter-spacing:-.02em}.sub{margin:0;color:var(--muted);font-size:13.5px;overflow-wrap:anywhere}.sub code{background:var(--soft)}.cards{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin:20px 0 24px}.card{background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:12px 13px;min-width:0}.card .label{display:block;margin-bottom:3px;color:var(--muted);font-size:12px}.card strong{display:block;font-size:21px;line-height:1.15;letter-spacing:-.01em}.card strong.small{font-size:16px}.section-head{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:4px 14px;margin:0 0 8px}.section-head h2{margin:0;font-size:16px}.section-head h3{margin:0;font-size:14px}.hint{color:var(--muted);font-size:12.5px}.table-wrap{width:100%;overflow-x:auto;border:1px solid var(--line);border-radius:12px;background:var(--panel);-webkit-overflow-scrolling:touch}table{width:100%;min-width:620px;border-collapse:collapse;font-size:13.5px}th,td{padding:10px 12px;border-bottom:1px solid var(--line);text-align:left;vertical-align:top}tr:last-child td{border-bottom:0}th{background:var(--soft);color:var(--muted);font-size:11.5px;font-weight:600;letter-spacing:.03em;text-transform:uppercase;white-space:nowrap}th.num,td.num{text-align:right;white-space:nowrap}.name{display:block;font-weight:600;line-height:1.35}.sub-id{display:block;margin-top:2px;color:var(--muted);font-size:11.5px;overflow-wrap:anywhere}.badge{display:inline-block;padding:2px 7px;border-radius:999px;font-size:11.5px;font-weight:650;line-height:1.4;white-space:nowrap}.good{color:var(--good);background:var(--good-soft)}.warn{color:var(--warn);background:var(--warn-soft)}.muted-badge{color:var(--muted);background:var(--soft)}.bar{height:6px;min-width:4px;border-radius:99px;background:var(--accent);opacity:.8}.bar-cell{width:28%}.value{font-weight:650}.grid-stats{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:1px;background:var(--line);border:1px solid var(--line);border-radius:12px;overflow:hidden}.stat{background:var(--panel);padding:10px 12px;min-width:0}.stat .k{display:block;color:var(--muted);font-size:11.5px;margin-bottom:2px;overflow-wrap:anywhere}.stat .v{display:block;font-weight:650;font-size:14px;overflow-wrap:anywhere}.note{margin:10px 2px 0;color:var(--muted);font-size:12.5px}.section-gap{margin-top:22px}details{margin-top:22px;background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:12px 14px}summary{cursor:pointer;font-weight:650}details ul{margin:10px 0 0;padding-left:19px;color:var(--muted);font-size:13px}details li{margin:6px 0}details code{background:var(--soft)}footer{margin-top:22px;padding-top:12px;border-top:1px solid var(--line);color:var(--muted);font-size:12px;display:flex;flex-wrap:wrap;gap:4px 14px;justify-content:space-between}@media(min-width:700px){.wrap{padding:34px 24px 56px}.cards{grid-template-columns:repeat(4,minmax(0,1fr));gap:12px}.card{padding:14px 15px}.card strong{font-size:23px}.grid-stats{grid-template-columns:repeat(4,minmax(0,1fr))}}
</style>
</head>
<body>
<div class="wrap">
  <div class="topline">
    <span class="brand">xgo</span>
    <span class="crib">--xgo-stats debug report</span>
  </div>
  <h1>xgo runtime stats</h1>
  <p class="sub">
    command <code>{{.Command}}</code> · {{.GoVersion}} · {{.GOOS}}/{{.GOARCH}} ·
    xgo <code>v{{.Xgo.Version}} ({{.Xgo.Revision}})</code> · generated <code>{{.GeneratedAt}}</code>
  </p>
  {{if .Error}}<p class="sub">error: <code>{{.Error}}</code></p>{{end}}

  <section class="cards" aria-label="Summary">
    <div class="card"><span class="label">Loaded packages</span><strong>{{.Packages.Loaded}}</strong></div>
    <div class="card"><span class="label">Traversed main</span><strong>{{.Packages.TraversedMain}}</strong></div>
    <div class="card"><span class="label">Files rewritten</span><strong>{{.Files.Rewritten}}</strong></div>
    <div class="card"><span class="label">Edits</span><strong>{{.Files.Edits}}</strong></div>
    <div class="card"><span class="label">Trap funcs</span><strong>{{.Files.TrapFuncs}}</strong></div>
    <div class="card"><span class="label">Prepare</span><strong class="small">{{ms .PhasesMs.Prepare}}</strong></div>
    <div class="card"><span class="label">Go exec</span><strong class="small">{{ms .PhasesMs.GoExec}}</strong></div>
    <div class="card"><span class="label">Status</span><strong class="small"><span class="badge {{if eq .Status "ok"}}good{{else}}warn{{end}}">{{.Status}}</span></strong></div>
  </section>

  <section aria-labelledby="phases-title">
    <div class="section-head">
      <h2 id="phases-title">Phases</h2>
      <span class="hint">stats overhead is excluded from phase timings</span>
    </div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Phase</th><th class="num">Duration</th><th class="bar-cell">Relative</th></tr></thead>
        <tbody>
          <tr><td><span class="name">setup</span><span class="sub-id">GOROOT / compiler / runtime prep</span></td><td class="num">{{ms .PhasesMs.Setup}}</td><td><div class="bar" style="{{barStyle .PhasesMs.Setup .PhasesMs.Total}}"></div></td></tr>
          <tr><td><span class="name">instrument</span><span class="sub-id">load → traverse → trap → edits</span></td><td class="num">{{ms .PhasesMs.Instrument}}</td><td><div class="bar" style="{{barStyle .PhasesMs.Instrument .PhasesMs.Total}}"></div></td></tr>
          <tr><td><span class="name">finish</span><span class="sub-id">compiler_extra + overlay write</span></td><td class="num">{{ms .PhasesMs.Finish}}</td><td><div class="bar" style="{{barStyle .PhasesMs.Finish .PhasesMs.Total}}"></div></td></tr>
          <tr><td><span class="name">prepare</span><span class="sub-id">setup + instrument + finish</span></td><td class="num value">{{ms .PhasesMs.Prepare}}</td><td><div class="bar" style="{{barStyle .PhasesMs.Prepare .PhasesMs.Total}}"></div></td></tr>
          <tr><td><span class="name">go exec</span><span class="sub-id">instrumented go command</span></td><td class="num value">{{ms .PhasesMs.GoExec}}</td><td><div class="bar" style="{{barStyle .PhasesMs.GoExec .PhasesMs.Total}}"></div></td></tr>
          <tr><td><span class="name">stats overhead</span><span class="sub-id">cache snapshot + stats setup</span></td><td class="num">{{ms .PhasesMs.StatsOverhead}}</td><td><div class="bar" style="{{barStyle .PhasesMs.StatsOverhead .PhasesMs.Total}}"></div></td></tr>
          <tr><td><span class="name">total</span></td><td class="num value">{{ms .PhasesMs.Total}}</td><td><div class="bar" style="{{barStyle .PhasesMs.Total .PhasesMs.Total}}"></div></td></tr>
        </tbody>
      </table>
    </div>

    <div class="section-head section-gap">
      <h3>Instrument breakdown</h3>
      <span class="hint">nested inside instrument</span>
    </div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Sub-phase</th><th class="num">Duration</th></tr></thead>
        <tbody>
          <tr><td>runtime link</td><td class="num">{{ms .InstrumentPhases.RuntimeLink}}</td></tr>
          <tr><td>load packages</td><td class="num">{{ms .InstrumentPhases.LoadPackages}}</td></tr>
          <tr><td>collect decls</td><td class="num">{{ms .InstrumentPhases.CollectDecls}}</td></tr>
          <tr><td>traverse</td><td class="num">{{ms .InstrumentPhases.Traverse}}</td></tr>
          <tr><td>instrument vars</td><td class="num">{{ms .InstrumentPhases.InstrumentVars}}</td></tr>
          <tr><td>instrument funcs</td><td class="num">{{ms .InstrumentPhases.InstrumentFuncs}}</td></tr>
          <tr><td>register functab</td><td class="num">{{ms .InstrumentPhases.RegisterFunctab}}</td></tr>
          <tr><td>apply edits</td><td class="num">{{ms .InstrumentPhases.ApplyEdits}}</td></tr>
        </tbody>
      </table>
    </div>
    <p class="note">Rendered by <code>--xgo-stats FILE</code> using the structured runStats model; JSON output carries the same fields.</p>
  </section>

  <section aria-labelledby="packages-title" class="section-gap">
    <div class="section-head">
      <h2 id="packages-title">Packages &amp; runtime</h2>
      <span class="hint">loaded from go list + classification during instrumentation</span>
    </div>
    <div class="grid-stats">
      <div class="stat"><span class="k">loaded</span><span class="v">{{.Packages.Loaded}}</span></div>
      <div class="stat"><span class="k">main</span><span class="v">{{.Packages.Main}}</span></div>
      <div class="stat"><span class="k">initial</span><span class="v">{{.Packages.Initial}}</span></div>
      <div class="stat"><span class="k">depOnly</span><span class="v">{{.Packages.DepOnly}}</span></div>
      <div class="stat"><span class="k">xgo</span><span class="v">{{.Packages.Xgo}}</span></div>
      <div class="stat"><span class="k">allowInstrument</span><span class="v">{{.Packages.AllowInstrument}}</span></div>
      <div class="stat"><span class="k">traversedMain</span><span class="v">{{.Packages.TraversedMain}}</span></div>
      <div class="stat"><span class="k">extraMain</span><span class="v">{{.Packages.ExtraMain}}</span></div>
      <div class="stat"><span class="k">extraPkgs</span><span class="v">{{.Packages.ExtraPkgs}}</span></div>
      <div class="stat"><span class="k">recordedPkgs</span><span class="v">{{.Packages.RecordedPkgs}}</span></div>
      <div class="stat"><span class="k">mode none / exported / all</span><span class="v">{{.Packages.ModeNone}} / {{.Packages.ModeExported}} / {{.Packages.ModeAll}}</span></div>
      <div class="stat"><span class="k">runtime linked / xgo pkgs</span><span class="v">{{.Runtime.RuntimeLinked}} / {{.Runtime.RuntimePackages}}</span></div>
      <div class="stat"><span class="k">hasTrapInterceptorRef</span><span class="v">{{.Runtime.HasTrapInterceptorRef}}</span></div>
      <div class="stat"><span class="k">needTrapAll</span><span class="v">{{.Runtime.NeedTrapAll}}</span></div>
      <div class="stat"><span class="k">trap funcs / vars</span><span class="v">{{.Files.TrapFuncs}} / {{.Files.TrapVars}}</span></div>
      <div class="stat"><span class="k">extra funcs / interfaces</span><span class="v">{{.Files.ExtraFuncs}} / {{.Files.ExtraInterfaces}}</span></div>
    </div>
  </section>

  <section aria-labelledby="files-title" class="section-gap">
    <div class="section-head">
      <h2 id="files-title">Files &amp; edits</h2>
      <span class="hint">scan → parse → instrument → rewrite</span>
    </div>
    <div class="grid-stats">
      <div class="stat"><span class="k">scanned</span><span class="v">{{.Files.Scanned}}</span></div>
      <div class="stat"><span class="k">parsed</span><span class="v">{{.Files.Parsed}}</span></div>
      <div class="stat"><span class="k">parseErrors</span><span class="v">{{.Files.ParseErrors}}</span></div>
      <div class="stat"><span class="k">tooLarge</span><span class="v">{{.Files.TooLarge}}</span></div>
      <div class="stat"><span class="k">testFilesSkipped</span><span class="v">{{.Files.TestFilesSkipped}}</span></div>
      <div class="stat"><span class="k">withEdits</span><span class="v">{{.Files.WithEdits}}</span></div>
      <div class="stat"><span class="k">rewritten</span><span class="v">{{.Files.Rewritten}}</span></div>
      <div class="stat"><span class="k">edits</span><span class="v">{{.Files.Edits}}</span></div>
      <div class="stat"><span class="k">inserts / replaces / deletes</span><span class="v">{{.Files.Inserts}} / {{.Files.Replaces}} / {{.Files.Deletes}}</span></div>
      <div class="stat"><span class="k">originalBytes</span><span class="v">{{bytes .Files.OriginalBytes}}</span></div>
      <div class="stat"><span class="k">rewrittenBytes</span><span class="v">{{bytes .Files.RewrittenBytes}}</span></div>
      <div class="stat"><span class="k">trapFuncs / trapVars</span><span class="v">{{.Files.TrapFuncs}} / {{.Files.TrapVars}}</span></div>
      <div class="stat"><span class="k">extraFiles</span><span class="v">{{.Files.ExtraFiles}}</span></div>
      <div class="stat"><span class="k">extraFuncs</span><span class="v">{{.Files.ExtraFuncs}}</span></div>
      <div class="stat"><span class="k">extraInterfaces</span><span class="v">{{.Files.ExtraInterfaces}}</span></div>
      <div class="stat"><span class="k">overlay entries / replacements</span><span class="v">{{.Overlay.Entries}} / {{.Overlay.Replacements}}</span></div>
    </div>
  </section>

  <section aria-labelledby="caches-title" class="section-gap">
    <div class="section-head">
      <h2 id="caches-title">Cache growth</h2>
      <span class="hint">sampled before / after the run</span>
    </div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Cache</th><th class="num">Before</th><th class="num">After</th><th class="num">Δ</th><th class="num">Files Δ</th></tr></thead>
        <tbody>
        {{range .Caches}}
          <tr>
            <td><span class="name">{{.Name}}</span><code class="sub-id">{{.Path}}</code></td>
            {{if .Sampled}}
            <td class="num">{{bytes .BeforeBytes}}</td>
            <td class="num value">{{bytes .AfterBytes}}</td>
            <td class="num"><span class="badge muted-badge">{{deltaBytes .DeltaBytes}}</span></td>
            <td class="num">{{.DeltaFiles}}</td>
            {{else}}
            <td class="num">—</td><td class="num value">—</td><td class="num"><span class="badge muted-badge">not sampled</span></td><td class="num">—</td>
            {{end}}
          </tr>
        {{else}}
          <tr><td colspan="5">No cache entries registered.</td></tr>
        {{end}}
        </tbody>
      </table>
    </div>
    <p class="note">Cache directory errors are recorded per entry as <code>error</code> in JSON; a failed snapshot does not abort the run.</p>
  </section>

  <details>
    <summary>Report metadata and format rules</summary>
    <ul>
      <li><code>--xgo-stats FILE</code>: <code>.json</code> writes JSON, <code>.html</code> writes this debug view, <code>.txt</code> or no suffix writes plain text.</li>
      <li>Internal structured <code>runStats</code> is rendered by the text/JSON/HTML renderers, keeping counts consistent across formats.</li>
      <li>HTML is self-contained: inline CSS, no external assets, no JavaScript.</li>
      <li><code>statsOverhead</code> includes cache sampling and stats setup, excluded from <code>prepare</code> / <code>goExec</code>.</li>
      <li>Project: <code>{{.ProjectDir}}</code> · main module: <code>{{.MainModule}}</code> · GOROOT: <code>{{.GOROOT}}</code></li>
    </ul>
  </details>

  <footer>
    <span>xgo stats debug report · schema v1</span>
    <span>self-contained HTML</span>
  </footer>
</div>
</body>
</html>
`

func renderXgoStatsHTML(s *runStats) ([]byte, error) {
	funcs := template.FuncMap{
		"ms":         func(ms int64) string { return formatStatsDurationMS(ms) },
		"bytes":      func(n int64) string { return formatBytes(n) },
		"deltaBytes": func(n int64) string { return formatDeltaBytes(n) },
		"barStyle": func(v int64, max int64) template.CSS {
			if max <= 0 {
				return template.CSS("width: 0%")
			}
			pct := float64(v) / float64(max) * 100
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			return template.CSS(fmt.Sprintf("width: %.1f%%", pct))
		},
	}
	t, err := template.New("xgo-stats").Funcs(funcs).Parse(statsHTMLTemplate)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, s); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
