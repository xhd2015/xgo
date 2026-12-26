package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var benchmarkNameSuffixRE = regexp.MustCompile(`^(.*)-(\d+)$`)

type rawBenchmarkSample struct {
	FullName    string
	Name        string
	GOMAXPROCS  int
	Iterations  int
	NsPerOp     float64
	BytesPerOp  *float64
	AllocsPerOp *float64
	Extra       map[string]float64
}

func parseBenchmarkOutput(output string) ([]rawBenchmarkSample, error) {
	var samples []rawBenchmarkSample
	lines := strings.Split(output, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if !strings.HasPrefix(line, "Benchmark") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			return nil, fmt.Errorf("malformed benchmark line: %q", line)
		}
		fullName := fields[0]
		name := fullName
		gomaxprocs := 0
		if m := benchmarkNameSuffixRE.FindStringSubmatch(fullName); m != nil {
			name = m[1]
			v, err := strconv.Atoi(m[2])
			if err != nil {
				return nil, fmt.Errorf("invalid benchmark suffix in %q: %w", line, err)
			}
			gomaxprocs = v
		}
		iterations, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("invalid iterations in %q: %w", line, err)
		}
		if len(fields[2:])%2 != 0 {
			return nil, fmt.Errorf("malformed benchmark metrics in %q", line)
		}
		sample := rawBenchmarkSample{
			FullName:   fullName,
			Name:       name,
			GOMAXPROCS: gomaxprocs,
			Iterations: iterations,
		}
		hasNsPerOp := false
		for i := 2; i < len(fields); i += 2 {
			value, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				return nil, fmt.Errorf("invalid metric value %q in %q: %w", fields[i], line, err)
			}
			unit := fields[i+1]
			switch unit {
			case "ns/op":
				sample.NsPerOp = value
				hasNsPerOp = true
			case "B/op":
				sample.BytesPerOp = float64Ptr(value)
			case "allocs/op":
				sample.AllocsPerOp = float64Ptr(value)
			default:
				if sample.Extra == nil {
					sample.Extra = make(map[string]float64)
				}
				sample.Extra[unit] = value
			}
		}
		if !hasNsPerOp {
			return nil, fmt.Errorf("benchmark line has no ns/op: %q", line)
		}
		samples = append(samples, sample)
	}
	return samples, nil
}

func aggregateBenchmarks(raw []rawBenchmarkSample) []BenchmarkReport {
	type group struct {
		name       string
		fullName   string
		gomaxprocs int
		samples    []rawBenchmarkSample
	}
	byKey := make(map[string]*group)
	var keys []string
	for _, s := range raw {
		key := s.Name + "\x00" + strconv.Itoa(s.GOMAXPROCS)
		g := byKey[key]
		if g == nil {
			g = &group{name: s.Name, fullName: s.FullName, gomaxprocs: s.GOMAXPROCS}
			byKey[key] = g
			keys = append(keys, key)
		}
		g.samples = append(g.samples, s)
	}
	sort.Strings(keys)
	results := make([]BenchmarkReport, 0, len(keys))
	for _, key := range keys {
		g := byKey[key]
		nsVals := make([]float64, 0, len(g.samples))
		bytesVals := make([]float64, 0, len(g.samples))
		allocsVals := make([]float64, 0, len(g.samples))
		samples := make([]BenchmarkSample, 0, len(g.samples))
		for _, s := range g.samples {
			nsVals = append(nsVals, s.NsPerOp)
			if s.BytesPerOp != nil {
				bytesVals = append(bytesVals, *s.BytesPerOp)
			}
			if s.AllocsPerOp != nil {
				allocsVals = append(allocsVals, *s.AllocsPerOp)
			}
			samples = append(samples, BenchmarkSample{
				Iterations:  s.Iterations,
				NsPerOp:     s.NsPerOp,
				BytesPerOp:  s.BytesPerOp,
				AllocsPerOp: s.AllocsPerOp,
				Extra:       s.Extra,
			})
		}
		results = append(results, BenchmarkReport{
			Name:        g.name,
			FullName:    g.fullName,
			GOMAXPROCS:  g.gomaxprocs,
			SampleCount: len(samples),
			NsPerOp:     medianFloat(nsVals),
			BytesPerOp:  medianFloatPtr(bytesVals),
			AllocsPerOp: medianFloatPtr(allocsVals),
			Samples:     samples,
		})
	}
	return results
}

func medianFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func medianFloatPtr(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	v := medianFloat(values)
	if math.IsNaN(v) {
		return nil
	}
	return float64Ptr(v)
}
