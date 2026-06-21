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

func cmdEval(cmd *cobra.Command, args []string) int {
	execute, _ := cmd.Flags().GetBool("execute")
	modelsStr, _ := cmd.Flags().GetString("models")
	maxTokens, _ := cmd.Flags().GetInt("max-tokens") // registered as fs.Int
	if maxTokens == 0 {
		maxTokens = 1000
	}

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: eval requires a prompt argument.")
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
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 2
		}
		providers = append(providers, p)
	}

	if len(providers) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no models specified.")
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
			fmt.Fprintf(os.Stderr, "polaris: skipping %s (not configured)\n", p.Name())
			continue
		}
		available = append(available, p)
	}

	if len(available) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no models available (check API keys).")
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
