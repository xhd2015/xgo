package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"sync"
)

// profileOptions configures profiling of the xgo process itself.
//
// The flag names mirror go test's profiling flags after the
// --xgo-profile- prefix:
//
//	--xgo-profile-cpuprofile          -> -cpuprofile
//	--xgo-profile-memprofile          -> -memprofile
//	--xgo-profile-memprofilerate      -> -memprofilerate
//	--xgo-profile-blockprofile        -> -blockprofile
//	--xgo-profile-blockprofilerate    -> -blockprofilerate
//	--xgo-profile-mutexprofile        -> -mutexprofile
//	--xgo-profile-mutexprofilefraction -> -mutexprofilefraction
//	--xgo-profile-trace               -> -trace
//
// goroutine and threadcreate have no go test flags, but are native
// runtime/pprof profiles, so they follow the same naming scheme.
type profileOptions struct {
	CPUProfile           string
	MemProfile           string
	BlockProfile         string
	MutexProfile         string
	GoroutineProfile     string
	ThreadCreateProfile  string
	TraceFile            string
	MemProfileRate       int
	BlockProfileRate     int
	MutexProfileFraction int
}

func (o profileOptions) enabled() bool {
	return o.CPUProfile != "" ||
		o.MemProfile != "" ||
		o.BlockProfile != "" ||
		o.MutexProfile != "" ||
		o.GoroutineProfile != "" ||
		o.ThreadCreateProfile != "" ||
		o.TraceFile != ""
}

// profileRawOptions collects the raw flag values and whether each flag was
// explicitly present, so empty/invalid values can be reported instead of
// being silently treated as "not set".
type profileRawOptions struct {
	cpuProfile, memProfile, blockProfile, mutexProfile string
	goroutineProfile, threadCreateProfile, traceFile   string

	cpuProfileSet, memProfileSet, blockProfileSet, mutexProfileSet bool
	goroutineProfileSet, threadCreateProfileSet, traceFileSet      bool

	memProfileRate, blockProfileRate, mutexProfileFraction          string
	memProfileRateSet, blockProfileRateSet, mutexProfileFractionSet bool
}

func (r profileRawOptions) build() (profileOptions, error) {
	out := profileOptions{
		MemProfileRate:       0,
		BlockProfileRate:     1,
		MutexProfileFraction: 1,
	}

	path := func(name, value string, set bool) (string, error) {
		if !set {
			return "", nil
		}
		if value == "" {
			return "", fmt.Errorf("%s: requires a non-empty file path", name)
		}
		return value, nil
	}
	intVal := func(name, raw string, set bool, def int) (int, error) {
		if !set {
			return def, nil
		}
		if raw == "" {
			return 0, fmt.Errorf("%s: requires an integer value", name)
		}
		v, err := strconv.Atoi(raw)
		if err != nil {
			return 0, fmt.Errorf("%s: invalid integer %q", name, raw)
		}
		return v, nil
	}

	var err error
	if out.CPUProfile, err = path("--xgo-profile-cpuprofile", r.cpuProfile, r.cpuProfileSet); err != nil {
		return profileOptions{}, err
	}
	if out.MemProfile, err = path("--xgo-profile-memprofile", r.memProfile, r.memProfileSet); err != nil {
		return profileOptions{}, err
	}
	if out.BlockProfile, err = path("--xgo-profile-blockprofile", r.blockProfile, r.blockProfileSet); err != nil {
		return profileOptions{}, err
	}
	if out.MutexProfile, err = path("--xgo-profile-mutexprofile", r.mutexProfile, r.mutexProfileSet); err != nil {
		return profileOptions{}, err
	}
	if out.GoroutineProfile, err = path("--xgo-profile-goroutineprofile", r.goroutineProfile, r.goroutineProfileSet); err != nil {
		return profileOptions{}, err
	}
	if out.ThreadCreateProfile, err = path("--xgo-profile-threadcreateprofile", r.threadCreateProfile, r.threadCreateProfileSet); err != nil {
		return profileOptions{}, err
	}
	if out.TraceFile, err = path("--xgo-profile-trace", r.traceFile, r.traceFileSet); err != nil {
		return profileOptions{}, err
	}
	if out.MemProfileRate, err = intVal("--xgo-profile-memprofilerate", r.memProfileRate, r.memProfileRateSet, 0); err != nil {
		return profileOptions{}, err
	}
	if out.BlockProfileRate, err = intVal("--xgo-profile-blockprofilerate", r.blockProfileRate, r.blockProfileRateSet, 1); err != nil {
		return profileOptions{}, err
	}
	if out.MutexProfileFraction, err = intVal("--xgo-profile-mutexprofilefraction", r.mutexProfileFraction, r.mutexProfileFractionSet, 1); err != nil {
		return profileOptions{}, err
	}

	// Output paths must be distinct: opening two profiles at the same path
	// would truncate each other.
	type namedPath struct {
		name string
		path string
	}
	paths := []namedPath{
		{"--xgo-profile-cpuprofile", out.CPUProfile},
		{"--xgo-profile-memprofile", out.MemProfile},
		{"--xgo-profile-blockprofile", out.BlockProfile},
		{"--xgo-profile-mutexprofile", out.MutexProfile},
		{"--xgo-profile-goroutineprofile", out.GoroutineProfile},
		{"--xgo-profile-threadcreateprofile", out.ThreadCreateProfile},
		{"--xgo-profile-trace", out.TraceFile},
	}
	seen := make(map[string]string, len(paths))
	for _, p := range paths {
		if p.path == "" {
			continue
		}
		if prev, ok := seen[p.path]; ok {
			return profileOptions{}, fmt.Errorf("duplicate profile output path %q for %s and %s", p.path, prev, p.name)
		}
		seen[p.path] = p.name
	}
	return out, nil
}

type xgoProfile struct {
	opts profileOptions

	cpuFile          *os.File
	memFile          *os.File
	blockFile        *os.File
	mutexFile        *os.File
	goroutineFile    *os.File
	threadCreateFile *os.File
	traceFile        *os.File

	cpuStarted   bool
	traceStarted bool

	once sync.Once
	err  error
}

func openProfileFile(flagName, path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("%s: create %s: %w", flagName, path, err)
	}
	return f, nil
}

func startXgoProfile(opts profileOptions) (*xgoProfile, error) {
	if !opts.enabled() {
		return nil, nil
	}

	p := &xgoProfile{opts: opts}
	var err error
	open := func(flagName, path string, dst **os.File) bool {
		f, openErr := openProfileFile(flagName, path)
		if openErr != nil {
			if err == nil {
				err = openErr
			}
			return false
		}
		*dst = f
		return true
	}
	// Open every output up front so an unwritable path fails before doing
	// the expensive instrumentation work, and so all paths are validated.
	open("--xgo-profile-cpuprofile", opts.CPUProfile, &p.cpuFile)
	open("--xgo-profile-memprofile", opts.MemProfile, &p.memFile)
	open("--xgo-profile-blockprofile", opts.BlockProfile, &p.blockFile)
	open("--xgo-profile-mutexprofile", opts.MutexProfile, &p.mutexFile)
	open("--xgo-profile-goroutineprofile", opts.GoroutineProfile, &p.goroutineFile)
	open("--xgo-profile-threadcreateprofile", opts.ThreadCreateProfile, &p.threadCreateFile)
	open("--xgo-profile-trace", opts.TraceFile, &p.traceFile)
	if err != nil {
		p.closeOpenFiles()
		return nil, err
	}

	// Mirror testing.before() semantics for the rates.
	if opts.MemProfile != "" && opts.MemProfileRate > 0 {
		runtime.MemProfileRate = opts.MemProfileRate
	}
	if opts.BlockProfile != "" && opts.BlockProfileRate >= 0 {
		runtime.SetBlockProfileRate(opts.BlockProfileRate)
	}
	if opts.MutexProfile != "" && opts.MutexProfileFraction >= 0 {
		runtime.SetMutexProfileFraction(opts.MutexProfileFraction)
	}

	if p.cpuFile != nil {
		if startErr := pprof.StartCPUProfile(p.cpuFile); startErr != nil {
			p.closeOpenFiles()
			return nil, fmt.Errorf("--xgo-profile-cpuprofile: start cpu profile: %w", startErr)
		}
		p.cpuStarted = true
	}
	if p.traceFile != nil {
		if startErr := trace.Start(p.traceFile); startErr != nil {
			if p.cpuStarted {
				pprof.StopCPUProfile()
				p.cpuStarted = false
			}
			p.closeOpenFiles()
			return nil, fmt.Errorf("--xgo-profile-trace: start trace: %w", startErr)
		}
		p.traceStarted = true
	}
	logDebug("xgo profile started: %v", profileOptionPaths(opts))
	return p, nil
}

func profileOptionPaths(opts profileOptions) []string {
	var paths []string
	add := func(name, path string) {
		if path != "" {
			paths = append(paths, name+"="+path)
		}
	}
	add("cpuprofile", opts.CPUProfile)
	add("memprofile", opts.MemProfile)
	add("blockprofile", opts.BlockProfile)
	add("mutexprofile", opts.MutexProfile)
	add("goroutineprofile", opts.GoroutineProfile)
	add("threadcreateprofile", opts.ThreadCreateProfile)
	add("trace", opts.TraceFile)
	return paths
}

func (p *xgoProfile) closeOpenFiles() {
	closeAll := func(files ...**os.File) {
		for _, file := range files {
			if *file != nil {
				(*file).Close()
				*file = nil
			}
		}
	}
	closeAll(&p.cpuFile, &p.memFile, &p.blockFile, &p.mutexFile, &p.goroutineFile, &p.threadCreateFile, &p.traceFile)
}

// Stop writes and closes all requested profiles. It is idempotent and safe
// to call on a nil receiver, so callers can always defer p.Stop().
func (p *xgoProfile) Stop() error {
	if p == nil {
		return nil
	}
	p.once.Do(func() {
		p.err = p.flush()
	})
	return p.err
}

func (p *xgoProfile) flush() error {
	var firstErr error
	setErr := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if p.cpuStarted {
		pprof.StopCPUProfile()
		p.cpuStarted = false
	}
	if p.cpuFile != nil {
		if err := p.cpuFile.Close(); err != nil {
			setErr(fmt.Errorf("--xgo-profile-cpuprofile: close %s: %w", p.opts.CPUProfile, err))
		}
		p.cpuFile = nil
	}
	if p.traceStarted {
		trace.Stop()
		p.traceStarted = false
	}
	if p.traceFile != nil {
		if err := p.traceFile.Close(); err != nil {
			setErr(fmt.Errorf("--xgo-profile-trace: close %s: %w", p.opts.TraceFile, err))
		}
		p.traceFile = nil
	}

	writeProfile := func(flagName, path string, file **os.File, profileName string, forceGC bool) {
		f := *file
		if f == nil {
			return
		}
		if forceGC {
			// Mirror go test -memprofile: materialize statistics first.
			runtime.GC()
		}
		if err := pprof.Lookup(profileName).WriteTo(f, 0); err != nil {
			setErr(fmt.Errorf("%s: write %s: %w", flagName, path, err))
		} else {
			logDebug("xgo profile written: %s %s", flagName, path)
		}
		if err := f.Close(); err != nil {
			setErr(fmt.Errorf("%s: close %s: %w", flagName, path, err))
		}
		*file = nil
	}
	writeProfile("--xgo-profile-memprofile", p.opts.MemProfile, &p.memFile, "allocs", true)
	writeProfile("--xgo-profile-blockprofile", p.opts.BlockProfile, &p.blockFile, "block", false)
	writeProfile("--xgo-profile-mutexprofile", p.opts.MutexProfile, &p.mutexFile, "mutex", false)
	writeProfile("--xgo-profile-goroutineprofile", p.opts.GoroutineProfile, &p.goroutineFile, "goroutine", false)
	writeProfile("--xgo-profile-threadcreateprofile", p.opts.ThreadCreateProfile, &p.threadCreateFile, "threadcreate", false)

	return firstErr
}
