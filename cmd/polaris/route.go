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
	if quality == "" {
		quality = inferQuality(task)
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
			fmt.Fprintln(os.Stderr, "polaris: --run needs a task prompt.")
			return 2
		}
		resp, qerr := provider.Query(task, maxTokens)
		if qerr != nil {
			fmt.Fprintf(os.Stderr, "polaris: %s query failed: %v\n", chosen, qerr)
			return 1
		}
		response = strings.TrimSpace(resp)
	}

	if jsonOut {
		out := map[string]any{
			"task": task, "quality": quality, "local": local,
			"chosen": chosen, "reason": reason, "providers": providers,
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
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		// still show the table so the user sees what's missing
		printProviderTable(providers, "")
		return 1
	}

	fmt.Printf("route: %s  (%s)\n", chosen, reason)
	fmt.Printf("task quality: %s\n\n", quality)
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

// inferQuality guesses a task's quality tier from its wording when --quality is
// unset: deep coding work routes to the strongest model, quick transforms to
// the cheapest. Defaults to high (better to overspend than under-think).
func inferQuality(task string) string {
	t := strings.ToLower(task)
	low := []string{"summarize", "summary", "classify", "extract", "list ", "format",
		"translate", "title", "rename", "tldr", "categorize", "tag "}
	for _, kw := range low {
		if strings.Contains(t, kw) {
			return "low"
		}
	}
	return "high"
}
