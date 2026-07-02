package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/checks"
	"github.com/example-org/private-repo/internal/llm"
	"github.com/example-org/private-repo/internal/memory"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/sources/claude"
	"github.com/example-org/private-repo/internal/suggest"
)

// cmdSuggest proposes the developer's next chat message to their coding agent,
// derived from a project's OWN tracked Claude conversation history.
//
//   - Default (retrieval, free): surfaces relevant/frequent/recent prior
//     prompts from the project's sessions. A trailing "<query>" (e.g. the
//     current draft) makes it context-aware; embeddings sharpen it when
//     POLARIS_EMBED_MODEL is set.
//   - --generate (opt-in, may spend tokens): a model reads the recent
//     conversation and synthesizes fresh next-prompts, routed cost-first so it
//     prefers a free local model. The interactive analog of `autopilot --seed`.
//
// Backs the chat pane's suggestion chips; useful standalone (`polaris suggest
// <p> | ...`) too.
func cmdSuggest(cmd *cobra.Command, args []string) int {
	n, _ := cmd.Flags().GetInt("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	generate, _ := cmd.Flags().GetBool("generate")
	model, _ := cmd.Flags().GetString("model")

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris suggest <project> [query]` needs a project.")
		return 2
	}
	pattern := args[0]
	query := strings.TrimSpace(strings.Join(args[1:], " "))
	if n <= 0 {
		n = 5
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	var suggestions []suggest.Suggestion
	if generate {
		prov, why, rerr := resolveSuggestProvider(model)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", rerr)
			return 1
		}
		// Recent conversation context: last turns of the newest session.
		var recent []claude.Turn
		if sess, _ := claude.Sessions(cfg.WorkingDir); len(sess) > 0 {
			recent, _ = claude.Transcript(sess[0].Path, 8)
		}
		gen, gerr := suggest.Generate(context.Background(), prov, recent, cfg.Name, "", n)
		if gerr != nil {
			fmt.Fprintf(os.Stderr, "polaris: generate via %s: %v\n", prov.Name(), gerr)
			return 1
		}
		suggestions = gen
		if !jsonOut && why != "" {
			fmt.Fprintf(os.Stderr, "polaris: generated via %s (%s)\n", prov.Name(), why)
		}
	} else {
		prompts, herr := suggest.HarvestPrompts(cfg.WorkingDir)
		if herr != nil {
			fmt.Fprintf(os.Stderr, "polaris: reading sessions for %s: %v\n", cfg.Name, herr)
			return 1
		}
		var embed suggest.EmbedFn
		if memory.EmbedAvailable() {
			embed = memory.Embed
		}
		suggestions = suggest.Retrieve(prompts, query, n, embed)
		// Zero-spend fallback: with no prior prompts to draw on, synthesize a
		// few from recent context -- but ONLY on a free (on-device apple /
		// local) provider, so a fresh project gets useful starter chips without
		// ever silently spending cloud quota.
		if len(suggestions) == 0 && query == "" {
			if prov, ok := freeProvider(); ok {
				var recent []claude.Turn
				if sess, _ := claude.Sessions(cfg.WorkingDir); len(sess) > 0 {
					recent, _ = claude.Transcript(sess[0].Path, 8)
				}
				if gen, gerr := suggest.Generate(context.Background(), prov, recent, cfg.Name, "", n); gerr == nil {
					suggestions = gen
				}
			}
		}
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"project":     cfg.Name,
			"query":       query,
			"generated":   generate,
			"suggestions": suggestions,
		})
	}

	if len(suggestions) == 0 {
		if generate {
			fmt.Printf("%s: the model returned no suggestions.\n", cfg.Name)
		} else {
			fmt.Printf("%s: no prior prompts to suggest from yet. Try `--generate`.\n", cfg.Name)
		}
		return 0
	}
	label := "from your history"
	if generate {
		label = "generated from recent context"
	}
	fmt.Printf("%s - suggested messages (%s):\n", cfg.Name, label)
	for _, s := range suggestions {
		reason := ""
		if s.Reason != "" {
			reason = "  (" + s.Reason + ")"
		}
		fmt.Printf("  - %s%s\n", s.Text, reason)
	}
	return 0
}

// resolveSuggestProvider picks the model for --generate. Default (""/"auto")
// routes COST-FIRST (apple > local > gemini > openai > claude) so suggestions
// prefer the free on-device model and don't silently burn Claude quota; an
// explicit --model is honored as given.
func resolveSuggestProvider(model string) (llm.Provider, string, error) {
	if model == "" || strings.EqualFold(model, "auto") {
		return llm.Route(llm.RoutePref{Quality: "low"})
	}
	p, err := llm.Resolve(model)
	return p, "explicit --model", err
}

// freeProvider returns a cost-0, actually-available provider (on-device apple
// or a configured local server) for the zero-spend auto-generate fallback --
// or ok=false when only paid cloud providers are available, so the fallback
// never silently burns quota.
func freeProvider() (llm.Provider, bool) {
	// Route already returns only an AVAILABLE provider, so we must NOT re-call
	// p.Available() here -- for apple that re-spawns the `--check` subprocess a
	// second time on this interactive path. Trust Route; gate only on cost.
	p, _, err := llm.Route(llm.RoutePref{Quality: "low"})
	if err != nil || p == nil || p.CostPerMillionTokens() != 0 {
		return nil, false
	}
	return p, true
}
