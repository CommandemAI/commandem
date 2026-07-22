package main

import (
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/tokens"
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
	for _, c := range configs {
		projects = append(projects, tokens.Project{Name: c.Name, WorkingDir: c.WorkingDir})
	}
	tr := tokens.Build(projects, since)

	var rep costReport
	if period != "" {
		rep.Period = period
		rep.Since = since
	}
	for _, r := range tr.ByProject {
		rep.Projects = append(rep.Projects, rowFromTokens(r))
	}
	rep.Total = rowFromTokens(tr.Total)
	rep.Total.Name = "" // total row carries no project name

	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].EstCostUSD > rep.Projects[j].EstCostUSD
	})

	if jsonOut {
		return emitJSON(rep)
	}

	hdr := "Claude cost estimate (all time)"
	if period != "" {
		hdr = fmt.Sprintf("Claude cost estimate (last %s)", period)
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
	fmt.Println("  (cache-aware, per-model estimate vs published list pricing;")
	fmt.Println("   actual subscription spend differs. See `tokens` for the breakdown.)")
	return 0
}

func cmdCostSingle(pattern string, since time.Time, period string, jsonOut bool) int {
	p, code := resolveProject(pattern)
	if p == nil {
		return code
	}
	tr := tokens.Build([]tokens.Project{{Name: p.Name, WorkingDir: p.WorkingDir}}, since)
	row := rowFromTokens(tr.Total)
	row.Name = p.Name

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
	fmt.Println("  (cache-aware, per-model estimate vs published list pricing;")
	fmt.Println("   actual subscription spend differs. See `tokens` for the breakdown.)")
	return 0
}
