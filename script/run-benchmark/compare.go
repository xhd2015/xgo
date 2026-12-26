package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xhd2015/xgo/support/git"
)

func resolveCompareRef(repoRoot string, ref string) (CompareWith, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return CompareWith{}, fmt.Errorf("--compare-with requires a non-empty ref")
	}
	if strings.HasPrefix(ref, "#") {
		n, ok := parsePRNumber(ref)
		if !ok {
			return CompareWith{}, fmt.Errorf("resolve PR %q: invalid PR number", ref)
		}
		return resolvePRRef(repoRoot, ref, n)
	}
	if sha, err := revParseCommit(repoRoot, ref); err == nil {
		return CompareWith{RequestedRef: ref, ResolvedCommit: sha, ResolutionMethod: "git-rev-parse"}, nil
	}
	n, isNum := parsePRNumber(ref)
	if isNum {
		return resolvePRRef(repoRoot, ref, n)
	}
	if err := git.FetchRef(repoRoot, "origin", ref); err == nil {
		if sha, err := revParseCommit(repoRoot, ref); err == nil {
			return CompareWith{RequestedRef: ref, ResolvedCommit: sha, ResolutionMethod: "git-fetch-ref"}, nil
		}
	}
	return CompareWith{}, fmt.Errorf("resolve ref %q: not found locally or on origin", ref)
}

func parsePRNumber(ref string) (int, bool) {
	s := strings.TrimSpace(ref)
	s = strings.TrimPrefix(s, "#")
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func revParseCommit(dir string, ref string) (string, error) {
	out, err := runGit(dir, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	return out, nil
}

func resolvePRRef(repoRoot string, ref string, n int) (CompareWith, error) {
	if sha, method, ok := resolvePRRefViaGh(repoRoot, n); ok {
		if sha, ok := ensureCommitPresent(repoRoot, sha); ok {
			return CompareWith{RequestedRef: ref, ResolvedCommit: sha, ResolutionMethod: method}, nil
		}
	}
	if sha, method, ok := resolvePRRefViaAPI(repoRoot, n); ok {
		if sha, ok := ensureCommitPresent(repoRoot, sha); ok {
			return CompareWith{RequestedRef: ref, ResolvedCommit: sha, ResolutionMethod: method}, nil
		}
	}
	if err := git.FetchRef(repoRoot, "origin", fmt.Sprintf("pull/%d/head", n)); err == nil {
		if sha, err := revParseCommit(repoRoot, "FETCH_HEAD"); err == nil {
			return CompareWith{RequestedRef: ref, ResolvedCommit: sha, ResolutionMethod: "git-fetch-pr-head"}, nil
		}
	}
	return CompareWith{}, fmt.Errorf("resolve PR %s: unable to resolve commit", ref)
}

func ensureCommitPresent(repoRoot string, sha string) (string, bool) {
	if resolved, err := revParseCommit(repoRoot, sha); err == nil {
		return resolved, true
	}
	if err := git.FetchRef(repoRoot, "origin", sha); err == nil {
		if resolved, err := revParseCommit(repoRoot, sha); err == nil {
			return resolved, true
		}
	}
	return "", false
}

func resolvePRRefViaGh(repoRoot string, n int) (string, string, bool) {
	if _, err := exec.LookPath("gh"); err != nil {
		return "", "", false
	}
	out, _, _, err := runCommand(repoRoot, "gh", "pr", "view", strconv.Itoa(n), "--json", "mergeCommit,headRefOid")
	if err != nil {
		return "", "", false
	}
	var v struct {
		HeadRefOid  string `json:"headRefOid"`
		MergeCommit *struct {
			Oid string `json:"oid"`
		} `json:"mergeCommit"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", "", false
	}
	if v.MergeCommit != nil && strings.TrimSpace(v.MergeCommit.Oid) != "" {
		return strings.TrimSpace(v.MergeCommit.Oid), "pr-merge-commit", true
	}
	if strings.TrimSpace(v.HeadRefOid) != "" {
		return strings.TrimSpace(v.HeadRefOid), "pr-head", true
	}
	return "", "", false
}

func resolvePRRefViaAPI(repoRoot string, n int) (string, string, bool) {
	remote, err := runGit(repoRoot, "remote", "get-url", "origin")
	if err != nil {
		return "", "", false
	}
	owner, repo, ok := parseGitHubRemote(remote)
	if !ok {
		return "", "", false
	}
	urlStr := fmt.Sprintf("https://api.github.com/repos/%s/%s/pulls/%d", owner, repo, n)
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest("GET", urlStr, nil)
	if err != nil {
		return "", "", false
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "xgo-run-benchmark")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", false
	}
	var v struct {
		MergeCommitSHA string `json:"merge_commit_sha"`
		Head           struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return "", "", false
	}
	if strings.TrimSpace(v.MergeCommitSHA) != "" {
		return strings.TrimSpace(v.MergeCommitSHA), "pr-merge-commit", true
	}
	if strings.TrimSpace(v.Head.SHA) != "" {
		return strings.TrimSpace(v.Head.SHA), "pr-head", true
	}
	return "", "", false
}

func parseGitHubRemote(remote string) (owner string, repo string, ok bool) {
	remote = strings.TrimSpace(remote)
	var path string
	switch {
	case strings.HasPrefix(remote, "git@"):
		rest := strings.TrimPrefix(remote, "git@")
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 || parts[0] != "github.com" {
			return "", "", false
		}
		path = parts[1]
	case strings.Contains(remote, "://"):
		u, err := url.Parse(remote)
		if err != nil || u.Host != "github.com" {
			return "", "", false
		}
		path = strings.TrimPrefix(u.Path, "/")
	default:
		return "", "", false
	}
	path = strings.TrimSuffix(path, ".git")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func baselineWorktreeDir(repoRoot string, sha string) string {
	return filepath.Join(repoRoot, "tmp", "benchmark", "baseline", sha)
}

func ensureBaselineWorktree(repoRoot string, sha string) (string, error) {
	dir := baselineWorktreeDir(repoRoot, sha)
	if info, err := os.Stat(dir); err == nil {
		if info.IsDir() {
			out, revErr := runGit(dir, "rev-parse", "HEAD")
			if revErr == nil && out == sha {
				return dir, nil
			}
		}
		_, _ = runGit(repoRoot, "worktree", "remove", "--force", dir)
		_, _ = runGit(repoRoot, "worktree", "prune")
		_ = os.RemoveAll(dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		return "", err
	}
	if _, err := runGit(repoRoot, "worktree", "add", "--detach", dir, sha); err != nil {
		_, _ = runGit(repoRoot, "worktree", "prune")
		return "", fmt.Errorf("create baseline worktree at %s: %w", dir, err)
	}
	out, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("verify baseline worktree HEAD: %w", err)
	}
	if out != sha {
		return "", fmt.Errorf("baseline worktree HEAD = %s, want %s", out, sha)
	}
	return dir, nil
}

func overlayTargetToBaseline(repoRoot string, worktreeDir string, target Target) (Target, error) {
	rel, err := filepath.Rel(repoRoot, target.ModuleDir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return Target{}, fmt.Errorf("target module %s is outside repo root %s", target.ModuleDir, repoRoot)
	}
	dstModule := filepath.Join(worktreeDir, rel)
	if err := copyTargetTree(target.ModuleDir, dstModule); err != nil {
		return Target{}, fmt.Errorf("overlay target %s to baseline: %w", target.ModuleRel, err)
	}
	bt := target
	bt.ModuleDir = dstModule
	bt.PackageDir = filepath.Join(dstModule, target.PackageRel)
	return bt, nil
}

func copyTargetTree(srcDir string, dstDir string) error {
	if err := os.RemoveAll(dstDir); err != nil {
		return err
	}
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dstDir, 0755)
		}
		if shouldSkipCopy(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dstPath := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dstPath, 0755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
			return err
		}
		return os.WriteFile(dstPath, data, info.Mode().Perm())
	})
}

func shouldSkipCopy(rel string) bool {
	slash := filepath.ToSlash(rel)
	if slash == ".git" || strings.HasPrefix(slash, ".git/") {
		return true
	}
	if slash == ".xgo/gen" || strings.HasPrefix(slash, ".xgo/gen/") {
		return true
	}
	return false
}
