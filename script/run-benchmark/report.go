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
	BuildOnly     bool              `json:"buildOnly,omitempty"`
	Private       bool              `json:"private,omitempty"`
	Error         string            `json:"error,omitempty"`
	PhasesMs      PhasesMs          `json:"phasesMs"`
	BenchPhasesMs *PhasesMs         `json:"benchPhasesMs,omitempty"`
	XgoStats      *XgoRunStats      `json:"xgoStats"`
	Outcome       *TestOutcome      `json:"outcome,omitempty"`
	Benchmarks    []BenchmarkReport `json:"benchmarks"`
}

type CorpusPhaseSummary struct {
	Modules         int    `json:"modules"`
	Prepare         *int64 `json:"prepare,omitempty"`
	Compile         *int64 `json:"compile,omitempty"`
	Run             *int64 `json:"run,omitempty"`
	Exec            *int64 `json:"exec,omitempty"`
	Total           *int64 `json:"total,omitempty"`
	MaxPrepareMs    *int64 `json:"maxPrepareMs,omitempty"`
	MaxExecMs       *int64 `json:"maxExecMs,omitempty"`
	MaxTotalMs      *int64 `json:"maxTotalMs,omitempty"`
	MedianPrepareMs *int64 `json:"medianPrepareMs,omitempty"`
	MedianExecMs    *int64 `json:"medianExecMs,omitempty"`
	MedianTotalMs   *int64 `json:"medianTotalMs,omitempty"`
}

type CorpusSummary struct {
	ModulesTotal   int                `json:"modulesTotal"`
	OK             int                `json:"ok"`
	Failed         int                `json:"failed"`
	Skipped        int                `json:"skipped"`
	Plain          int                `json:"plain,omitempty"`
	BuildOnly      int                `json:"buildOnly,omitempty"`
	FailedModules  []string           `json:"failedModules,omitempty"`
	SkippedModules []string           `json:"skippedModules,omitempty"`
	Xgo            CorpusPhaseSummary `json:"xgo"`
	PlainMode      CorpusPhaseSummary `json:"plainMode"`
	Stats          *SnapshotStats     `json:"stats,omitempty"`
}

type CorpusMetricDelta struct {
	Current  int64 `json:"current"`
	Baseline int64 `json:"baseline"`
	Delta    int64 `json:"delta"`
}

type CorpusPhasesDelta struct {
	Prepare CorpusMetricDelta `json:"prepare"`
	Exec    CorpusMetricDelta `json:"exec"`
	Total   CorpusMetricDelta `json:"total"`
}

type CorpusComparisonSummary struct {
	Current             *CorpusSummary    `json:"current,omitempty"`
	Baseline            *CorpusSummary    `json:"baseline,omitempty"`
	IntersectionModules int               `json:"intersectionModules"`
	AddedModules        []string          `json:"addedModules,omitempty"`
	RemovedModules      []string          `json:"removedModules,omitempty"`
	PhasesMs            CorpusPhasesDelta `json:"phasesMs"`
	StatsCurrent        *SnapshotStats    `json:"statsCurrent,omitempty"`
	StatsBaseline       *SnapshotStats    `json:"statsBaseline,omitempty"`
}

type CorpusBenchmarkRow struct {
	Name                string   `json:"name"`
	Module              string   `json:"module,omitempty"`
	CurrentNsPerOp      float64  `json:"currentNsPerOp"`
	BaselineNsPerOp     *float64 `json:"baselineNsPerOp,omitempty"`
	CurrentBytesPerOp   *float64 `json:"currentBytesPerOp,omitempty"`
	BaselineBytesPerOp  *float64 `json:"baselineBytesPerOp,omitempty"`
	CurrentAllocsPerOp  *float64 `json:"currentAllocsPerOp,omitempty"`
	BaselineAllocsPerOp *float64 `json:"baselineAllocsPerOp,omitempty"`
	GOMAXPROCS          int      `json:"gomaxprocs,omitempty"`
}

type CorpusModuleRow struct {
	Name                 string `json:"name"`
	Mode                 string `json:"mode,omitempty"`
	Status               string `json:"status"`
	Prepare              *int64 `json:"prepare,omitempty"`
	BaselinePrepare      *int64 `json:"baselinePrepare,omitempty"`
	Exec                 *int64 `json:"exec,omitempty"`
	BaselineExec         *int64 `json:"baselineExec,omitempty"`
	Total                *int64 `json:"total,omitempty"`
	BaselineTotal        *int64 `json:"baselineTotal,omitempty"`
	FilesScanned         *int   `json:"filesScanned,omitempty"`
	BaselineFilesScanned *int   `json:"baselineFilesScanned,omitempty"`
	Edits                *int   `json:"edits,omitempty"`
	BaselineEdits        *int   `json:"baselineEdits,omitempty"`
	TrapFuncs            *int   `json:"trapFuncs,omitempty"`
	BaselineTrapFuncs    *int   `json:"baselineTrapFuncs,omitempty"`
	Error                string `json:"error,omitempty"`
	BaselineError        string `json:"baselineError,omitempty"`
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
	SchemaVersion    int                      `json:"schemaVersion"`
	Kind             string                   `json:"kind"`
	GeneratedAt      string                   `json:"generatedAt"`
	Xgo              XgoInfo                  `json:"xgo"`
	CompareWith      *CompareWith             `json:"compareWith,omitempty"`
	Runs             int                      `json:"runs,omitempty"`
	Snapshot         *SnapshotMeta            `json:"snapshot,omitempty"`
	CorpusSummary    *CorpusComparisonSummary `json:"corpusSummary,omitempty"`
	CorpusModules    []CorpusModuleRow        `json:"corpusModules,omitempty"`
	CorpusBenchmarks []CorpusBenchmarkRow     `json:"corpusBenchmarks,omitempty"`
	ToolBuildMs      ToolBuildStats           `json:"toolBuildMs"`
	Targets          []TargetReport           `json:"targets"`
	Baseline         *BaselineReport          `json:"baseline,omitempty"`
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
