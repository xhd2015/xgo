package edit

import (
	"github.com/xhd2015/xgo/instrument/config"
	"github.com/xhd2015/xgo/instrument/load"
)

func (c *Packages) LoadPackage(pkgPath string) (*Package, bool, error) {
	pkg, ok := c.PackageByPath[pkgPath]
	if ok {
		if !pkg.Parsed {
			// Initial loading created a metadata-only placeholder; parse its
			// files now without running `go list` again.
			config.LogDebug("materialize package: %s", pkgPath)
			if err := c.MaterializePackage(pkg); err != nil {
				return nil, false, err
			}
			return pkg, false, nil
		}
		return pkg, true, nil
	}

	// usually triggered by test-only imports
	config.LogDebug("trigger load package: %s", pkgPath)
	opts := c.LoadOptions
	opts.Deps = false
	opts.ParseFilter = nil
	pkgs, err := load.LoadPackages([]string{pkgPath}, opts)
	if err != nil {
		return nil, false, err
	}
	c.Add(pkgs)
	return c.PackageByPath[pkgPath], false, nil
}

// MaterializePackage parses a metadata-only package from its already
// discovered GoPackage metadata, without running `go list`.
func (c *Packages) MaterializePackage(pkg *Package) error {
	if pkg == nil || pkg.Parsed {
		return nil
	}
	opts := c.LoadOptions
	opts.Deps = false
	opts.ParseFilter = nil
	opts.IncludeTest = false
	load.ParsePackages([]*load.Package{pkg.LoadPackage}, opts)
	c.populatePackage(pkg)
	return nil
}

// MaterializePackages parses a batch of metadata-only packages concurrently.
func (c *Packages) MaterializePackages(pkgs []*Package) error {
	var loadPkgs []*load.Package
	var editPkgs []*Package
	for _, pkg := range pkgs {
		if pkg == nil || pkg.Parsed {
			continue
		}
		loadPkgs = append(loadPkgs, pkg.LoadPackage)
		editPkgs = append(editPkgs, pkg)
	}
	if len(loadPkgs) == 0 {
		return nil
	}
	opts := c.LoadOptions
	opts.Deps = false
	opts.ParseFilter = nil
	opts.IncludeTest = false
	load.ParsePackages(loadPkgs, opts)
	for _, pkg := range editPkgs {
		c.populatePackage(pkg)
	}
	return nil
}

func (c *Packages) LoadPackages(pkgPaths []string) error {
	var missing []string
	for _, pkgPath := range pkgPaths {
		pkg, ok := c.PackageByPath[pkgPath]
		if !ok || !pkg.Parsed {
			missing = append(missing, pkgPath)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	opts := c.LoadOptions
	opts.Deps = false
	opts.ParseFilter = nil
	missingPkgs, err := load.LoadPackages(missing, opts)
	if err != nil {
		return err
	}
	c.Add(missingPkgs)
	return nil
}

func InitPkgFlag(pkg *Package) {
	isXgo, allow := config.CheckInstrument(pkg.LoadPackage.GoPackage.ImportPath)
	if isXgo {
		pkg.Xgo = true
	}
	if allow {
		pkg.AllowInstrument = true
	}
}
