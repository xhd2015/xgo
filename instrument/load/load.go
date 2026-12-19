package load

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/xhd2015/xgo/instrument/config"
	"github.com/xhd2015/xgo/instrument/overlay"
	"github.com/xhd2015/xgo/support/goinfo"
)

type LoadOptions struct {
	Dir         string
	Overlay     overlay.Overlay
	Mod         string
	IncludeTest bool
	ModFile     string // -modfile flag
	Deps        bool   // -deps flag

	// OverlayFile is passed to `go list -overlay=` during package discovery.
	// Overlay (in-memory) is used only when reading/parsing file contents.
	// Callers that rely on go.mod replacements visible only through an overlay
	// (e.g. doctest vendor-gomod bridges) must set OverlayFile or discovery
	// returns Incomplete packages with empty GoFiles.
	OverlayFile string

	// ParseFilter selects which packages discovered by `go list` should have
	// their files read and parsed eagerly. Nil parses every package
	// (backward-compatible default). Packages not selected remain in the
	// result with metadata only (Parsed=false, Files=nil) and can be
	// materialized later with ParsePackages.
	ParseFilter func(pkg *goinfo.Package) bool

	// max file size to parse
	// if file size is larger than this
	// see https://github.com/xhd2015/xgo/issues/303
	// for more background
	MaxFileSize int64

	Goroot string

	FilterErrorFile bool

	Fset *token.FileSet
}

type Package struct {
	GoPackage *goinfo.Package
	Files     []*File
	Parsed    bool
}

type File struct {
	AbsPath string
	Name    string
	Content []byte
	Error   error
	Syntax  *ast.File
}

type Packages struct {
	Fset     *token.FileSet
	Packages []*Package
}

func LoadPackages(args []string, opts LoadOptions) (*Packages, error) {
	dir := opts.Dir
	deps := opts.Deps
	mod := opts.Mod
	modFile := opts.ModFile
	goroot := opts.Goroot
	fset := opts.Fset

	pkgs, err := goinfo.ListPackages(args, goinfo.LoadPackageOptions{
		Dir:         dir,
		Mod:         mod,
		ModFile:     modFile,
		Goroot:      goroot,
		Deps:        deps,
		Test:        false, // NOTE: don't set it
		OverlayFile: opts.OverlayFile,
	})
	if err != nil {
		return nil, err
	}

	if fset == nil {
		fset = token.NewFileSet()
	}
	opts.Fset = fset
	loadPkgs := make([]*Package, len(pkgs))
	for i, pkg := range pkgs {
		loadPkgs[i] = &Package{
			GoPackage: pkg,
		}
	}

	begin := time.Now()

	selected := loadPkgs
	if opts.ParseFilter != nil {
		selected = make([]*Package, 0, len(loadPkgs))
		for _, pkg := range loadPkgs {
			if opts.ParseFilter(pkg.GoPackage) {
				selected = append(selected, pkg)
			}
		}
		if config.EnabledLogDebug() {
			config.LogDebug("LoadPackages: selected %d of %d packages for parsing", len(selected), len(loadPkgs))
		}
	}
	numFiles, numErrFiles := ParsePackages(selected, opts)

	// serial loading:
	// - LoadPackages: loaded 173 packages, parsed 1636 files, cost 1.054140333s
	// - LoadPackages: loaded 2250 packages, parsed 14565 files, cost 4.262132333s
	// parallel loading:
	// - LoadPackages: loaded 2487 packages, parsed 11973 files, 6 files error, cost 709.993875ms
	if config.EnabledLogDebug() {
		config.LogDebug("LoadPackages: loaded %d packages, parsed %d files, %d files error, cost %v", len(loadPkgs), numFiles, numErrFiles, time.Since(begin))
	}

	return &Packages{
		Fset:     fset,
		Packages: loadPkgs,
	}, nil
}

// ParsePackages reads and parses the files of the given packages whose
// metadata was already discovered (or that were not parsed yet). It reuses
// opts.Overlay/Fset/MaxFileSize/FilterErrorFile and does not run `go list`.
// Packages with Parsed already true are skipped.
func ParsePackages(loadPkgs []*Package, opts LoadOptions) (numFiles int, numErrFiles int) {
	if len(loadPkgs) == 0 {
		return 0, 0
	}
	var targets []*Package
	for _, pkg := range loadPkgs {
		if !pkg.Parsed {
			targets = append(targets, pkg)
		}
	}
	if len(targets) == 0 {
		return 0, 0
	}

	overlayFS := opts.Overlay
	fset := opts.Fset
	if fset == nil {
		fset = token.NewFileSet()
	}
	maxFileSize := opts.MaxFileSize
	filterErrorFile := opts.FilterErrorFile

	// Build the file lists first so small (typically lazily materialized)
	// package sets do not pay for a full reader/parser worker pool.
	type pkgFileList struct {
		files []*File
	}
	var fileLists []pkgFileList
	var totalFiles int
	for _, pkg := range targets {
		var files []string
		for _, file := range pkg.GoPackage.GoFiles {
			if !strings.HasSuffix(file, ".go") {
				continue
			}
			files = append(files, file)
		}
		if opts.IncludeTest {
			for _, file := range pkg.GoPackage.TestGoFiles {
				if !strings.HasSuffix(file, ".go") {
					continue
				}
				files = append(files, file)
			}
			for _, file := range pkg.GoPackage.XTestGoFiles {
				if !strings.HasSuffix(file, ".go") {
					continue
				}
				files = append(files, file)
			}
		}
		if len(files) == 0 {
			continue
		}
		pkgFiles := make([]*File, len(files))
		for i, file := range files {
			pkgFiles[i] = &File{
				AbsPath: filepath.Join(pkg.GoPackage.Dir, file),
				Name:    file,
			}
		}
		pkg.Files = pkgFiles
		fileLists = append(fileLists, pkgFileList{files: pkgFiles})
		totalFiles += len(pkgFiles)
	}

	if totalFiles > 0 {
		if totalFiles <= 8 {
			// Sequential path for a small number of files: avoids spawning a
			// worker pool per lazily materialized dependency package.
			for _, fl := range fileLists {
				for _, f := range fl.files {
					content, err := readFile(overlayFS, f.AbsPath, maxFileSize)
					if err != nil {
						f.Error = err
						continue
					}
					f.Content = content
					syntax, err := parseFile(fset, f.AbsPath, f.Content)
					f.Error = err
					f.Syntax = syntax
				}
			}
		} else {
			var wg sync.WaitGroup
			done := make(chan struct{})

			// credit to https://github.com/golang/tools/blob/4ec26d68b3c042c274fa5dcc633cb014846e2dd9/go/packages/packages.go#L1332
			// see https://github.com/xhd2015/xgo/issues/336
			ioLimit := 20
			if totalFiles < ioLimit {
				ioLimit = totalFiles
			}
			cpuLimit := runtime.GOMAXPROCS(0)
			if cpuLimit < 1 {
				cpuLimit = 1
			}
			if totalFiles < cpuLimit {
				cpuLimit = totalFiles
			}

			readChan := make(chan *File, ioLimit)
			parseChan := make(chan *File, cpuLimit)

			// parallelize readers and parsers
			for i := 0; i < ioLimit; i++ {
				go func() {
					for {
						select {
						case f := <-readChan:
							content, err := readFile(overlayFS, f.AbsPath, maxFileSize)
							if err != nil {
								// mark the file done
								wg.Done()
								f.Error = err
								continue
							}
							f.Content = content
							parseChan <- f
						case <-done:
							return
						}
					}
				}()
			}

			// Parsing is CPU intensive
			for i := 0; i < cpuLimit; i++ {
				go func() {
					for {
						select {
						case f := <-parseChan:
							syntax, err := parseFile(fset, f.AbsPath, f.Content)

							f.Error = err
							f.Syntax = syntax

							// mark the file done
							// see https://github.com/xhd2015/xgo/issues/344
							wg.Done()
						case <-done:
							return
						}
					}
				}()
			}

			for _, fl := range fileLists {
				for _, f := range fl.files {
					wg.Add(1)
					readChan <- f
				}
			}
			wg.Wait()
			close(done)
		}
	}

	// filter error files
	for _, pkg := range targets {
		n := len(pkg.Files)
		j := 0
		for i := 0; i < n; i++ {
			file := pkg.Files[i]
			if filterErrorFile && file.Error != nil {
				continue
			}
			pkg.Files[j] = file
			j++
		}
		pkg.Files = pkg.Files[:j]
		pkg.Parsed = true

		numFiles += n
		numErrFiles += n - j
	}
	return numFiles, numErrFiles
}

func readFile(overlayFS overlay.Overlay, absFilePath string, maxFileSize int64) ([]byte, error) {
	if maxFileSize > 0 {
		size, err := overlayFS.Size(overlay.AbsFile(absFilePath))
		if err != nil {
			return nil, err
		}
		if size > maxFileSize {
			return nil, fmt.Errorf("file size %d large than %d", size, maxFileSize)
		}
	}
	_, content, err := overlayFS.ReadBytes(overlay.AbsFile(absFilePath))
	// Normalize CRLF to LF: git core.autocrlf on Windows injects \r
	// into all files including raw string literals inside backticks.
	// The Go scanner strips \r from BasicLit.Value but token.FileSet
	// byte offsets include them, causing BasicLit.End() and thus
	// GenDecl.End() to be short by the \r count. Normalizing before
	// parsing eliminates this discrepancy entirely.
	content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	return content, err
}

func parseFile(fset *token.FileSet, absFilePath string, content []byte) (*ast.File, error) {
	// xgo resolves identifiers and scopes itself (instrument/resolve); the
	// parser's deprecated object resolution is unused and costs significant
	// CPU and ast.Scope/ast.Object allocations on every parsed file.
	return parser.ParseFile(fset, string(absFilePath), content, parser.ParseComments|parser.SkipObjectResolution)
}

func (c *Packages) Filter(f func(pkg *Package) bool) *Packages {
	var filtered []*Package
	for _, pkg := range c.Packages {
		if f(pkg) {
			filtered = append(filtered, pkg)
		}
	}
	return &Packages{
		Fset:     c.Fset,
		Packages: filtered,
	}
}

func readAndParseFile(fset *token.FileSet, absFilePath string, overlayFS overlay.Overlay) *File {
	f := &File{
		AbsPath: absFilePath,
		Name:    filepath.Base(absFilePath),
	}

	_, content, err := overlayFS.ReadBytes(overlay.AbsFile(absFilePath))
	if err != nil {
		f.Error = err
		return f
	}
	f.Content = content

	file, err := parser.ParseFile(fset, string(absFilePath), content, parser.ParseComments)
	if err != nil {
		f.Error = err
		return f
	}

	f.Syntax = file
	return f
}
