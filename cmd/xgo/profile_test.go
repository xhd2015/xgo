package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseXgoProfileFlags(t *testing.T) {
	opts, err := parseOptions("test", []string{
		"--xgo-profile-cpuprofile", "/tmp/xgo.cpu",
		"--xgo-profile-memprofile=/tmp/xgo.mem",
		"--xgo-profile-memprofilerate", "1024",
		"--xgo-profile-blockprofile", "/tmp/xgo.block",
		"--xgo-profile-blockprofilerate=2",
		"--xgo-profile-mutexprofile", "/tmp/xgo.mutex",
		"--xgo-profile-mutexprofilefraction", "4",
		"--xgo-profile-goroutineprofile", "/tmp/xgo.goroutine",
		"--xgo-profile-threadcreateprofile", "/tmp/xgo.thread",
		"--xgo-profile-trace=/tmp/xgo.trace",
		"--trap-stdlib",
		"-count=1",
		"./server/",
	})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	want := profileOptions{
		CPUProfile:           "/tmp/xgo.cpu",
		MemProfile:           "/tmp/xgo.mem",
		BlockProfile:         "/tmp/xgo.block",
		MutexProfile:         "/tmp/xgo.mutex",
		GoroutineProfile:     "/tmp/xgo.goroutine",
		ThreadCreateProfile:  "/tmp/xgo.thread",
		TraceFile:            "/tmp/xgo.trace",
		MemProfileRate:       1024,
		BlockProfileRate:     2,
		MutexProfileFraction: 4,
	}
	if !reflect.DeepEqual(opts.profile, want) {
		t.Fatalf("profile options mismatch:\n got: %+v\nwant: %+v", opts.profile, want)
	}
	wantRemain := []string{"-count=1", "./server/"}
	if !reflect.DeepEqual(opts.remainArgs, wantRemain) {
		t.Fatalf("remainArgs mismatch: got %v want %v", opts.remainArgs, wantRemain)
	}
}

func TestParseXgoProfileFlagsDefaults(t *testing.T) {
	opts, err := parseOptions("test", []string{"./server/"})
	if err != nil {
		t.Fatalf("parseOptions: %v", err)
	}
	if opts.profile.enabled() {
		t.Fatalf("expected profiling disabled by default: %+v", opts.profile)
	}
	if opts.profile.BlockProfileRate != 1 || opts.profile.MutexProfileFraction != 1 || opts.profile.MemProfileRate != 0 {
		t.Fatalf("unexpected rate defaults: %+v", opts.profile)
	}
}

func TestParseXgoProfileFlagsErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "empty cpuprofile path",
			args: []string{"--xgo-profile-cpuprofile=", "./server/"},
			want: "requires a non-empty file path",
		},
		{
			name: "missing cpuprofile value",
			args: []string{"--xgo-profile-cpuprofile"},
			want: "requires value",
		},
		{
			name: "duplicate output path",
			args: []string{
				"--xgo-profile-cpuprofile", "/tmp/xgo.p",
				"--xgo-profile-memprofile=/tmp/xgo.p",
				"./server/",
			},
			want: "duplicate profile output path",
		},
		{
			name: "invalid integer rate",
			args: []string{"--xgo-profile-blockprofilerate", "abc", "./server/"},
			want: "invalid integer",
		},
		{
			name: "empty integer rate",
			args: []string{"--xgo-profile-mutexprofilefraction=", "./server/"},
			want: "requires an integer value",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseOptions("test", tt.args)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
		})
	}
}
