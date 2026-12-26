package main

import (
	"path/filepath"
	"strings"
)

type outputFormat int

const (
	formatText outputFormat = iota
	formatJSON
	formatHTML
)

func formatFromPath(path string) (outputFormat, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".json":
		return formatJSON, true
	case ".html":
		return formatHTML, true
	case ".txt", "":
		return formatText, true
	default:
		return formatText, false
	}
}

type XgoInfo struct {
	Version  string `json:"version"`
	Revision string `json:"revision"`
	Number   int    `json:"number"`
}

type CompareWith struct {
	RequestedRef     string `json:"requestedRef"`
	ResolvedCommit   string `json:"resolvedCommit"`
	ResolutionMethod string `json:"resolutionMethod"`
}

type ToolBuildStats struct {
	Current  int64  `json:"current"`
	Baseline *int64 `json:"baseline,omitempty"`
}

type PhasesMs struct {
	Prepare *int64 `json:"prepare"`
	Compile *int64 `json:"compile"`
	Run     *int64 `json:"run"`
	Exec    *int64 `json:"exec,omitempty"`
	Total   *int64 `json:"total"`
}

type TestOutcome struct {
	ExitCode       int    `json:"exitCode"`
	Status         string `json:"status"`
	PackagesOK     int    `json:"packagesOK"`
	PackagesFailed int    `json:"packagesFailed"`
}

type BenchmarkSample struct {
	Iterations  int                `json:"iterations"`
	NsPerOp     float64            `json:"nsPerOp"`
	BytesPerOp  *float64           `json:"bytesPerOp"`
	AllocsPerOp *float64           `json:"allocsPerOp"`
	Extra       map[string]float64 `json:"extraMetrics,omitempty"`
}

type BenchmarkReport struct {
	Name        string            `json:"name"`
	FullName    string            `json:"fullName"`
	GOMAXPROCS  int               `json:"gomaxprocs"`
	SampleCount int               `json:"sampleCount"`
	NsPerOp     float64           `json:"nsPerOp"`
	BytesPerOp  *float64          `json:"bytesPerOp"`
	AllocsPerOp *float64          `json:"allocsPerOp"`
	Samples     []BenchmarkSample `json:"samples"`
}

type TargetReport struct {
	Name          string            `json:"name,omitempty"`
	Module        string            `json:"module"`
	Project       *SnapshotProject  `json:"project,omitempty"`
	Dir           string            `json:"dir"`
	Package       string            `json:"package"`
	Kind          string            `json:"kind"`
	Mode          string            `json:"mode,omitempty"`
	Status        string            `json:"status"`
	Error         string            `json:"error,omitempty"`
	PhasesMs      PhasesMs          `json:"phasesMs"`
	BenchPhasesMs *PhasesMs         `json:"benchPhasesMs,omitempty"`
	XgoStats      *XgoRunStats      `json:"xgoStats"`
	Outcome       *TestOutcome      `json:"outcome,omitempty"`
	Benchmarks    []BenchmarkReport `json:"benchmarks"`
}

type SnapshotMeta struct {
	Path           string `json:"path"`
	Version        string `json:"version"`
	Commit         string `json:"commit"`
	Dirty          bool   `json:"dirty"`
	ParentCommit   string `json:"parentCommit,omitempty"`
	ParentVersion  string `json:"parentVersion,omitempty"`
	ParentSnapshot string `json:"parentSnapshot,omitempty"`
}

type BaselineReport struct {
	ResolvedCommit string         `json:"resolvedCommit"`
	Targets        []TargetReport `json:"targets"`
}

type Report struct {
	SchemaVersion int             `json:"schemaVersion"`
	Kind          string          `json:"kind"`
	GeneratedAt   string          `json:"generatedAt"`
	Xgo           XgoInfo         `json:"xgo"`
	CompareWith   *CompareWith    `json:"compareWith,omitempty"`
	Runs          int             `json:"runs,omitempty"`
	Snapshot      *SnapshotMeta   `json:"snapshot,omitempty"`
	ToolBuildMs   ToolBuildStats  `json:"toolBuildMs"`
	Targets       []TargetReport  `json:"targets"`
	Baseline      *BaselineReport `json:"baseline,omitempty"`
}

func int64Ptr(v int64) *int64 {
	return &v
}

func float64Ptr(v float64) *float64 {
	return &v
}

func msValue(v int64) int64 {
	return v
}
