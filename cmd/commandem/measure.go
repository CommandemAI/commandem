package main

// `commandem measure` -- the context-effectiveness harness (roadmap phase 51).
// A with/without A/B over the context commandem injects (standing directives,
// recipes, memory seeds) scored by DETERMINISTIC checkers (internal/ctxeval).
// Dry-run by default (the plan is free); --execute spends provider tokens
// (confirmed once); every result appends to measurements.jsonl so evidence
// ACCUMULATES across runs, summarized by --history. The defensive claim this
// backs: commandem's injected context is MEASURED, the inert gets pruned, and
// anyone can re-run the measurement on their own machine.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

func measurementsPath() string { return support.Path("measurements.jsonl") }

// measureKind maps the positional subject to a ctxeval kind filter.
func measureKind(args []string) (string, bool) {
	if len(args) == 0 {
		return "", true
	}
	switch strings.ToLower(args[0]) {
	case "all":
		return "", true
	case "directives", "directive":
		return ctxeval.KindDirective, true
	case "recipes", "recipe":
		return ctxeval.KindRecipe, true
	case "seeds", "seed":
		return ctxeval.KindSeed, true
	}
	return "", false
}

func cmdMeasure(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	execute, _ := cmd.Flags().GetBool("execute")
	yes, _ := cmd.Flags().GetBool("yes")
	trials, _ := cmd.Flags().GetInt("trials")
	model, _ := cmd.Flags().GetString("model")
	maxTokens, _ := cmd.Flags().GetInt("max-tokens")
	history, _ := cmd.Flags().GetBool("history")

	kind, ok := measureKind(args)
	if !ok {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem measure [all|directives|recipes|seeds] [--execute]")
		return 2
	}
	tasks := ctxeval.FilterKind(ctxeval.Battery(), kind)

	if history {
		return measureHistory(tasks, jsonOut)
	}

	if !execute {
		return measurePlan(tasks, trials, model, jsonOut)
	}

	provider, why, rerr := resolveMeasureProvider(model)
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
		return 1
	}
	calls := len(tasks) * 2 * max(trials, 1)
	if !yes {
		fmt.Fprintf(os.Stderr, "About to make %d calls to %s (%s). This spends that provider's tokens/quota. Proceed? [y/N] ",
			calls, provider.Name(), why)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(os.Stderr, "Aborted (nothing spent).")
			return 0
		}
	}

	// Progress to stderr so --json keeps a clean stdout.
	results := ctxeval.Run(provider.Query, tasks, trials, provider.Name(), maxTokens, func(line string) {
		fmt.Fprintln(os.Stderr, "  "+line)
	})
	for _, r := range results {
		if b, err := json.Marshal(r); err == nil {
			_ = store.AppendLineCapped(measurementsPath(), b, 0o644, 10000)
		}
	}
	sums := ctxeval.Summarize(results, tasks)

	if jsonOut {
		return emitJSON(map[string]any{
			"model": provider.Name(), "trials": max(trials, 1),
			"results": results, "summary": sums,
		})
	}
	fmt.Printf("\nContext measurement (%s, %d trial(s) per arm):\n\n", provider.Name(), max(trials, 1))
	printMeasureSummary(sums)
	errored := 0
	for _, r := range results {
		if r.Err != "" {
			errored++
		}
	}
	if errored > 0 {
		fmt.Printf("\n%d call(s) errored (excluded from the rates above).\n", errored)
	}
	fmt.Println("\nHonest caveats: single-turn proxy tasks, small n this run (directional, not")
	fmt.Println("an effect size). Evidence accumulates in measurements.jsonl; see the whole")
	fmt.Println("record with `commandem measure --history`. Methodology: docs/measurement.md.")
	return 0
}

// resolveMeasureProvider picks the provider under measurement. Default routes
// quality-first (the claim is about the agents people actually use).
func resolveMeasureProvider(model string) (llm.Provider, string, error) {
	if model == "" || strings.EqualFold(model, "auto") {
		return llm.Route(llm.RoutePref{})
	}
	p, err := llm.Resolve(model)
	if err != nil {
		return nil, "", err
	}
	if !p.Available() {
		return nil, "", fmt.Errorf("the %s provider isn't available (configure it, or pass a different --model)", p.Name())
	}
	return p, "explicit --model", nil
}

// measurePlan is the free dry-run: the battery, each artifact's token cost, and
// the exact command that would spend. Deterministic; Route reads only
// availability, so no tokens move.
func measurePlan(tasks []ctxeval.Task, trials int, model string, jsonOut bool) int {
	calls := len(tasks) * 2 * max(trials, 1)
	providerName, why := "(none available)", ""
	if p, w, err := resolveMeasureProvider(model); err == nil {
		providerName, why = p.Name(), w
	}

	if jsonOut {
		type planTask struct {
			Task          string `json:"task"`
			Kind          string `json:"kind"`
			Artifact      string `json:"artifact"`
			ContextTokens int    `json:"context_tokens"`
			Check         string `json:"check"`
		}
		plan := make([]planTask, 0, len(tasks))
		for _, t := range tasks {
			plan = append(plan, planTask{Task: t.ID, Kind: t.Kind, Artifact: t.Artifact,
				ContextTokens: ctxeval.EstTokens(t.Context), Check: t.CheckDoc})
		}
		return emitJSON(map[string]any{
			"dry_run": true, "battery": plan, "calls": calls, "model": providerName,
		})
	}

	fmt.Println("Context measurement battery (with/without A/B, deterministic checkers):")
	fmt.Println()
	fmt.Printf("  %-12s %-19s %-26s %10s  %s\n", "KIND", "TASK", "ARTIFACT", "CTX TOKENS", "CHECK")
	for _, t := range tasks {
		fmt.Printf("  %-12s %-19s %-26s %10s  %s\n",
			t.Kind, t.ID, t.Artifact, fmt.Sprintf("~%d", ctxeval.EstTokens(t.Context)), t.CheckDoc)
	}
	fmt.Println()
	fmt.Printf("Plan: %d task(s) x 2 arms x %d trial(s) = %d provider calls (%s", len(tasks), max(trials, 1), calls, providerName)
	if why != "" {
		fmt.Printf(", %s", why)
	}
	fmt.Println(").")
	fmt.Println("Dry-run (free). Execute the A/B with:  commandem measure --execute")
	if n := len(loadMeasurements()); n > 0 {
		fmt.Printf("Accumulated evidence: %d measurement(s) on file (commandem measure --history).\n", n)
	}
	return 0
}

// measureHistory summarizes EVERY accumulated measurement -- the growing
// evidence base behind the "measured, not stockpiled" claim.
func measureHistory(tasks []ctxeval.Task, jsonOut bool) int {
	all := loadMeasurements()
	sums := ctxeval.Summarize(all, tasks)
	models := map[string]bool{}
	for _, r := range all {
		if r.Model != "" {
			models[r.Model] = true
		}
	}
	if jsonOut {
		names := make([]string, 0, len(models))
		for m := range models {
			names = append(names, m)
		}
		return emitJSON(map[string]any{"count": len(all), "models": names, "summary": sums})
	}
	if len(all) == 0 {
		fmt.Println("commandem: no measurements yet -- run `commandem measure --execute` to start the evidence base.")
		return 0
	}
	fmt.Printf("Accumulated context measurements: %d call(s), %d model(s).\n\n", len(all), len(models))
	printMeasureSummary(sums)
	return 0
}

// loadMeasurements reads measurements.jsonl, skipping unparseable lines (the
// jsonl doctrine: a torn trailing line never poisons the read).
func loadMeasurements() []ctxeval.Result {
	f, err := os.Open(measurementsPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []ctxeval.Result
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var r ctxeval.Result
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Task != "" {
			out = append(out, r)
		}
	}
	return out
}

func printMeasureSummary(sums []ctxeval.ArtifactSummary) {
	fmt.Printf("  %-28s %-11s %7s %9s %8s %11s  %s\n",
		"ARTIFACT", "KIND", "WITH", "WITHOUT", "DELTA", "CTX TOKENS", "VERDICT")
	for _, s := range sums {
		fmt.Printf("  %-28s %-11s %7s %9s %8s %11s  %s\n",
			s.Artifact, s.Kind,
			fmt.Sprintf("%d/%d", s.WithPass, s.WithN),
			fmt.Sprintf("%d/%d", s.WithoutPass, s.WithoutN),
			fmt.Sprintf("%+.0fpt", s.Delta),
			fmt.Sprintf("~%d", s.ContextTokens),
			s.Verdict)
	}
}
