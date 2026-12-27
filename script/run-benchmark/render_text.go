package main

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
)

func renderText(report *Report) []byte {
	var b bytes.Buffer
	fmt.Fprintln(&b, "xgo benchmark report")
	fmt.Fprintf(&b, "generated: %s\n", report.GeneratedAt)
	fmt.Fprintf(&b, "xgo: v%s %s BUILD_%d\n", report.Xgo.Version, report.Xgo.Revision, report.Xgo.Number)
	if report.CompareWith != nil {
		fmt.Fprintf(&b, "compareWith: %s -> %s (%s)\n", report.CompareWith.RequestedRef, report.CompareWith.ResolvedCommit, report.CompareWith.ResolutionMethod)
		if report.Baseline != nil {
			fmt.Fprintf(&b, "baseline: %s\n", report.Baseline.ResolvedCommit)
		}
		if report.Snapshot != nil {
			parent := report.Snapshot.ParentCommit
			if parent == "" {
				parent = "—"
			}
			fmt.Fprintf(&b, "snapshot: %s version=%s commit=%s dirty=%t parent=%s",
				report.Snapshot.Path, report.Snapshot.Version, report.Snapshot.Commit, report.Snapshot.Dirty, parent)
			if report.Snapshot.ParentVersion != "" {
				fmt.Fprintf(&b, " parentVersion=%s", report.Snapshot.ParentVersion)
			}
			fmt.Fprintln(&b)
		}
	}
	fmt.Fprintf(&b, "toolBuildMs: current=%s", formatMsPtr(&report.ToolBuildMs.Current))
	if report.ToolBuildMs.Baseline != nil {
		fmt.Fprintf(&b, " baseline=%s", formatMsPtr(report.ToolBuildMs.Baseline))
	}
	fmt.Fprintln(&b)

	renderCorpusText(&b, report)

	for _, target := range report.Targets {
		if target.Kind == "module" {
			continue
		}
		baseTarget := findBaselineTarget(report.Baseline, target)
		if target.Kind == "project" {
			fmt.Fprintf(&b, "\nTARGET %s project (%s, %s)\n", target.Name, target.Dir, target.Package)
		} else if target.Kind == "private" {
			fmt.Fprintf(&b, "\nTARGET %s private (%s)\n", target.Name, target.Package)
		} else {
			fmt.Fprintf(&b, "\nTARGET %s (%s)\n", target.Dir, target.Package)
		}
		fmt.Fprintf(&b, "status: %s\n", target.Status)
		if target.Error != "" {
			fmt.Fprintf(&b, "error: %s\n", target.Error)
		}
		if baseTarget != nil {
			fmt.Fprintf(&b, "baseline status: %s\n", baseTarget.Status)
			if baseTarget.Error != "" {
				fmt.Fprintf(&b, "baseline error: %s\n", baseTarget.Error)
			}
		}

		if target.Outcome != nil {
			fmt.Fprintln(&b, "\nOUTCOME")
			fmt.Fprintf(&b, "  current: status=%s exitCode=%d packagesOK=%d packagesFailed=%d\n",
				target.Outcome.Status, target.Outcome.ExitCode, target.Outcome.PackagesOK, target.Outcome.PackagesFailed)
			if baseTarget != nil && baseTarget.Outcome != nil {
				fmt.Fprintf(&b, "  baseline: status=%s exitCode=%d packagesOK=%d packagesFailed=%d\n",
					baseTarget.Outcome.Status, baseTarget.Outcome.ExitCode, baseTarget.Outcome.PackagesOK, baseTarget.Outcome.PackagesFailed)
			}
		}

		fmt.Fprintln(&b, "\nPHASES")
		w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
		if baseTarget != nil {
			fmt.Fprintln(w, "  phase\tcurrent\tbaseline\tdelta")
			writePhaseCompareRow(w, "prepare", target.PhasesMs.Prepare, baseTarget.PhasesMs.Prepare)
			if target.PhasesMs.Compile != nil || baseTarget.PhasesMs.Compile != nil {
				writePhaseCompareRow(w, "compile", target.PhasesMs.Compile, baseTarget.PhasesMs.Compile)
			}
			if target.PhasesMs.Run != nil || baseTarget.PhasesMs.Run != nil {
				writePhaseCompareRow(w, "run", target.PhasesMs.Run, baseTarget.PhasesMs.Run)
			}
			if target.PhasesMs.Exec != nil || baseTarget.PhasesMs.Exec != nil {
				writePhaseCompareRow(w, "exec", target.PhasesMs.Exec, baseTarget.PhasesMs.Exec)
			}
			writePhaseCompareRow(w, "total", target.PhasesMs.Total, baseTarget.PhasesMs.Total)
		} else {
			fmt.Fprintln(w, "  phase\tduration")
			fmt.Fprintf(w, "  prepare\t%s\n", formatMsPtr(target.PhasesMs.Prepare))
			if target.PhasesMs.Compile != nil {
				fmt.Fprintf(w, "  compile\t%s\n", formatMsPtr(target.PhasesMs.Compile))
			}
			if target.PhasesMs.Run != nil {
				fmt.Fprintf(w, "  run\t%s\n", formatMsPtr(target.PhasesMs.Run))
			}
			if target.PhasesMs.Exec != nil {
				fmt.Fprintf(w, "  exec\t%s\n", formatMsPtr(target.PhasesMs.Exec))
			}
			fmt.Fprintf(w, "  total\t%s\n", formatMsPtr(target.PhasesMs.Total))
		}
		w.Flush()

		if len(target.Benchmarks) > 0 || (baseTarget != nil && len(baseTarget.Benchmarks) > 0) {
			fmt.Fprintln(&b, "\nBENCHMARKS")
			w = tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
			if baseTarget != nil {
				fmt.Fprintln(w, "  benchmark\tcurrent ns/op\tbaseline ns/op\tdelta\tcurrent B/op\tbaseline B/op\tcurrent allocs/op\tbaseline allocs/op")
				for _, bench := range target.Benchmarks {
					baseBench := findBaselineBenchmark(baseTarget, bench)
					if baseBench != nil {
						fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
							bench.Name,
							formatFloat(bench.NsPerOp), formatFloat(baseBench.NsPerOp), formatDeltaPercent(bench.NsPerOp, baseBench.NsPerOp),
							formatFloatPtr(bench.BytesPerOp), formatFloatPtr(baseBench.BytesPerOp),
							formatFloatPtr(bench.AllocsPerOp), formatFloatPtr(baseBench.AllocsPerOp),
						)
					} else {
						fmt.Fprintf(w, "  %s\t%s\t—\t—\t%s\t—\t%s\t—\n",
							bench.Name, formatFloat(bench.NsPerOp), formatFloatPtr(bench.BytesPerOp), formatFloatPtr(bench.AllocsPerOp))
					}
				}
				for _, baseBench := range baseTarget.Benchmarks {
					if findBenchmarkByName(target.Benchmarks, baseBench.Name, baseBench.GOMAXPROCS) == nil {
						fmt.Fprintf(w, "  %s\t—\t%s\t—\t—\t%s\t—\t%s\n",
							baseBench.Name, formatFloat(baseBench.NsPerOp), formatFloatPtr(baseBench.BytesPerOp), formatFloatPtr(baseBench.AllocsPerOp))
					}
				}
			} else {
				fmt.Fprintln(w, "  benchmark\tsamples\tns/op\tB/op\tallocs/op")
				for _, bench := range target.Benchmarks {
					fmt.Fprintf(w, "  %s\t%d\t%s\t%s\t%s\n",
						bench.Name, bench.SampleCount, formatFloat(bench.NsPerOp), formatFloatPtr(bench.BytesPerOp), formatFloatPtr(bench.AllocsPerOp))
				}
			}
			w.Flush()
		}

		fmt.Fprintln(&b, "\nXGO STATS")
		if target.XgoStats == nil {
			fmt.Fprintln(&b, "  unavailable")
		} else {
			s := target.XgoStats
			fmt.Fprintf(&b, "  phases: setup=%s instrument=%s finish=%s prepare=%s goExec=%s total=%s statsOverhead=%s\n",
				formatMsValue(s.PhasesMs.Setup), formatMsValue(s.PhasesMs.Instrument), formatMsValue(s.PhasesMs.Finish),
				formatMsValue(s.PhasesMs.Prepare), formatMsValue(s.PhasesMs.GoExec), formatMsValue(s.PhasesMs.Total),
				formatMsValue(s.PhasesMs.StatsOverhead))
			fmt.Fprintf(&b, "  packages: loaded=%d main=%d initial=%d depOnly=%d xgo=%d allowInstrument=%d traversedMain=%d extraPkgs=%d\n",
				s.Packages.Loaded, s.Packages.Main, s.Packages.Initial, s.Packages.DepOnly, s.Packages.Xgo,
				s.Packages.AllowInstrument, s.Packages.TraversedMain, s.Packages.ExtraPkgs)
			fmt.Fprintf(&b, "  files: scanned=%d parsed=%d parseErrors=%d tooLarge=%d skippedTest=%d withEdits=%d rewritten=%d edits=%d trapFuncs=%d trapVars=%d\n",
				s.Files.Scanned, s.Files.Parsed, s.Files.ParseErrors, s.Files.TooLarge, s.Files.TestFilesSkipped,
				s.Files.WithEdits, s.Files.Rewritten, s.Files.Edits, s.Files.TrapFuncs, s.Files.TrapVars)
			fmt.Fprintf(&b, "  overlay: entries=%d replacements=%d compilerExtraPkgs=%d compilerExtraFiles=%d\n",
				s.Overlay.Entries, s.Overlay.Replacements, s.Overlay.CompilerExtraPkgs, s.Overlay.CompilerExtraFiles)
			if len(s.Caches) > 0 {
				fmt.Fprintln(&b, "  caches:")
				for _, c := range s.Caches {
					if !c.Sampled {
						fmt.Fprintf(&b, "    %-24s %s (not sampled)\n", c.Name, c.Path)
						continue
					}
					fmt.Fprintf(&b, "    %-24s before=%s after=%s delta=%s files: %d -> %d (%+d)\n",
						c.Name, formatBytesValue(c.BeforeBytes), formatBytesValue(c.AfterBytes),
						formatDeltaBytesValue(c.DeltaBytes), c.BeforeFiles, c.AfterFiles, c.DeltaFiles)
				}
			}
		}
		if baseTarget != nil {
			rows := buildStatsComparison(target.XgoStats, baseTarget.XgoStats)
			if len(rows) > 0 {
				fmt.Fprintln(&b, "\nXGO STATS COMPARISON")
				w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
				fmt.Fprintln(w, "  metric\tcurrent\tbaseline\tdelta")
				for _, row := range rows {
					fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", row.Label, row.Current, row.Baseline, row.Delta)
				}
				w.Flush()
			}
		}
	}
	return b.Bytes()
}

func writePhaseCompareRow(w *tabwriter.Writer, name string, cur, base *int64) {
	delta := "—"
	if cur != nil && base != nil {
		delta = formatMsSigned(*cur - *base)
	}
	fmt.Fprintf(w, "  %s\t%s\t%s\t%s\n", name, formatMsPtr(cur), formatMsPtr(base), delta)
}

func findBaselineTarget(baseline *BaselineReport, target TargetReport) *TargetReport {
	if baseline == nil {
		return nil
	}
	for i := range baseline.Targets {
		bt := &baseline.Targets[i]
		if bt.Name != "" && target.Name != "" && bt.Name == target.Name &&
			(bt.Kind == "" || target.Kind == "" || bt.Kind == target.Kind) {
			return bt
		}
	}
	for i := range baseline.Targets {
		bt := &baseline.Targets[i]
		if bt.Package == target.Package && bt.Dir == target.Dir {
			return bt
		}
	}
	return nil
}

func findBaselineBenchmark(baseTarget *TargetReport, bench BenchmarkReport) *BenchmarkReport {
	return findBenchmarkByName(baseTarget.Benchmarks, bench.Name, bench.GOMAXPROCS)
}

func findBenchmarkByName(benchmarks []BenchmarkReport, name string, gomaxprocs int) *BenchmarkReport {
	for i := range benchmarks {
		if benchmarks[i].Name == name && benchmarks[i].GOMAXPROCS == gomaxprocs {
			return &benchmarks[i]
		}
	}
	return nil
}

func formatMsValue(ms int64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.2fs", float64(ms)/1000)
	}
	return fmt.Sprintf("%dms", ms)
}

func formatMsPtr(p *int64) string {
	if p == nil {
		return "—"
	}
	return formatMsValue(*p)
}

func formatMsSigned(ms int64) string {
	if ms == 0 {
		return "0ms"
	}
	sign := "+"
	if ms < 0 {
		sign = "-"
		ms = -ms
	}
	return sign + formatMsValue(ms)
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}

func formatFloatPtr(p *float64) string {
	if p == nil {
		return "—"
	}
	return strconv.FormatFloat(*p, 'f', 2, 64)
}

func formatDeltaPercent(cur, base float64) string {
	if base == 0 {
		return "—"
	}
	return fmt.Sprintf("%+.2f%%", (cur-base)/base*100)
}

func formatBytesValue(n int64) string {
	if n == 0 {
		return "0 B"
	}
	const unit = 1024
	neg := n < 0
	if neg {
		n = -n
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	v := float64(n)
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	prefix := ""
	if neg {
		prefix = "-"
	}
	if i == 0 {
		return fmt.Sprintf("%s%d %s", prefix, n, units[i])
	}
	return fmt.Sprintf("%s%.2f %s", prefix, v, units[i])
}

func formatDeltaBytesValue(n int64) string {
	if n == 0 {
		return "0"
	}
	if n > 0 {
		return "+" + formatBytesValue(n)
	}
	return formatBytesValue(n)
}

var _ = strings.TrimSpace
