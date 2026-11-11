package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/tokens"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// costRow is one project's estimated cost, derived from Claude transcript
// token counts. The dollar figure is CACHE-AWARE and PER-MODEL (via
// internal/tokens): Opus is priced ~1.7x Sonnet, and a cache read is ~0.1x
// fresh input, so a flat rate both understated Opus-heavy work and overstated
// cache-heavy work. On a Max (flat-rate) plan actual spend differs -- treat it
// as a relative ranking, not an invoice. See `tokens` for the full by-task /
// by-model breakdown behind this rollup.
//
// The JSON shape is FROZEN (the menubar + user scripts parse it). input_tokens
// deliberately folds cache-create + cache-read into the input figure (the
// "context billed" reading it has always carried); only est_cost_usd changed
// meaning, becoming correct.
type costRow struct {
	Name            string                     `json:"name"`
	Sessions        int                        `json:"sessions"`
	InputTokens     int64                      `json:"input_tokens"`
	OutputTokens    int64                      `json:"output_tokens"`
	EstCostUSD      float64                    `json:"est_cost_usd"`
	Providers       []providerRunAccounting    `json:"providers,omitempty"`
	ArchiveAnalysis *archiveAccountingAnalysis `json:"archive_analysis,omitempty"`
}

type costReport struct {
	Period          string                    `json:"period,omitempty"`
	Since           time.Time                 `json:"since,omitempty"`
	Projects        []costRow                 `json:"projects"`
	Total           costRow                   `json:"total"`
	Providers       []providerRunAccounting   `json:"providers"`
	ArchiveAnalysis archiveAccountingAnalysis `json:"archive_analysis"`
}

// MarshalJSON omits Since when zero (no --period given) instead of
// rendering the Go zero sentinel. Checked against
// menubar/Sources/CommandemMenuBar/SpendWidget.swift's SpendWidgetEnvelope,
// which does not decode `since` at all -- safe to omit.
func (r costReport) MarshalJSON() ([]byte, error) {
	type wire costReport
	return json.Marshal(struct {
		wire
		Since *time.Time `json:"since,omitempty"`
	}{
		wire:  wire(r),
		Since: wiretime.Ptr(r.Since),
	})
}

// rowFromTokens maps a tokens engine row into the frozen costRow shape.
// input_tokens folds cache (total minus output) to preserve the field's
// long-standing "context billed" meaning; est_cost_usd is the cache-aware,
// per-model cost.
func rowFromTokens(r tokens.Row) costRow {
	return costRow{
		Name:         r.Label,
		Sessions:     r.Sessions,
		InputTokens:  r.Usage.Total() - r.Usage.Output,
		OutputTokens: r.Usage.Output,
		EstCostUSD:   r.CostUSD,
	}
}

func cmdCost(cmd *cobra.Command, args []string) int {
	period, _ := cmd.Flags().GetString("period")
	jsonOut, _ := cmd.Flags().GetBool("json")

	var since time.Time
	if period != "" {
		var err error
		since, err = parsePeriod(period)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// Single project mode.
	if len(args) == 1 {
		return cmdCostSingle(args[0], since, period, jsonOut)
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem cost` accepts zero or one project pattern.")
		return 2
	}

	// All projects mode -- one shared scan, mapped to the frozen shape.
	projects := make([]tokens.Project, 0, len(configs))
	var projectGaps []string
	for _, c := range configs {
		rows, gaps := claudeTokenProjects(c.Name, c.WorkingDir)
		projects = append(projects, rows...)
		projectGaps = append(projectGaps, gaps...)
	}
	tr := tokens.Build(projects, since)

	var rep costReport
	if period != "" {
		rep.Period = period
		rep.Since = since
	}
	legacyByProject := map[string]tokens.Row{}
	for _, row := range tr.ByProject {
		legacyByProject[row.Project] = row
	}
	for _, config := range configs {
		row := costRow{Name: config.Name}
		if legacy, ok := legacyByProject[config.Name]; ok {
			row = rowFromTokens(legacy)
		}
		row.Providers = collectProviderRunAccounting(config.Name, since)
		projectSources := tokenSourcesForProject(tr.Sources, config.Name)
		analysis := archiveAnalysis(projectSources, nil)
		row.ArchiveAnalysis = &analysis
		if row.Sessions > 0 || providerAccountingHasRuns(row.Providers) || analysis.TokenEvidence == statsUnknown {
			rep.Projects = append(rep.Projects, row)
		}
	}
	rep.Total = rowFromTokens(tr.Total)
	rep.Total.Name = "" // total row carries no project name
	rep.Providers = collectProviderRunAccounting("", since)
	rep.ArchiveAnalysis = archiveAnalysis(tr.Sources, projectGaps)

	sort.Slice(rep.Projects, func(i, j int) bool {
		if rep.Projects[i].EstCostUSD != rep.Projects[j].EstCostUSD {
			return rep.Projects[i].EstCostUSD > rep.Projects[j].EstCostUSD
		}
		return strings.ToLower(rep.Projects[i].Name) < strings.ToLower(rep.Projects[j].Name)
	})

	if jsonOut {
		return emitJSON(rep)
	}

	span := "all time"
	if period != "" {
		span = "last " + period
	}
	// LEAD with relative share + tokens, not a dollar headline. On a flat-rate
	// (Max) plan the dollar figure is an estimate vs LIST pricing, not the user's
	// bill -- an audit finding was that a "$14k" headline reads as fake and
	// erodes trust. What actually matters for a quota plan is WHICH project/task
	// burns the most, i.e. the relative share; the dollar rides along, abbreviated
	// and clearly caveated.
	renderProviderCosts(rep.Providers, "", period)
	fmt.Printf("Claude archive list-price share (%s)\n\n", span)
	if rep.ArchiveAnalysis.Partial {
		fmt.Println("  Coverage is partial; unreadable Profile/project sources are excluded.")
		for _, gap := range rep.ArchiveAnalysis.Gaps {
			fmt.Printf("  note: %s\n", gap)
		}
		fmt.Println()
	}
	archiveRows := make([]costRow, 0, len(rep.Projects))
	for _, row := range rep.Projects {
		if row.Sessions > 0 && row.ArchiveAnalysis != nil && row.ArchiveAnalysis.TokenEvidence == statsReported {
			archiveRows = append(archiveRows, row)
		}
	}
	if len(archiveRows) == 0 {
		fmt.Println("  No Claude archive usage found.")
		return 0
	}
	total := rep.Total.EstCostUSD
	maxShare := 0.0
	if total > 0 {
		maxShare = archiveRows[0].EstCostUSD / total * 100 // sorted desc, so [0] is largest
	}
	for _, p := range archiveRows {
		share := 0.0
		if total > 0 {
			share = p.EstCostUSD / total * 100
		}
		toks := p.InputTokens + p.OutputTokens
		fmt.Printf("  %-24s %4.0f%%  %-8s %9s tok   ~%s\n",
			clip(p.Name, 24), share, shareBar(share, maxShare), humanTokens(toks), abbrevUSD(p.EstCostUSD))
	}
	fmt.Println()
	fmt.Printf("  Total: %s tokens across %d sessions  (~%s vs list)\n",
		humanTokens(rep.Total.InputTokens+rep.Total.OutputTokens), rep.Total.Sessions, abbrevUSD(total))
	fmt.Println()
	fmt.Println("  Share = each project's portion of the Claude archive estimate. On a")
	fmt.Println("  flat-rate plan the $ is list-price analysis, NOT your provider bill.")
	fmt.Println("  Provider/Profile rows above are separate receipt-reported run evidence.")
	fmt.Println("  `tokens` has the by-session / by-model breakdown.")
	return 0
}

// humanTokens abbreviates a token count: 19_640_000_000 -> "19.6B".
func humanTokens(n int64) string {
	f := float64(n)
	switch {
	case f >= 1e9:
		return fmt.Sprintf("%.1fB", f/1e9)
	case f >= 1e6:
		return fmt.Sprintf("%.1fM", f/1e6)
	case f >= 1e3:
		return fmt.Sprintf("%.0fK", f/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// abbrevUSD renders a dollar estimate compactly + de-emphasized: $14293 ->
// "$14.3k", $9.40 -> "$9.40". Deliberately terse so it reads as a rough
// magnitude, not a precise invoice.
func abbrevUSD(f float64) string {
	switch {
	case f >= 1000:
		return fmt.Sprintf("$%.1fk", f/1000)
	case f >= 1:
		return fmt.Sprintf("$%.0f", f)
	default:
		return fmt.Sprintf("$%.2f", f)
	}
}

// shareBar is a small proportional bar, scaled so the LARGEST share fills it
// (relative comparison across the fleet, not an absolute-of-100% bar that would
// be a sliver when spread over a dozen projects).
func shareBar(share, maxShare float64) string {
	const width = 8
	if maxShare <= 0 {
		return ""
	}
	n := int(share/maxShare*float64(width) + 0.5)
	if n > width {
		n = width
	}
	return strings.Repeat("█", n)
}

func cmdCostSingle(pattern string, since time.Time, period string, jsonOut bool) int {
	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}
	projects, projectGaps := claudeTokenProjects(p.Name, p.WorkingDir)
	tr := tokens.Build(projects, since)
	row := rowFromTokens(tr.Total)
	row.Name = p.Name
	row.Providers = collectProviderRunAccounting(p.Name, since)
	analysis := archiveAnalysis(tr.Sources, projectGaps)
	row.ArchiveAnalysis = &analysis

	if jsonOut {
		return emitJSON(row)
	}

	span := "all time"
	if period != "" {
		span = "last " + period
	}
	renderProviderCosts(row.Providers, p.Name, period)
	fmt.Printf("Claude archive list-price analysis for %s (%s)\n\n", p.Name, span)
	if analysis.TokenEvidence != statsReported {
		fmt.Printf("  Token evidence %s; a list-price estimate is unavailable.\n", analysis.TokenEvidence)
		for _, gap := range analysis.Gaps {
			fmt.Printf("  note: %s\n", gap)
		}
		return 0
	}
	if analysis.Partial {
		fmt.Println("  Coverage is partial; unreadable Profile sources are excluded.")
		for _, gap := range analysis.Gaps {
			fmt.Printf("  note: %s\n", gap)
		}
		fmt.Println()
	}
	fmt.Printf("  sessions        %d\n", row.Sessions)
	fmt.Printf("  tokens          %s  (input incl. cache %s, output %s)\n",
		humanTokens(row.InputTokens+row.OutputTokens), commifyInt64(row.InputTokens), commifyInt64(row.OutputTokens))
	fmt.Printf("  est. vs list    ~%s\n", abbrevUSD(row.EstCostUSD))
	fmt.Println()
	fmt.Println("  The archive $ is an estimate vs LIST pricing, not your provider bill.")
	fmt.Println("  Provider/Profile rows above are separate receipt-reported run evidence.")
	fmt.Printf("  `tokens %s` has the by-session / by-model breakdown.\n", p.Name)
	return 0
}

func tokenSourcesForProject(sources []tokens.Source, project string) []tokens.Source {
	var out []tokens.Source
	for _, source := range sources {
		if source.Project == project {
			out = append(out, source)
		}
	}
	return out
}

func providerAccountingHasRuns(rows []providerRunAccounting) bool {
	for _, row := range rows {
		if row.Runs > 0 {
			return true
		}
	}
	return false
}

func renderProviderCosts(rows []providerRunAccounting, scope, period string) {
	span := "all time"
	if period != "" {
		span = "last " + period
	}
	title := "Provider/Profile reported run cost"
	if scope != "" {
		title += " for " + scope
	}
	fmt.Printf("%s (%s)\n\n", title, span)
	shown := 0
	for _, row := range rows {
		if row.Runs == 0 {
			continue
		}
		shown++
		owner := row.Identity.Provider + "@" + row.Identity.Profile
		if row.Cost.USD == nil {
			fmt.Printf("  %-28s cost not reported%s · %d run(s)\n", owner, estSuffix(row.Cost), row.Runs)
			continue
		}
		suffix := "reported"
		if row.Cost.Partial {
			suffix = fmt.Sprintf("reported; %d run(s) unknown", row.Cost.UnknownRuns)
		}
		fmt.Printf("  %-28s $%10.4f · %s\n", owner, *row.Cost.USD, suffix)
	}
	if shown == 0 {
		fmt.Println("  No finished runs with provider-reported cost telemetry.")
	}
	fmt.Println()
}
