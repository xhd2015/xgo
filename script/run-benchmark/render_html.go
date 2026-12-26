package main

import (
	"bytes"
	"fmt"
	"html/template"
)

type htmlPhaseRow struct {
	Name     string
	Current  string
	Baseline string
	Delta    string
}

type htmlBenchRow struct {
	Name           string
	CurrentNs      string
	BaselineNs     string
	DeltaNs        string
	CurrentBytes   string
	BaselineBytes  string
	CurrentAllocs  string
	BaselineAllocs string
}

type htmlTargetView struct {
	Name            string
	Kind            string
	Dir             string
	Package         string
	Status          string
	Error           string
	Compare         bool
	BaselineStatus  string
	BaselineError   string
	OutcomeCurrent  string
	OutcomeBaseline string
	Phases          []htmlPhaseRow
	Benchmarks      []htmlBenchRow
	XgoStats        *XgoRunStats
	CacheRows       []XgoCacheStats
	StatsRows       []statsComparisonRow
}

type htmlReportView struct {
	GeneratedAt      string
	Snapshot         *SnapshotMeta
	Xgo              XgoInfo
	CompareWith      *CompareWith
	BaselineCommit   string
	ToolBuildCurrent string
	ToolBuildBase    string
	Corpus           *htmlCorpusView
	Targets          []htmlTargetView
}

func renderHTML(report *Report) ([]byte, error) {
	view := htmlReportView{
		GeneratedAt:      report.GeneratedAt,
		Snapshot:         report.Snapshot,
		Xgo:              report.Xgo,
		CompareWith:      report.CompareWith,
		ToolBuildCurrent: formatMsPtr(&report.ToolBuildMs.Current),
	}
	if report.ToolBuildMs.Baseline != nil {
		view.ToolBuildBase = formatMsPtr(report.ToolBuildMs.Baseline)
	}
	if report.Baseline != nil {
		view.BaselineCommit = report.Baseline.ResolvedCommit
	}
	view.Corpus = buildHTMLCorpusView(report)
	for _, t := range report.Targets {
		if t.Kind == "module" {
			continue
		}
		vt := htmlTargetView{
			Name:     t.Name,
			Kind:     t.Kind,
			Dir:      t.Dir,
			Package:  t.Package,
			Status:   t.Status,
			Error:    t.Error,
			XgoStats: t.XgoStats,
		}
		if t.Outcome != nil {
			vt.OutcomeCurrent = formatOutcome(t.Outcome)
		}
		if t.XgoStats != nil {
			vt.CacheRows = t.XgoStats.Caches
		}
		bt := findBaselineTarget(report.Baseline, t)
		if bt != nil {
			vt.Compare = true
			vt.BaselineStatus = bt.Status
			vt.BaselineError = bt.Error
			vt.StatsRows = buildStatsComparison(t.XgoStats, bt.XgoStats)
			if bt.Outcome != nil {
				vt.OutcomeBaseline = formatOutcome(bt.Outcome)
			}
			vt.Phases = []htmlPhaseRow{
				htmlPhase("prepare", t.PhasesMs.Prepare, bt.PhasesMs.Prepare),
			}
			if t.PhasesMs.Compile != nil || bt.PhasesMs.Compile != nil {
				vt.Phases = append(vt.Phases, htmlPhase("compile", t.PhasesMs.Compile, bt.PhasesMs.Compile))
			}
			if t.PhasesMs.Run != nil || bt.PhasesMs.Run != nil {
				vt.Phases = append(vt.Phases, htmlPhase("run", t.PhasesMs.Run, bt.PhasesMs.Run))
			}
			if t.PhasesMs.Exec != nil || bt.PhasesMs.Exec != nil {
				vt.Phases = append(vt.Phases, htmlPhase("exec", t.PhasesMs.Exec, bt.PhasesMs.Exec))
			}
			vt.Phases = append(vt.Phases, htmlPhase("total", t.PhasesMs.Total, bt.PhasesMs.Total))
			for _, b := range t.Benchmarks {
				bb := findBaselineBenchmark(bt, b)
				row := htmlBenchRow{
					Name:          b.Name,
					CurrentNs:     formatFloat(b.NsPerOp),
					CurrentBytes:  formatFloatPtr(b.BytesPerOp),
					CurrentAllocs: formatFloatPtr(b.AllocsPerOp),
				}
				if bb != nil {
					row.BaselineNs = formatFloat(bb.NsPerOp)
					row.DeltaNs = formatDeltaPercent(b.NsPerOp, bb.NsPerOp)
					row.BaselineBytes = formatFloatPtr(bb.BytesPerOp)
					row.BaselineAllocs = formatFloatPtr(bb.AllocsPerOp)
				} else {
					row.BaselineNs = "—"
					row.DeltaNs = "—"
					row.BaselineBytes = "—"
					row.BaselineAllocs = "—"
				}
				vt.Benchmarks = append(vt.Benchmarks, row)
			}
			for _, bb := range bt.Benchmarks {
				if findBenchmarkByName(t.Benchmarks, bb.Name, bb.GOMAXPROCS) == nil {
					vt.Benchmarks = append(vt.Benchmarks, htmlBenchRow{
						Name:           bb.Name,
						CurrentNs:      "—",
						BaselineNs:     formatFloat(bb.NsPerOp),
						DeltaNs:        "—",
						CurrentBytes:   "—",
						BaselineBytes:  formatFloatPtr(bb.BytesPerOp),
						CurrentAllocs:  "—",
						BaselineAllocs: formatFloatPtr(bb.AllocsPerOp),
					})
				}
			}
		} else {
			vt.Phases = []htmlPhaseRow{
				htmlPhaseNoCompare("prepare", t.PhasesMs.Prepare),
			}
			if t.PhasesMs.Compile != nil {
				vt.Phases = append(vt.Phases, htmlPhaseNoCompare("compile", t.PhasesMs.Compile))
			}
			if t.PhasesMs.Run != nil {
				vt.Phases = append(vt.Phases, htmlPhaseNoCompare("run", t.PhasesMs.Run))
			}
			if t.PhasesMs.Exec != nil {
				vt.Phases = append(vt.Phases, htmlPhaseNoCompare("exec", t.PhasesMs.Exec))
			}
			vt.Phases = append(vt.Phases, htmlPhaseNoCompare("total", t.PhasesMs.Total))
			for _, b := range t.Benchmarks {
				vt.Benchmarks = append(vt.Benchmarks, htmlBenchRow{
					Name:          fmt.Sprintf("%s (%d samples)", b.Name, b.SampleCount),
					CurrentNs:     formatFloat(b.NsPerOp),
					CurrentBytes:  formatFloatPtr(b.BytesPerOp),
					CurrentAllocs: formatFloatPtr(b.AllocsPerOp),
				})
			}
		}
		view.Targets = append(view.Targets, vt)
	}
	t, err := template.New("benchmark-report").Funcs(template.FuncMap{
		"formatMs":   formatMsValue,
		"bytes":      formatBytesValue,
		"deltaBytes": formatDeltaBytesValue,
	}).Parse(benchmarkHTMLTemplateText)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, view); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func formatOutcome(outcome *TestOutcome) string {
	return fmt.Sprintf("status=%s exitCode=%d packagesOK=%d packagesFailed=%d", outcome.Status, outcome.ExitCode, outcome.PackagesOK, outcome.PackagesFailed)
}

func htmlPhase(name string, cur, base *int64) htmlPhaseRow {
	delta := "—"
	if cur != nil && base != nil {
		delta = formatMsSigned(*cur - *base)
	}
	return htmlPhaseRow{Name: name, Current: formatMsPtr(cur), Baseline: formatMsPtr(base), Delta: delta}
}

func htmlPhaseNoCompare(name string, cur *int64) htmlPhaseRow {
	return htmlPhaseRow{Name: name, Current: formatMsPtr(cur), Baseline: "—", Delta: "—"}
}

const benchmarkHTMLTemplateText = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>xgo benchmark report</title>
<style>
:root{--bg:#f5f6f8;--panel:#fff;--text:#111827;--muted:#6b7280;--line:#e5e7eb;--soft:#f3f4f6;--accent:#0f766e;--accent-soft:#e6f4f1;--good:#047857;--good-soft:#dff5ea;--bad:#b91c1c;--bad-soft:#fde8e8;--code-bg:#f0f2f5}
@media(prefers-color-scheme:dark){:root{--bg:#0b0f14;--panel:#121821;--text:#e8edf3;--muted:#8b98a9;--line:#263140;--soft:#1a2330;--accent:#5eead4;--accent-soft:#10302c;--good:#6ee7b7;--good-soft:#113226;--bad:#fca5a5;--bad-soft:#3a1b1b;--code-bg:#1b2431}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--text);font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Arial,sans-serif}code,.num{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,"Liberation Mono",monospace}code{font-size:.86em;background:var(--code-bg);padding:.12em .38em;border-radius:5px;overflow-wrap:anywhere}.wrap{max-width:1080px;margin:0 auto;padding:20px 14px 44px}.topline{display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin-bottom:12px}.brand{display:inline-block;padding:3px 9px;border-radius:7px;background:var(--accent);color:var(--panel);font-weight:700;font-size:13px}.crib{color:var(--muted);font-size:12.5px;font-weight:600;text-transform:uppercase;letter-spacing:.04em}h1{margin:0 0 6px;font-size:clamp(22px,5vw,30px);line-height:1.2}.sub{margin:0;color:var(--muted);font-size:13.5px;overflow-wrap:anywhere}.section{margin-top:24px;background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:14px;min-width:0}.section h2{margin:0 0 8px;font-size:17px}.target-head{display:flex;flex-wrap:wrap;justify-content:space-between;gap:8px;align-items:baseline}.badge{display:inline-block;padding:2px 7px;border-radius:999px;font-size:11.5px;font-weight:650}.good{color:var(--good);background:var(--good-soft)}.bad{color:var(--bad);background:var(--bad-soft)}.hint{color:var(--muted);font-size:12.5px}.error{color:var(--bad);word-break:break-word;font-size:13px;margin:6px 0}.table-wrap{width:100%;overflow-x:auto;border:1px solid var(--line);border-radius:10px;margin-top:10px}table{width:100%;min-width:620px;border-collapse:collapse;font-size:13px}th,td{padding:8px 10px;border-bottom:1px solid var(--line);text-align:left;vertical-align:top}tr:last-child td{border-bottom:0}th{background:var(--soft);color:var(--muted);font-size:11.5px;text-transform:uppercase;letter-spacing:.03em;white-space:nowrap}th.num,td.num{text-align:right;white-space:nowrap}.name{font-weight:600}.grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;margin-top:10px}.stat{background:var(--soft);border-radius:8px;padding:8px 10px;min-width:0}.stat .k{display:block;color:var(--muted);font-size:11.5px}.stat .v{display:block;font-weight:650;font-size:14px;overflow-wrap:anywhere}.note{margin:8px 0 0;color:var(--muted);font-size:12.5px}details{margin-top:18px;background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:12px 14px}summary{cursor:pointer;font-weight:650}ul{margin:8px 0 0;padding-left:18px;color:var(--muted);font-size:13px}footer{margin-top:22px;padding-top:10px;border-top:1px solid var(--line);color:var(--muted);font-size:12px;display:flex;flex-wrap:wrap;justify-content:space-between;gap:4px 14px}@media(min-width:700px){.wrap{padding:34px 24px 56px}.grid{grid-template-columns:repeat(4,minmax(0,1fr))}}
</style>
</head>
<body>
<div class="wrap">
  <div class="topline"><span class="brand">xgo</span><span class="crib">benchmark report</span></div>
  <h1>xgo benchmark report</h1>
  <p class="sub">
    generated <code>{{.GeneratedAt}}</code> · xgo <code>v{{.Xgo.Version}} {{.Xgo.Revision}} BUILD_{{.Xgo.Number}}</code>
    · tool build current <code>{{.ToolBuildCurrent}}</code>{{if .ToolBuildBase}} baseline <code>{{.ToolBuildBase}}</code>{{end}}
    {{if .CompareWith}}<br>compare with <code>{{.CompareWith.RequestedRef}}</code> → <code>{{.CompareWith.ResolvedCommit}}</code> ({{.CompareWith.ResolutionMethod}}){{end}}
    {{if .Snapshot}}<br>snapshot <code>{{.Snapshot.Path}}</code> version <code>{{.Snapshot.Version}}</code> commit <code>{{.Snapshot.Commit}}</code> dirty <code>{{.Snapshot.Dirty}}</code> parent <code>{{if .Snapshot.ParentCommit}}{{.Snapshot.ParentCommit}}{{else}}—{{end}}</code>{{end}}
  </p>

  {{if .Corpus}}
  <section class="section">
    <div class="target-head">
      <div><h2>runtime/test/... <span class="hint">· runtime test corpus summary</span></h2><span class="hint">all runtime/test modules and subpackages aggregated here; baseline totals include added/removed, sums use intersection</span></div>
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
    {{if .Corpus.Benchmarks}}
    <h2 style="margin-top:16px">corpus benchmarks (ns/op)</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Benchmark</th><th class="num">Current ns/op</th><th class="num">Baseline ns/op</th><th class="num">Delta</th><th class="num">Current B/op</th><th class="num">Baseline B/op</th><th class="num">Current allocs/op</th><th class="num">Baseline allocs/op</th></tr></thead>
        <tbody>{{range .Corpus.Benchmarks}}<tr><td class="name">{{.Name}}</td><td class="num">{{.CurrentNs}}</td><td class="num">{{.BaselineNs}}</td><td class="num">{{.DeltaNs}}</td><td class="num">{{.CurrentBytes}}</td><td class="num">{{.BaselineBytes}}</td><td class="num">{{.CurrentAllocs}}</td><td class="num">{{.BaselineAllocs}}</td></tr>{{end}}</tbody>
      </table>
    </div>
    {{end}}
    <details>
      <summary>modules sorted by total delta (regressions first) · {{len .Corpus.Modules}} modules</summary>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Module</th><th>Mode</th><th>Status</th><th class="num">Prepare (cur / base)</th><th class="num">Exec</th><th class="num">Total</th><th class="num">Delta total</th><th class="num">Files scanned</th><th class="num">Edits</th><th class="num">Trap funcs</th><th>Error</th></tr></thead>
          <tbody>{{range .Corpus.Modules}}<tr><td class="name">{{.Name}}</td><td>{{.Mode}}</td><td>{{.Status}}</td><td class="num">{{.Prepare}}</td><td class="num">{{.Exec}}</td><td class="num">{{.Total}}</td><td class="num">{{.DeltaTotal}}</td><td class="num">{{.FilesScanned}}</td><td class="num">{{.Edits}}</td><td class="num">{{.TrapFuncs}}</td><td>{{if .Error}}{{.Error}}{{else}}{{.BaselineError}}{{end}}</td></tr>{{end}}</tbody>
        </table>
      </div>
    </details>
  </section>
  {{end}}
  {{range .Targets}}
  <section class="section">
    <div class="target-head">
      <div><h2>{{if .Name}}{{.Name}} · {{end}}{{.Dir}}</h2><span class="hint">{{.Kind}} · {{.Package}}</span></div>
      <div><span class="badge {{if eq .Status "ok"}}good{{else}}bad{{end}}">{{.Status}}</span>{{if .Compare}} <span class="hint">baseline: {{.BaselineStatus}}{{if .BaselineError}} — {{.BaselineError}}{{end}}</span>{{end}}</div>
    </div>
    {{if .Error}}<p class="error">error: {{.Error}}</p>{{end}}
    {{if .OutcomeCurrent}}
    <div class="grid">
      <div class="stat"><span class="k">outcome current</span><span class="v">{{.OutcomeCurrent}}</span></div>
      {{if .OutcomeBaseline}}<div class="stat"><span class="k">outcome baseline</span><span class="v">{{.OutcomeBaseline}}</span></div>{{end}}
    </div>
    {{end}}
    <div class="table-wrap">
      <table>
        <thead><tr><th>Phase</th><th class="num">Current</th><th class="num">Baseline</th><th class="num">Delta</th></tr></thead>
        <tbody>{{range .Phases}}<tr><td>{{.Name}}</td><td class="num">{{.Current}}</td><td class="num">{{.Baseline}}</td><td class="num">{{.Delta}}</td></tr>{{end}}</tbody>
      </table>
    </div>
    {{if .Benchmarks}}
    <div class="table-wrap">
      <table>
        <thead><tr><th>Benchmark</th><th class="num">Current ns/op</th><th class="num">Baseline ns/op</th><th class="num">Delta</th><th class="num">Current B/op</th><th class="num">Baseline B/op</th><th class="num">Current allocs/op</th><th class="num">Baseline allocs/op</th></tr></thead>
        <tbody>{{range .Benchmarks}}<tr><td class="name">{{.Name}}</td><td class="num">{{.CurrentNs}}</td><td class="num">{{.BaselineNs}}</td><td class="num">{{.DeltaNs}}</td><td class="num">{{.CurrentBytes}}</td><td class="num">{{.BaselineBytes}}</td><td class="num">{{.CurrentAllocs}}</td><td class="num">{{.BaselineAllocs}}</td></tr>{{end}}</tbody>
      </table>
    </div>
    {{end}}
    <h2 style="margin-top:16px">xgo internal stats</h2>
    {{if .XgoStats}}
    <div class="grid">
      <div class="stat"><span class="k">packages loaded / traversed</span><span class="v">{{.XgoStats.Packages.Loaded}} / {{.XgoStats.Packages.TraversedMain}}</span></div>
      <div class="stat"><span class="k">files rewritten / edits</span><span class="v">{{.XgoStats.Files.Rewritten}} / {{.XgoStats.Files.Edits}}</span></div>
      <div class="stat"><span class="k">trap funcs / vars</span><span class="v">{{.XgoStats.Files.TrapFuncs}} / {{.XgoStats.Files.TrapVars}}</span></div>
      <div class="stat"><span class="k">xgo prepare / goExec</span><span class="v">{{formatMs .XgoStats.PhasesMs.Prepare}} / {{formatMs .XgoStats.PhasesMs.GoExec}}</span></div>
    </div>
    {{if .CacheRows}}
    <div class="table-wrap">
      <table>
        <thead><tr><th>Cache</th><th class="num">Before</th><th class="num">After</th><th class="num">Δ</th><th class="num">Files Δ</th></tr></thead>
        <tbody>{{range .CacheRows}}<tr><td><span class="name">{{.Name}}</span><code>{{.Path}}</code></td>{{if .Sampled}}<td class="num">{{bytes .BeforeBytes}}</td><td class="num">{{bytes .AfterBytes}}</td><td class="num">{{deltaBytes .DeltaBytes}}</td><td class="num">{{.DeltaFiles}}</td>{{else}}<td class="num">—</td><td class="num">—</td><td class="num">not sampled</td><td class="num">—</td>{{end}}</tr>{{end}}</tbody>
      </table>
    </div>
    {{end}}
    {{else}}
    <p class="note">xgo internal stats unavailable for this target.</p>
    {{end}}
    {{if .StatsRows}}
    <h2 style="margin-top:16px">xgo internal stats comparison</h2>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Metric</th><th class="num">Current</th><th class="num">Baseline</th><th class="num">Delta</th></tr></thead>
        <tbody>{{range .StatsRows}}<tr><td class="name">{{.Label}}</td><td class="num">{{.Current}}</td><td class="num">{{.Baseline}}</td><td class="num">{{.Delta}}</td></tr>{{end}}</tbody>
      </table>
    </div>
    {{end}}
  </section>
  {{end}}

  <details>
    <summary>Report metadata</summary>
    <ul>
      <li>Format selected by <code>-o FILE</code> extension: <code>.json</code>, <code>.html</code>, <code>.txt</code> or no suffix (plaintext).</li>
      <li>Compile phase runs <code>xgo test --xgo-stats &lt;tmp.json&gt; --project-dir &lt;module-dir&gt; -c -o &lt;bin&gt; &lt;package&gt;</code>; benchmark flags go only to the compiled test binary.</li>
      <li>Benchmark samples use median for aggregate ns/op, B/op, allocs/op and retain raw samples.</li>
      <li>Baseline without <code>--xgo-stats</code> leaves internal stats unavailable; no log-debug parsing is attempted.</li>
    </ul>
  </details>
  <footer><span>xgo benchmark report · schema v1</span><span>self-contained HTML</span></footer>
</div>
</body>
</html>
`
