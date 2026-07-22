package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/tokens"
)

// cmdTokens is the token-usage analysis verb: token spend by project, by
// session (task), by model, and overall, with cache-aware per-model cost.
// Distinct from `cost` (a single per-project dollar rollup): `tokens` is the
// breakdown -- which task/model burns the most and how cache-efficient it is.
func cmdTokens(cmd *cobra.Command, args []string) int {
	period, _ := cmd.Flags().GetString("period")
	jsonOut, _ := cmd.Flags().GetBool("json")
	bySession, _ := cmd.Flags().GetBool("by-session")
	byModel, _ := cmd.Flags().GetBool("by-model")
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
		fmt.Fprintln(os.Stderr, "commandem: `commandem tokens` accepts zero or one project pattern.")
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// Resolve the scan set: one project (if a pattern is given) or all.
	var projects []tokens.Project
	scope := ""
	if len(args) == 1 {
		p, code := resolveProject(args[0])
		if p == nil {
			return code
		}
		projects = []tokens.Project{{Name: p.Name, WorkingDir: p.WorkingDir}}
		scope = p.Name
		// A single project defaults to its by-session breakdown (the useful
		// "which task cost what" view); --by-model still overrides.
		if !byModel {
			bySession = true
		}
	} else {
		for _, c := range configs {
			projects = append(projects, tokens.Project{Name: c.Name, WorkingDir: c.WorkingDir})
		}
	}

	rep := tokens.Build(projects, since)
	rep.Period = period

	if jsonOut {
		return emitJSON(rep)
	}

	renderTokens(rep, scope, period, top, bySession, byModel)
	return 0
}

// renderTokens prints the human view. Default is the by-project rollup; flags
// switch to the by-session (task) or by-model breakdown.
func renderTokens(rep tokens.Report, scope, period string, top int, bySession, byModel bool) {
	span := "all time"
	if period != "" {
		span = "last " + period
	}
	title := "Claude token usage"
	if scope != "" {
		title += " for " + scope
	}
	fmt.Printf("%s (%s)\n\n", title, span)

	if rep.Total.Turns == 0 {
		fmt.Println("  No Claude token usage found.")
		return
	}

	switch {
	case byModel:
		fmt.Println("  By model")
		for _, r := range rep.ByModel {
			printTokenRow(r.Label, r)
		}
	case bySession:
		fmt.Println("  By session (task)")
		rows := rep.BySession
		if len(rows) > top {
			rows = rows[:top]
		}
		for _, r := range rows {
			label := r.Label
			if scope == "" {
				label = r.Project + ": " + r.Label
			}
			printTokenRow(clip(label, 40), r)
		}
		if len(rep.BySession) > top {
			fmt.Printf("  ... and %d more sessions (use -n to show more)\n", len(rep.BySession)-top)
		}
	default:
		fmt.Println("  By project")
		for _, r := range rep.ByProject {
			printTokenRow(r.Label, r)
		}
	}

	fmt.Println()
	t := rep.Total
	fmt.Printf("  Total: $%.2f  %s tokens  %d sessions  %d turns  (%.0f%% from cache)\n",
		t.CostUSD, commifyInt64(t.Usage.Total()), t.Sessions, t.Turns, t.CacheHitRate()*100)
	fmt.Println()
	fmt.Println("  (estimate vs published list pricing, cache-aware + per-model;")
	fmt.Println("   on a flat-rate plan actual spend differs -- use it for relative analysis)")
}

// printTokenRow prints one aligned row: label, cost, total tokens, cache-hit%.
func printTokenRow(label string, r tokens.Row) {
	fmt.Printf("  %-42s $%8.2f  %10s tok  %3.0f%% cache\n",
		label, r.CostUSD, commifyInt64(r.Usage.Total()), r.CacheHitRate()*100)
}
