package main

import (
	"testing"
)

func TestParseBenchmarkOutput(t *testing.T) {
	out := `goos: linux
goarch: amd64
pkg: example.com/bench
cpu: AMD
BenchmarkPlain-16    1000    123.4 ns/op    12 B/op    3 allocs/op
BenchmarkSub/size=1-16    2000    45.6 ns/op    0 B/op    0 allocs/op
BenchmarkMB-16    500    20.0 ns/op    10 MB/s    1 B/op    0 allocs/op
PASS
ok  example.com/bench 1.2s
`
	samples, err := parseBenchmarkOutput(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 3 {
		t.Fatalf("samples = %d, want 3", len(samples))
	}
	if samples[0].Name != "BenchmarkPlain" || samples[0].GOMAXPROCS != 16 || samples[0].NsPerOp != 123.4 {
		t.Fatalf("plain sample = %+v", samples[0])
	}
	if samples[1].Name != "BenchmarkSub/size=1" || samples[1].NsPerOp != 45.6 {
		t.Fatalf("sub sample = %+v", samples[1])
	}
	if samples[2].Extra["MB/s"] != 10 {
		t.Fatalf("extra metrics = %+v", samples[2].Extra)
	}
}

func TestParseBenchmarkOutputErrors(t *testing.T) {
	cases := []string{
		"BenchmarkBad-16 1000 10.0",
		"BenchmarkBad-16 notint 10.0 ns/op",
		"BenchmarkBad-16 1000 10.0 ns/op odd",
		"BenchmarkBad-16 1000 10.0 B/op",
	}
	for _, in := range cases {
		if _, err := parseBenchmarkOutput(in); err == nil {
			t.Errorf("expected error for %q", in)
		}
	}
	if samples, err := parseBenchmarkOutput("PASS\nok  x\n"); err != nil || len(samples) != 0 {
		t.Fatalf("noise output = %v, %v", samples, err)
	}
}

func TestAggregateBenchmarksMedianAndSamples(t *testing.T) {
	samples := []rawBenchmarkSample{
		{Name: "BenchX", FullName: "BenchX-8", GOMAXPROCS: 8, Iterations: 10, NsPerOp: 3, BytesPerOp: float64Ptr(2), AllocsPerOp: float64Ptr(1)},
		{Name: "BenchX", FullName: "BenchX-8", GOMAXPROCS: 8, Iterations: 11, NsPerOp: 1, BytesPerOp: float64Ptr(4), AllocsPerOp: float64Ptr(3)},
		{Name: "BenchX", FullName: "BenchX-8", GOMAXPROCS: 8, Iterations: 12, NsPerOp: 2, BytesPerOp: float64Ptr(6), AllocsPerOp: float64Ptr(2)},
	}
	report := aggregateBenchmarks(samples)
	if len(report) != 1 {
		t.Fatalf("report len = %d", len(report))
	}
	b := report[0]
	if b.SampleCount != 3 || len(b.Samples) != 3 {
		t.Fatalf("sampleCount=%d samples=%d", b.SampleCount, len(b.Samples))
	}
	if b.NsPerOp != 2 {
		t.Fatalf("median ns = %v, want 2", b.NsPerOp)
	}
	if b.BytesPerOp == nil || *b.BytesPerOp != 4 {
		t.Fatalf("median bytes = %v, want 4", b.BytesPerOp)
	}
	if b.AllocsPerOp == nil || *b.AllocsPerOp != 2 {
		t.Fatalf("median allocs = %v, want 2", b.AllocsPerOp)
	}
}

func TestFormatFromPath(t *testing.T) {
	tests := []struct {
		path string
		want outputFormat
		ok   bool
	}{
		{"report.json", formatJSON, true},
		{"report.JSON", formatJSON, true},
		{"report.html", formatHTML, true},
		{"report.txt", formatText, true},
		{"report", formatText, true},
		{"report.log", formatText, false},
	}
	for _, tt := range tests {
		got, ok := formatFromPath(tt.path)
		if got != tt.want || ok != tt.ok {
			t.Errorf("formatFromPath(%q) = (%v,%v), want (%v,%v)", tt.path, got, ok, tt.want, tt.ok)
		}
	}
}
