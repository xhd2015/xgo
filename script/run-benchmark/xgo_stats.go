package main

import (
	"encoding/json"
	"os"
)

type XgoStatsInfo struct {
	Version  string `json:"version"`
	Revision string `json:"revision"`
	Number   int    `json:"number"`
}

type XgoPhasesMs struct {
	Setup         int64 `json:"setup"`
	Instrument    int64 `json:"instrument"`
	Finish        int64 `json:"finish"`
	Prepare       int64 `json:"prepare"`
	GoExec        int64 `json:"goExec"`
	Total         int64 `json:"total"`
	StatsOverhead int64 `json:"statsOverhead"`
}

type XgoInstrumentPhasesMs struct {
	RuntimeLink     int64 `json:"runtimeLink"`
	LoadPackages    int64 `json:"loadPackages"`
	CollectDecls    int64 `json:"collectDecls"`
	Traverse        int64 `json:"traverse"`
	InstrumentVars  int64 `json:"instrumentVars"`
	InstrumentFuncs int64 `json:"instrumentFuncs"`
	RegisterFunctab int64 `json:"registerFunctab"`
	ApplyEdits      int64 `json:"applyEdits"`
}

type XgoRuntimeStats struct {
	RuntimeLinked         bool `json:"runtimeLinked"`
	RuntimePackages       int  `json:"runtimePackages"`
	HasTrapInterceptorRef bool `json:"hasTrapInterceptorRef"`
	NeedTrapAll           bool `json:"needTrapAll"`
}

type XgoPackageStats struct {
	Loaded          int `json:"loaded"`
	Main            int `json:"main"`
	Initial         int `json:"initial"`
	DepOnly         int `json:"depOnly"`
	Xgo             int `json:"xgo"`
	AllowInstrument int `json:"allowInstrument"`
	TraversedMain   int `json:"traversedMain"`
	ExtraMain       int `json:"extraMain"`
	ExtraPkgs       int `json:"extraPkgs"`
	RecordedPkgs    int `json:"recordedPkgs"`
	ModeNone        int `json:"modeNone"`
	ModeExported    int `json:"modeExported"`
	ModeAll         int `json:"modeAll"`
}

type XgoFileStats struct {
	Scanned          int   `json:"scanned"`
	Parsed           int   `json:"parsed"`
	ParseErrors      int   `json:"parseErrors"`
	TooLarge         int   `json:"tooLarge"`
	TestFilesSkipped int   `json:"testFilesSkipped"`
	WithEdits        int   `json:"withEdits"`
	Rewritten        int   `json:"rewritten"`
	Edits            int   `json:"edits"`
	Inserts          int   `json:"inserts"`
	Replaces         int   `json:"replaces"`
	Deletes          int   `json:"deletes"`
	OriginalBytes    int64 `json:"originalBytes"`
	RewrittenBytes   int64 `json:"rewrittenBytes"`
	TrapFuncs        int   `json:"trapFuncs"`
	TrapVars         int   `json:"trapVars"`
	ExtraFiles       int   `json:"extraFiles"`
	ExtraFuncs       int   `json:"extraFuncs"`
	ExtraInterfaces  int   `json:"extraInterfaces"`
}

type XgoOverlayStats struct {
	Entries            int `json:"entries"`
	Replacements       int `json:"replacements"`
	CompilerExtraPkgs  int `json:"compilerExtraPkgs"`
	CompilerExtraFiles int `json:"compilerExtraFiles"`
}

type XgoCacheStats struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Sampled     bool   `json:"sampled"`
	BeforeBytes int64  `json:"beforeBytes"`
	AfterBytes  int64  `json:"afterBytes"`
	DeltaBytes  int64  `json:"deltaBytes"`
	BeforeFiles int64  `json:"beforeFiles"`
	AfterFiles  int64  `json:"afterFiles"`
	DeltaFiles  int64  `json:"deltaFiles"`
	Error       string `json:"error,omitempty"`
}

type XgoRunStats struct {
	SchemaVersion    int                   `json:"schemaVersion"`
	Kind             string                `json:"kind"`
	GeneratedAt      string                `json:"generatedAt"`
	Xgo              XgoStatsInfo          `json:"xgo"`
	Command          string                `json:"command"`
	Args             []string              `json:"args"`
	ProjectDir       string                `json:"projectDir"`
	MainModule       string                `json:"mainModule"`
	GoVersion        string                `json:"goVersion"`
	GOROOT           string                `json:"goroot"`
	GOOS             string                `json:"goos"`
	GOARCH           string                `json:"goarch"`
	Status           string                `json:"status"`
	Error            string                `json:"error"`
	PhasesMs         XgoPhasesMs           `json:"phasesMs"`
	InstrumentPhases XgoInstrumentPhasesMs `json:"instrumentPhasesMs"`
	Runtime          XgoRuntimeStats       `json:"runtime"`
	Packages         XgoPackageStats       `json:"packages"`
	Files            XgoFileStats          `json:"files"`
	Overlay          XgoOverlayStats       `json:"overlay"`
	Caches           []XgoCacheStats       `json:"caches"`
}

func readXgoStats(path string) (*XgoRunStats, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var stats XgoRunStats
	if err := json.Unmarshal(data, &stats); err != nil {
		return nil, err
	}
	return &stats, nil
}
