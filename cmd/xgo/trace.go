package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xhd2015/xgo/cmd/xgo/asset"
	"github.com/xhd2015/xgo/instrument/constants"
	instrument_embed "github.com/xhd2015/xgo/instrument/embed"
	"github.com/xhd2015/xgo/instrument/overlay"
	"github.com/xhd2015/xgo/support/cmd"
	"github.com/xhd2015/xgo/support/filecopy"
	"github.com/xhd2015/xgo/support/fileutil"
	"github.com/xhd2015/xgo/support/goinfo"
	"github.com/xhd2015/xgo/support/goparse"
)

type importResult struct {
	mod              string
	modfile          string
	runtimeModuleDir string
	// modReplace contains:
	//   /project/go.sum => /project/.xgo/gen/overlay/project/go.sum
	//   /project/vendor/some/pkg/go.mod => /project/.xgo/gen/overlay/project/vendor/some/pkg/go.mod
	// and also a go.sum update:
	//   /project/go.sum => /project/.xgo/gen/overlay/project/go.sum
	modReplace  map[overlay.AbsFile]overlay.AbsFile
	fileReplace map[overlay.AbsFile]overlay.AbsFile

	// traceImportsDeferred: the import of runtime/trace was not added to
	// the packages of the command, instrumentUserCode adds it to the ones
	// it loads, or addBlankImports must still run (with overlayDir)
	traceImportsDeferred bool
	// pristineTrace is the content of the extracted runtime's trace.go,
	// whose instrumented version replaces it on disk: instrumentation reads
	// this instead of resetting the file, which concurrent runs may be
	// compiling
	pristineTraceFile string
	pristineTrace     []byte
	overlayDir        string
}

func getProjectRoot(projectDir string, modRootRel []string) string {
	projectRoot := projectDir
	n := len(modRootRel)
	for i := 0; i < n; i++ {
		projectRoot = filepath.Dir(projectRoot)
	}
	return projectRoot
}

// projectRoot is the directory containing go.mod
func getVendorDir(projectRoot string) (string, error) {
	// not forcing mod
	vendor := filepath.Join(projectRoot, "vendor")
	_, statErr := os.Stat(vendor)
	if statErr != nil {
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
		return "", nil
	}
	return vendor, nil
}

// importRuntimeDepGenOverlay detect if the target package already
// has github.com/xhd2015/xgo/runtime as dependency,
// if not, dynamically modify the go.mod to include that,
// and add a blank import in the main package
// after the dependency is added, the -mod flag will be forced setting to -mod=mod
// even if the original build has -mod=vendor.
// by employing this technique with -modfile=replacedModFile, we can instruct go
// to build with different modules.
// TODO: may apply tags
func importRuntimeDepGenOverlay(test bool, goroot string, goBinary string, goVersion *goinfo.GoVersion, absModFile string, xgoSrc string, projectDir string, projectRoot string, localXgoGenDir string, mainModule string, mod string, forceCopyRuntime bool, forceLoad bool, args []string, deferTraceImports bool) (*importResult, error) {
	if mainModule == "" {
		// only work with module
		return nil, nil
	}
	projectDir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	var vendorDir string
	if mod == "vendor" || mod == "" {
		vendorDir, err = getVendorDir(projectDir)
		if err != nil {
			return nil, err
		}
	}
	if mod == "vendor" && vendorDir == "" {
		return nil, fmt.Errorf("-mod=vendor: vendor dir not found")
	}
	var needLoad bool
	if forceLoad {
		needLoad = true
	} else {
		needLoad, err = checkNeedLoadDep(goroot, goBinary, projectRoot, vendorDir, absModFile)
		if err != nil {
			return nil, err
		}
	}

	// use .xgo/gen/runtime, .xgo/gen/project
	// to hold tmp files
	absGenDir, err := filepath.Abs(localXgoGenDir)
	if err != nil {
		return nil, err
	}
	overlayDir := filepath.Join(absGenDir, "overlay")
	err = os.MkdirAll(overlayDir, 0755)
	if err != nil {
		return nil, err
	}

	modulesDir := filepath.Join(absGenDir, "modules")
	err = os.MkdirAll(modulesDir, 0755)
	if err != nil {
		return nil, err
	}
	// the runtime is extracted per runtime version: xgo always uses the one
	// it embeds, and binaries of different versions can run in the same
	// project (e.g. `go tool xgo` pinned per branch). Sharing a directory
	// left an older xgo with a newer runtime whose links it lacks.
	runtimeNumber, err := embeddedRuntimeNumber()
	if err != nil {
		return nil, err
	}
	suffix := "_" + strconv.Itoa(runtimeNumber)
	if isDevelopment {
		suffix = "_dev"
	}

	res := &importResult{}
	if needLoad {
		runtimeModuleDir := filepath.Join(modulesDir, filepath.Join(strings.Split(constants.RUNTIME_MODULE, "/")...)+suffix)
		logDebug("loading dependency: %s into %s", constants.RUNTIME_MODULE, runtimeModuleDir)
		err := os.MkdirAll(runtimeModuleDir, 0755)
		if err != nil {
			return nil, err
		}

		overlayInfo, err := loadDependency(goroot, goBinary, goVersion, absModFile, xgoSrc, projectRoot, mainModule, vendorDir, overlayDir, runtimeModuleDir, forceCopyRuntime)
		if err != nil {
			return nil, err
		}
		if overlayInfo != nil {
			logDebug("go mod replace: %d", len(overlayInfo.modReplace))
			res.modReplace = overlayInfo.modReplace
			res.mod = overlayInfo.mod
			res.modfile = overlayInfo.modfile
			res.runtimeModuleDir = runtimeModuleDir
			res.pristineTraceFile = overlayInfo.pristineTraceFile
			res.pristineTrace = overlayInfo.pristineTrace
		}
	}

	pkgArgs := getPkgArgs(args)
	var fileReplace map[string]string
	if mainModule != constants.RUNTIME_MODULE {
		// When building xgo/runtime itself, skip blank import injection.
		// The runtime module already compiles all its packages; injecting
		// import _ "runtime/trace" creates a cycle: core → trace → internal/trap → core.
		// See patches/go1.25/issues/RUNTIME_LIB_SELF_REQUIRE.md
		if deferTraceImports {
			// saves listing the packages here: instrumentation loads them
			res.traceImportsDeferred = true
			res.overlayDir = overlayDir
		} else {
			fileReplace, err = addBlankImports(goroot, goBinary, projectDir, pkgArgs, test, overlayDir)
			if err != nil {
				return nil, err
			}
		}
	}

	absFileReplace := make(map[overlay.AbsFile]overlay.AbsFile, len(fileReplace))
	for k, v := range fileReplace {
		absFileReplace[overlay.AbsFile(k)] = overlay.AbsFile(v)
	}
	res.fileReplace = absFileReplace
	logDebug("go file replace: %d", len(fileReplace))

	return res, nil
}

// when listing in vendor mod, only Path and Version is effective
type ListModule struct {
	Path    string
	Main    bool
	Version string
	Dir     string
	GoMod   string
	Error   *ListError
}
type ListError struct {
	Err string
}

func checkNeedLoadDep(goroot string, goBinary string, projectRoot string, vendorDir string, modfile string) (bool, error) {
	effectiveMod := "mod"
	if vendorDir != "" {
		effectiveMod = "vendor"
	}
	// -e: suppress error
	//  if github.com/xhd2015/xgo/runtime does not exists,
	//  err: "module github.com/xhd2015/xgo/runtime: not a known dependency"
	listArgs := []string{"list", "-m", "-json", "-mod=" + effectiveMod, "-e"}
	if modfile != "" {
		listArgs = append(listArgs, "-modfile", modfile)
	}
	listArgs = append(listArgs, constants.RUNTIME_MODULE)

	logDebug("go %v", listArgs)
	// go list -m -json -mod=$effective_mod -modfile $modfile -e github.com/xhd2015/xgo
	output, err := cmd.Dir(projectRoot).Env([]string{
		"GOROOT=" + goroot,
	}).Output(goBinary, listArgs...)
	if err != nil {
		return false, err
	}
	var listModule *ListModule
	dec := json.NewDecoder(strings.NewReader(output))
	if dec.More() {
		err := dec.Decode(&listModule)
		if err != nil {
			return false, err
		}
	}
	if listModule == nil {
		return true, nil
	}
	if listModule.Error != nil {
		logDebug("list err: %s", listModule.Error.Err)
		return true, nil
	}
	if effectiveMod != "vendor" {
		return false, nil
	}
	// check if vendor/${trace}/trace.go exists
	if !isFile(filepath.Join(vendorDir, constants.RUNTIME_TRACE_PKG, "trace.go")) {
		return true, nil
	}
	return false, nil
}

type dependencyInfo struct {
	modReplace map[overlay.AbsFile]overlay.AbsFile
	// the -mod flag
	mod string
	// the -modfile flag
	modfile string // alternative go.mod

	pristineTraceFile string
	pristineTrace     []byte
}

func loadDependency(goroot string, goBinary string, goVersion *goinfo.GoVersion, modfileOption string, xgoSrc string, projectRoot string, mainModule string, vendorDir string, tmpOverlayDir string, tmpRuntime string, forceCopyRuntime bool) (*dependencyInfo, error) {
	var pristineTraceFile string
	var pristineTrace []byte
	if isDevelopment {
		err := filecopy.NewOptions().Ignore(".xgo", "test").CopyReplaceDir(filepath.Join(xgoSrc, "runtime"), tmpRuntime)
		if err != nil {
			return nil, err
		}
	} else {
		var skipFullCopy bool
		if !forceCopyRuntime {
			ok, err := needCopyRuntimeFromXgo(tmpRuntime)
			if err != nil {
				return nil, err
			}
			if !ok {
				skipFullCopy = true
			}
		}

		//  cache copy
		if !skipFullCopy {
			logDebug("extracting runtime from xgo to %s", tmpRuntime)
			err := os.RemoveAll(tmpRuntime)
			if err != nil {
				return nil, err
			}
			err = instrument_embed.CopyDir(asset.RuntimeGenFS, asset.RuntimeGen, tmpRuntime, instrument_embed.CopyOptions{})
			if err != nil {
				return nil, err
			}
			err = os.Rename(filepath.Join(tmpRuntime, "go.mod.txt"), filepath.Join(tmpRuntime, "go.mod"))
			if err != nil {
				return nil, err
			}
		}
		// trace.go is instrumented from its pristine content every time
		content, err := asset.RuntimeGenFS.ReadFile(asset.RuntimeGen + "/trace/trace.go")
		if err != nil {
			return nil, err
		}
		pristineTraceFile, err = filepath.Abs(filepath.Join(tmpRuntime, "trace", "trace.go"))
		if err != nil {
			return nil, err
		}
		pristineTrace = content
	}

	goMod := modfileOption
	if modfileOption == "" {
		goMod = filepath.Join(projectRoot, "go.mod")
	}
	// edit a private copy: other runs in the project may be using the
	// published one, see publishGoMod
	if err := os.MkdirAll(tmpOverlayDir, 0755); err != nil {
		return nil, err
	}
	editDir, err := os.MkdirTemp(tmpOverlayDir, ".tmp-gomod-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(editDir)
	tmpGoMod := filepath.Join(editDir, "go.mod")
	err = filecopy.CopyFileAll(goMod, tmpGoMod)
	if err != nil {
		return nil, err
	}

	// Copy go.sum alongside go.mod so -modfile can find it
	goSum := strings.TrimSuffix(goMod, "go.mod") + "go.sum"
	tmpGoSum := strings.TrimSuffix(tmpGoMod, "go.mod") + "go.sum"
	_ = filecopy.CopyFileAll(goSum, tmpGoSum) // best-effort: go.sum may not exist

	// use -modfile ?
	var modfile string
	var mod string
	goModReplace := make(map[overlay.AbsFile]overlay.AbsFile)
	if vendorDir != "" {
		var hasReplace bool

		// read vendor/modules.txt,
		vendorInfo, err := goinfo.ParseVendor(vendorDir)
		if err != nil {
			return nil, err
		}
		replacedModules := make([]string, 0, len(vendorInfo.VendorList))
		// get all modules, convert all deps to replace
		for _, mod := range vendorInfo.VendorList {
			// modInfo is completely optional
			modInfo := vendorInfo.VendorMeta[mod]
			modPath := mod.Path
			if modInfo.Replacement.Path != "" &&
				!isLocalReplace(modInfo.Replacement.Path) { // !isLocalReplace, see https://github.com/xhd2015/xgo/issues/87#issuecomment-2074722912
				modPath = modInfo.Replacement.Path
			}
			vendorModPath := filepath.Join(vendorDir, modPath)
			vendorModFile := filepath.Join(vendorModPath, "go.mod")
			replaceModFile := fileutil.RebasePath(tmpOverlayDir, vendorModFile)
			// replace goMod => vendor=>

			// NOTE: if replace without require, go will automatically add
			//     version v0.0.0-00010101000000-000000000000
			// https://stackoverflow.com/questions/58012771/go-mod-fails-to-find-version-v0-0-0-00010101000000-000000000000-of-a-dependency
			//
			// to suppress this message, always add require
			version := mod.Version
			if version == "" {
				version = "v0.0.0-00010101000000-000000000000"
			}
			requireCmd := fmt.Sprintf("-require=%s@%s", modPath, version)

			// logDebug("replace %s -> %s", modPath, vendorModPath)
			replacedModules = append(replacedModules,
				requireCmd,
				fmt.Sprintf("-replace=%s=%s", modPath, vendorModPath),
			)
			hasReplace = true
			// create placeholder go.mod for each module
			modGoVersion := modInfo.GoVersion
			if modGoVersion == "" {
				modGoVersion = fmt.Sprintf("%d.%d", goVersion.Major, goVersion.Minor)
			}
			err := createGoModPlaceholder(replaceModFile, modPath, modGoVersion)
			if err != nil {
				return nil, err
			}
			goModReplace[overlay.AbsFile(vendorModFile)] = overlay.AbsFile(replaceModFile)
		}
		logDebug("num replaced modules: %d", len(replacedModules)/2)

		if hasReplace {
			if false {
				// go.sum needs to be synced?
				goSum := filepath.Join(projectRoot, "go.sum")
				tmpGoSum := fileutil.RebasePath(tmpOverlayDir, goSum)
				err := os.MkdirAll(filepath.Dir(tmpGoSum), 0755)
				if err != nil {
					return nil, err
				}
				// write an empty go.sum
				err = os.WriteFile(tmpGoSum, nil, 0755)
				if err != nil {
					return nil, err
				}
				goModReplace[overlay.AbsFile(goSum)] = overlay.AbsFile(tmpGoSum)
			}
			// force use -mod=mod
			mod = "mod" // force use mod after replaced vendor
			modfile = tmpGoMod
			for _, replaceModuleGroup := range splitArgsBatch(replacedModules, 100) {
				// go mod edit -replace go.mod
				editArgs := make([]string, 0, 3+len(replaceModuleGroup))
				editArgs = append(editArgs, "mod", "edit")
				editArgs = append(editArgs, replaceModuleGroup...)
				editArgs = append(editArgs, tmpGoMod)
				err = cmd.Env([]string{
					"GOROOT=" + goroot,
				}).Run(goBinary, editArgs...)
				if err != nil {
					return nil, err
				}
			}

		}
	} else {
		// TODO: why
		modfile = tmpGoMod
	}

	// When building xgo/runtime itself, don't add self-require.
	// require+replace here causes a module to require itself,
	// which Go 1.25 rejects. See patches/go1.25/issues/RUNTIME_LIB_SELF_REQUIRE.md
	if mainModule != constants.RUNTIME_MODULE {
		logDebug("require %s v%s, replaced: %s", constants.RUNTIME_MODULE, VERSION, tmpRuntime)
		modEditArgs := []string{"mod", "edit",
			fmt.Sprintf("-require=%s@v%s", constants.RUNTIME_MODULE, VERSION),
			fmt.Sprintf("-replace=%s=%s", constants.RUNTIME_MODULE, tmpRuntime),
		}
		// In Go 1.26+, 'go mod tidy' is required when using old go directives (e.g. go 1.14)
		// with require/replace. Bump the go directive to the toolchain version to avoid
		// this. Include the patch version: a dependency may declare e.g. go 1.26.0,
		// which is higher than a bare go 1.26, and then go reports
		// "updates to go.mod needed".
		if goDirective := modGoDirective(goVersion); goDirective != "" {
			modEditArgs = append(modEditArgs, "-go="+goDirective)
		}
		modEditArgs = append(modEditArgs, tmpGoMod)
		err = cmd.Env([]string{
			"GOROOT=" + goroot,
		}).Run(goBinary, modEditArgs...)
		if err != nil {
			return nil, err
		}
	}
	publishedGoMod, err := publishGoMod(filepath.Dir(fileutil.RebasePath(tmpOverlayDir, goMod)), tmpGoMod, tmpGoSum)
	if err != nil {
		return nil, err
	}
	if modfile == "" {
		goModReplace[overlay.AbsFile(goMod)] = overlay.AbsFile(publishedGoMod)
	} else if modfile == tmpGoMod {
		modfile = publishedGoMod
	}
	return &dependencyInfo{
		modReplace:        goModReplace,
		mod:               mod,
		modfile:           modfile,
		pristineTraceFile: pristineTraceFile,
		pristineTrace:     pristineTrace,
	}, nil
}

func readRuntimeGenFile(xgoSrc string, path []string) ([]byte, error) {
	if isDevelopment {
		rtPath := filepath.Join(xgoSrc, "runtime", filepath.Join(path...))
		return os.ReadFile(rtPath)
	}
	return asset.RuntimeGenFS.ReadFile(asset.RuntimeGen + "/" + strings.Join(path, "/"))
}

func needCopyRuntimeFromXgo(targetRuntimeDir string) (bool, error) {
	// compare version
	versionFilePath := []string{"core", "version.go"}

	fsVersionFile := filepath.Join(targetRuntimeDir, filepath.Join(versionFilePath...))
	fsVersion, readFsVersionErr := os.ReadFile(fsVersionFile)
	if readFsVersionErr != nil {
		if !os.IsNotExist(readFsVersionErr) {
			return false, readFsVersionErr
		}
		return true, nil
	}
	if len(fsVersion) == 0 {
		return true, nil
	}
	fsConstants, fsErr := goparse.ExtractConstants(fsVersionFile, string(fsVersion))
	if fsErr != nil {
		return true, nil
	}

	fsNumber, ok := fsConstants["NUMBER"]
	if !ok {
		return true, nil
	}
	fsNumberInt, _ := strconv.Atoi(fsNumber)
	if fsNumberInt <= 0 {
		return true, nil
	}
	embedNumberInt, err := embeddedRuntimeNumber()
	if err != nil {
		return false, err
	}
	if fsNumberInt < embedNumberInt {
		logDebug("fs version number: %d < embed version number: %d, need extracting from xgo", fsNumberInt, embedNumberInt)
		return true, nil
	}
	logDebug("fs version number: %d >= embed version number: %d, skip extracting from xgo", fsNumberInt, embedNumberInt)
	return false, nil
}

// system may have limit on single go command
func splitArgsBatch(args []string, limit int) [][]string {
	if len(args) <= limit {
		return [][]string{args}
	}
	n := len(args) / limit
	remain := len(args) - n*limit
	bcap := n
	if remain > 0 {
		bcap++
	}
	groups := make([][]string, bcap)
	off := 0
	for i := 0; i < n; i++ {
		group := make([]string, limit)
		for j := 0; j < limit; j++ {
			group[j] = args[off]
			off++
		}
		groups[i] = group
	}
	if remain > 0 {
		group := make([]string, remain)
		for i := 0; i < remain; i++ {
			group[i] = args[off]
			off++
		}
		groups[bcap-1] = group
	}
	return groups
}

func isLocalReplace(modPath string) bool {
	// ./ or ../
	if modPath == "." || modPath == ".." {
		return true
	}
	if strings.HasPrefix(modPath, "./") {
		return true
	}
	if strings.HasPrefix(modPath, "../") {
		return true
	}
	return false
}

func addBlankImports(goroot string, goBinary string, projectDir string, pkgArgs []string, test bool, tmpProjectDir string) (replace map[string]string, err error) {
	// list files, add init
	// NOTE: go build tag applies,
	// ignored files will be placed to IgnoredGoFiles

	// meanings:
	//   TestGoFiles       []string   // _test.go files in package
	//   XTestGoFiles      []string   // _test.go files outside package
	// XTestGoFiles are files with another package name, such as api_test for api
	listArgs := []string{"list", "-json"}
	listArgs = append(listArgs, pkgArgs...)
	output, err := cmd.Dir(projectDir).Env([]string{
		"GOROOT=" + goroot,
	}).Output(goBinary, listArgs...)
	if err != nil {
		return nil, err
	}
	var pkgs []*GoListPkg
	dec := json.NewDecoder(strings.NewReader(output))
	for dec.More() {
		var pkg *GoListPkg
		err := dec.Decode(&pkg)
		if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, pkg)
	}

	replace = make(map[string]string)
	for _, pkg := range pkgs {
		if pkg.Standard {
			// skip std packages
			continue
		}
		type pkgInfo struct {
			imports        []string
			files          []string
			addForAllFiles bool
		}
		var pkgInfos []pkgInfo

		// no matter test or not,adding to the
		// original package is always fine.
		// it is a catch-all workaround
		// when there is no source files, then we add to all tests
		// the fact is: go allows duplicate blank imports

		var hasGoFiles bool
		if len(pkg.GoFiles) > 0 {
			hasGoFiles = true
			pkgInfos = append(pkgInfos, pkgInfo{pkg.Imports, pkg.GoFiles, false})
		}
		if !hasGoFiles {
			// previous we check mayHaveCover: https://github.com/xhd2015/xgo/issues/285
			// now fixed: https://github.com/xhd2015/xgo/issues/300
			pkgInfos = append(pkgInfos, pkgInfo{nil, pkg.TestGoFiles, true})
			pkgInfos = append(pkgInfos, pkgInfo{nil, pkg.XTestGoFiles, true})
		}
		for _, p := range pkgInfos {
			mapping, err := addBlankImportForPackage(pkg.Dir, tmpProjectDir, p.imports, p.files, p.addForAllFiles)
			if err != nil {
				return nil, err
			}
			for srcFile, dstFile := range mapping {
				replace[srcFile] = dstFile
			}
		}
	}
	return replace, nil
}
func addBlankImportForPackage(srcDir string, dstDir string, imports []string, files []string, allFile bool) (map[string]string, error) {
	if len(files) == 0 {
		// no files
		return nil, nil
	}
	if !allFile {
		// check if already has trace
		for _, imp := range imports {
			if imp == constants.RUNTIME_TRACE_PKG {
				return nil, nil
			}
		}
		// take the first one
		files = files[0:1]
	}

	mapping := make(map[string]string, len(files))
	for _, file := range files {
		srcFile := filepath.Join(srcDir, file)
		rebased := fileutil.RebasePath(dstDir, srcFile)
		// add blank import
		// NOTE: go allows duplicate blank imports
		content, err := os.ReadFile(srcFile)
		if err != nil {
			return nil, err
		}
		newContent, ok := addBlankImport(string(content))
		if !ok {
			return nil, nil
		}
		// by content: concurrent runs may read it, see overlay.MakeGoOverlay
		dstFile, err := overlay.WriteContentFile(filepath.Dir(rebased), filepath.Base(rebased), []byte(newContent))
		if err != nil {
			return nil, err
		}
		mapping[srcFile] = dstFile
	}
	return mapping, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isDir(path string) bool {
	stat, err := os.Stat(path)
	if err != nil {
		return false
	}
	return stat.IsDir()
}

func isFile(path string) bool {
	stat, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !stat.IsDir()
}

// see go-release/go1.22.2/src/cmd/go/internal/list/list.go
type GoListPkg struct {
	Dir        string // real dir
	ImportPath string
	Root       string // project root
	Standard   bool

	GoFiles      []string // .go source files (excluding CgoFiles, TestGoFiles, XTestGoFiles)
	TestGoFiles  []string
	XTestGoFiles []string // _test.go files outside package

	// Dependency information
	Deps         []string // all (recursively) imported dependencies
	Imports      []string // import paths used by this package
	TestImports  []string // imports from TestGoFiles
	XTestImports []string // imports from XTestGoFiles

}

func addBlankImport(content string) (string, bool) {
	var base int
	idx := strings.Index(content, "package ")
	if idx < 0 {
		return "", false
	}
	base += idx
	subContent := content[idx:]
	rIdx := strings.Index(subContent, "\r")
	if rIdx > 0 {
		base += rIdx
		subContent = subContent[rIdx+1:]
	}
	nIdx := strings.Index(subContent, "\n")
	if nIdx < 0 {
		q := fmt.Sprintf(";import _ %q", constants.RUNTIME_TRACE_PKG)
		return content + q, true
	}
	base += nIdx
	sep := ";"
	if base > 0 && content[base-1] == ';' {
		sep = ""
	}
	q := fmt.Sprintf("%simport _ %q", sep, constants.RUNTIME_TRACE_PKG)
	return content[:base] + q + content[base:], true
}

// applyBlankImportThroughOverlay injects import _ "…/runtime/trace" into the
// effective content of each prep source. Content is read via overlayFS so a
// prior caller -overlay file redirect is honored: the blank import is applied
// to the replacement body instead of overwriting it with a copy of the original.
//
// When overlay read fails, falls back to the prep-generated file (OverrideFile).
func applyBlankImportThroughOverlay(overlayFS overlay.Overlay, fileReplace map[overlay.AbsFile]overlay.AbsFile) error {
	if len(fileReplace) == 0 {
		return nil
	}
	for src, prepTarget := range fileReplace {
		_, content, err := overlayFS.Read(src)
		if err != nil {
			if prepTarget == "" {
				return fmt.Errorf("read source for blank import %s: %w", src, err)
			}
			// Prep already wrote an injected copy of the original; use it as a
			// file redirect when the effective source is not readable.
			overlayFS.OverrideFile(src, prepTarget)
			continue
		}
		if strings.Contains(content, constants.RUNTIME_TRACE_PKG) {
			// Replacement or original already pulls in the trace package.
			continue
		}
		newContent, ok := addBlankImport(content)
		if !ok {
			continue
		}
		overlayFS.OverrideContent(src, newContent)
	}
	return nil
}

func createGoModPlaceholder(file string, modPath string, goVersion string) error {
	dir := filepath.Dir(file)
	err := os.MkdirAll(dir, 0755)
	if err != nil {
		return err
	}
	content := fmt.Sprintf("module %s\ngo %s\n", modPath, goVersion)
	err = overlay.WriteFileIfChanged(file, []byte(content))
	if err != nil {
		return err
	}
	return nil
}

// modGoDirective returns the value for `go mod edit -go=`, or "" when the
// existing go directive does not need to be bumped. The patch version is
// included because a dependency may declare e.g. `go 1.26.0`, which is higher
// than a bare `go 1.26` and makes go report "updates to go.mod needed".
func modGoDirective(goVersion *goinfo.GoVersion) string {
	if goVersion.Minor < 26 {
		return ""
	}
	// A prerelease or development toolchain (e.g. go1.27rc2, go1.28-devel)
	// sorts below the corresponding release version (1.27.0, 1.28.0), so
	// writing the patch version would make go reject its own go.mod.
	if goVersion.Development || goVersion.Prerelease {
		return fmt.Sprintf("%d.%d", goVersion.Major, goVersion.Minor)
	}
	return fmt.Sprintf("%d.%d.%d", goVersion.Major, goVersion.Minor, goVersion.Patch)
}

// embeddedRuntimeNumber returns the NUMBER of the runtime xgo embeds.
func embeddedRuntimeNumber() (int, error) {
	// you need to run `go run ./script/generate` to sync runtime and cmd/xgo/runtime_gen
	embedPath := concatEmbedPath(asset.RuntimeGen, joinEmbedPath([]string{"core", "version.go"}))
	embedVersion, err := asset.RuntimeGenFS.ReadFile(embedPath)
	if err != nil {
		return 0, err
	}
	embedConstants, err := goparse.ExtractConstants(embedPath, string(embedVersion))
	if err != nil {
		return 0, err
	}
	number, err := strconv.Atoi(embedConstants["NUMBER"])
	if err != nil || number <= 0 {
		return 0, fmt.Errorf("invalid NUMBER in embedded %s: %q", embedPath, embedConstants["NUMBER"])
	}
	return number, nil
}

// publishGoMod copies the edited go.mod, and its go.sum, into a directory
// under dir named after their contents and returns the new go.mod: the go
// command of a run reads them (and may add to go.sum) while other runs in
// the project prepare theirs.
func publishGoMod(dir string, goMod string, goSum string) (string, error) {
	files := make(map[string][]byte, 2)
	content, err := os.ReadFile(goMod)
	if err != nil {
		return "", err
	}
	files["go.mod"] = content
	if content, err := os.ReadFile(goSum); err == nil {
		files["go.sum"] = content
	}
	contentDir, err := overlay.WriteContentFiles(dir, files)
	if err != nil {
		return "", err
	}
	return filepath.Join(contentDir, "go.mod"), nil
}
