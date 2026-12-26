package main

import (
	"fmt"
	"strconv"
)

type statsComparisonRow struct {
	Group    string
	Key      string
	Label    string
	Current  string
	Baseline string
	Delta    string
}

func buildStatsComparison(current, baseline *XgoRunStats) []statsComparisonRow {
	var rows []statsComparisonRow
	addCount := func(group string, key string, get func(*XgoRunStats) int) {
		cur := "—"
		base := "—"
		delta := "—"
		if current != nil {
			cur = strconv.Itoa(get(current))
		}
		if baseline != nil {
			base = strconv.Itoa(get(baseline))
		}
		if current != nil && baseline != nil {
			delta = formatCountDelta(int64(get(current)), int64(get(baseline)))
		}
		rows = append(rows, statsComparisonRow{
			Group: group, Key: key, Label: key, Current: cur, Baseline: base, Delta: delta,
		})
	}
	addBytes := func(group string, key string, get func(*XgoRunStats) int64) {
		cur := "—"
		base := "—"
		delta := "—"
		if current != nil {
			cur = formatBytesValue(get(current))
		}
		if baseline != nil {
			base = formatBytesValue(get(baseline))
		}
		if current != nil && baseline != nil {
			delta = formatBytesDelta(get(current), get(baseline))
		}
		rows = append(rows, statsComparisonRow{
			Group: group, Key: key, Label: key, Current: cur, Baseline: base, Delta: delta,
		})
	}
	addBool := func(group string, key string, get func(*XgoRunStats) bool) {
		cur := "—"
		base := "—"
		delta := "—"
		if current != nil {
			cur = strconv.FormatBool(get(current))
		}
		if baseline != nil {
			base = strconv.FormatBool(get(baseline))
		}
		if current != nil && baseline != nil {
			if get(current) == get(baseline) {
				delta = "0"
			} else {
				delta = "changed"
			}
		}
		rows = append(rows, statsComparisonRow{
			Group: group, Key: key, Label: key, Current: cur, Baseline: base, Delta: delta,
		})
	}

	// packages
	addCount("packages", "packages.loaded", func(s *XgoRunStats) int { return s.Packages.Loaded })
	addCount("packages", "packages.main", func(s *XgoRunStats) int { return s.Packages.Main })
	addCount("packages", "packages.initial", func(s *XgoRunStats) int { return s.Packages.Initial })
	addCount("packages", "packages.depOnly", func(s *XgoRunStats) int { return s.Packages.DepOnly })
	addCount("packages", "packages.xgo", func(s *XgoRunStats) int { return s.Packages.Xgo })
	addCount("packages", "packages.allowInstrument", func(s *XgoRunStats) int { return s.Packages.AllowInstrument })
	addCount("packages", "packages.traversedMain", func(s *XgoRunStats) int { return s.Packages.TraversedMain })
	addCount("packages", "packages.extraMain", func(s *XgoRunStats) int { return s.Packages.ExtraMain })
	addCount("packages", "packages.extraPkgs", func(s *XgoRunStats) int { return s.Packages.ExtraPkgs })
	addCount("packages", "packages.recordedPkgs", func(s *XgoRunStats) int { return s.Packages.RecordedPkgs })
	addCount("packages", "packages.modeNone", func(s *XgoRunStats) int { return s.Packages.ModeNone })
	addCount("packages", "packages.modeExported", func(s *XgoRunStats) int { return s.Packages.ModeExported })
	addCount("packages", "packages.modeAll", func(s *XgoRunStats) int { return s.Packages.ModeAll })

	// files and edits
	addCount("files", "files.scanned", func(s *XgoRunStats) int { return s.Files.Scanned })
	addCount("files", "files.parsed", func(s *XgoRunStats) int { return s.Files.Parsed })
	addCount("files", "files.parseErrors", func(s *XgoRunStats) int { return s.Files.ParseErrors })
	addCount("files", "files.tooLarge", func(s *XgoRunStats) int { return s.Files.TooLarge })
	addCount("files", "files.testFilesSkipped", func(s *XgoRunStats) int { return s.Files.TestFilesSkipped })
	addCount("files", "files.withEdits", func(s *XgoRunStats) int { return s.Files.WithEdits })
	addCount("files", "files.rewritten", func(s *XgoRunStats) int { return s.Files.Rewritten })
	addCount("files", "files.edits", func(s *XgoRunStats) int { return s.Files.Edits })
	addCount("files", "files.inserts", func(s *XgoRunStats) int { return s.Files.Inserts })
	addCount("files", "files.replaces", func(s *XgoRunStats) int { return s.Files.Replaces })
	addCount("files", "files.deletes", func(s *XgoRunStats) int { return s.Files.Deletes })
	addBytes("files", "files.originalBytes", func(s *XgoRunStats) int64 { return s.Files.OriginalBytes })
	addBytes("files", "files.rewrittenBytes", func(s *XgoRunStats) int64 { return s.Files.RewrittenBytes })

	// functions and traps
	addCount("functions", "files.trapFuncs", func(s *XgoRunStats) int { return s.Files.TrapFuncs })
	addCount("functions", "files.trapVars", func(s *XgoRunStats) int { return s.Files.TrapVars })
	addCount("functions", "files.extraFiles", func(s *XgoRunStats) int { return s.Files.ExtraFiles })
	addCount("functions", "files.extraFuncs", func(s *XgoRunStats) int { return s.Files.ExtraFuncs })
	addCount("functions", "files.extraInterfaces", func(s *XgoRunStats) int { return s.Files.ExtraInterfaces })

	// overlay
	addCount("overlay", "overlay.entries", func(s *XgoRunStats) int { return s.Overlay.Entries })
	addCount("overlay", "overlay.replacements", func(s *XgoRunStats) int { return s.Overlay.Replacements })
	addCount("overlay", "overlay.compilerExtraPkgs", func(s *XgoRunStats) int { return s.Overlay.CompilerExtraPkgs })
	addCount("overlay", "overlay.compilerExtraFiles", func(s *XgoRunStats) int { return s.Overlay.CompilerExtraFiles })

	// runtime
	addBool("runtime", "runtime.linked", func(s *XgoRunStats) bool { return s.Runtime.RuntimeLinked })
	addCount("runtime", "runtime.runtimePackages", func(s *XgoRunStats) int { return s.Runtime.RuntimePackages })

	return rows
}

func formatCountDelta(cur, base int64) string {
	if cur == base {
		return "0"
	}
	d := cur - base
	if base == 0 {
		return fmt.Sprintf("%+d", d)
	}
	pct := float64(d) / float64(base) * 100
	return fmt.Sprintf("%+d (%+.1f%%)", d, pct)
}

func formatBytesDelta(cur, base int64) string {
	if cur == base {
		return "0"
	}
	d := cur - base
	delta := formatDeltaBytesValue(d)
	if base == 0 {
		return delta
	}
	pct := float64(d) / float64(base) * 100
	return fmt.Sprintf("%s (%+.1f%%)", delta, pct)
}
