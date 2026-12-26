package main

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
)

func fmtMsPair(cur, base *int64) string {
	curStr := "—"
	if cur != nil {
		curStr = formatMsValue(*cur)
	}
	if base == nil {
		return curStr
	}
	return curStr + " / " + formatMsValue(*base)
}

func fmtIntPair(cur, base *int) string {
	curStr := "—"
	if cur != nil {
		curStr = strconv.Itoa(*cur)
	}
	if base == nil {
		return curStr
	}
	return curStr + " / " + strconv.Itoa(*base)
}

func fmtTotalDelta(cur, base *int64) string {
	if cur == nil || base == nil {
		return "—"
	}
	return formatMsSigned(*cur - *base)
}

func corpusCountsLine(title string, s *CorpusSummary) string {
	if s == nil {
		return fmt.Sprintf("  %s: —", title)
	}
	return fmt.Sprintf("  %s: total=%d ok=%d failed=%d skipped=%d plain=%d buildOnly=%d",
		title, s.ModulesTotal, s.OK, s.Failed, s.Skipped, s.Plain, s.BuildOnly)
}

func renderCorpusText(b *bytes.Buffer, report *Report) {
	comp := report.CorpusSummary
	if comp == nil || comp.Current == nil {
		return
	}
	fmt.Fprintln(b, "\nTARGET runtime/test/... (runtime test corpus)")
	fmt.Fprintln(b, "  modules aggregated under runtime/test/...; per-module rows below")
	fmt.Fprintln(b, corpusCountsLine("modules current", comp.Current))
	if comp.Baseline != nil {
		fmt.Fprintln(b, corpusCountsLine("modules baseline", comp.Baseline))
		fmt.Fprintf(b, "  intersection: %d modules; added: %d; removed: %d\n",
			comp.IntersectionModules, len(comp.AddedModules), len(comp.RemovedModules))
		if len(comp.AddedModules) > 0 {
			fmt.Fprintf(b, "  added modules: %s\n", strings.Join(comp.AddedModules, ", "))
		}
		if len(comp.RemovedModules) > 0 {
			fmt.Fprintf(b, "  removed modules: %s\n", strings.Join(comp.RemovedModules, ", "))
		}
	}
	if len(comp.Current.FailedModules) > 0 {
		fmt.Fprintf(b, "  failed current: %s\n", strings.Join(comp.Current.FailedModules, ", "))
	}
	if comp.Baseline != nil && len(comp.Baseline.FailedModules) > 0 {
		fmt.Fprintf(b, "  failed baseline: %s\n", strings.Join(comp.Baseline.FailedModules, ", "))
	}
	if len(comp.Current.SkippedModules) > 0 {
		fmt.Fprintf(b, "  skipped current: %s\n", strings.Join(comp.Current.SkippedModules, ", "))
	}

	hasBase := comp.Baseline != nil
	fmt.Fprintln(b, "\n  phases (xgo intersection modules)")
	w := tabwriter.NewWriter(b, 0, 4, 2, ' ', 0)
	if hasBase {
		fmt.Fprintln(w, "    phase\tcurrent\tbaseline\tdelta")
		fmt.Fprintf(w, "    prepare\t%s\t%s\t%s\n", formatMsValue(comp.PhasesMs.Prepare.Current), formatMsValue(comp.PhasesMs.Prepare.Baseline), formatMsSigned(comp.PhasesMs.Prepare.Delta))
		fmt.Fprintf(w, "    exec\t%s\t%s\t%s\n", formatMsValue(comp.PhasesMs.Exec.Current), formatMsValue(comp.PhasesMs.Exec.Baseline), formatMsSigned(comp.PhasesMs.Exec.Delta))
		fmt.Fprintf(w, "    total\t%s\t%s\t%s\n", formatMsValue(comp.PhasesMs.Total.Current), formatMsValue(comp.PhasesMs.Total.Baseline), formatMsSigned(comp.PhasesMs.Total.Delta))
	} else {
		fmt.Fprintln(w, "    phase\tcurrent\tbaseline\tdelta")
		fmt.Fprintf(w, "    prepare\t%s\t—\t—\n", formatMsValue(comp.PhasesMs.Prepare.Current))
		fmt.Fprintf(w, "    exec\t%s\t—\t—\n", formatMsValue(comp.PhasesMs.Exec.Current))
		fmt.Fprintf(w, "    total\t%s\t—\t—\n", formatMsValue(comp.PhasesMs.Total.Current))
	}
	w.Flush()

	if hasBase {
		fmt.Fprintln(b, "\n  stats (xgo intersection modules)")
		w = tabwriter.NewWriter(b, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "    metric\tcurrent\tbaseline\tdelta")
		for _, row := range aggregateStatsRows(comp.StatsCurrent, comp.StatsBaseline) {
			fmt.Fprintf(w, "    %s\t%s\t%s\t%s\n", row.Label, row.Current, row.Baseline, row.Delta)
		}
		w.Flush()
	}

	if len(report.CorpusBenchmarks) > 0 {
		fmt.Fprintln(b, "\n  benchmarks (ns/op, B/op, allocs/op)")
		w = tabwriter.NewWriter(b, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "    benchmark\tcurrent ns/op\tbaseline ns/op\tdelta\tcurrent B/op\tbaseline B/op\tcurrent allocs/op\tbaseline allocs/op")
		for _, row := range report.CorpusBenchmarks {
			baseNs := "—"
			delta := "—"
			baseBytes := "—"
			baseAllocs := "—"
			if row.BaselineNsPerOp != nil {
				baseNs = formatFloat(*row.BaselineNsPerOp)
				delta = formatDeltaPercent(row.CurrentNsPerOp, *row.BaselineNsPerOp)
				baseBytes = formatFloatPtr(row.BaselineBytesPerOp)
				baseAllocs = formatFloatPtr(row.BaselineAllocsPerOp)
			}
			fmt.Fprintf(w, "    %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				row.Name, formatFloat(row.CurrentNsPerOp), baseNs, delta,
				formatFloatPtr(row.CurrentBytesPerOp), baseBytes,
				formatFloatPtr(row.CurrentAllocsPerOp), baseAllocs)
		}
		w.Flush()
	}

	if cur := comp.Current.Xgo; cur.MedianTotalMs != nil || cur.MaxTotalMs != nil {
		fmt.Fprintf(b, "\n  module total (xgo): current max=%s median=%s", formatMsPtr(cur.MaxTotalMs), formatMsPtr(cur.MedianTotalMs))
		if comp.Baseline != nil {
			base := comp.Baseline.Xgo
			fmt.Fprintf(b, "; baseline max=%s median=%s", formatMsPtr(base.MaxTotalMs), formatMsPtr(base.MedianTotalMs))
		}
		fmt.Fprintln(b)
	}

	if len(report.CorpusModules) > 0 {
		fmt.Fprintln(b, "\n  modules sorted by total delta (regressions first; added/removed last)")
		w = tabwriter.NewWriter(b, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "    module\tmode\tstatus\tprepare\t\texec\t\ttotal\t\tdelta\tscanned\tedits\ttrapFuncs")
		for _, row := range report.CorpusModules {
			fmt.Fprintf(w, "    %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				row.Name,
				emptyDash(row.Mode),
				row.Status,
				fmtMsPair(row.Prepare, row.BaselinePrepare),
				fmtMsPair(row.Exec, row.BaselineExec),
				fmtMsPair(row.Total, row.BaselineTotal),
				fmtTotalDelta(row.Total, row.BaselineTotal),
				fmtIntPair(row.FilesScanned, row.BaselineFilesScanned),
				fmtIntPair(row.Edits, row.BaselineEdits),
				fmtIntPair(row.TrapFuncs, row.BaselineTrapFuncs),
			)
		}
		w.Flush()
	}
}

func emptyDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

type htmlCorpusCounts struct {
	Total     int
	OK        int
	Failed    int
	Skipped   int
	Plain     int
	BuildOnly int
	MaxTotal  string
	Median    string
}

type htmlCorpusModuleRow struct {
	Name          string
	Mode          string
	Status        string
	Prepare       string
	Exec          string
	Total         string
	DeltaTotal    string
	FilesScanned  string
	Edits         string
	TrapFuncs     string
	Error         string
	BaselineError string
}

type htmlCorpusView struct {
	Current        *htmlCorpusCounts
	Baseline       *htmlCorpusCounts
	HasBaseline    bool
	Intersection   int
	Added          []string
	Removed        []string
	FailedCurrent  []string
	FailedBaseline []string
	SkippedCurrent []string
	Phases         []htmlPhaseRow
	StatsRows      []statsComparisonRow
	Benchmarks     []htmlBenchRow
	Modules        []htmlCorpusModuleRow
}

func htmlCountsFromSummary(s *CorpusSummary) *htmlCorpusCounts {
	if s == nil {
		return nil
	}
	return &htmlCorpusCounts{
		Total:     s.ModulesTotal,
		OK:        s.OK,
		Failed:    s.Failed,
		Skipped:   s.Skipped,
		Plain:     s.Plain,
		BuildOnly: s.BuildOnly,
		MaxTotal:  formatMsPtr(s.Xgo.MaxTotalMs),
		Median:    formatMsPtr(s.Xgo.MedianTotalMs),
	}
}

func buildHTMLCorpusView(report *Report) *htmlCorpusView {
	comp := report.CorpusSummary
	if comp == nil || comp.Current == nil {
		return nil
	}
	view := &htmlCorpusView{
		Current:        htmlCountsFromSummary(comp.Current),
		Baseline:       htmlCountsFromSummary(comp.Baseline),
		HasBaseline:    comp.Baseline != nil,
		Intersection:   comp.IntersectionModules,
		Added:          comp.AddedModules,
		Removed:        comp.RemovedModules,
		FailedCurrent:  comp.Current.FailedModules,
		SkippedCurrent: comp.Current.SkippedModules,
	}
	if comp.Baseline != nil {
		view.FailedBaseline = comp.Baseline.FailedModules
	}
	if view.HasBaseline {
		view.Phases = []htmlPhaseRow{
			htmlPhase("prepare", int64Ptr(comp.PhasesMs.Prepare.Current), int64Ptr(comp.PhasesMs.Prepare.Baseline)),
			htmlPhase("exec", int64Ptr(comp.PhasesMs.Exec.Current), int64Ptr(comp.PhasesMs.Exec.Baseline)),
			htmlPhase("total", int64Ptr(comp.PhasesMs.Total.Current), int64Ptr(comp.PhasesMs.Total.Baseline)),
		}
		view.StatsRows = aggregateStatsRows(comp.StatsCurrent, comp.StatsBaseline)
	} else {
		view.Phases = []htmlPhaseRow{
			htmlPhaseNoCompare("prepare", int64Ptr(comp.PhasesMs.Prepare.Current)),
			htmlPhaseNoCompare("exec", int64Ptr(comp.PhasesMs.Exec.Current)),
			htmlPhaseNoCompare("total", int64Ptr(comp.PhasesMs.Total.Current)),
		}
	}
	for _, row := range report.CorpusBenchmarks {
		hb := htmlBenchRow{
			Name:           row.Name,
			CurrentNs:      formatFloat(row.CurrentNsPerOp),
			CurrentBytes:   formatFloatPtr(row.CurrentBytesPerOp),
			CurrentAllocs:  formatFloatPtr(row.CurrentAllocsPerOp),
			BaselineNs:     "—",
			DeltaNs:        "—",
			BaselineBytes:  "—",
			BaselineAllocs: "—",
		}
		if row.BaselineNsPerOp != nil {
			hb.BaselineNs = formatFloat(*row.BaselineNsPerOp)
			hb.DeltaNs = formatDeltaPercent(row.CurrentNsPerOp, *row.BaselineNsPerOp)
			hb.BaselineBytes = formatFloatPtr(row.BaselineBytesPerOp)
			hb.BaselineAllocs = formatFloatPtr(row.BaselineAllocsPerOp)
		}
		view.Benchmarks = append(view.Benchmarks, hb)
	}
	for _, row := range report.CorpusModules {
		view.Modules = append(view.Modules, htmlCorpusModuleRow{
			Name:          row.Name,
			Mode:          emptyDash(row.Mode),
			Status:        row.Status,
			Prepare:       fmtMsPair(row.Prepare, row.BaselinePrepare),
			Exec:          fmtMsPair(row.Exec, row.BaselineExec),
			Total:         fmtMsPair(row.Total, row.BaselineTotal),
			DeltaTotal:    fmtTotalDelta(row.Total, row.BaselineTotal),
			FilesScanned:  fmtIntPair(row.FilesScanned, row.BaselineFilesScanned),
			Edits:         fmtIntPair(row.Edits, row.BaselineEdits),
			TrapFuncs:     fmtIntPair(row.TrapFuncs, row.BaselineTrapFuncs),
			Error:         row.Error,
			BaselineError: row.BaselineError,
		})
	}
	return view
}

const corpusHTMLTemplatePart = `
  {{if .Corpus}}
  <section class="section">
    <div class="target-head">
      <div><h2>runtime test corpus summary</h2><span class="hint">xgo modules phases/stats and module-level deltas; baseline totals include added/removed, sums use intersection</span></div>
    </div>
    <div class="grid">
      <div class="stat"><span class="k">modules current</span><span class="v">{{.Corpus.Current.Total}} total · {{.Corpus.Current.OK}} ok · {{.Corpus.Current.Failed}} failed · {{.Corpus.Current.Skipped}} skipped</span></div>
      {{if .Corpus.HasBaseline}}<div class="stat"><span class="k">modules baseline</span><span class="v">{{.Corpus.Baseline.Total}} total · {{.Corpus.Baseline.OK}} ok · {{.Corpus.Baseline.Failed}} failed · {{.Corpus.Baseline.Skipped}} skipped</span></div>{{end}}
      <div class="stat"><span class="k">plain / build-only</span><span class="v">{{.Corpus.Current.Plain}} plain · {{.Corpus.Current.BuildOnly}} build-only</span></div>
      {{if .Corpus.HasBaseline}}<div class="stat"><span class="k">intersection / added / removed</span><span class="v">{{.Corpus.Intersection}} / {{len .Corpus.Added}} / {{len .Corpus.Removed}}</span></div>{{end}}
      <div class="stat"><span class="k">xgo module total max / median</span><span class="v">current {{.Corpus.Current.MaxTotal}} / {{.Corpus.Current.Median}}{{if .Corpus.HasBaseline}}<br>baseline {{.Corpus.Baseline.MaxTotal}} / {{.Corpus.Baseline.Median}}{{end}}</span></div>
    </div>
    {{if .Corpus.Added}}<p class="note">added modules: {{range .Corpus.Added}}<code>{{.}}</code> {{end}}</p>{{end}}
    {{if .Corpus.Removed}}<p class="note">removed modules: {{range .Corpus.Removed}}<code>{{.}}</code> {{end}}</p>{{end}}
    {{if .Corpus.FailedCurrent}}<p class="error">failed current: {{range .Corpus.FailedCurrent}}<code>{{.}}</code> {{end}}</p>{{end}}
    {{if .Corpus.FailedBaseline}}<p class="error">failed baseline: {{range .Corpus.FailedBaseline}}<code>{{.}}</code> {{end}}</p>{{end}}
    {{if .Corpus.SkippedCurrent}}<p class="note">skipped current: {{range .Corpus.SkippedCurrent}}<code>{{.}}</code> {{end}}</p>{{end}}
    <h2 style="margin-top:16px">corpus phases (xgo intersection modules)</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Phase</th><th class="num">Current</th><th class="num">Baseline</th><th class="num">Delta</th></tr></thead>
        <tbody>{{range .Corpus.Phases}}<tr><td>{{.Name}}</td><td class="num">{{.Current}}</td><td class="num">{{.Baseline}}</td><td class="num">{{.Delta}}</td></tr>{{end}}</tbody>
      </table>
    </div>
    {{if .Corpus.StatsRows}}
    <h2 style="margin-top:16px">corpus xgo stats (xgo intersection modules)</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Metric</th><th class="num">Current</th><th class="num">Baseline</th><th class="num">Delta</th></tr></thead>
        <tbody>{{range .Corpus.StatsRows}}<tr><td class="name">{{.Label}}</td><td class="num">{{.Current}}</td><td class="num">{{.Baseline}}</td><td class="num">{{.Delta}}</td></tr>{{end}}</tbody>
      </table>
    </div>
    {{end}}
    <h2 style="margin-top:16px">modules sorted by total delta (regressions first)</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Module</th><th>Mode</th><th>Status</th><th class="num">Prepare (cur / base)</th><th class="num">Exec</th><th class="num">Total</th><th class="num">Delta total</th><th class="num">Files scanned</th><th class="num">Edits</th><th class="num">Trap funcs</th><th>Error</th></tr></thead>
        <tbody>{{range .Corpus.Modules}}<tr><td class="name">{{.Name}}</td><td>{{.Mode}}</td><td>{{.Status}}</td><td class="num">{{.Prepare}}</td><td class="num">{{.Exec}}</td><td class="num">{{.Total}}</td><td class="num">{{.DeltaTotal}}</td><td class="num">{{.FilesScanned}}</td><td class="num">{{.Edits}}</td><td class="num">{{.TrapFuncs}}</td><td>{{if .Error}}{{.Error}}{{else}}{{.BaselineError}}{{end}}</td></tr>{{end}}</tbody>
      </table>
    </div>
  </section>
  {{end}}
`
