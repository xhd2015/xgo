package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func sanitizedGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		name := e
		if idx := strings.IndexByte(e, '='); idx >= 0 {
			name = e[:idx]
		}
		if name == "GIT_CONFIG_COUNT" || strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_") {
			continue
		}
		out = append(out, e)
	}
	return out
}

func runCommand(dir string, name string, args ...string) (stdout []byte, stderr []byte, durationMs int64, err error) {
	return runCommandWithEnv(dir, nil, name, args...)
}

func runCommandWithEnv(dir string, env []string, name string, args ...string) (stdout []byte, stderr []byte, durationMs int64, err error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	var outBuf bytes.Buffer
	var errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	start := time.Now()
	err = cmd.Run()
	durationMs = time.Since(start).Milliseconds()
	return outBuf.Bytes(), errBuf.Bytes(), durationMs, err
}

func runGit(dir string, args ...string) (string, error) {
	out, errOut, _, err := runCommandWithEnv(dir, sanitizedGitEnv(os.Environ()), "git", args...)
	if err != nil {
		msg := strings.TrimSpace(string(errOut))
		if msg == "" {
			msg = strings.TrimSpace(string(out))
		}
		if msg != "" {
			return "", fmt.Errorf("git %s: %s: %w", strings.Join(args, " "), msg, err)
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func tailText(b []byte, max int) string {
	s := strings.TrimSpace(string(b))
	if max > 0 && len(s) > max {
		return s[len(s)-max:]
	}
	return s
}

func commandError(phase string, err error, stderr []byte, stdout []byte) string {
	detail := tailText(stderr, 2000)
	if detail == "" {
		detail = tailText(stdout, 2000)
	}
	if detail != "" {
		return fmt.Sprintf("%s: %v: %s", phase, err, detail)
	}
	return fmt.Sprintf("%s: %v", phase, err)
}

func runTool(args []string, dir string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	out, errOut, _, err := runCommand(dir, args[0], args[1:]...)
	if err != nil {
		if len(errOut) > 0 {
			return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(errOut)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
