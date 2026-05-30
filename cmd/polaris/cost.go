package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources/claude"
)

// costRow is one project's estimated cost, derived from Claude
// transcript token counts. Cost estimation uses Anthropic's published
// per-token pricing as a proxy; actual subscription spend may differ
// (Max plans are usage-based with an included allowance).
type costRow struct {
	Name         string  `json:"name"`
	Sessions     int     `json:"sessions"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	EstCostUSD   float64 `json:"est_cost_usd"`
}

type costReport struct {
	Period   string    `json:"period,omitempty"`
	Since    time.Time `json:"since,omitempty"`
	Projects []costRow `json:"projects"`
	Total    costRow   `json:"total"`
}

// Sonnet pricing (the most common model for polaris chat/ask). These
// are rough estimates for directional "which project costs the most"
// ranking, not invoicing. Updated when Anthropic publishes new rates.
const (
	inputPricePer1M  = 3.0  // USD per 1M input tokens (Sonnet 4)
	outputPricePer1M = 15.0 // USD per 1M output tokens (Sonnet 4)
)

func estimateCost(inputTokens, outputTokens int64) float64 {
	return float64(inputTokens)/1e6*inputPricePer1M +
		float64(outputTokens)/1e6*outputPricePer1M
}

func cmdCost(args []string) int {
	fs := flag.NewFlagSet("cost", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris cost [--period <duration>] [--json] [<pattern>]")
		fmt.Fprintln(fs.Output(),
			"  Estimated Claude cost per project from transcript token counts.")
		fmt.Fprintln(fs.Output(),
			"  Uses published Sonnet per-token pricing as a proxy; actual")
		fmt.Fprintln(fs.Output(),
			"  subscription spend may differ. See `polaris usage` for raw stats.")
		fs.PrintDefaults()
	}
	period := fs.String("period", "", "Lookback period (e.g. 7d, 30d, 168h). Empty = all time.")
	jsonOut := fs.Bool("json", false, "Emit machine-readable JSON.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	var since time.Time
	if *period != "" {
		var err error
		since, err = parsePeriod(*period)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 2
		}
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	rest := fs.Args()

	// Single project mode.
	if len(rest) == 1 {
		return cmdCostSingle(rest[0], configs, since, *period, *jsonOut)
	}
	if len(rest) > 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris cost` accepts zero or one project pattern.")
		return 2
	}

	// All projects mode.
	var rep costReport
	if *period != "" {
		rep.Period = *period
		rep.Since = since
	}

	for _, c := range configs {
		row := buildCostRow(c.Name, c.WorkingDir, since)
		if row.Sessions > 0 {
			rep.Projects = append(rep.Projects, row)
		}
		rep.Total.Sessions += row.Sessions
		rep.Total.InputTokens += row.InputTokens
		rep.Total.OutputTokens += row.OutputTokens
		rep.Total.EstCostUSD += row.EstCostUSD
	}

	// Sort by estimated cost descending.
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].EstCostUSD > rep.Projects[j].EstCostUSD
	})

	if *jsonOut {
		return emitJSON(rep)
	}

	hdr := "Claude cost estimate (all time)"
	if *period != "" {
		hdr = fmt.Sprintf("Claude cost estimate (last %s)", *period)
	}
	fmt.Println(hdr)
	fmt.Println()
	if len(rep.Projects) == 0 {
		fmt.Println("  No Claude sessions found.")
		return 0
	}
	for _, p := range rep.Projects {
		fmt.Printf("  %-26s $%.2f  (%d sessions)\n", p.Name, p.EstCostUSD, p.Sessions)
	}
	fmt.Println()
	fmt.Printf("  Total: $%.2f across %d sessions\n", rep.Total.EstCostUSD, rep.Total.Sessions)
	fmt.Println()
	fmt.Println("  (estimate based on published Sonnet per-token pricing;")
	fmt.Println("   actual subscription spend may differ)")
	return 0
}

func cmdCostSingle(pattern string, configs []registry.ProjectConfig, since time.Time, period string, jsonOut bool) int {
	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}
	row := buildCostRow(p.Name, p.WorkingDir, since)

	if jsonOut {
		return emitJSON(row)
	}

	hdr := fmt.Sprintf("Claude cost estimate for %s (all time)", p.Name)
	if period != "" {
		hdr = fmt.Sprintf("Claude cost estimate for %s (last %s)", p.Name, period)
	}
	fmt.Println(hdr)
	fmt.Println()
	fmt.Printf("  sessions        %d\n", row.Sessions)
	fmt.Printf("  input tokens    %s\n", commifyInt64(row.InputTokens))
	fmt.Printf("  output tokens   %s\n", commifyInt64(row.OutputTokens))
	fmt.Printf("  est. cost       $%.2f\n", row.EstCostUSD)
	fmt.Println()
	fmt.Println("  (estimate based on published Sonnet per-token pricing;")
	fmt.Println("   actual subscription spend may differ)")
	return 0
}

func buildCostRow(name, workingDir string, since time.Time) costRow {
	var st claude.Stats
	if since.IsZero() {
		var err error
		st, err = claude.Aggregate(workingDir)
		if err != nil {
			return costRow{Name: name}
		}
	} else {
		_, window, err := claude.AggregateWindowRange(workingDir, since, time.Time{})
		if err != nil {
			return costRow{Name: name}
		}
		st = window
	}
	return costRow{
		Name:         name,
		Sessions:     st.Sessions,
		InputTokens:  st.InputTokens,
		OutputTokens: st.OutputTokens,
		EstCostUSD:   estimateCost(st.InputTokens, st.OutputTokens),
	}
}
