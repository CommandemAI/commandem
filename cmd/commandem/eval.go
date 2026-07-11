package main

// `polaris eval` sends the same prompt to multiple models and compares
// outputs side by side. DRY-RUN by default (never sends without
// --execute). Useful for comparing model quality on a specific task.

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/llm"
)

// evalResult holds one model's response.
type evalResult struct {
	Model    string
	Response string
	Err      error
}

// runProviderCheck reports each LLM provider's readiness (the switch-safety
// check). Availability-only by default; --live sends a canary round-trip to
// every available provider and fails (exit 1) if any available one can't reply.
func runProviderCheck(live, jsonOut bool) int {
	statuses := llm.SelfCheck(live)
	if jsonOut {
		return emitJSON(map[string]any{"providers": statuses, "live": live})
	}
	fmt.Println("Provider switch-safety check:")
	allLiveOK := true
	for _, s := range statuses {
		avail := "not configured"
		if s.Available {
			avail = "available"
		}
		line := fmt.Sprintf("  %-8s  %s", s.Name, avail)
		if s.Live {
			if s.OK {
				line += fmt.Sprintf("  -> OK (%dms): %q", s.LatencyMS, s.Sample)
			} else {
				allLiveOK = false
				line += fmt.Sprintf("  -> FAILED: %s", s.Err)
			}
		}
		fmt.Println(line)
	}
	switch {
	case !live:
		fmt.Println("\nAvailability only. Add --live to send a canary round-trip to each available provider.")
	case !allLiveOK:
		fmt.Println("\nSome available providers failed the live round-trip (see above).")
		return 1
	default:
		fmt.Println("\nEvery available provider round-trips cleanly -- switching between them (and back) is safe.")
	}
	return 0
}

func cmdEval(cmd *cobra.Command, args []string) int {
	execute, _ := cmd.Flags().GetBool("execute")
	check, _ := cmd.Flags().GetBool("check")
	live, _ := cmd.Flags().GetBool("live")
	jsonOut, _ := cmd.Flags().GetBool("json")
	modelsStr, _ := cmd.Flags().GetString("models")
	maxTokens, _ := cmd.Flags().GetInt("max-tokens") // registered as fs.Int
	if maxTokens == 0 {
		maxTokens = 1000
	}

	// --check verifies each provider is ready so a model switch (claude ->
	// openai -> gemini -> local -> claude) is known-safe before you rely on
	// it. No prompt needed; --live also sends a canary round-trip.
	if check {
		return runProviderCheck(live, jsonOut)
	}

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: eval requires a prompt argument.")
		return 2
	}
	prompt := strings.Join(args, " ")

	// Parse model list.
	modelNames := strings.Split(modelsStr, ",")
	var providers []llm.Provider
	for _, name := range modelNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		p, err := llm.Resolve(name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		providers = append(providers, p)
	}

	if len(providers) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no models specified.")
		return 2
	}

	if !execute {
		// Dry-run: show availability and cost estimates.
		fmt.Println("Models:")
		availCount := 0
		for _, p := range providers {
			avail := "not configured"
			if p.Available() {
				avail = "available"
				availCount++
			}
			tokens := estimateTokens(prompt)
			cost := float64(tokens) * p.CostPerMillionTokens() / 1_000_000
			fmt.Printf("  %-8s  %s  (estimated cost: ~$%.4f for %d input tokens)\n",
				p.Name(), avail, cost, tokens)
		}
		fmt.Printf("\nPrompt (%d chars, ~%d tokens):\n", len(prompt), estimateTokens(prompt))
		if len(prompt) > 200 {
			fmt.Printf("  %s...\n", prompt[:200])
		} else {
			fmt.Printf("  %s\n", prompt)
		}
		fmt.Printf("\n%d model(s) available. Add --execute to send.\n", availCount)
		return 0
	}

	// Execute: query all available models in parallel.
	var available []llm.Provider
	for _, p := range providers {
		if !p.Available() {
			fmt.Fprintf(os.Stderr, "commandem: skipping %s (not configured)\n", p.Name())
			continue
		}
		available = append(available, p)
	}

	if len(available) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no models available (check API keys).")
		return 1
	}

	results := make([]evalResult, len(available))
	var wg sync.WaitGroup
	for i, p := range available {
		i, p := i, p
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := p.Query(prompt, maxTokens)
			results[i] = evalResult{Model: p.Name(), Response: resp, Err: err}
		}()
	}
	wg.Wait()

	// Print results.
	for _, r := range results {
		fmt.Printf("=== %s ===\n", r.Model)
		if r.Err != nil {
			fmt.Printf("Error: %v\n", r.Err)
		} else {
			fmt.Println(r.Response)
		}
		fmt.Println()
	}

	successCount := 0
	for _, r := range results {
		if r.Err == nil {
			successCount++
		}
	}
	fmt.Printf("Models: %d queried, %d succeeded. Max tokens: %d per model.\n",
		len(results), successCount, maxTokens)
	return 0
}
