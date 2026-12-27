package main

import (
	"runtime"
	"strings"
)

// executableName returns the platform executable file name for base:
// on Windows ".exe" is appended when it is not already present.
func executableName(base string) string {
	return executableNameForOS(runtime.GOOS, base)
}

func executableNameForOS(goos, base string) string {
	if goos == "windows" && !strings.HasSuffix(strings.ToLower(base), ".exe") {
		return base + ".exe"
	}
	return base
}
