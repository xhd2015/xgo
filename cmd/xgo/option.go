package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/xhd2015/xgo/support/flag"
	"github.com/xhd2015/xgo/support/goinfo"
)

type options struct {
	flagA       bool
	projectDir  string
	output      string
	flagV       bool
	flagX       bool
	flagC       bool
	flagRun     string
	xgoSrc      string
	debugTarget string
	vscode      string
	withGoroot  string
	dumpIR      string
	dumpAST     string

	logCompile bool

	logDebug *string
	// --debug-compile, --debug-compile=x
	debugCompile *string

	debug *string

	noBuildOutput   bool
	noInstrument    bool
	resetInstrument bool
	noSetup         bool

	// --options-from-file file
	optionsFromFile string

	// --mock-rule: rules from command line
	// amend the --options-from-file.
	// it will take higher priority
	mockRules []string
	// --mock-rule-include-as-main-module / XGO_MOCK_RULE_INCLUDE_AS_MAIN_MODULE:
	// effective comma-separated module paths (flag wins over env) that count as
	// main for mock_rules main_module matching / related instrumentation only
	// (additive to the real process main module). Empty = real main only.
	mockRuleIncludeAsMainModule string
	// dev only
	debugWithDlv bool
	xgoHome      string

	// TODO: make these options available only at develop
	// deprecated
	syncXgoOnly   bool
	setupDev      bool
	buildCompiler bool
	syncWithLink  bool

	mod string
	// recognize go flags as is
	// -gcflags
	// can repeat
	gcflags []string

	overlay string
	modfile string
	tags    string
	// --trap-stdlib
	trapStdlib bool
	// --trap-all
	// "": default, "true"->true, "false"->false
	trapAll string

	// --trap pkg
	// where pkg cannot be runtime
	trap []string

	// xgo test --trace

	// --strace, --strace=on, --strace=off
	// --stack-stackTrace, --stack-stackTrace=off, --stack-stackTrace=on
	// to be used in test mode
	// the parsed value is either on or off, mapping:
	//  "",true, on => on
	//  false, off => off
	//  other => error
	stackTrace string
	// --strace-dir
	stackTraceDir string
	// --strace-snapshot-main-module-default
	straceSnapshotMainModuleDefault string

	// --delete
	deleteFlag bool

	// --go
	// this flag indicates the xgo is called from
	// go command, so checks can be bypassed
	goFlag bool
	// --xgo-race-safe
	// skip some functionalities that are not race-safe
	xgoRaceSafe bool

	// --unified
	// use unified test mode
	unified bool

	// --use-file-patches
	// use file-based .xgo.patch instead of programmatic patching
	// nil = not set; resolved later based on go version
	useFilePatches *bool

	// --patch-goroot-in-place
	// when set for `xgo setup`, skip syncing/copying the GOROOT
	// and directly patch the given --with-goroot in-place.
	// caller is responsible for providing a fresh/copy of the GOROOT.
	patchGorootInPlace bool

	// --skip-rebuild-compiler-and-go
	// when set for `xgo setup`, skip rebuilding compiler and go binaries
	// after patching. Used by tests to speed up src-only comparisons.
	skipRebuildCompilerAndGo bool

	// xgo profiling flags: profile the xgo process itself
	profile profileOptions

	// --xgo-stats FILE: write internal run stats
	xgoStats        string
	xgoStatsNoCache bool

	remainArgs []string

	testArgs   []string
	buildFlags []string
	progFlags  []string

	noLineDirective bool
}

func parseOptions(cmd string, args []string) (*options, error) {
	var flagA bool
	var flagV bool
	var flagX bool
	var flagC bool // -c: used by go test
	var flagRun string
	var projectDir string
	var output string
	var debugTarget string
	var vscode string

	var noInstrument bool
	var resetInstrument bool
	var noSetup bool

	var optionsFromFile string
	var mockRules []string
	var mockRuleIncludeAsMainModule string

	var debugWithDlv bool
	var xgoHome string

	var xgoSrc string
	var syncXgoOnly bool
	var setupDev bool
	var buildCompiler bool

	var syncWithLink *bool
	var withGoroot string
	var dumpIR string
	var dumpAST string

	var logCompile bool
	var logDebug *string
	var debugCompile *string
	var debug *string

	var noBuildOutput bool

	var mod string
	var gcflags []string
	var overlay string
	var modfile string
	var tags string
	var stackTrace string
	var stackTraceDir string
	var straceSnapshotMainModuleDefault string
	var trapStdlib bool
	var trapAll string
	var trap []string

	var unified bool

	var remainArgs []string
	var testArgs []string
	var buildFlags []string
	var progFlags []string

	var noLineDirective bool

	var deleteFlag bool
	var goFlag bool
	var xgoRaceSafe bool

	var useFilePatches *bool
	var patchGorootInPlace bool
	var skipRebuildCompilerAndGo bool
	var profileRaw profileRawOptions
	var xgoStats string
	var xgoStatsSet bool
	var xgoStatsNoCache bool

	nArg := len(args)

	type FlagValue struct {
		Flags  []string
		Value  *string
		Single bool
		Set    func(v string)
	}

	var flagValues []FlagValue = []FlagValue{
		{
			Flags: []string{"--project-dir"},
			Value: &projectDir,
		},
		{
			Flags: []string{"-o", "--o"},
			Value: &output,
		},
		{
			Flags: []string{"--debug-target"},
			Value: &debugTarget,
		},
		{
			Flags: []string{"--vscode"},
			Value: &vscode,
		},
		{
			Flags: []string{"--xgo-src"},
			Value: &xgoSrc,
		},
		{
			Flags: []string{"--with-goroot"},
			Value: &withGoroot,
		},
		{
			Flags: []string{"--options-from-file"},
			Value: &optionsFromFile,
		},
		{
			Flags: []string{"--mock-rule"},
			Set: func(v string) {
				mockRules = append(mockRules, v)
			},
		},
		{
			Flags: []string{"--mock-rule-include-as-main-module"},
			Value: &mockRuleIncludeAsMainModule,
		},
		{
			Flags: []string{"--dump-ir"},
			Value: &dumpIR,
		},
		{
			Flags: []string{"--dump-ast"},
			Value: &dumpAST,
		},
		{
			Flags: []string{"-run", "--run"},
			Set: func(v string) {
				flagRun = v
			},
		},
		{
			Flags: []string{"-mod", "--mod"},
			Set: func(v string) {
				mod = v
			},
		},
		{
			Flags: []string{"-gcflags", "--gcflags"},
			Set: func(v string) {
				gcflags = append(gcflags, v)
			},
		},
		{
			Flags: []string{"-overlay", "--overlay"},
			Set: func(v string) {
				overlay = v
			},
		},
		{
			Flags: []string{"-modfile", "--modfile"},
			Set: func(v string) {
				modfile = v
			},
		},
		{
			Flags: []string{"-tags", "--tags"},
			Set: func(v string) {
				tags = v
			},
		},
		{
			Flags:  []string{"--log-debug"},
			Single: true,
			Set: func(v string) {
				logDebug = &v
			},
		},
		{
			Flags: []string{"--build-flag"},
			Set: func(v string) {
				buildFlags = append(buildFlags, v)
			},
		},
		{
			Flags: []string{"--prog-flag"},
			Set: func(v string) {
				progFlags = append(progFlags, v)
			},
		},
		{
			Flags: []string{"--trap"},
			Set: func(v string) {
				trap = append(trap, v)
			},
		},
		{
			Flags:  []string{"--go"},
			Single: true,
			Set: func(v string) {
				goFlag = true
			},
		},
		{
			Flags:  []string{"--xgo-race-safe"},
			Single: true,
			Set: func(v string) {
				xgoRaceSafe = v == "" || v == "true"
			},
		},
		{
			Flags: []string{"--xgo-cpuprofile"},
			Set: func(v string) {
				profileRaw.cpuProfile = v
				profileRaw.cpuProfileSet = true
			},
		},
		{
			Flags: []string{"--xgo-memprofile"},
			Set: func(v string) {
				profileRaw.memProfile = v
				profileRaw.memProfileSet = true
			},
		},
		{
			Flags: []string{"--xgo-memprofilerate"},
			Set: func(v string) {
				profileRaw.memProfileRate = v
				profileRaw.memProfileRateSet = true
			},
		},
		{
			Flags: []string{"--xgo-blockprofile"},
			Set: func(v string) {
				profileRaw.blockProfile = v
				profileRaw.blockProfileSet = true
			},
		},
		{
			Flags: []string{"--xgo-blockprofilerate"},
			Set: func(v string) {
				profileRaw.blockProfileRate = v
				profileRaw.blockProfileRateSet = true
			},
		},
		{
			Flags: []string{"--xgo-mutexprofile"},
			Set: func(v string) {
				profileRaw.mutexProfile = v
				profileRaw.mutexProfileSet = true
			},
		},
		{
			Flags: []string{"--xgo-mutexprofilefraction"},
			Set: func(v string) {
				profileRaw.mutexProfileFraction = v
				profileRaw.mutexProfileFractionSet = true
			},
		},
		{
			Flags: []string{"--xgo-goroutineprofile"},
			Set: func(v string) {
				profileRaw.goroutineProfile = v
				profileRaw.goroutineProfileSet = true
			},
		},
		{
			Flags: []string{"--xgo-threadcreateprofile"},
			Set: func(v string) {
				profileRaw.threadCreateProfile = v
				profileRaw.threadCreateProfileSet = true
			},
		},
		{
			Flags: []string{"--xgo-profile-trace"},
			Set: func(v string) {
				profileRaw.traceFile = v
				profileRaw.traceFileSet = true
			},
		},
		{
			Flags: []string{"--xgo-stats"},
			Set: func(v string) {
				xgoStats = v
				xgoStatsSet = true
			},
		},
		{
			Flags:  []string{"--xgo-stats-no-cache"},
			Single: true,
			Set: func(v string) {
				xgoStatsNoCache = true
			},
		},
	}

	// Allow isolated toolchain installs for release-binary cache regression tests
	// and callers that share a persistent cache across worker homes.
	flagValues = append(flagValues, FlagValue{
		Flags: []string{"--xgo-home"},
		Value: &xgoHome,
	})
	if cmd == "setup" {
		flagValues = append(flagValues, FlagValue{
			Flags:  []string{"--delete"},
			Single: true,
			Set: func(v string) {
				deleteFlag = true
			},
		})
		flagValues = append(flagValues, FlagValue{
			Flags:  []string{"--patch-goroot-in-place"},
			Single: true,
			Set: func(v string) {
				patchGorootInPlace = true
			},
		})
		flagValues = append(flagValues, FlagValue{
			Flags:  []string{"--skip-rebuild-compiler-and-go"},
			Single: true,
			Set: func(v string) {
				skipRebuildCompilerAndGo = true
			},
		})
	}

	if cmd == "test" {
		trapStdlib = true
		flagValues = append(flagValues, FlagValue{
			Flags:  []string{"--unified"},
			Single: true,
			Set: func(v string) {
				if v == "" || v == "true" {
					unified = true
				} else if v == "false" {
					unified = false
				} else {
					panic(fmt.Errorf("unrecognized value %s: %s, expects <empty>,true or false", "--unified", v))
				}
			},
		})
	}

	for i := 0; i < nArg; i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			if cmd == "run" || cmd == "exec" {
				// run and exec consumes all remaining args
				remainArgs = append(remainArgs, args[i:]...)
				break
			}
			remainArgs = append(remainArgs, arg)
			continue
		}
		if cmd == "test" && (arg == "-args" || arg == "--args") {
			// pass everything after -args to test binary
			testArgs = append(testArgs, args[i+1:]...)
			break
		}
		if arg == "--" {
			remainArgs = append(remainArgs, args[i+1:]...)
			break
		}
		if arg == "-" {
			return nil, fmt.Errorf("unrecognized flag: %s", arg)
		}
		if arg == "-a" || arg == "--a" {
			flagA = true
			continue
		}
		if arg == "-x" || arg == "--x" {
			flagX = true
			continue
		}
		if arg == "-c" || arg == "--c" {
			flagC = true
			continue
		}
		if arg == "-v" || arg == "--v" {
			flagV = true
			continue
		}
		if arg == "--log-compile" {
			logCompile = true
			continue
		}
		if arg == "--sync-xgo-only" {
			syncXgoOnly = true
			continue
		}
		if arg == "--setup-dev" {
			setupDev = true
			continue
		}
		if V1_0_0 && arg == "--build-compiler" {
			buildCompiler = true
			continue
		}
		if arg == "--sync-with-link" {
			v := true
			syncWithLink = &v
			continue
		}
		if arg == "--no-build-output" {
			noBuildOutput = true
			continue
		}
		if arg == "--no-instrument" {
			noInstrument = true
			continue
		}
		if arg == "--reset-instrument" {
			resetInstrument = true
			continue
		}
		if arg == "--no-setup" {
			noSetup = true
			continue
		}
		if arg == "--no-line-directive" {
			noLineDirective = true
			continue
		}
		if arg == "--use-file-patches" {
			v := true
			useFilePatches = &v
			continue
		}
		if strings.HasPrefix(arg, "--use-file-patches=") {
			val := strings.TrimPrefix(arg, "--use-file-patches=")
			if val == "true" || val == "" {
				v := true
				useFilePatches = &v
			} else if val == "false" {
				v := false
				useFilePatches = &v
			} else {
				return nil, fmt.Errorf("--use-file-patches expects true or false, got %q", val)
			}
			continue
		}

		if isDevelopment {
			debugCompileVal, ok := tryParseOption("--debug-compile", args, &i)
			if ok {
				debugCompile = &debugCompileVal
				continue
			}
		}
		debugVal, ok := tryParseEqSuffixValue("--debug", args[i])
		if ok {
			debug = &debugVal
			continue
		}

		// strace dir
		stackTraceDirVal, ok, err := tryParseRequiredValue("--strace-dir", args, &i)
		if err != nil {
			return nil, err
		}
		if !ok {
			stackTraceDirVal, ok, err = tryParseRequiredValue("--stack-trace-dir", args, &i)
			if err != nil {
				return nil, err
			}
		}
		if ok {
			stackTraceDir = stackTraceDirVal
			continue
		}

		argVal, ok := parseStackTraceFlag(arg)
		if ok {
			stackTrace = argVal
			continue
		}
		stackTraceMainModuleDefaultFlag, val := flag.TrySingleFlag([]string{"--strace-snapshot-main-module-default"}, arg)
		if stackTraceMainModuleDefaultFlag != "" {
			straceSnapshotMainModuleDefault = val
			continue
		}

		// supported flag: --trap-stdlib, --trap-stdlib=false, --trap-stdlib=true
		trapStdlibFlag, trapStdlibVal := flag.TrySingleFlag([]string{"--trap-stdlib"}, arg)
		if trapStdlibFlag != "" {
			if trapStdlibVal == "" || trapStdlibVal == "true" {
				trapStdlib = true
			} else {
				trapStdlib = false
			}
			continue
		}
		// supported flag: --trap-all, --trap-all=false, --trap-all=true
		trapAllFlag, trapAllVal := flag.TrySingleFlag([]string{"--trap-all"}, arg)
		if trapAllFlag != "" {
			if trapAllVal == "" || trapAllVal == "true" {
				trapAll = "true"
			} else {
				trapAll = "false"
			}
			continue
		}

		if isDevelopment && arg == "--debug-with-dlv" {
			debugWithDlv = true
			continue
		}
		var found bool
		for _, flagVal := range flagValues {
			if flagVal.Single {
				flag, val := flag.TrySingleFlag(flagVal.Flags, arg)
				if flag != "" {
					flagVal.Set(val)
					found = true
					break
				}
				continue
			}
			ok, err := flag.TryParseFlagsValue(flagVal.Flags, flagVal.Value, flagVal.Set, &i, args)
			if err != nil {
				return nil, err
			}
			if ok {
				found = true
				break
			}
		}
		if found {
			continue
		}

		// check if single dash flags, this is usually go flags, such as -ldflags...
		// NOTE: according to https://github.com/xhd2015/xgo/issues/321
		// go supports both --flag and -flag syntax
		if strings.HasPrefix(arg, "-") {
			eqIdx := strings.Index(arg, "=")
			if eqIdx >= 0 {
				// things like -count=0
				remainArgs = append(remainArgs, arg)
				continue
			}
			if i+1 < nArg && !strings.HasPrefix(args[i+1], "-") {
				// -count 0
				// check if next arg starts with "-" (i.e. an option)
				remainArgs = append(remainArgs, arg, args[i+1])
				i++
				continue
			}
			// -count
			remainArgs = append(remainArgs, arg)
			continue
		}

		return nil, fmt.Errorf("unrecognized flag: %s", arg)
	}

	profileOpts, err := profileRaw.build()
	if err != nil {
		return nil, err
	}
	if xgoStatsSet && xgoStats == "" {
		return nil, fmt.Errorf("--xgo-stats: requires a non-empty file path")
	}

	return &options{
		flagA:       flagA,
		flagV:       flagV,
		flagX:       flagX,
		flagC:       flagC,
		flagRun:     flagRun,
		projectDir:  projectDir,
		output:      output,
		xgoSrc:      xgoSrc,
		debugTarget: debugTarget,
		vscode:      vscode,
		withGoroot:  withGoroot,
		dumpIR:      dumpIR,
		dumpAST:     dumpAST,

		logCompile:   logCompile,
		logDebug:     logDebug,
		debugCompile: debugCompile,
		debug:        debug,

		noBuildOutput:   noBuildOutput,
		noInstrument:    noInstrument,
		resetInstrument: resetInstrument,
		noSetup:         noSetup,

		optionsFromFile: optionsFromFile,
		mockRules:       mockRules,
		// Effective list: flag replaces env (whole string); empty flag falls back to env.
		mockRuleIncludeAsMainModule: firstNonEmpty(mockRuleIncludeAsMainModule, os.Getenv("XGO_MOCK_RULE_INCLUDE_AS_MAIN_MODULE")),

		debugWithDlv: debugWithDlv,
		xgoHome:      xgoHome,

		syncXgoOnly:   syncXgoOnly,
		setupDev:      setupDev,
		buildCompiler: buildCompiler,
		// default false
		syncWithLink: syncWithLink != nil && *syncWithLink,

		mod:                             mod,
		gcflags:                         gcflags,
		overlay:                         overlay,
		modfile:                         modfile,
		tags:                            tags,
		stackTrace:                      stackTrace,
		stackTraceDir:                   stackTraceDir,
		straceSnapshotMainModuleDefault: straceSnapshotMainModuleDefault,
		trapStdlib:                      trapStdlib,
		trapAll:                         trapAll,
		trap:                            trap,

		unified: unified,

		remainArgs:               remainArgs,
		testArgs:                 testArgs,
		buildFlags:               buildFlags,
		progFlags:                progFlags,
		noLineDirective:          noLineDirective,
		deleteFlag:               deleteFlag,
		goFlag:                   goFlag,
		xgoRaceSafe:              xgoRaceSafe,
		useFilePatches:           useFilePatches,
		patchGorootInPlace:       patchGorootInPlace,
		skipRebuildCompilerAndGo: skipRebuildCompilerAndGo,
		profile:                  profileOpts,
		xgoStats:                 xgoStats,
		xgoStatsNoCache:          xgoStatsNoCache,
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// parse: --opt=x, --opt x, --opt, but not --opt -x
func tryParseOption(flag string, args []string, i *int) (string, bool) {
	v, j, ok := tryParseOptionalValue(flag, args, *i)
	if !ok {
		return "", false
	}
	*i = j
	return v, true
}

// parse: --opt=x, --opt x,  even --opt -x
func tryParseRequiredValue(flag string, args []string, i *int) (string, bool, error) {
	v, j, ok, err := tryParseValue(flag, args, *i, false)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, nil
	}
	*i = j
	return v, true, nil
}

func tryParseOptionalValue(flag string, args []string, i int) (string, int, bool) {
	val, i, ok, err := tryParseValue(flag, args, i, true)
	if err != nil {
		panic(err)
	}
	return val, i, ok
}

func tryParseValue(flag string, args []string, i int, optional bool) (string, int, bool, error) {
	arg := args[i]
	if !strings.HasPrefix(arg, flag) {
		return "", i, false, nil
	}
	suffix := arg[len(flag):]
	if suffix == "" {
		if optional {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return "", i, true, nil
			}
		} else {
			if i+1 >= len(args) {
				return "", i, false, fmt.Errorf("%s: requires value", flag)
			}
		}
		return args[i+1], i + 1, true, nil
	}
	if !strings.HasPrefix(suffix, "=") {
		return "", i, false, nil
	}
	return suffix[1:], i, true, nil
}

func tryParseEqSuffixValue(flag string, arg string) (string, bool) {
	if !strings.HasPrefix(arg, flag) {
		return "", false
	}
	suffix := arg[len(flag):]
	if suffix == "" {
		return "", true
	}
	if !strings.HasPrefix(suffix, "=") {
		return "", false
	}
	return suffix[1:], true
}

func parseStackTraceFlag(arg string) (string, bool) {
	var stackTracePrefix string
	if strings.HasPrefix(arg, "--strace") {
		stackTracePrefix = "--strace"
	} else if strings.HasPrefix(arg, "--stack-trace") {
		stackTracePrefix = "--stack-trace"
	}
	if stackTracePrefix == "" {
		return "", false
	}
	if len(arg) == len(stackTracePrefix) {
		return "on", true
	}
	if arg[len(stackTracePrefix)] != '=' {
		return "", false
	}
	val := arg[len(stackTracePrefix)+1:]
	if val == "" || val == "on" || val == "true" {
		return "on", true
	}
	if val == "off" || val == "false" {
		return "off", true
	}
	panic(fmt.Errorf("unrecognized value %s: %s, expects on|off", arg, val))
}

func resolveUseFilePatches(explicit *bool, goVersion *goinfo.GoVersion) (value bool, warning string, err error) {
	if explicit == nil {
		// default: go1.25+ uses file-based patches
		if goVersion != nil && goVersion.Major == 1 && goVersion.Minor >= 25 {
			return true, "", nil
		}
		return false, "", nil
	}
	if *explicit {
		if goVersion == nil || !(goVersion.Major == 1 && goVersion.Minor >= 24) {
			ver := "unknown"
			if goVersion != nil {
				ver = fmt.Sprintf("go%d.%d", goVersion.Major, goVersion.Minor)
			}
			return false, "", fmt.Errorf("--use-file-patches is only supported for go1.24+, got %s; use --use-file-patches=false to disable", ver)
		}
		return true, "", nil
	}
	// explicitly false — go1.26 is the last version that supports legacy instrument_go
	if goVersion != nil && goVersion.Major == 1 && goVersion.Minor > 26 {
		return false, "", fmt.Errorf("--use-file-patches=false is not supported for go%d.%d; from go1.27 onward, file-based patches are always used", goVersion.Major, goVersion.Minor)
	}
	return false, "", nil
}

func getPkgArgs(args []string) []string {
	n := len(args)
	newArgs := make([]string, 0, n)
	for i := 0; i < n; i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			newArgs = append(newArgs, arg)
			continue
		}
		if len(newArgs) > 0 {
			// The first flag after a package ends the go test package list.
			break
		}
		if arg == "-args" {
			// go test -args: pass everything after to underlying program
			break
		}
		eqIdx := strings.Index(arg, "=")
		if eqIdx >= 0 {
			// self hosted arg
			continue
		}
		// make --opt equivalent with -opt
		if strings.HasPrefix(arg, "--") {
			arg = arg[1:]
		}
		switch arg {
		case "-a", "-n", "-race", "-masan", "-asan", "-cover", "-v", "-work", "-x", "-linkshared", "-buildvcs", // shared among build,test,run
			"-args", "-c", "-json": // -json for test
			// zero arg
		default:
			// 1 arg
			i++
		}
	}
	return newArgs
}

// flags of go build, go test and test binaries, to tell package arguments
// from flag values
var goBoolFlags = map[string]bool{
	"a": true, "n": true, "race": true, "msan": true, "asan": true, "cover": true, "v": true,
	"work": true, "x": true, "linkshared": true, "buildvcs": true, "trimpath": true,
	"modcacherw": true, "json": true, "c": true, "i": true, "failfast": true, "short": true,
	"benchmem": true, "fullpath": true,
}

var goValueFlags = map[string]bool{
	"C": true, "o": true, "p": true, "asmflags": true, "buildmode": true, "compiler": true,
	"gccgoflags": true, "gcflags": true, "installsuffix": true, "ldflags": true, "mod": true,
	"modfile": true, "overlay": true, "pgo": true, "pkgdir": true, "tags": true, "toolexec": true,
	"covermode": true, "coverpkg": true, "exec": true, "vet": true, "bench": true,
	"benchtime": true, "blockprofile": true, "blockprofilerate": true, "count": true,
	"coverprofile": true, "cpu": true, "cpuprofile": true, "fuzz": true, "fuzzminimizetime": true,
	"fuzztime": true, "list": true, "memprofile": true, "memprofilerate": true,
	"mutexprofile": true, "mutexprofilefraction": true, "outputdir": true, "parallel": true,
	"run": true, "skip": true, "shuffle": true, "timeout": true, "trace": true,
}

// targetPatterns returns the package patterns that the go command line of
// cmd builds, "." if it names none, or nil if they cannot be told apart
// from flag values with certainty, or are .go files: the caller then
// instruments the whole main module.
func targetPatterns(cmd string, args []string) []string {
	var patterns []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-args" || arg == "--args" {
			// the rest is for the test binary
			break
		}
		if !strings.HasPrefix(arg, "-") {
			if strings.HasSuffix(arg, ".go") {
				return nil
			}
			patterns = append(patterns, arg)
			if cmd == "run" {
				// the rest is for the program
				break
			}
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		if strings.Contains(name, "=") {
			continue
		}
		name = strings.TrimPrefix(name, "test.")
		switch {
		case goBoolFlags[name]:
		case goValueFlags[name]:
			i++
		default:
			return nil
		}
	}
	if len(patterns) == 0 {
		return []string{"."}
	}
	return patterns
}
