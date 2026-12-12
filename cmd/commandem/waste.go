package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/tokens"
	"github.com/CommandemAI/commandem/internal/wasteanalysis"
)

// wasteSummary is the always-present aggregate, so a consumer gets the totals
// even when the findings LIST is filtered to high-confidence by default.
type wasteSummary struct {
	Flagged                 int     `json:"flagged"` // total flagged (all confidences)
	HighConfidence          int     `json:"high_confidence"`
	MediumConfidence        int     `json:"medium_confidence"`
	Shown                   int     `json:"shown"` // findings in the list given the filter
	EstWastedUSDShown       float64 `json:"est_wasted_usd_shown"`
	EstWastedUSDAll         float64 `json:"est_wasted_usd_all"`
	ShowingMediumConfidence bool    `json:"showing_medium_confidence"`
}

// wasteCLIReport is the --json contract: an OBJECT with the payload under named
// keys (never a bare array), additive per the CLI conventions.
type wasteCLIReport struct {
	Scope    string                  `json:"scope,omitempty"`
	Period   string                  `json:"period,omitempty"`
	Findings []wasteanalysis.Finding `json:"findings"`
	Summary  wasteSummary            `json:"summary"`
	Caveats  []string                `json:"caveats"`
}

// wasteCaveats are the honest limits, carried into --json too so a machine
// consumer grades the findings correctly (they mirror the package doc).
var wasteCaveats = []string{
	"a finding is a lead to review, not a verdict: this verb is read-only and never auto-acts",
	"the task is inferred from a session's FIRST user message, so a session that opens trivially but deepens is a false positive",
	"the complexity scorer is coarse and biased cheap (see docs/router-accuracy.md), so some appropriate spends are flagged -- medium-confidence findings especially",
	"a low-cache-hit-rate finding is judged against a turn-count-derived ideal curve, not a measured baseline, so a session that resumed after compaction or legitimately pastes large disjoint content each turn can still be flagged (see docs/cache-hit-rate-detector-accuracy.md)",
	"on a flat-rate plan the dollar figures are estimates vs list pricing, not an invoice; use them for relative analysis",
}

// cmdWaste is the usage WASTE-DETECTION verb (Mission 673): it flags Claude
// sessions showing either of two waste signals -- model-tier overspend
// (a session's model family OUTRANKS what commandem's own complexity-aware
// routing policy would have picked for its task) or low cache-hit rate (a
// session's prompt-cache hit rate falls well below what its turn count should
// plausibly achieve). Audit-shaped and OBSERVATION-ONLY -- it reads
// transcripts, never writes and never spends. By default it shows only
// HIGH-CONFIDENCE findings from either detector (the measured-clean signal;
// see the waste detector accuracy note (internal) and docs/cache-hit-rate-detector-
// accuracy.md); --all adds the noisier medium-confidence ones. See also
// `commandem tokens` (the usage breakdown it reads) and `commandem route`
// (the routing policy the model-tier detector compares against).
func cmdWaste(cmd *cobra.Command, args []string) int {
	period, _ := cmd.Flags().GetString("period")
	jsonOut, _ := cmd.Flags().GetBool("json")
	all, _ := cmd.Flags().GetBool("all")
	top, _ := cmd.Flags().GetInt("top")
	if top <= 0 {
		top = 20
	}

	var since time.Time
	if period != "" {
		var err error
		since, err = parsePeriod(period)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem waste` accepts zero or one project pattern.")
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	var projects []tokens.Project
	scope := ""
	if len(args) == 1 {
		p, code := resolveProject(args[0])
		if p == nil {
			return code
		}
		projects, _ = claudeTokenProjects(p.Name, p.WorkingDir)
		scope = p.Name
	} else {
		for _, c := range configs {
			rows, _ := claudeTokenProjects(c.Name, c.WorkingDir)
			projects = append(projects, rows...)
		}
	}

	rep := tokens.Build(projects, since)
	findings := wasteanalysis.Analyze(rep)

	// Split by confidence. High-confidence is the default surface (measured
	// clean); medium is gated behind --all.
	var high, medium []wasteanalysis.Finding
	var wastedAll float64
	for _, f := range findings {
		wastedAll += f.WastedUSD
		if f.Confidence == wasteanalysis.ConfidenceHigh {
			high = append(high, f)
		} else {
			medium = append(medium, f)
		}
	}
	shown := high
	if all {
		shown = findings // already sorted by wasted desc
	}
	var wastedShown float64
	for _, f := range shown {
		wastedShown += f.WastedUSD
	}
	summary := wasteSummary{
		Flagged: len(findings), HighConfidence: len(high), MediumConfidence: len(medium),
		Shown: len(shown), EstWastedUSDShown: wastedShown, EstWastedUSDAll: wastedAll,
		ShowingMediumConfidence: all,
	}

	if jsonOut {
		return emitJSON(wasteCLIReport{
			Scope: scope, Period: period, Findings: shown, Summary: summary, Caveats: wasteCaveats,
		})
	}

	renderWaste(rep, shown, summary, scope, period, top, all)
	return 0
}

func renderWaste(rep tokens.Report, shown []wasteanalysis.Finding, summary wasteSummary, scope, period string, top int, all bool) {
	span := "all time"
	if period != "" {
		span = "last " + period
	}
	title := "Usage waste"
	if scope != "" {
		title += " for " + scope
	}
	fmt.Printf("%s (%s)\n\n", title, span)

	if rep.Total.Turns == 0 {
		fmt.Println("  No reported Claude archive token usage found to analyze.")
		return
	}
	if summary.Flagged == 0 {
		fmt.Println("  No waste detected -- every session's model matched or undershot what its")
		fmt.Println("  task complexity warranted, and no session's cache hit rate fell below its")
		fmt.Println("  turn-count floor. (This checks overspend and low cache efficiency only.)")
		fmt.Println()
		printWasteCaveats()
		return
	}

	rows := shown
	truncated := 0
	if len(rows) > top {
		truncated = len(rows) - top
		rows = rows[:top]
	}
	for _, f := range rows {
		switch f.Kind {
		case wasteanalysis.KindLowCacheHitRate:
			fmt.Printf("  %-42s cache %5.1f%% (floor %5.1f%%)  %-6s  ~$%6.2f wasted\n",
				clip(f.Label, 42), f.CacheHitRate*100, f.ExpectedCacheHitRate*100, f.Confidence, f.WastedUSD)
		default:
			fmt.Printf("  %-42s %-6s->%-6s  %-6s  ~$%6.2f wasted  (%s)\n",
				clip(f.Label, 42), f.ActualModel, f.ExpectedModel, f.Confidence, f.WastedUSD, f.ComplexityTier)
		}
	}
	if truncated > 0 {
		fmt.Printf("  ... and %d more (use -n to show more)\n", truncated)
	}
	fmt.Println()

	fmt.Printf("  %d session(s) flagged: %d high-confidence, %d medium-confidence. Est. wasted ~$%.2f.\n",
		summary.Flagged, summary.HighConfidence, summary.MediumConfidence, summary.EstWastedUSDAll)
	if !all && summary.MediumConfidence > 0 {
		fmt.Printf("  Showing high-confidence only; %d medium-confidence finding(s) hidden (--all to show).\n", summary.MediumConfidence)
	}
	fmt.Println()
	printWasteCaveats()
}

func printWasteCaveats() {
	fmt.Println("  (observation only -- never writes, never spends, never auto-acts;")
	fmt.Println("   task complexity is inferred from each session's first message, and the")
	fmt.Println("   complexity scorer is coarse + cheap-biased, so a finding is a lead to")
	fmt.Println("   review, not a verdict. Dollar figures are list-price estimates.)")
}
