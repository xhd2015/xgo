package main

import "testing"

func TestExecutableNameForOS(t *testing.T) {
	cases := []struct {
		goos string
		base string
		want string
	}{
		{"linux", "bench.test", "bench.test"},
		{"darwin", "xgo-current", "xgo-current"},
		{"windows", "bench.test", "bench.test.exe"},
		{"windows", "xgo-current", "xgo-current.exe"},
		{"windows", "gh.exe", "gh.exe"},
		{"windows", "GH.EXE", "GH.EXE"},
		{"linux", "gh.exe", "gh.exe"},
	}
	for _, tc := range cases {
		if got := executableNameForOS(tc.goos, tc.base); got != tc.want {
			t.Errorf("executableNameForOS(%q, %q) = %q, want %q", tc.goos, tc.base, got, tc.want)
		}
	}
}
