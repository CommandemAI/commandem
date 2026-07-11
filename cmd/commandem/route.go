package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/llm"
)

// cmdRoute is polaris's model router surfaced as a verb: given a task, it picks
// the best AVAILABLE provider by policy (quality-first, or cheapest with
// --quality low; --local forces no cloud egress; --max-cost caps spend) and
// explains the choice. It is the inspectable side of `--model auto`, which every
// llm verb (eval/review/brief-me/...) accepts. With --run it sends the task to
// the chosen provider and prints the reply.
//
// Routing reads only each provider's availability + cost -- no tokens spent
// unless you pass --run.
func cmdRoute(cmd *cobra.Command, args []string) int {
	quality, _ := cmd.Flags().GetString("quality")
	local, _ := cmd.Flags().GetBool("local")
	maxCost, _ := cmd.Flags().GetFloat64("max-cost")
	run, _ := cmd.Flags().GetBool("run")
	maxTokens, _ := cmd.Flags().GetInt("max-tokens")
	jsonOut, _ := cmd.Flags().GetBool("json")

	task := strings.TrimSpace(strings.Join(args, " "))
	// Complexity-aware: with no explicit --quality, estimate the task's tier
	// (free, no model) and route accordingly -- trivial work to a cheap/on-device
	// model, hard work to the strongest. With a task but forced --quality, we
	// still estimate for display so the choice is inspectable.
	var cx *llm.Complexity
	if task != "" {
		c := llm.EstimateComplexity(task)
		cx = &c
		if quality == "" {
			quality = llm.QualityForTier(c.Tier)
		}
	}
	if quality == "" {
		quality = "high" // no task to estimate from: default to strongest
	}

	pref := llm.RoutePref{Quality: quality, Local: local, MaxCost: maxCost}
	provider, reason, err := llm.Route(pref)

	// Provider availability table (no spend).
	var providers []providerRow
	for _, name := range llm.Models() {
		p, rerr := llm.Resolve(name)
		if rerr != nil {
			continue
		}
		providers = append(providers, providerRow{name, p.Available(), p.CostPerMillionTokens()})
	}

	chosen := ""
	if err == nil {
		chosen = provider.Name()
	}

	var response string
	if run && err == nil {
		if task == "" {
			fmt.Fprintln(os.Stderr, "commandem: --run needs a task prompt.")
			return 2
		}
		resp, qerr := provider.Query(task, maxTokens)
		if qerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s query failed: %v\n", chosen, qerr)
			return 1
		}
		response = strings.TrimSpace(resp)
	}

	if jsonOut {
		out := map[string]any{
			"task": task, "quality": quality, "local": local,
			"chosen": chosen, "reason": reason, "providers": providers,
		}
		if cx != nil {
			out["complexity"] = cx
		}
		if note := llm.LocalAdequacyNote(quality); note != "" && chosen == "local" {
			out["local_note"] = note
		}
		if err != nil {
			out["error"] = err.Error()
		}
		if run && response != "" {
			out["response"] = response
		}
		return emitJSON(out)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		// still show the table so the user sees what's missing
		printProviderTable(providers, "")
		return 1
	}

	fmt.Printf("route: %s  (%s)\n", chosen, reason)
	if cx != nil {
		fmt.Printf("task quality: %s  (complexity %s)\n", quality, cx.Reason)
	} else {
		fmt.Printf("task quality: %s\n", quality)
	}
	if note := llm.LocalAdequacyNote(quality); note != "" && chosen == "local" {
		fmt.Printf("note: %s\n", note)
	}
	fmt.Println()
	printProviderTable(providers, chosen)
	if run {
		fmt.Printf("\n--- %s response ---\n%s\n", chosen, response)
	} else if task != "" {
		fmt.Printf("\n(re-run with --run to send the task to %s)\n", chosen)
	}
	return 0
}

// providerRow is one provider's routing-relevant state for the table + --json.
type providerRow struct {
	Name      string  `json:"name"`
	Available bool    `json:"available"`
	Cost      float64 `json:"cost_per_1m"`
}

func printProviderTable(providers []providerRow, chosen string) {
	for _, p := range providers {
		mark := " "
		if p.Name == chosen {
			mark = "*"
		}
		status := "not configured"
		if p.Available {
			status = "available"
		}
		fmt.Printf("  %s %-8s $%5.2f/1M  %s\n", mark, p.Name, p.Cost, status)
	}
}
