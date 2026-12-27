package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed projects.json
var embeddedProjectsJSON []byte

type Project struct {
	Name   string   `json:"name"`
	Repo   string   `json:"repo"`
	Ref    string   `json:"ref"`
	Args   []string `json:"args,omitempty"`
	Flags  []string `json:"flags,omitempty"`
	Source string   `json:"source,omitempty"`
}

func parseProjectCatalog(data []byte) ([]Project, error) {
	var projects []Project
	if err := json.Unmarshal(data, &projects); err != nil {
		return nil, fmt.Errorf("parse projects catalog: %w", err)
	}
	if len(projects) == 0 {
		return nil, fmt.Errorf("projects catalog is empty")
	}
	seen := make(map[string]bool, len(projects))
	for i := range projects {
		p := &projects[i]
		p.Name = strings.TrimSpace(p.Name)
		p.Repo = strings.TrimSpace(p.Repo)
		p.Ref = strings.TrimSpace(p.Ref)
		if p.Name == "" {
			return nil, fmt.Errorf("projects catalog entry %d: empty name", i)
		}
		if p.Repo == "" {
			return nil, fmt.Errorf("projects catalog entry %q: empty repo", p.Name)
		}
		if p.Ref == "" {
			return nil, fmt.Errorf("projects catalog entry %q: empty ref", p.Name)
		}
		if seen[p.Name] {
			return nil, fmt.Errorf("projects catalog: duplicate project %q", p.Name)
		}
		seen[p.Name] = true
		if len(p.Args) == 0 {
			p.Args = []string{"./..."}
		}
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	return projects, nil
}

func loadProjectCatalog() ([]Project, error) {
	return parseProjectCatalog(embeddedProjectsJSON)
}

func availableProjectNames(catalog []Project) string {
	names := make([]string, 0, len(catalog))
	for _, p := range catalog {
		names = append(names, p.Name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func selectProjects(catalog []Project, requested []string, warnf func(format string, args ...interface{})) ([]Project, error) {
	byName := make(map[string]Project, len(catalog))
	for _, p := range catalog {
		byName[p.Name] = p
	}
	var selected []Project
	seen := make(map[string]bool, len(requested))
	for _, raw := range requested {
		name := strings.TrimSpace(raw)
		if name == "" {
			return nil, fmt.Errorf("--project: requires a non-empty project name")
		}
		p, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("unknown project %q; available: %s", name, availableProjectNames(catalog))
		}
		if seen[name] {
			if warnf != nil {
				warnf("project %q specified more than once, using first occurrence", name)
			}
			continue
		}
		seen[name] = true
		selected = append(selected, p)
	}
	return selected, nil
}

func projectTargets(projects []Project) []Target {
	targets := make([]Target, 0, len(projects))
	for i := range projects {
		p := projects[i]
		displayArg := strings.Join(p.Args, " ")
		targets = append(targets, Target{
			Name:          p.Name,
			Module:        p.Name,
			ModuleDir:     "",
			ModuleRel:     "projects/" + p.Name,
			PackageDir:    "",
			PackageRel:    ".",
			PackageArg:    displayArg,
			PackageImport: displayArg,
			Kind:          "project",
			Project:       &p,
		})
	}
	return targets
}

func resolveTargetsWithProjects(repoRoot string, opts *cliOptions, warnf func(format string, args ...interface{})) ([]Target, error) {
	var targets []Target
	if len(opts.projects) > 0 {
		catalog, err := loadProjectCatalog()
		if err != nil {
			return nil, err
		}
		selected, err := selectProjects(catalog, opts.projects, warnf)
		if err != nil {
			return nil, err
		}
		targets = append(targets, projectTargets(selected)...)
	}
	if len(opts.targets) > 0 {
		internal, err := discoverTargets(repoRoot, opts.targets)
		if err != nil {
			return nil, err
		}
		targets = append(targets, internal...)
	} else if len(opts.projects) == 0 && !opts.runtimeTests && len(opts.privateProjectDirs) == 0 {
		internal, err := discoverTargets(repoRoot, nil)
		if err != nil {
			return nil, err
		}
		targets = append(targets, internal...)
	}
	if opts.runtimeTests {
		modules, err := runtimeTestTargets(repoRoot, opts.runtimeTestFilter, warnf)
		if err != nil {
			return nil, err
		}
		targets = append(targets, modules...)
	}
	if len(opts.privateProjectDirs) > 0 {
		privateTargets, err := resolvePrivateTargets(repoRoot, opts, warnf)
		if err != nil {
			return nil, err
		}
		targets = append(targets, privateTargets...)
	}
	return targets, nil
}

func projectCacheDir(tmpRoot string, p Project) string {
	return filepath.Join(tmpRoot, "projects", p.Name, p.Ref)
}

func projectWorktreeDir(tmpRoot string, label string, p Project) string {
	return filepath.Join(tmpRoot, "runs", label, "projects", p.Name, "src")
}

func ensureProjectCache(tmpRoot string, p Project) (string, error) {
	cacheDir := projectCacheDir(tmpRoot, p)
	if info, err := os.Stat(cacheDir); err == nil && info.IsDir() {
		if head, revErr := runGit(cacheDir, "rev-parse", "HEAD"); revErr == nil && head == p.Ref {
			return cacheDir, nil
		}
		if _, fetchErr := runGit(cacheDir, "fetch", "--depth", "1", "origin", p.Ref); fetchErr == nil {
			if _, chkErr := runGit(cacheDir, "checkout", "--detach", "--force", p.Ref); chkErr == nil {
				if head, revErr := runGit(cacheDir, "rev-parse", "HEAD"); revErr == nil && head == p.Ref {
					return cacheDir, nil
				}
			}
		}
		_ = os.RemoveAll(cacheDir)
	}
	if err := os.MkdirAll(filepath.Dir(cacheDir), 0755); err != nil {
		return "", err
	}
	if _, err := runGit(tmpRoot, "clone", "--no-checkout", "--depth", "1", p.Repo, cacheDir); err != nil {
		return "", fmt.Errorf("clone %s: %w", p.Repo, err)
	}
	if _, err := runGit(cacheDir, "rev-parse", "--verify", p.Ref+"^{commit}"); err != nil {
		if _, fetchErr := runGit(cacheDir, "fetch", "--depth", "1", "origin", p.Ref); fetchErr != nil {
			_ = os.RemoveAll(cacheDir)
			return "", fmt.Errorf("fetch %s at %s: %w", p.Repo, p.Ref, fetchErr)
		}
	}
	if _, err := runGit(cacheDir, "checkout", "--detach", "--force", p.Ref); err != nil {
		_ = os.RemoveAll(cacheDir)
		return "", fmt.Errorf("checkout %s at %s: %w", p.Repo, p.Ref, err)
	}
	head, err := runGit(cacheDir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if head != p.Ref {
		return "", fmt.Errorf("project cache %s HEAD = %s, want %s", p.Name, head, p.Ref)
	}
	return cacheDir, nil
}

func ensureProjectWorktree(tmpRoot string, label string, p Project) (string, error) {
	cacheDir, err := ensureProjectCache(tmpRoot, p)
	if err != nil {
		return "", err
	}
	worktreeDir := projectWorktreeDir(tmpRoot, label, p)
	if info, err := os.Stat(worktreeDir); err == nil && info.IsDir() {
		// Recreate per run to avoid stale .xgo/gen and modified files.
		_, _ = runGit(cacheDir, "worktree", "remove", "--force", worktreeDir)
		_, _ = runGit(cacheDir, "worktree", "prune")
		_ = os.RemoveAll(worktreeDir)
	}
	if err := os.MkdirAll(filepath.Dir(worktreeDir), 0755); err != nil {
		return "", err
	}
	if _, err := runGit(cacheDir, "worktree", "add", "--detach", worktreeDir, p.Ref); err != nil {
		_, _ = runGit(cacheDir, "worktree", "prune")
		return "", fmt.Errorf("create worktree for project %s: %w", p.Name, err)
	}
	head, err := runGit(worktreeDir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if head != p.Ref {
		return "", fmt.Errorf("project worktree %s HEAD = %s, want %s", p.Name, head, p.Ref)
	}
	return worktreeDir, nil
}

func projectTestArgs(xgoStatsPath string, projectDir string, p Project) []string {
	args := []string{"test"}
	if xgoStatsPath != "" {
		args = append(args, "--xgo-stats", xgoStatsPath)
	}
	args = append(args, "--project-dir", projectDir)
	args = append(args, p.Flags...)
	args = append(args, p.Args...)
	return args
}

func parseTestOutcome(output string, exitCode int) TestOutcome {
	outcome := TestOutcome{ExitCode: exitCode}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "ok", "?":
			outcome.PackagesOK++
		case "FAIL":
			outcome.PackagesFailed++
		}
	}
	if exitCode == 0 && outcome.PackagesFailed == 0 {
		outcome.Status = "ok"
	} else {
		outcome.Status = "fail"
	}
	return outcome
}
