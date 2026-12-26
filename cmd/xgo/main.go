package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	runtimedebug "runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/xhd2015/xgo/cmd/xgo/exec_tool"
	"github.com/xhd2015/xgo/cmd/xgo/pathsum"
	test_explorer "github.com/xhd2015/xgo/cmd/xgo/test-explorer"
	"github.com/xhd2015/xgo/instrument/build"
	"github.com/xhd2015/xgo/instrument/config"
	"github.com/xhd2015/xgo/instrument/constants"
	"github.com/xhd2015/xgo/instrument/instrument_go/instrument_gc"
	"github.com/xhd2015/xgo/instrument/instrument_xgo_runtime"
	"github.com/xhd2015/xgo/instrument/overlay"
	cmd_support "github.com/xhd2015/xgo/support/cmd"
	debug_support "github.com/xhd2015/xgo/support/debug"
	"github.com/xhd2015/xgo/support/goinfo"
	"github.com/xhd2015/xgo/support/netutil"
	"github.com/xhd2015/xgo/support/osinfo"
)

// usage:
//   xgo build main.go
//   xgo build .
//   xgo run main
//   xgo exec go version
//
// low level flags:
//   -disable-trap          disable trap
//   -disable-runtime-link  disable runtime link

var closeDebug func()

// since xgo V1_0.1.0, xgo does not instrument the compiler anymore

const V1_0_0 = false

func main() {
	// instrumenting keeps the syntax of every main module package alive
	// while it allocates: collecting less often saves several percent of
	// the setup time for about a tenth more peak memory
	if os.Getenv("GOGC") == "" {
		runtimedebug.SetGCPercent(400)
	}
	args := os.Args[1:]

	var cmd string
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}

	if cmd == "" {
		fmt.Fprintf(os.Stderr, "xgo: requires command\nRun 'xgo help' for usage.\n")
		os.Exit(1)
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Print(strings.TrimPrefix(help, "\n"))
		return
	}
	if cmd == "version" {
		fmt.Println(VERSION)
		return
	}
	if cmd == "revision" {
		if len(args) > 0 && args[0] == "--core" {
			fmt.Println(getCoreRevision())
		} else {
			fmt.Println(getRevision())
		}
		return
	}
	if cmd == "upgrade" {
		err := handleUpgrade(args)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			os.Exit(1)
		}
		return
	}
	if cmd == "exec_tool" {
		exec_tool.Main(args)
		return
	}
	if cmd == "test-explorer" || cmd == "explorer" || cmd == "e" {
		err := test_explorer.Main(args, &test_explorer.Options{
			DefaultGoCommand: "xgo",
		})
		consumeErrAndExit(err)
		return
	}
	if cmd == "tool" {
		err := handleTool(args)
		consumeErrAndExit(err)
		return
	}
	if cmd == "shadow" {
		consumeErrAndExit(fmt.Errorf("shadow is deprecated, use `xgo setup` instead"))
		return
	}
	if cmd != "build" && cmd != "run" && cmd != "test" && cmd != "exec" && cmd != "setup" {
		fmt.Fprintf(os.Stderr, "xgo %s: unknown command\nRun 'xgo help' for usage.\n", cmd)
		os.Exit(1)
	}
	defer func() {
		if closeDebug != nil {
			// always close the debug log regardless of panic
			defer closeDebug()
		}
	}()

	err := handleBuild(cmd, args)
	if err != nil {
		code, stderr := parseErr(err)
		logDebug("finished with error: %s", stderr)
		if len(stderr) > 0 {
			os.Stderr.Write(stderr)
			os.Stderr.WriteString("\n")
		}
		os.Exit(code)
		return
	}
	logDebug("finished successfully")
}

func parseXgoFlags(s string) []string {
	n := len(s)
	var list []string
	var bytes []byte
	for i := 0; i < n; i++ {
		if isFlagSpace(s[i]) {
			if len(bytes) > 0 {
				list = append(list, string(bytes))
				bytes = bytes[:0]
			}
			continue
		}
		bytes = append(bytes, s[i])
	}
	if len(bytes) > 0 {
		list = append(list, string(bytes))
	}
	return list
}
func isFlagSpace(s byte) bool {
	return s == ' ' || s == '\t' || s == '\r' || s == '\n'
}

func handleBuild(cmd string, args []string) (retErr error) {
	cmdRun := cmd == "run"
	cmdBuild := cmd == "build"
	cmdTest := cmd == "test"
	cmdExec := cmd == "exec"
	cmdSetup := cmd == "setup"
	var xgoFlags []string
	actualArgs := args
	if !cmdExec {
		// exec does not consume XGO_FLAGS
		xgoFlags = parseXgoFlags(os.Getenv(exec_tool.XGO_FLAGS))
		actualArgs = append(xgoFlags, args...)
	}
	opts, err := parseOptions(cmd, actualArgs)
	if err != nil {
		return err
	}
	stats, err := startXgoStats(opts.xgoStats, cmd, args, opts.xgoStatsNoCache)
	if err != nil {
		return err
	}
	if stats != nil {
		defer func() {
			if err := stats.Stop(retErr); err != nil {
				if retErr == nil {
					retErr = err
				} else {
					logDebug("write xgo stats: %v", err)
				}
			}
		}()
	}
	profile, err := startXgoProfile(opts.profile)
	if err != nil {
		return err
	}
	if profile != nil {
		defer func() {
			if err := profile.Stop(); err != nil {
				if retErr == nil {
					retErr = err
				} else {
					logDebug("flush xgo profile: %v", err)
				}
			}
		}()
	}
	remainArgs := opts.remainArgs
	testArgs := opts.testArgs
	buildFlags := opts.buildFlags
	trimpath := buildTrimpath(remainArgs, buildFlags, os.Getenv("GOFLAGS"))
	progFlags := opts.progFlags
	flagA := opts.flagA
	projectDir := opts.projectDir
	overlayBaseDir := projectDir
	if overlayBaseDir == "" {
		overlayBaseDir, err = os.Getwd()
		if err != nil {
			return fmt.Errorf("resolve overlay base directory: %w", err)
		}
	} else {
		overlayBaseDir, err = filepath.Abs(overlayBaseDir)
		if err != nil {
			return fmt.Errorf("resolve overlay base directory: %w", err)
		}
	}
	overlayPathOpts := overlay.PathOptions{BaseDir: overlayBaseDir}
	if overlayFile := opts.overlay; overlayFile != "" {
		opts.overlay = string(overlay.ResolveAbsFile(overlay.AbsFile(overlayFile), overlayPathOpts))
	}
	output := opts.output
	flagV := opts.flagV
	flagX := opts.flagX
	flagC := opts.flagC
	flagRun := opts.flagRun
	logCompile := opts.logCompile
	logDebugOption := opts.logDebug
	debugCompile := opts.debugCompile
	debug := opts.debug
	optXgoSrc := opts.xgoSrc
	noBuildOutput := opts.noBuildOutput
	noInstrument := opts.noInstrument
	resetInstrument := opts.resetInstrument
	noSetup := opts.noSetup

	debugWithDlv := opts.debugWithDlv
	xgoHome := opts.xgoHome
	syncXgoOnly := opts.syncXgoOnly
	setupDev := opts.setupDev
	buildCompiler := opts.buildCompiler
	syncWithLink := opts.syncWithLink
	debugTarget := opts.debugTarget
	vscode := opts.vscode
	mod := opts.mod
	gcflags := opts.gcflags
	overlayFile := opts.overlay
	modfile := opts.modfile
	tags := opts.tags
	withGoroot := opts.withGoroot
	dumpIR := opts.dumpIR
	dumpAST := opts.dumpAST
	stackTrace := opts.stackTrace
	stackTraceDir := opts.stackTraceDir
	straceSnapshotMainModuleDefault := opts.straceSnapshotMainModuleDefault
	trapStdlib := opts.trapStdlib
	trapAll := opts.trapAll
	trapPkgs := opts.trap
	unified := opts.unified
	noLineDirective := opts.noLineDirective
	deleteFlag := opts.deleteFlag
	goFlag := opts.goFlag
	xgoRaceSafe := opts.xgoRaceSafe

	if cmdExec && len(remainArgs) == 0 {
		return fmt.Errorf("exec requires command")
	}

	closeDebug, err = setupDebugLog(logDebugOption)
	if err != nil {
		return err
	}
	if logDebugOption != nil {
		logStartup()
	}
	logDebug("XGO_FLAGS: %s", __DEBUG_CMD_ARGS(xgoFlags))

	if config.EnabledLogDebug() {
		wd, _ := os.Getwd()
		logDebug("current working dir: %s", wd)
	}

	goroot, err := checkGoroot(projectDir, withGoroot)
	if err != nil {
		return err
	}
	// make the goroot abs
	goroot, err = filepath.Abs(goroot)
	if err != nil {
		return err
	}
	logDebug("effective GOROOT: %s", goroot)

	// create a tmp dir for communication with exec_tool
	tmpRoot, err := getStableTmpDir()
	if err != nil {
		return err
	}
	// the globalXgoTmpDir can be thought as a shortly-stable cache dir
	//  - it won't gets deleted in a short period
	//  - the system will reclaim it if out of storage
	// it will hold:
	//  - instrumentation
	//  - build cache
	globalXgoTmpDir := filepath.Join(tmpRoot, "xgo")
	logDebug("xgoTmpDir: %s", globalXgoTmpDir)
	err = os.MkdirAll(globalXgoTmpDir, 0755)
	if err != nil {
		return err
	}

	subPaths, mainModule, err := goinfo.ResolveMainModule(projectDir)
	if err != nil {
		if !errors.Is(err, goinfo.ErrGoModNotFound) && !errors.Is(err, goinfo.ErrGoModDoesNotHaveModule) {
			return err
		}
	}
	projectRootDir := projectDir
	for i, n := 0, len(subPaths); i < n; i++ {
		projectRootDir = filepath.Dir(projectRootDir)
	}

	// generate at .xgo/gen
	// and add .xgo/gen to .gitignore
	localXgoGenDir, err := getLocalXgoGenDir(projectRootDir)
	if err != nil {
		return err
	}

	localTmp := filepath.Join(localXgoGenDir, "tmp")
	err = os.MkdirAll(localTmp, 0755)
	if err != nil {
		return err
	}

	// sessionTmpDir is specifically for this run session
	sessionTmpDir, err := os.MkdirTemp(localTmp, cmd)
	logDebug("sessionTmpDir: %s", sessionTmpDir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(sessionTmpDir)
	sessionTmpDir, err = filepath.Abs(sessionTmpDir)
	if err != nil {
		return err
	}

	var vscodeDebugFile string
	var vscodeDebugFileSuffix string
	if !noInstrument && debugTarget != "" {
		var err error
		vscodeDebugFile, vscodeDebugFileSuffix, err = getVscodeDebugFile(sessionTmpDir, vscode)
		if err != nil {
			return err
		}
	}

	var tmpIRFile string
	var tmpASTFile string
	if !noInstrument {
		if dumpIR != "" {
			tmpIRFile = filepath.Join(sessionTmpDir, "dump-ir")
		}
		if dumpAST != "" {
			tmpASTFile = filepath.Join(sessionTmpDir, "dump-ast")
		}
	}

	// build the exec tool
	goVersion, err := checkGoVersion(goroot, !noInstrument)
	if err != nil {
		return err
	}

	useFilePatches, warning, err := resolveUseFilePatches(opts.useFilePatches, goVersion)
	if err != nil {
		return err
	}
	if warning != "" {
		fmt.Fprintf(os.Stderr, "%s\n", warning)
	}
	opts.useFilePatches = &useFilePatches

	goVersionName := fmt.Sprintf("go%d.%d.%d", goVersion.Major, goVersion.Minor, goVersion.Patch)
	logDebug("go version: %s", goVersionName)
	stats.setContext(projectDir, mainModule, goVersionName, goroot)

	// abs xgo dir of ~/.xgo
	xgoDir, err := getOrMakeAbsXgoHome(xgoHome)
	if err != nil {
		return err
	}
	binDir := filepath.Join(xgoDir, "bin")
	logDir := filepath.Join(localXgoGenDir, "log")
	instrumentSuffix := ""
	if isDevelopment {
		instrumentSuffix = "-dev"
	}

	const INSTRUMENT_XGO_REVISION_FILE = "xgo-revision.txt"

	var instrumentDir string
	var instrumentCacheDir string

	// detect if the GOROOT is already instrumented
	var instrumented bool
	gorootParent := filepath.Dir(goroot)
	if gorootParent != "/" && gorootParent != goroot && filepath.Base(goroot) == goVersionName {
		revisionFile := filepath.Join(gorootParent, INSTRUMENT_XGO_REVISION_FILE)
		stat, statErr := os.Stat(revisionFile)
		if statErr != nil && !os.IsNotExist(statErr) {
			return statErr
		}
		// the revision exists as a file
		if stat != nil && !stat.IsDir() {
			instrumentDir = gorootParent
			instrumented = true
			logDebug("%s exists, GOROOT %s is already instrumented", revisionFile, goroot)
		}
	}

	if !instrumented {
		// cache map by orig goroot
		mappedGorootName, err := pathsum.PathSum(goVersionName+"_", goroot)
		if err != nil {
			return err
		}
		// ~/.xgo/go-instrument/go1.21.0
		instrumentDir = filepath.Join(xgoDir, "go-instrument"+instrumentSuffix, mappedGorootName+"_"+instrumentRevisionKey(getCoreRevision(), *opts.useFilePatches))
		if opts.skipRebuildCompilerAndGo {
			// Source-only setup must never be mistaken for a runnable toolchain.
			instrumentDir += "_src-only"
		}
	}

	// cache maps to instrument dir
	// previously we use GOROOT as key,
	// but it's buggy, see https://github.com/xhd2015/xgo/issues/311#issuecomment-2798875611
	mappedInstrumentName, err := pathsum.PathSum(goVersionName+"_", instrumentDir)
	if err != nil {
		return err
	}
	// only put cache in tmp dir, which is perdiocally cleaned
	// if put GOROOT into tmp dir, it can be partially cleaned
	// which causes incomplete directory and thus break build
	//
	// for cache: /tmp/xgo/go-instrument/go1.21.0
	instrumentCacheDir = filepath.Join(globalXgoTmpDir, "go-instrument"+instrumentSuffix, mappedInstrumentName)

	logDebug("instrument dir: %s", instrumentDir)
	if cmdSetup && deleteFlag {
		for _, dir := range []string{instrumentDir, instrumentCacheDir} {
			lease, err := lockCache(dir, true, true)
			if err != nil {
				return err
			}
			err = os.RemoveAll(dir)
			lease.close()
			if err != nil {
				return err
			}
		}
		if flagV {
			fmt.Fprintf(os.Stdout, "rm -rf %s\n", instrumentDir)
		}
		return nil
	}

	exeSuffix := osinfo.EXE_SUFFIX
	// NOTE: on Windows, go build -o xxx will always yield xxx.exe
	compileLog := filepath.Join(logDir, "compile.log")
	compilerBin := filepath.Join(instrumentDir, "compile"+exeSuffix)
	compilerBuildID := filepath.Join(instrumentDir, "compile.buildid.txt")
	instrumentGoroot := filepath.Join(instrumentDir, goVersionName)
	if opts.patchGorootInPlace {
		instrumentGoroot = goroot
	}
	packageDataDir := filepath.Join(instrumentDir, "pkgdata")

	includeAsMainModules := parseModuleList(opts.mockRuleIncludeAsMainModule)
	optionsFromFile, optionsFromFileContent, err := mergeOptionFiles(sessionTmpDir, opts.optionsFromFile, opts.mockRules, includeAsMainModules)
	if err != nil {
		return err
	}

	var enableStackTrace bool
	if stackTrace == "on" || stackTrace == "true" {
		enableStackTrace = true
	}

	// NOTE: since xgo v1.1.1, after switched to -overlay
	// and fixed related go bugs in
	//  - https://github.com/xhd2015/xgo/issues/318
	//  - https://github.com/xhd2015/xgo/issues/311
	// we no longer need separate build cache
	// but we need to separate it from normal GOCACHE
	buildCacheDir := resolveBuildCacheDir(instrumentCacheDir, os.Getenv(XGO_BUILD_CACHE_DIR), sharedBuildCacheNamespace(goVersionName, instrumentSuffix))
	revisionFile := filepath.Join(instrumentDir, INSTRUMENT_XGO_REVISION_FILE)
	stats.registerCaches(goroot, []cacheDirSpec{
		{Name: "xgo-build-cache", Path: buildCacheDir},
		{Name: "xgo-instrument-cache", Path: instrumentCacheDir},
		{Name: "xgo-instrumented-goroot", Path: instrumentGoroot},
		{Name: "project-xgo-gen", Path: localXgoGenDir},
	})
	stats.startPhase("setup")

	var realXgoSrc string
	if isDevelopment {
		realXgoSrc = optXgoSrc
		if realXgoSrc == "" {
			_, statErr := os.Stat(filepath.Join("cmd", "xgo", "main.go"))
			if statErr == nil {
				realXgoSrc, _ = os.Getwd()
			}
		}
		if realXgoSrc == "" {
			return fmt.Errorf("requires --xgo-src")
		}
	}

	setupDone := make(chan struct{})
	go func() {
		d := 1 * time.Second
		if isDevelopment {
			d = 5 * time.Second
		}
		select {
		case <-time.After(d):
			fmt.Fprintf(os.Stderr, "xgo is taking a while to setup, please wait...\n")
		case <-setupDone:
		}
	}()

	var coreRevisionChanged bool
	if !noInstrument {
		// Lock order is target GOROOT, source (cold setup only), default cache,
		// then override cache. In-place writers hold only their GOROOT lease. GC only
		// tries locks without waiting, so it cannot invert this order.
		var sourceLease *cacheLock
		defer func() { sourceLease.close() }()
		var instrumentLease *cacheLock
		if !noSetup && !instrumented && !opts.patchGorootInPlace && !isDevelopment {
			instrumentLease, err = prepareInstrumentDir(instrumentDir, instrumentSetupRecord(getCoreRevision(), goVersionName, *opts.useFilePatches), resetInstrument || buildCompiler, func(stage string) error {
				// Only cold setup reads the original tree. Keep its lease
				// through the invocation so in-place patchers cannot race it.
				if sourceLease == nil {
					sourceDir, sourceErr := sourceGorootLeaseDir(xgoDir, goroot)
					if sourceErr != nil {
						return sourceErr
					}
					sourceLease, err = lockCache(sourceDir, false, true)
					if err != nil {
						return err
					}
				}
				stageGoroot := filepath.Join(stage, goVersionName)
				if err := syncGoroot(goroot, stageGoroot, filepath.Join(stage, "full-sync-record.txt"), *opts.useFilePatches && runtime.GOOS != "windows"); err != nil {
					return err
				}
				if err := patchRuntime(goroot, stageGoroot, realXgoSrc, goVersion, true, true, false, *opts.useFilePatches, opts.skipRebuildCompilerAndGo); err != nil {
					return err
				}
				if err := os.MkdirAll(filepath.Join(stage, "pkgdata"), 0755); err != nil {
					return err
				}
				return os.WriteFile(filepath.Join(stage, INSTRUMENT_XGO_REVISION_FILE), []byte(getCoreRevision()), 0644)
			})
		} else {
			// Development and in-place patching mutate their tree directly;
			// serialize them for the entire invocation, including consumers.
			leaseDir := instrumentLeaseDir(instrumentDir, goroot, instrumented, opts.patchGorootInPlace)
			if opts.patchGorootInPlace && !instrumented {
				leaseDir, err = sourceGorootLeaseDir(xgoDir, goroot)
				if err != nil {
					return err
				}
			}
			instrumentLease, err = lockCache(leaseDir, !noSetup && (!instrumented || isDevelopment || opts.patchGorootInPlace), true)
		}
		if err != nil {
			return err
		}
		defer instrumentLease.close()

		if !noSetup && (!instrumented && isDevelopment || opts.patchGorootInPlace) {
			if err := ensureDirs(binDir, logDir, instrumentDir, packageDataDir); err != nil {
				return err
			}
			coreRevisionChanged, err = checkRevisionChanged(revisionFile, getCoreRevision())
			if err != nil {
				return err
			}
			_, gorootErr := os.Stat(instrumentGoroot)
			if !opts.patchGorootInPlace && !instrumented {
				if err := syncGoroot(goroot, instrumentGoroot, filepath.Join(instrumentDir, "full-sync-record.txt"), false); err != nil {
					return err
				}
			}
			if err := patchRuntime(goroot, instrumentGoroot, realXgoSrc, goVersion, isDevelopment || syncWithLink || setupDev || buildCompiler, resetInstrument || buildCompiler || coreRevisionChanged || gorootErr != nil || opts.patchGorootInPlace, isDevelopment, *opts.useFilePatches, opts.skipRebuildCompilerAndGo); err != nil {
				return err
			}
			if err := os.WriteFile(revisionFile, []byte(getCoreRevision()), 0644); err != nil {
				return err
			}
		}

		cacheLease, err := lockCache(instrumentCacheDir, false, true)
		if err != nil {
			return err
		}
		defer cacheLease.close()
		if os.Getenv(XGO_BUILD_CACHE_DIR) != "" {
			buildLease, err := lockCache(buildCacheDir, false, true)
			if err != nil {
				return err
			}
			defer buildLease.close()
		}
		// Go's cache is content addressed and safe to share. Never clear it
		// on reset/revision changes: a linker may still be reading it.
		if err := os.MkdirAll(buildCacheDir, 0755); err != nil {
			return err
		}
		gcStaleCaches(cacheGCUnits(instrumentDir, instrumentCacheDir, buildCacheDir, os.Getenv(XGO_BUILD_CACHE_DIR), !instrumented), time.Now())
	}

	if isDevelopment && setupDev {
		logDebug("setup dev dir: %s", instrumentGoroot)
		err := setupDevDir(instrumentGoroot, setupDev)
		if err != nil {
			return err
		}
		if setupDev {
			return nil
		}
	}
	if cmdSetup {
		// finished setup
		fmt.Fprintf(os.Stdout, "%s\n", instrumentGoroot)
		return nil
	}
	if syncXgoOnly {
		return nil
	}

	var compilerChanged bool
	var toolExecFlag string
	if V1_0_0 {
		if !noInstrument {
			logDebug("build instrument tools: %s", instrumentGoroot)
			xgoBin := os.Args[0]
			compilerChanged, toolExecFlag, err = buildInstrumentTool(instrumentGoroot, realXgoSrc, compilerBin, compilerBuildID, "", xgoBin, debugTarget, logCompile, noSetup, debugWithDlv)
			if err != nil {
				return err
			}
			logDebug("compiler changed: %v", compilerChanged)
			logDebug("tool exec flags: %v", toolExecFlag)
		}
	}
	close(setupDone)

	if V1_0_0 && buildCompiler {
		fmt.Printf("%s\n", compilerBin)
		return nil
	}
	if trapStdlib {
		trapPkgs = append(trapPkgs, config.PREDEFINED_STD_PKGS...)
	}
	logDebug("trap stdlib: %v", trapStdlib)

	// before invoking exec_tool, tail follow its log
	if logCompile {
		go tailLog(compileLog)
	}
	var debugCompilePkg string
	var debugCompileLogFile string

	var runDebug bool
	var testDebug bool
	var buildDebug bool

	var runFlagsAfterBuild []string
	if debug != nil && *debug != "false" {
		if cmdRun {
			runDebug = true
		} else if cmdTest {
			if !flagC {
				testDebug = true
			} else {
				buildDebug = true
			}
		} else if cmdBuild {
			buildDebug = true
		} else {
			return fmt.Errorf("invalid --debug flag")
		}
	}

	debugMode := runDebug || testDebug || buildDebug
	var finalBuildOutput string

	execCmdEnv := build.MakeGorootEnv(os.Environ(), instrumentGoroot)

	var execCmd *exec.Cmd
	var logCmdExec func()

	var instrumentUserCodeResult *instrumentResult
	if !cmdExec {
		if modfile != "" {
			// make modfile absolute
			modfile, err = filepath.Abs(modfile)
			if err != nil {
				return nil
			}
		}
		instrumentGo := filepath.Join(instrumentGoroot, "bin", "go"+osinfo.EXE_SUFFIX)
		if debugCompile != nil {
			if *debugCompile != "" {
				debugCompilePkg = *debugCompile
			} else {
				// find the main package we are compile
				pkgs, err := goinfo.ListPackagePaths(projectDir, mod, remainArgs)
				if err != nil {
					return err
				}
				if len(pkgs) == 0 {
					return fmt.Errorf("--debug-compile: no packages")
				}
				if len(pkgs) > 1 {
					return fmt.Errorf("--debug-compile: need 1 package, found: %d", len(pkgs))
				}
				debugCompilePkg = pkgs[0]
			}
			debugCompileLogFile = filepath.Join(sessionTmpDir, "debug-compile.log")
			go tailLog(debugCompileLogFile)
			logDebug("debug compile package: %s", debugCompilePkg)
		}
		overlayFS := overlay.MakeOverlay()
		var callerOverlay *overlay.ParsedOverlay
		if overlayFile != "" {
			goOverlay, err := overlay.ReadGoOverlay(overlayFile)
			if err != nil {
				return err
			}
			// One pass: resolve + canonicalize each mapping. overlayFS uses a
			// single path identity per file (see overlay.absFileKey).
			callerOverlay = overlay.ParseGoOverlay(goOverlay, overlayPathOpts)
			callerOverlay.ApplyFileRedirects(overlayFS)
		}
		// TODO: remove this check once most clients are updated
		needUpgrade, coreVersion, err := instrument_xgo_runtime.CheckRuntimeLegacyVersion(instrumentGoroot, projectDir, overlayFS, mod, modfile, overlayFile, goVersion)
		if err != nil {
			return fmt.Errorf("checking version %s: %w", constants.RUNTIME_CORE_PKG, err)
		}
		logDebug("need upgrade: %v, core version: %s", needUpgrade, coreVersion)

		if needUpgrade {
			fmt.Fprintf(os.Stderr, `WARNING: xgo v%s cannot work with deprecated xgo/runtime v%s.
xgo will try best to compile with newer xgo/runtime v%s, it's recommended to upgrade via:
  go get %s@latest
`, VERSION, coreVersion, CORE_VERSION, constants.RUNTIME_MODULE)
		}

		projectRoot := getProjectRoot(projectDir, subPaths)
		var xgoRuntimeModuleDir string

		// the most important result of `importRuntimeDepGenOverlay`
		// is the standalone runtime module dir,i.e. `xgoRuntimeModuleDir`
		// except this, there are no other significant new go files
		// introduced. following steps that loads packages should
		// sticks to old mod and modfile
		modForLoad := mod
		modfileForLoad := modfile
		// In Go 1.25+, overlays cannot replace files in GOMODCACHE.
		// Always load runtime into a local dir so xgo writes modifications
		// there instead of creating GOMODCACHE overlays.
		needLocalRuntime := goVersion.Minor >= 25
		pkgPatterns := targetPatterns(cmd, remainArgs)
		// set when instrumentUserCode should add import _ "…/runtime/trace"
		// to the packages of the command
		var traceImports *importResult
		if enableStackTrace || needUpgrade || needLocalRuntime {
			// check if xgo/runtime ready
			impResult, impRuntimeErr := importRuntimeDepGenOverlay(cmdTest, instrumentGoroot, instrumentGo, goVersion, modfile, realXgoSrc, projectDir, projectRoot, localXgoGenDir, mainModule, mod, resetInstrument || flagA, needUpgrade || needLocalRuntime, remainArgs, pkgPatterns != nil)
			if impRuntimeErr != nil {
				// can be silently ignored
				if enableStackTrace {
					fmt.Fprintf(os.Stderr, "WARNING: --strace requires: import _ %q\n   failed to auto import %s: %v\n", constants.RUNTIME_TRACE_PKG, constants.RUNTIME_TRACE_PKG, impRuntimeErr)
				} else if needUpgrade {
					fmt.Fprintf(os.Stderr, "WARNING: auto upgrade fails: %v\n", impRuntimeErr)
				} else if needLocalRuntime {
					// Go 1.25+: loading runtime locally failed, fall back to overlay
					// (may fail if runtime is in GOMODCACHE)
					logDebug("WARNING: failed to load runtime locally for Go 1.25+: %v", impRuntimeErr)
				} else {
					return impRuntimeErr
				}
			} else if impResult != nil {
				if impResult.mod != "" {
					mod = impResult.mod
				}
				if impResult.modfile != "" {
					modfile = impResult.modfile
				}
				// Inject import _ "…/runtime/trace" into the *effective* source
				// text (after any caller -overlay redirect), so --strace prep
				// and user overlays compose instead of overwriting each other.
				err = applyBlankImportThroughOverlay(overlayFS, impResult.fileReplace)
				if err != nil {
					return err
				}
				if impResult.traceImportsDeferred {
					traceImports = impResult
				}
				// after we have replaced modules, and use -mod=mod
				// go will try to read target modules's go.mod even
				// they don't exist.
				// so here we also put these phantom files in the overlay,
				// they just don't have to exist in vendor
				for mod, target := range impResult.modReplace {
					overlayFS.OverrideFile(mod, target)
				}
				xgoRuntimeModuleDir = impResult.runtimeModuleDir
				if impResult.pristineTraceFile != "" {
					// instrumented from this, see overrideXgoContent
					overlayFS.OverrideContent(overlay.AbsFile(impResult.pristineTraceFile), string(impResult.pristineTrace))
				}
			}
		}

		var opts FileOptions
		if len(optionsFromFileContent) > 0 {
			err = json.Unmarshal(optionsFromFileContent, &opts)
			if err != nil {
				return err
			}
		}
		// coverage and instrument have conflicts,
		// see https://github.com/xhd2015/xgo/issues/301
		// TODO: enhance this to be extract -coverpkg pkg1,pkg2,...
		var mayHaveCover bool
		// example:
		//    -cover -coverpkg github.com/xhd2015/xgo/... -coverprofile cover.out
		for _, arg := range args {
			if strings.HasPrefix(arg, "-cover") {
				mayHaveCover = true
				break
			}
		}

		var collectTestTrace bool
		var collectTestTraceDir string
		if cmdTest && enableStackTrace {
			collectTestTrace = true
			collectTestTraceDir = stackTraceDir
		}
		// Prefer CLI/env effective list; fall back to list already in options file if any.
		instrumentIncludeAsMain := includeAsMainModules
		if len(instrumentIncludeAsMain) == 0 {
			instrumentIncludeAsMain = opts.MockRuleIncludeAsMainModule
		}
		stats.endPhase("setup")
		stats.startPhase("instrument")
		instrumentUserCodeResult, err = instrumentUserCode(instrumentGoroot, projectDir, projectRoot, goVersion, realXgoSrc, modForLoad, modfileForLoad, mainModule, instrumentIncludeAsMain, xgoRuntimeModuleDir, mayHaveCover, overlayFS, overlayFile, cmdTest, opts.FilterRules, trapPkgs, trapAll, collectTestTrace, collectTestTraceDir, xgoRaceSafe, goFlag, needUpgrade, trimpath, pkgPatterns, traceImports != nil, stats != nil)
		stats.endPhase("instrument")
		if err != nil {
			return err
		}
		if instrumentUserCodeResult != nil {
			stats.mergeInstrumentStats(instrumentUserCodeResult.stats)
		}
		stats.startPhase("finish")
		stats.setOverlayEntries(len(overlayFS))
		if traceImports != nil && (instrumentUserCodeResult == nil || !instrumentUserCodeResult.traceImportsAdded) {
			// instrumentation stopped before adding them
			fileReplace, err := addBlankImports(instrumentGoroot, instrumentGo, projectDir, getPkgArgs(remainArgs), cmdTest, traceImports.overlayDir)
			if err != nil {
				return err
			}
			absFileReplace := make(map[overlay.AbsFile]overlay.AbsFile, len(fileReplace))
			for k, v := range fileReplace {
				absFileReplace[overlay.AbsFile(k)] = overlay.AbsFile(v)
			}
			err = applyBlankImportThroughOverlay(overlayFS, absFileReplace)
			if err != nil {
				return err
			}
		}

		// write compiler extra file
		if instrumentUserCodeResult != nil && instrumentUserCodeResult.compilerExtra != nil && len(instrumentUserCodeResult.compilerExtra.Packages) > 0 {
			absLocalGen, err := filepath.Abs(localXgoGenDir)
			if err != nil {
				return fmt.Errorf("make compiler extra file absolute: %w", err)
			}
			compilerExtraFile, compilerExtraSumFile, err := writeCompilerExtra(instrumentUserCodeResult.compilerExtra, filepath.Join(absLocalGen, "overlay"))
			if err != nil {
				return err
			}
			execCmdEnv = append(execCmdEnv, exec_tool.XGO_COMPILER_SYNTAX_REWRITE_ENABLE+"=true")
			execCmdEnv = append(execCmdEnv, exec_tool.XGO_COMPILER_SYNTAX_REWRITE_PACKAGES_FILE+"="+compilerExtraFile)
			execCmdEnv = append(execCmdEnv, exec_tool.XGO_COMPILER_SYNTAX_REWRITE_PACKAGES_SUM_FILE+"="+compilerExtraSumFile)
		}

		if len(overlayFS) > 0 {
			// generated files are kept by content, see MakeGoOverlay
			genOverlayDir := filepath.Join(localXgoGenDir, "overlay")
			if err := overlay.MaybeCleanGoOverlay(genOverlayDir, 24*time.Hour, 7*24*time.Hour); err != nil {
				logDebug("clean overlay: %v", err)
			}
			generatedGoOverlay, err := overlayFS.MakeGoOverlay(genOverlayDir, overlay.Options{
				NoLineDirective: noLineDirective,
				PathMappings:    getPathMappings(instrumentGoroot, projectRoot),
			})
			if err != nil {
				return err
			}
			goOverlay, err := overlay.ComposeGoOverlays(callerOverlay, generatedGoOverlay, overlayPathOpts)
			if err != nil {
				return fmt.Errorf("compose go overlays: %w", err)
			}
			stats.setOverlayReplacements(len(goOverlay.Replace))
			// Go uses caller-supplied paths literally. Project composed targets
			// onto resolved source spellings after compose on canonical keys.
			if callerOverlay != nil {
				callerOverlay.ProjectOntoCallerSources(goOverlay)
			}
			if len(goOverlay.Replace) > 0 {
				// other runs in the project can use other overlays
				overlayFile, err = goOverlay.WriteContent(genOverlayDir)
				if err != nil {
					return err
				}
				logDebug("write overlay file: %s", overlayFile)
				if projectDir != "" {
					overlayFile, err = filepath.Abs(overlayFile)
					if err != nil {
						return err
					}
				}
			}
		}
		stats.endPhase("finish")
		logDebug("resolved main module: %s", mainModule)
		execCmdEnv = append(execCmdEnv, exec_tool.XGO_MAIN_MODULE+"="+mainModule)
		// GOCACHE="$shdir/build-cache" PATH=$goroot/bin:$PATH GOROOT=$goroot DEBUG_PKG=$debug go build -toolexec="$shdir/exce_tool $cmd" "${build_flags[@]}" "$@"
		var buildCmdArgs []string
		if !runDebug {
			buildCmdArgs = []string{cmd}
		} else {
			buildCmdArgs = []string{"build"}
		}

		if toolExecFlag != "" {
			buildCmdArgs = append(buildCmdArgs, toolExecFlag)
		}
		// A fresh core revision already has an isolated build-cache namespace.
		// Forcing -a on its first test run prevents Go from saving the pre-link
		// test-cache key. Later runs then relink every cached test indefinitely.
		// Keep explicit -a and the legacy compiler-change rebuild behavior.
		if flagA || compilerChanged || (coreRevisionChanged && !cmdTest) {
			buildCmdArgs = append(buildCmdArgs, "-a")
		}
		if flagV {
			if !testDebug {
				buildCmdArgs = append(buildCmdArgs, "-v")
			} else {
				runFlagsAfterBuild = append(runFlagsAfterBuild, "-test.v")
			}
		}
		if flagX {
			buildCmdArgs = append(buildCmdArgs, "-x")
		}
		if flagC && !testDebug {
			buildCmdArgs = append(buildCmdArgs, "-c")
		}
		if flagRun != "" {
			if !testDebug {
				buildCmdArgs = append(buildCmdArgs, "-run", flagRun)
			} else {
				runFlagsAfterBuild = append(runFlagsAfterBuild, "-test.run", flagRun)
			}
		}
		if overlayFile != "" {
			buildCmdArgs = append(buildCmdArgs, "-overlay", overlayFile)
		}
		if mod != "" {
			buildCmdArgs = append(buildCmdArgs, "-mod="+mod)
		}
		if modfile != "" {
			buildCmdArgs = append(buildCmdArgs, "-modfile", modfile)
		}
		if tags != "" {
			buildCmdArgs = append(buildCmdArgs, "-tags", tags)
		}
		var hasBuildDebug bool
		for _, f := range gcflags {
			if f == "all=-N -l" || f == "all=-l -N" {
				hasBuildDebug = true
			}
			buildCmdArgs = append(buildCmdArgs, "-gcflags="+f)
		}

		if debugMode {
			if !hasBuildDebug {
				buildCmdArgs = append(buildCmdArgs, "-gcflags=all=-N -l")
			}
			if testDebug {
				buildCmdArgs = append(buildCmdArgs, "-c")
			}
		}
		if debugCompilePkg != "" {
			execCmdEnv = append(execCmdEnv, instrument_gc.XGO_HELPER_DEBUG_PKG+"="+debugCompilePkg)
		}
		if unified {
			execCmdEnv = append(execCmdEnv, exec_tool.XGO_UNIFIEDTEST+"=true")
		}

		if cmdBuild || (cmdTest && flagC) || debugMode {
			// output
			if !debugMode && noBuildOutput {
				discardOut := filepath.Join(sessionTmpDir, "discard.out")
				buildCmdArgs = append(buildCmdArgs, "-o", discardOut)
			} else if output != "" {
				finalBuildOutput = output
				if projectDir != "" {
					// make absolute
					absOutput, err := filepath.Abs(output)
					if err != nil {
						return fmt.Errorf("make output absolute: %w", err)
					}
					finalBuildOutput = absOutput
				}
			} else if debugMode {
				finalBuildOutput = filepath.Join(sessionTmpDir, "debug.bin")
			}
			if finalBuildOutput != "" {
				buildCmdArgs = append(buildCmdArgs, "-o", finalBuildOutput)
			}
		}
		if len(buildFlags) > 0 {
			buildCmdArgs = append(buildCmdArgs, buildFlags...)
		}
		buildCmdArgs = append(buildCmdArgs, build.ExternalLinkerFlags(goVersion)...)
		if len(progFlags) > 0 {
			runFlagsAfterBuild = append(runFlagsAfterBuild, progFlags...)
		}
		if len(remainArgs) > 0 {
			if !runDebug {
				buildCmdArgs = append(buildCmdArgs, remainArgs...)
			} else {
				buildCmdArgs = append(buildCmdArgs, remainArgs[0])
				runFlagsAfterBuild = append(runFlagsAfterBuild, remainArgs[1:]...)
			}
		}

		if cmdTest && len(testArgs) > 0 {
			if !testDebug {
				buildCmdArgs = append(buildCmdArgs, "-args")
				buildCmdArgs = append(buildCmdArgs, testArgs...)
			} else {
				runFlagsAfterBuild = append(runFlagsAfterBuild, testArgs...)
			}
		}
		logCmdExec = func() {
			logDebug("command: %s %s", instrumentGo, __DEBUG_CMD_ARGS(buildCmdArgs))
			if len(runFlagsAfterBuild) > 0 {
				logDebug("prog flags: %v", runFlagsAfterBuild)
			}
		}
		execCmd = exec.Command(instrumentGo, buildCmdArgs...)
	} else {
		execCmdPath := remainArgs[0]
		// is just a name, we check if it inside instrumented GOROOT/bin
		if !strings.Contains(execCmdPath, string(filepath.Separator)) {
			checkCmdPath := filepath.Join(instrumentGoroot, "bin", remainArgs[0])
			fi, statErr := os.Stat(checkCmdPath)
			if statErr == nil && !fi.IsDir() {
				logDebug("replace command %s with: %s", remainArgs[0], checkCmdPath)
				execCmdPath = checkCmdPath
			}
		}
		logCmdExec = func() {
			logDebug("command: %s %s", execCmdPath, __DEBUG_CMD_ARGS(remainArgs[1:]))
		}
		execCmd = exec.Command(execCmdPath, remainArgs[1:]...)
	}
	if !noInstrument {
		execCmdEnv = append(execCmdEnv, "GOCACHE="+buildCacheDir)
		if !cmdExec {
			// exec allows go to call `go build`,`go test` and `go run` in turn
			execCmdEnv = append(execCmdEnv, exec_tool.GO_BYPASS_XGO+"=true")
		}
	}

	if !noInstrument && V1_0_0 {
		execCmdEnv = append(execCmdEnv, "XGO_COMPILER_BIN="+compilerBin)
		execCmdEnv = append(execCmdEnv, exec_tool.XGO_COMPILE_PKG_DATA_DIR+"="+packageDataDir)
		// xgo versions
		execCmdEnv = append(execCmdEnv, "XGO_TOOLCHAIN_VERSION="+CORE_VERSION)
		execCmdEnv = append(execCmdEnv, "XGO_TOOLCHAIN_REVISION="+CORE_REVISION)
		execCmdEnv = append(execCmdEnv, "XGO_TOOLCHAIN_VERSION_NUMBER="+strconv.FormatInt(CORE_NUMBER, 10))

		// IR
		execCmdEnv = append(execCmdEnv, "XGO_DEBUG_DUMP_IR="+dumpIR)
		execCmdEnv = append(execCmdEnv, "XGO_DEBUG_DUMP_IR_FILE="+tmpIRFile)

		// AST
		execCmdEnv = append(execCmdEnv, "XGO_DEBUG_DUMP_AST="+dumpAST)
		execCmdEnv = append(execCmdEnv, "XGO_DEBUG_DUMP_AST_FILE="+tmpASTFile)

		// vscode debug
		var xgoDebugVscode string
		if vscodeDebugFile != "" {
			xgoDebugVscode = vscodeDebugFile + vscodeDebugFileSuffix
		}
		execCmdEnv = append(execCmdEnv, exec_tool.XGO_DEBUG_VSCODE+"="+xgoDebugVscode)

		// debug compile package
		execCmdEnv = append(execCmdEnv, exec_tool.XGO_DEBUG_COMPILE_PKG+"="+debugCompilePkg)
		execCmdEnv = append(execCmdEnv, exec_tool.XGO_DEBUG_COMPILE_LOG_FILE+"="+debugCompileLogFile)

		// stack trace
		if stackTrace != "" {
			execCmdEnv = append(execCmdEnv, exec_tool.XGO_STACK_TRACE+"="+stackTrace)
		}
		if stackTraceDir != "" {
			execCmdEnv = append(execCmdEnv, exec_tool.XGO_STACK_TRACE_DIR+"="+stackTraceDir)
		}
		if enableStackTrace && straceSnapshotMainModuleDefault != "" {
			execCmdEnv = append(execCmdEnv, exec_tool.XGO_STRACE_SNAPSHOT_MAIN_MODULE_DEFAULT+"="+straceSnapshotMainModuleDefault)
		}

		// compiler options (make abs)
		var absOptionsFromFile string
		if optionsFromFile != "" {
			absOptionsFromFile, err = filepath.Abs(optionsFromFile)
			if err != nil {
				return err
			}
		}
		execCmdEnv = append(execCmdEnv, exec_tool.XGO_COMPILER_OPTIONS_FILE+"="+absOptionsFromFile)

		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		execCmdEnv = append(execCmdEnv, exec_tool.XGO_SRC_WD+"="+wd)
	}

	if config.EnabledLogDebug() {
		// filter env
		var logEnv []string
		for _, env := range execCmdEnv {
			if !strings.HasPrefix(env, "GO") && !strings.HasPrefix(env, "XGO") && !strings.HasPrefix(env, "PATH=") {
				continue
			}
			logEnv = append(logEnv, env)
		}
		logDebug("command go env: %v...", logEnv)
	}

	printDir := projectDir
	if printDir == "" {
		printDir = "."
	}
	logDebug("command dir: %v", printDir)

	if projectDir != "" {
		execCmd.Dir = projectDir
	}
	execCmd.Env = execCmdEnv
	execCmd.Stdout = os.Stdout
	execCmd.Stderr = os.Stderr
	logDebug("command executable path: %v", execCmd.Path)
	if logCmdExec != nil {
		logCmdExec()
	}
	// Stop profiling before the child go command runs: --xgo-profile-* only
	// profiles the xgo process itself, and waiting for the child would else
	// inflate the profile duration without recording any xgo CPU.
	if err := profile.Stop(); err != nil {
		return err
	}
	// loading and instrumenting a large project leaves gigabytes of heap
	// that nothing references anymore; hand it back to the OS instead of
	// holding it next to the compilers and tests for the whole command
	runtimedebug.FreeOSMemory()
	stats.startPhase("goExec")
	err = execCmd.Run()
	stats.endPhase("goExec")
	if err != nil {
		return err
	}
	logDebug("command success")

	if debugMode {
		err := netutil.ServePort("localhost", 2345, true, 500*time.Millisecond, func(port int) {
			fmt.Fprintln(os.Stderr, debug_support.FormatDlvPrompt(port))
		}, func(port int) error {
			// dlv exec --api-version=2 --listen=localhost:2345 --accept-multiclient --headless ./debug.bin
			return cmd_support.Debug().Run("dlv", debug_support.FormatDlvArgs(finalBuildOutput, port, runFlagsAfterBuild)...)
		})
		if err != nil {
			return err
		}
	}

	// if dump IR is not nil, output to stdout
	if tmpIRFile != "" {
		// ast file not exists
		err := checkedCopyToStdout(tmpIRFile, "--dump-ir not effective, use -a to trigger recompile or check if you package path matches")
		if err != nil {
			return err
		}
	}
	if tmpASTFile != "" {
		// ast file not exists
		err := checkedCopyToStdout(tmpASTFile, "--dump-ast not effective, use -a to trigger recompile or check if you package path matches")
		if err != nil {
			return err
		}
	}
	if (vscode == "stdout" || strings.HasPrefix(vscode, "stdout?")) && vscodeDebugFile != "" {
		err := copyToStdout(vscodeDebugFile)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("vscode debug not effective, use -a to trigger recompile")
			}
			return err
		}
	}
	return nil
}

func getPathMappings(instrumentGoroot string, projectRoot string) []overlay.PathMapping {
	absProjectRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		panic(err)
	}
	pathMappings := []overlay.PathMapping{
		{
			From: instrumentGoroot,
			To:   "GOROOT",
		},
		{
			From: absProjectRoot,
			To:   "PROJECT",
		},
	}
	gopaths := strings.Split(os.Getenv("GOPATH"), string(filepath.ListSeparator))
	var i int
	for _, gopath := range gopaths {
		if gopath != "" {
			absGopath, absErr := filepath.Abs(gopath)
			if absErr != nil {
				continue
			}
			name := "GOPATH"
			if i > 0 {
				name = fmt.Sprintf("GOPATH_%d", i)
			}
			i++
			pathMappings = append(pathMappings, overlay.PathMapping{
				From: absGopath,
				To:   name,
			})
		}
	}
	return pathMappings
}

func checkedCopyToStdout(file string, msg string) error {
	err := copyToStdout(file)
	if err != nil {
		// ir file not exists
		if errors.Is(err, os.ErrNotExist) {
			return errors.New(msg)
		}
		return err
	}
	return nil
}

func checkGoVersion(goroot string, needCheckVersion bool) (*goinfo.GoVersion, error) {
	// check if we are using expected go version
	goVersionStr, err := goinfo.GetGoVersionOutput(filepath.Join(goroot, "bin", "go"))
	if err != nil {
		return nil, err
	}
	goVersion, err := goinfo.ParseGoVersion(goVersionStr)
	if err != nil {
		return nil, err
	}
	if needCheckVersion {
		minor := goVersion.Minor
		if goVersion.Major != 1 || (minor < 17 || minor > 27) {
			return nil, fmt.Errorf("xgo only support go1.17 ~ go1.27, current: %s", goVersionStr)
		}
	}
	return goVersion, nil
}

// getOrMakeAbsXgoHome returns absolute path to xgo homoe
func getOrMakeAbsXgoHome(xgoHome string) (string, error) {
	dir, err := getOrMakeAbsXgoHomeUnresolved(xgoHome)
	if err != nil {
		return "", err
	}
	return canonicalXgoHome(dir), nil
}

// canonicalXgoHome resolves symlinks in the xgo home path. Several accounts
// (CI runner slots) commonly share one instrumented toolchain through a
// ~/.xgo symlink; without resolving it each account would see the same
// toolchain under a different path string, and that string leaks into the
// compiler's -trimpath rewrite rules and the instrumented stdlib stubs, so
// identical builds produced different objects per account and never shared
// a build cache. A path that does not exist yet is returned unchanged.
func canonicalXgoHome(dir string) string {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return dir
	}
	return resolved
}

func getOrMakeAbsXgoHomeUnresolved(xgoHome string) (string, error) {
	if xgoHome == "" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("get config under home directory: %v", err)
		}
		return filepath.Join(homeDir, ".xgo"), nil
	}

	absHome, err := filepath.Abs(xgoHome)
	if err != nil {
		return "", fmt.Errorf("make abs --xgo-home %s: %w", xgoHome, err)
	}
	absHomeDir := filepath.Dir(absHome)
	if absHomeDir == "." || absHomeDir == "" || absHomeDir == "/" || absHomeDir == absHome {
		return "", fmt.Errorf("invalid --xgo-home: %s", xgoHome)
	}
	_, err = os.Stat(absHomeDir)
	if err != nil {
		return "", fmt.Errorf("not found --xgo-home %s: %w", xgoHome, err)
	}
	return absHome, nil
}

// getStableTmpDir for build caches
func getStableTmpDir() (string, error) {
	if runtime.GOOS != "windows" {
		// the publicly known /tmp dir
		const KNOWN_TMP = "/tmp"
		info, err := os.Stat(KNOWN_TMP)
		if err == nil && info.IsDir() {
			return KNOWN_TMP, nil
		}
	}
	tmpDir := os.TempDir()
	if tmpDir == "" {
		return "", fmt.Errorf("cannot get tmp dir")
	}
	return tmpDir, nil
}

func getNakedGo() string {
	if nakedGoReplacement != "" {
		return nakedGoReplacement
	}
	return "go"
}
func getGoEnvRoot(dir string) (string, error) {
	goroot, err := cmd_support.Dir(dir).Output(getNakedGo(), "env", "GOROOT")
	if err != nil {
		return "", err
	}
	// remove special characters from output
	goroot = strings.ReplaceAll(goroot, "\n", "")
	goroot = strings.ReplaceAll(goroot, "\r", "")
	return goroot, nil
}

var nakedGoReplacement = os.Getenv("XGO_REAL_GO_BINARY")

func checkGoroot(dir string, goroot string) (string, error) {
	if goroot == "" {
		// use env first because dir will affect the actual
		// go version used
		// because with new go toolchain mechanism, even with:
		//    which go -> /Users/xhd2015/installed/go1.21.7/bin/go
		// the actual go still points to go1.22.0
		//    go version ->
		// go tool chain: https://go.dev/doc/toolchain
		// GOTOOLCHAIN=auto
		envGoroot, envErr := getGoEnvRoot(dir)
		if envErr == nil && envGoroot != "" {
			return envGoroot, nil
		}
		goroot = runtime.GOROOT()
		if goroot != "" {
			return goroot, nil
		}

		var errSuffix string
		if envErr != nil {
			var errMsg string
			if e, ok := envErr.(*exec.ExitError); ok {
				errMsg = string(e.Stderr)
			} else {
				errMsg = envErr.Error()
			}
			errSuffix = fmt.Sprintf(": go env GOROOT: %v", errMsg)
		}
		return "", fmt.Errorf("requires GOROOT or --with-goroot%s", errSuffix)
	}
	_, err := os.Stat(goroot)
	if err == nil {
		return goroot, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if filepath.Base(goroot) != goroot {
		return "", err
	}
	// check if inside go-release
	releaseGo := filepath.Join("go-release", goroot)
	releaseStat, statErr := os.Stat(releaseGo)
	if statErr == nil && releaseStat.IsDir() {
		return releaseGo, nil
	}
	if strings.HasPrefix(goroot, "go") {
		fmt.Fprintf(os.Stderr, "WARNING %s does not exist, download it with:\n          go run ./script/download-go %s\n", goroot, goroot)
	}
	return "", err
}

func ensureDirs(binDir string, logDir string, instrumentDir string, packageDataDir string) error {
	err := os.MkdirAll(binDir, 0755)
	if err != nil {
		return fmt.Errorf("create ~/.xgo/bin: %w", err)
	}
	err = os.MkdirAll(logDir, 0755)
	if err != nil {
		return fmt.Errorf("create ~/.xgo/log: %w", err)
	}
	err = os.MkdirAll(instrumentDir, 0755)
	if err != nil {
		return fmt.Errorf("create %s: %w", filepath.Base(instrumentDir), err)
	}
	if V1_0_0 {
		// only needed for older xgo
		err = os.MkdirAll(packageDataDir, 0755)
		if err != nil {
			return fmt.Errorf("create %s: %w", filepath.Base(packageDataDir), err)
		}
	}
	return nil
}

func assertDir(dir string) error {
	fileInfo, err := os.Stat(dir)
	if err != nil {
		return err
		// return fmt.Errorf("stat ~/.xgo/src: %v", err)
	}
	if !fileInfo.IsDir() {
		return fmt.Errorf("not a dir")
	}
	return nil
}

func parseErr(err error) (code int, stderr []byte) {
	if err == nil {
		return 0, nil
	}
	if err, ok := err.(*exec.ExitError); ok {
		return err.ExitCode(), err.Stderr
	}
	return 1, []byte(err.Error())
}

func consumeErrAndExit(err error) {
	code, stderr := parseErr(err)
	if len(stderr) > 0 {
		os.Stderr.Write(stderr)
		os.Stderr.WriteString("\n")
	}
	os.Exit(code)
}

type __DEBUG_CMD_ARGS []string

func (c __DEBUG_CMD_ARGS) String() string {
	list := make([]string, 0, len(c))
	for _, arg := range c {
		if arg == "" {
			list = append(list, `""`)
			continue
		}
		idxSpace := strings.Index(arg, " ")
		if idxSpace < 0 {
			list = append(list, arg)
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			list = append(list, strconv.Quote(arg))
			continue
		}
		idxEq := strings.Index(arg, "=")
		if idxEq < 0 {
			list = append(list, strconv.Quote(arg))
			continue
		}
		list = append(list, arg[:idxEq+1]+strconv.Quote(arg[idxEq+1:]))
	}
	return strings.Join(list, " ")
}

// buildTrimpath reports whether the underlying go command will build with
// -trimpath: either passed on the xgo command line (it is forwarded verbatim)
// or set through GOFLAGS, which the go command honours implicitly.
func buildTrimpath(remainArgs []string, buildFlags []string, goflags string) bool {
	isTrimpath := func(arg string) bool {
		return arg == "-trimpath" || arg == "--trimpath" || arg == "-trimpath=true" || arg == "--trimpath=true"
	}
	for _, arg := range remainArgs {
		if isTrimpath(arg) {
			return true
		}
	}
	for _, arg := range buildFlags {
		if isTrimpath(arg) {
			return true
		}
	}
	for _, arg := range strings.Fields(goflags) {
		if isTrimpath(arg) {
			return true
		}
	}
	return false
}

// XGO_BUILD_CACHE_DIR overrides where xgo keeps the GOCACHE used for
// instrumented builds. By default that cache lives under the temp directory
// so it is cleaned periodically; on CI hosts whose TMPDIR is per job or per
// runner slot this makes every slot rebuild and retest from scratch. Point it
// at a persistent, shared location (for example "$(go env GOCACHE)/xgo") to
// share compiled packages and cached test results across checkouts. Objects
// from the instrumented toolchain never collide with plain go builds because
// Go keys cache entries on the compiler binary's own build ID.
const XGO_BUILD_CACHE_DIR = "XGO_BUILD_CACHE_DIR"

// resolveBuildCacheDir returns the GOCACHE for instrumented builds. The
// override is namespaced so different Go versions or xgo revisions never
// share one cache directory.
func resolveBuildCacheDir(instrumentCacheDir string, override string, namespace string) string {
	if override == "" {
		return filepath.Join(instrumentCacheDir, "build-cache")
	}
	return filepath.Join(override, namespace)
}

// sharedBuildCacheNamespace identifies the instrumented toolchain by content,
// not by location: Go version, xgo version and xgo revision. The default
// per-machine cache is keyed on the instrumented GOROOT's path instead, which
// differs per HOME, and the whole point of XGO_BUILD_CACHE_DIR is to let
// several homes (CI runner slots) that built identical toolchains share one
// cache.
func sharedBuildCacheNamespace(goVersionName string, instrumentSuffix string) string {
	rev := REVISION
	if i := strings.IndexByte(rev, '+'); i >= 0 {
		rev = rev[:i]
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	return buildCacheNamespace(goVersionName, VERSION, rev, getCoreRevision(), instrumentSuffix)
}

func buildCacheNamespace(goVersion, version, revision, coreRevision, suffix string) string {
	// Include the full core identity, including its +N development suffix.
	// A durable override must not reuse pre-instrumentation-change artifacts.
	epoch := sha256.Sum256([]byte(coreRevision))
	return fmt.Sprintf("%s_xgo%s_%s_core%x%s", goVersion, version, revision, epoch[:8], suffix)
}

// Managed readers and in-place writers must use the same lease namespace.
// Unmanaged in-place roots have no wrapper, so coordinate on GOROOT itself.
func instrumentLeaseDir(instrumentDir, goroot string, instrumented, inPlace bool) string {
	if inPlace && !instrumented {
		return goroot
	}
	return instrumentDir
}
