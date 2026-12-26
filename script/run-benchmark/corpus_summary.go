package main

import (
	"sort"
)

func sumInt64New(a, b int64) int64 { return a + b }

func addInt64Ptr(dst **int64, v *int64) {
	if v == nil {
		return
	}
	if *dst == nil {
		x := *v
		*dst = &x
		return
	}
	**dst += *v
}

func addIntPtr(dst **int, v *int) {
	if v == nil {
		return
	}
	if *dst == nil {
		x := *v
		*dst = &x
		return
	}
	**dst += *v
}

func addStatsFromRunStats(agg *SnapshotStats, stats *XgoRunStats) {
	if stats == nil {
		return
	}
	agg.Packages.Loaded += stats.Packages.Loaded
	agg.Packages.Main += stats.Packages.Main
	agg.Packages.Initial += stats.Packages.Initial
	agg.Packages.DepOnly += stats.Packages.DepOnly
	agg.Packages.Xgo += stats.Packages.Xgo
	agg.Packages.AllowInstrument += stats.Packages.AllowInstrument
	agg.Packages.TraversedMain += stats.Packages.TraversedMain
	agg.Packages.ExtraMain += stats.Packages.ExtraMain
	agg.Packages.ExtraPkgs += stats.Packages.ExtraPkgs
	agg.Packages.RecordedPkgs += stats.Packages.RecordedPkgs
	agg.Packages.ModeNone += stats.Packages.ModeNone
	agg.Packages.ModeExported += stats.Packages.ModeExported
	agg.Packages.ModeAll += stats.Packages.ModeAll

	agg.Files.Scanned += stats.Files.Scanned
	agg.Files.Parsed += stats.Files.Parsed
	agg.Files.ParseErrors += stats.Files.ParseErrors
	agg.Files.TooLarge += stats.Files.TooLarge
	agg.Files.TestFilesSkipped += stats.Files.TestFilesSkipped
	agg.Files.WithEdits += stats.Files.WithEdits
	agg.Files.Rewritten += stats.Files.Rewritten
	agg.Files.Edits += stats.Files.Edits
	agg.Files.Inserts += stats.Files.Inserts
	agg.Files.Replaces += stats.Files.Replaces
	agg.Files.Deletes += stats.Files.Deletes
	agg.Files.OriginalBytes += stats.Files.OriginalBytes
	agg.Files.RewrittenBytes += stats.Files.RewrittenBytes
	agg.Files.TrapFuncs += stats.Files.TrapFuncs
	agg.Files.TrapVars += stats.Files.TrapVars
	agg.Files.ExtraFiles += stats.Files.ExtraFiles
	agg.Files.ExtraFuncs += stats.Files.ExtraFuncs
	agg.Files.ExtraInterfaces += stats.Files.ExtraInterfaces

	agg.Overlay.Entries += stats.Overlay.Entries
	agg.Overlay.Replacements += stats.Overlay.Replacements
	agg.Overlay.CompilerExtraPkgs += stats.Overlay.CompilerExtraPkgs
	agg.Overlay.CompilerExtraFiles += stats.Overlay.CompilerExtraFiles
}

func medianInt64(values []int64) *int64 {
	if len(values) == 0 {
		return nil
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	mid := len(sorted) / 2
	var v int64
	if len(sorted)%2 == 1 {
		v = sorted[mid]
	} else {
		v = (sorted[mid-1] + sorted[mid]) / 2
	}
	return &v
}

func maxInt64Ptr(values []int64) *int64 {
	if len(values) == 0 {
		return nil
	}
	m := values[0]
	for _, v := range values[1:] {
		if v > m {
			m = v
		}
	}
	return &m
}

func buildCorpusSummary(targets []TargetReport) *CorpusSummary {
	hasModule := false
	for _, t := range targets {
		if t.Kind == "module" {
			hasModule = true
			break
		}
	}
	if !hasModule {
		return nil
	}
	summary := &CorpusSummary{
		Xgo:       CorpusPhaseSummary{},
		PlainMode: CorpusPhaseSummary{},
		Stats:     &SnapshotStats{},
	}
	xgo := []TargetReport{}
	plain := []TargetReport{}
	for _, t := range targets {
		if t.Kind != "module" {
			continue
		}
		summary.ModulesTotal++
		if t.PlainGo() {
			summary.Plain++
			summary.PlainMode.Modules++
		} else {
			summary.Xgo.Modules++
		}
		if t.BuildOnly {
			summary.BuildOnly++
		}
		switch t.Status {
		case "skipped":
			summary.Skipped++
			summary.SkippedModules = append(summary.SkippedModules, t.Name)
		case "error", "fail":
			summary.Failed++
			summary.FailedModules = append(summary.FailedModules, t.Name)
		default:
			summary.OK++
		}
		if t.Status == "skipped" {
			continue
		}
		if t.PlainGo() {
			plain = append(plain, t)
		} else {
			xgo = append(xgo, t)
			addStatsFromRunStats(summary.Stats, t.XgoStats)
		}
	}
	sort.Strings(summary.FailedModules)
	sort.Strings(summary.SkippedModules)
	fillPhaseSummary(&summary.Xgo, xgo)
	fillPhaseSummary(&summary.PlainMode, plain)
	return summary
}

func (t TargetReport) PlainGo() bool { return t.Mode == "plain" }

func fillPhaseSummary(dst *CorpusPhaseSummary, targets []TargetReport) {
	var prepares, execs, totals []int64
	for _, t := range targets {
		if t.PhasesMs.Prepare != nil {
			prepares = append(prepares, *t.PhasesMs.Prepare)
			addInt64Ptr(&dst.Prepare, t.PhasesMs.Prepare)
		}
		if t.PhasesMs.Exec != nil {
			execs = append(execs, *t.PhasesMs.Exec)
			addInt64Ptr(&dst.Exec, t.PhasesMs.Exec)
		}
		if t.PhasesMs.Total != nil {
			totals = append(totals, *t.PhasesMs.Total)
			addInt64Ptr(&dst.Total, t.PhasesMs.Total)
		}
		addInt64Ptr(&dst.Compile, t.PhasesMs.Compile)
		addInt64Ptr(&dst.Run, t.PhasesMs.Run)
	}
	dst.MaxPrepareMs = maxInt64Ptr(prepares)
	dst.MaxExecMs = maxInt64Ptr(execs)
	dst.MaxTotalMs = maxInt64Ptr(totals)
	dst.MedianPrepareMs = medianInt64(prepares)
	dst.MedianExecMs = medianInt64(execs)
	dst.MedianTotalMs = medianInt64(totals)
}

func aggregateCorpusStats(targets []TargetReport) *SnapshotStats {
	agg := &SnapshotStats{}
	for _, t := range targets {
		if t.Kind != "module" || t.PlainGo() {
			continue
		}
		addStatsFromRunStats(agg, t.XgoStats)
	}
	return agg
}

func sumCorpusPhases(targets []TargetReport) (prepare, exec, total int64) {
	for _, t := range targets {
		if t.Kind != "module" || t.PlainGo() {
			continue
		}
		if t.PhasesMs.Prepare != nil {
			prepare += *t.PhasesMs.Prepare
		}
		if t.PhasesMs.Exec != nil {
			exec += *t.PhasesMs.Exec
		}
		if t.PhasesMs.Total != nil {
			total += *t.PhasesMs.Total
		}
	}
	return
}

func buildCorpusModuleRows(current []TargetReport, baselineByName map[string]TargetReport) []CorpusModuleRow {
	var rows []CorpusModuleRow
	seen := map[string]bool{}
	add := func(name string, cur *TargetReport, base *TargetReport) {
		row := CorpusModuleRow{Name: name}
		if cur != nil {
			row.Mode = cur.Mode
			row.Status = cur.Status
			row.Error = cur.Error
			row.Prepare = cur.PhasesMs.Prepare
			row.Exec = cur.PhasesMs.Exec
			row.Total = cur.PhasesMs.Total
			if cur.XgoStats != nil {
				row.FilesScanned = intPtr(cur.XgoStats.Files.Scanned)
				row.Edits = intPtr(cur.XgoStats.Files.Edits)
				row.TrapFuncs = intPtr(cur.XgoStats.Files.TrapFuncs)
			}
		}
		if base != nil {
			if row.Mode == "" {
				row.Mode = base.Mode
			}
			if row.Status == "" {
				row.Status = base.Status
			}
			row.BaselineError = base.Error
			row.BaselinePrepare = base.PhasesMs.Prepare
			row.BaselineExec = base.PhasesMs.Exec
			row.BaselineTotal = base.PhasesMs.Total
			if base.XgoStats != nil {
				row.BaselineFilesScanned = intPtr(base.XgoStats.Files.Scanned)
				row.BaselineEdits = intPtr(base.XgoStats.Files.Edits)
				row.BaselineTrapFuncs = intPtr(base.XgoStats.Files.TrapFuncs)
			}
		}
		if row.Status == "" {
			row.Status = "ok"
		}
		rows = append(rows, row)
	}
	for _, t := range current {
		if t.Kind != "module" {
			continue
		}
		seen[t.Name] = true
		var basePtr *TargetReport
		if bt, ok := baselineByName[t.Name]; ok {
			b := bt
			basePtr = &b
		}
		add(t.Name, &t, basePtr)
	}
	for name, bt := range baselineByName {
		if seen[name] {
			continue
		}
		b := bt
		add(name, nil, &b)
	}
	sortCorpusModuleRows(rows)
	return rows
}

// sortCorpusModuleRows puts modules present on both sides first by total delta
// descending (regressions first), then added modules by current total, then
// removed modules by baseline total.
func sortCorpusModuleRows(rows []CorpusModuleRow) {
	group := func(r CorpusModuleRow) int {
		if r.Total != nil && r.BaselineTotal != nil {
			return 0
		}
		if r.BaselineTotal == nil {
			return 1
		}
		return 2
	}
	key := func(r CorpusModuleRow) int64 {
		switch group(r) {
		case 0:
			return *r.Total - *r.BaselineTotal
		case 1:
			if r.Total != nil {
				return *r.Total
			}
			return 0
		default:
			if r.BaselineTotal != nil {
				return *r.BaselineTotal
			}
			return 0
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		gi, gj := group(rows[i]), group(rows[j])
		if gi != gj {
			return gi < gj
		}
		ki, kj := key(rows[i]), key(rows[j])
		if ki != kj {
			return ki > kj
		}
		return rows[i].Name < rows[j].Name
	})
}

func intPtr(v int) *int { return &v }

// populateCorpusSummary fills Report.CorpusSummary and CorpusModules from the
// current targets and any baseline (snapshot or compare-with) targets.
func populateCorpusSummary(report *Report) {
	var baselineTargets []TargetReport
	hasBase := false
	if report.Baseline != nil {
		baselineTargets = report.Baseline.Targets
		hasBase = true
	}
	curSummary := buildCorpusSummary(report.Targets)
	if curSummary == nil {
		return
	}
	var baseSummary *CorpusSummary
	if hasBase {
		baseSummary = buildCorpusSummary(baselineTargets)
	}
	baselineByName := map[string]TargetReport{}
	if hasBase {
		for _, t := range baselineTargets {
			if t.Kind == "module" {
				baselineByName[t.Name] = t
			}
		}
	}
	comp := &CorpusComparisonSummary{
		Current:  curSummary,
		Baseline: baseSummary,
	}
	curModules := map[string]bool{}
	var interCur, interBase []TargetReport
	for _, t := range report.Targets {
		if t.Kind != "module" {
			continue
		}
		curModules[t.Name] = true
		if bt, ok := baselineByName[t.Name]; ok {
			interCur = append(interCur, t)
			interBase = append(interBase, bt)
		} else if hasBase {
			comp.AddedModules = append(comp.AddedModules, t.Name)
		}
	}
	for name := range baselineByName {
		if !curModules[name] {
			comp.RemovedModules = append(comp.RemovedModules, name)
		}
	}
	sort.Strings(comp.AddedModules)
	sort.Strings(comp.RemovedModules)
	comp.IntersectionModules = len(interCur)
	if hasBase {
		cp, ce, ct := sumCorpusPhases(interCur)
		bp, be, bt := sumCorpusPhases(interBase)
		comp.PhasesMs = CorpusPhasesDelta{
			Prepare: CorpusMetricDelta{Current: cp, Baseline: bp, Delta: cp - bp},
			Exec:    CorpusMetricDelta{Current: ce, Baseline: be, Delta: ce - be},
			Total:   CorpusMetricDelta{Current: ct, Baseline: bt, Delta: ct - bt},
		}
		comp.StatsCurrent = aggregateCorpusStats(interCur)
		comp.StatsBaseline = aggregateCorpusStats(interBase)
		report.CorpusModules = buildCorpusModuleRows(report.Targets, baselineByName)
	} else {
		cp, ce, ct := sumCorpusPhases(report.Targets)
		comp.PhasesMs = CorpusPhasesDelta{
			Prepare: CorpusMetricDelta{Current: cp, Delta: cp},
			Exec:    CorpusMetricDelta{Current: ce, Delta: ce},
			Total:   CorpusMetricDelta{Current: ct, Delta: ct},
		}
		comp.StatsCurrent = aggregateCorpusStats(report.Targets)
		report.CorpusModules = buildCorpusModuleRows(report.Targets, nil)
	}
	report.CorpusSummary = comp
	report.CorpusBenchmarks = buildCorpusBenchmarkRows(report.Targets, baselineByName)
}

func buildCorpusBenchmarkRows(current []TargetReport, baselineByName map[string]TargetReport) []CorpusBenchmarkRow {
	var rows []CorpusBenchmarkRow
	for _, t := range current {
		if t.Kind != "module" || len(t.Benchmarks) == 0 {
			continue
		}
		var bt *TargetReport
		if b, ok := baselineByName[t.Name]; ok {
			bt = &b
		}
		for _, bench := range t.Benchmarks {
			display := bench.Name
			if t.Name != "" {
				display = t.Name + "::" + bench.Name
			}
			row := CorpusBenchmarkRow{
				Name:               display,
				Module:             t.Name,
				CurrentNsPerOp:     bench.NsPerOp,
				CurrentBytesPerOp:  bench.BytesPerOp,
				CurrentAllocsPerOp: bench.AllocsPerOp,
				GOMAXPROCS:         bench.GOMAXPROCS,
			}
			if bt != nil {
				if bb := findBenchmarkByName(bt.Benchmarks, bench.Name, bench.GOMAXPROCS); bb != nil {
					row.BaselineNsPerOp = float64Ptr(bb.NsPerOp)
					row.BaselineBytesPerOp = bb.BytesPerOp
					row.BaselineAllocsPerOp = bb.AllocsPerOp
				}
			}
			rows = append(rows, row)
		}
	}
	sortCorpusBenchmarkRows(rows)
	return rows
}

func sortCorpusBenchmarkRows(rows []CorpusBenchmarkRow) {
	pct := func(r CorpusBenchmarkRow) float64 {
		if r.BaselineNsPerOp == nil || *r.BaselineNsPerOp == 0 {
			return 0
		}
		return (r.CurrentNsPerOp - *r.BaselineNsPerOp) / *r.BaselineNsPerOp
	}
	sort.SliceStable(rows, func(i, j int) bool {
		bi, bj := rows[i].BaselineNsPerOp != nil, rows[j].BaselineNsPerOp != nil
		if bi != bj {
			return bi
		}
		if bi {
			if pi, pj := pct(rows[i]), pct(rows[j]); pi != pj {
				return pi > pj
			}
		}
		return rows[i].Name < rows[j].Name
	})
}

// aggregateStatsRowBuild converts aggregated SnapshotStats into the display rows
// used by per-target stats comparison, skipping runtime booleans.
func aggregateStatsRows(current, baseline *SnapshotStats) []statsComparisonRow {
	var curStats, baseStats *XgoRunStats
	if current != nil {
		curStats = &XgoRunStats{Packages: current.Packages, Files: current.Files, Overlay: current.Overlay}
	}
	if baseline != nil {
		baseStats = &XgoRunStats{Packages: baseline.Packages, Files: baseline.Files, Overlay: baseline.Overlay}
	}
	rows := buildStatsComparison(curStats, baseStats)
	out := rows[:0]
	for _, row := range rows {
		if row.Group == "runtime" {
			continue
		}
		out = append(out, row)
	}
	return out
}

var _ = sumInt64New
