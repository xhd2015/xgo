package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Target struct {
	Name          string
	Module        string
	ModuleDir     string
	ModuleRel     string
	PackageDir    string
	PackageRel    string
	PackageArg    string
	PackageImport string
	Kind          string
	Project       *Project
	Args          []string
	Flags         []string
	Env           []string
	PlainGo       bool
	BuildOnly     bool
	Skip          string
}

var benchmarkFuncRE = regexp.MustCompile(`(?m)^func\s+Benchmark\w*\s*\(`)

func discoverTargets(repoRoot string, explicit []string) ([]Target, error) {
	if len(explicit) > 0 {
		var targets []Target
		for _, arg := range explicit {
			absDir, err := filepath.Abs(arg)
			if err != nil {
				return nil, fmt.Errorf("resolve target %q: %w", arg, err)
			}
			info, err := os.Stat(absDir)
			if err != nil {
				return nil, fmt.Errorf("target %q: %w", arg, err)
			}
			if !info.IsDir() {
				return nil, fmt.Errorf("target %q is not a directory", arg)
			}
			moduleDir, scopeDir, err := resolveModuleForTarget(absDir)
			if err != nil {
				return nil, fmt.Errorf("target %q: %w", arg, err)
			}
			var found []Target
			if scopeDir == moduleDir {
				found, err = scanModule(repoRoot, moduleDir)
			} else {
				found, err = scanPackageDir(repoRoot, moduleDir, scopeDir)
			}
			if err != nil {
				return nil, err
			}
			if len(found) == 0 {
				return nil, fmt.Errorf("no benchmark functions found in %s", arg)
			}
			targets = append(targets, found...)
		}
		return sortTargets(targets), nil
	}

	root := filepath.Join(repoRoot, "runtime", "test")
	var targets []Target
	modules, err := findGoModDirs(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("no benchmark targets found under runtime/test")
		}
		return nil, err
	}
	for _, moduleDir := range modules {
		found, err := scanModule(repoRoot, moduleDir)
		if err != nil {
			return nil, err
		}
		targets = append(targets, found...)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("no benchmark targets found under runtime/test")
	}
	return sortTargets(targets), nil
}

func resolveModuleForTarget(absDir string) (moduleDir string, scopeDir string, err error) {
	if fileExists(filepath.Join(absDir, "go.mod")) {
		return absDir, absDir, nil
	}
	dir := absDir
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", fmt.Errorf("go.mod not found for %s", absDir)
		}
		dir = parent
		if fileExists(filepath.Join(dir, "go.mod")) {
			return dir, absDir, nil
		}
	}
}

func findGoModDirs(root string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "tmp", ".xgo":
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" {
			dirs = append(dirs, filepath.Dir(path))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(dirs)
	return dirs, nil
}

func scanModule(repoRoot string, moduleDir string) ([]Target, error) {
	modulePath, err := readModulePath(moduleDir)
	if err != nil {
		return nil, err
	}
	var targets []Target
	err = filepath.WalkDir(moduleDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path != moduleDir {
			if d.Name() == "go.mod" || fileExists(filepath.Join(path, "go.mod")) {
				return filepath.SkipDir
			}
			switch d.Name() {
			case ".git", "vendor", "tmp", ".xgo", "testdata":
				return filepath.SkipDir
			}
		}
		ok, err := dirHasBenchmark(path)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		t, err := makeTarget(repoRoot, moduleDir, modulePath, path)
		if err != nil {
			return err
		}
		targets = append(targets, t)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return targets, nil
}

func scanPackageDir(repoRoot string, moduleDir string, packageDir string) ([]Target, error) {
	modulePath, err := readModulePath(moduleDir)
	if err != nil {
		return nil, err
	}
	ok, err := dirHasBenchmark(packageDir)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	t, err := makeTarget(repoRoot, moduleDir, modulePath, packageDir)
	if err != nil {
		return nil, err
	}
	return []Target{t}, nil
}

func makeTarget(repoRoot string, moduleDir string, modulePath string, packageDir string) (Target, error) {
	relPkg, err := filepath.Rel(moduleDir, packageDir)
	if err != nil {
		return Target{}, err
	}
	relPkg = filepath.ToSlash(relPkg)
	moduleRel, err := filepath.Rel(repoRoot, moduleDir)
	if err != nil {
		moduleRel = moduleDir
	} else if strings.HasPrefix(moduleRel, "..") {
		moduleRel = moduleDir
	} else {
		moduleRel = filepath.ToSlash(moduleRel)
	}
	packageImport := modulePath
	packageArg := "."
	if relPkg != "." && relPkg != "" {
		packageImport = modulePath + "/" + relPkg
		packageArg = "./" + relPkg
	}
	return Target{
		Module:        modulePath,
		ModuleDir:     moduleDir,
		ModuleRel:     moduleRel,
		PackageDir:    packageDir,
		PackageRel:    relPkg,
		PackageArg:    packageArg,
		PackageImport: packageImport,
		Kind:          "internal",
	}, nil
}

func dirHasBenchmark(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return false, err
		}
		if benchmarkFuncRE.Match(data) {
			return true, nil
		}
	}
	return false, nil
}

func readModulePath(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			path := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			path = strings.Trim(path, `"`)
			if path != "" {
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("module path not found in %s", filepath.Join(dir, "go.mod"))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sortTargets(targets []Target) []Target {
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].ModuleRel != targets[j].ModuleRel {
			return targets[i].ModuleRel < targets[j].ModuleRel
		}
		return targets[i].PackageImport < targets[j].PackageImport
	})
	return targets
}
