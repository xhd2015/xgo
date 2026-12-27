package main

import (
	"testing"

	"github.com/xhd2015/xgo/support/goinfo"
)

func TestModGoDirective(t *testing.T) {
	tests := []struct {
		name      string
		goVersion *goinfo.GoVersion
		want      string
	}{
		{
			name:      "before go1.26 keeps existing directive",
			goVersion: &goinfo.GoVersion{Major: 1, Minor: 25, Patch: 3},
			want:      "",
		},
		{
			name:      "go1.26.0 includes patch to match deps declaring go 1.26.0",
			goVersion: &goinfo.GoVersion{Major: 1, Minor: 26, Patch: 0},
			want:      "1.26.0",
		},
		{
			name:      "go1.26.3 includes patch",
			goVersion: &goinfo.GoVersion{Major: 1, Minor: 26, Patch: 3},
			want:      "1.26.3",
		},
		{
			name:      "go1.27.0 includes patch",
			goVersion: &goinfo.GoVersion{Major: 1, Minor: 27, Patch: 0},
			want:      "1.27.0",
		},
		{
			name:      "prerelease toolchain omits patch",
			goVersion: &goinfo.GoVersion{Major: 1, Minor: 27, Patch: 0, Prerelease: true},
			want:      "1.27",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := modGoDirective(tt.goVersion); got != tt.want {
				t.Errorf("modGoDirective(%v) = %q, want %q", tt.goVersion, got, tt.want)
			}
		})
	}
}

func TestAddBlankImport(t *testing.T) {
	importStr := `import _ "github.com/xhd2015/xgo/runtime/trace"`

	tests := []struct {
		name    string
		content string
		want    string
		wantOK  bool
	}{
		{
			name:    "simple package line",
			content: "package pkg\n",
			want:    "package pkg;" + importStr + "\n",
			wantOK:  true,
		},
		{
			name:    "package line without newline",
			content: "package pkg",
			want:    "package pkg;" + importStr,
			wantOK:  true,
		},
		{
			name:    "package line already ends with semicolon",
			content: "package pkg;import \"runtime\";\n",
			want:    "package pkg;import \"runtime\";" + importStr + "\n",
			wantOK:  true,
		},
		{
			name:    "package line with no trailing semicolon",
			content: "package pkg\n",
			want:    "package pkg;" + importStr + "\n",
			wantOK:  true,
		},
		{
			name:    "no package keyword",
			content: "not a go file",
			want:    "",
			wantOK:  false,
		},
		{
			name:    "package line ending with semicolon and \\r\\n",
			content: "package pkg;\r\n",
			want:    "package pkg;" + importStr + "\r\n",
			wantOK:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := addBlankImport(tt.content)
			if ok != tt.wantOK {
				t.Errorf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
func TestModGoDirectiveDevelopment(t *testing.T) {
	version := modGoDirective(&goinfo.GoVersion{Major: 1, Minor: 28, Development: true})
	if version != "1.28" {
		t.Fatalf("modGoDirective(development) = %q, want %q", version, "1.28")
	}
}
