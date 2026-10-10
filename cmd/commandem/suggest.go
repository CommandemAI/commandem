package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/polarisignore"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/suggest"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdSuggest proposes the developer's next chat message to their coding agent,
// derived from a project's own provider-neutral conversation inventory.
//
//   - Default (retrieval, free): surfaces relevant/frequent/recent prior
//     prompts from the project's sessions. A trailing "<query>" (e.g. the
//     current draft) makes it context-aware; embeddings sharpen it when
//     COMMANDEM_EMBED_MODEL is set.
//   - --generate (opt-in, may spend tokens): a model reads the recent
//     conversation and synthesizes fresh next-prompts, routed cost-first so it
//     prefers a free local model. The interactive analog of `autopilot --seed`.
//
// Backs the chat pane's suggestion chips; useful standalone (`commandem suggest
// <p> | ...`) too.
func cmdSuggest(cmd *cobra.Command, args []string) int {
	n, _ := cmd.Flags().GetInt("limit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	generate, _ := cmd.Flags().GetBool("generate")
	reply, _ := cmd.Flags().GetBool("reply")
	model, _ := cmd.Flags().GetString("model")
	accept, _ := cmd.Flags().GetString("accept")

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem suggest <project> [query]` needs a project.")
		return 2
	}
	pattern := args[0]
	query := strings.TrimSpace(strings.Join(args[1:], " "))
	if n <= 0 {
		n = 5
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// --accept: record that the user tapped a suggestion (the feedback signal
	// that re-ranks future retrieval toward what they pick), then exit.
	if strings.TrimSpace(accept) != "" {
		if aerr := recordAcceptFeedback(cfg.Name, accept); aerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: record feedback: %v\n", aerr)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"project": cfg.Name, "accepted": accept})
		}
		return 0
	}

	// --reply: reactive smart-replies to the assistant's LAST message (the
	// analog of a messaging app's suggested responses), distinct from the
	// next-message retrieval/generate paths below.
	if reply {
		return suggestReplies(cfg, model, n, jsonOut)
	}

	var suggestions []suggest.Suggestion
	if generate {
		prov, why, rerr := resolveSuggestProvider(model)
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
			return 1
		}
		// Recent conversation context: last turns of the newest session across
		// all readable providers and Profiles.
		var recent []sessiongraph.ConvTurn
		if sessions := gatherConversationInventory(cfg.WorkingDir, 1, 8); len(sessions) > 0 {
			recent = sessions[0].Turns
		}
		gen, gerr := suggest.Generate(context.Background(), prov, recent, cfg.Name, "", n)
		if gerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: generate via %s: %v\n", prov.Name(), gerr)
			return 1
		}
		suggestions = gen
		if !jsonOut && why != "" {
			fmt.Fprintf(os.Stderr, "commandem: generated via %s (%s)\n", prov.Name(), why)
		}
	} else {
		ignorePatterns, herr := polarisignore.Load(cfg.WorkingDir)
		if herr != nil {
			fmt.Fprintf(os.Stderr, "commandem: reading privacy filters for %s: %v\n", cfg.Name, herr)
			return 1
		}
		inventory := gatherConversationInventory(cfg.WorkingDir, 40, 200)
		prompts := suggest.HarvestPrompts(inventory, ignorePatterns)
		var embed suggest.EmbedFn
		if memory.EmbedAvailable() {
			embed = memory.Embed
		}
		suggestions = suggest.Retrieve(prompts, query, n, embed, loadAcceptFeedback())
		// Zero-spend fallback: with no prior prompts to draw on, synthesize a
		// few from recent context -- but ONLY on a free (on-device apple /
		// local) provider, so a fresh project gets useful starter chips without
		// ever silently spending cloud quota.
		if len(suggestions) == 0 && query == "" {
			if prov, ok := freeProvider(); ok {
				var recent []sessiongraph.ConvTurn
				if sessions := gatherConversationInventory(cfg.WorkingDir, 1, 8); len(sessions) > 0 {
					recent = sessions[0].Turns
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

// suggestReplies generates SHORT tap-to-send replies to the coding agent's most
// recent message. The target message comes from stdin (the menubar pipes the
// exact assistant text it is showing) or, failing that, the last assistant turn
// of the newest session. Default routing is FREE-ONLY (on-device apple / local)
// because this fires on every completed turn -- it must never silently spend
// cloud quota; an explicit --model opts into a paid provider.
func suggestReplies(cfg *registry.ProjectConfig, model string, n int, jsonOut bool) int {
	started := time.Now()
	generation := deterministicReplyGeneration()
	finish := func(reps []suggest.Suggestion) int {
		elapsed := time.Since(started).Milliseconds()
		generation.ElapsedMS = &elapsed
		return emitReplies(cfg, reps, jsonOut, generation)
	}
	if n <= 0 {
		n = 3
	}
	msg := readReplyTarget(cfg.WorkingDir)
	if strings.TrimSpace(msg) == "" {
		return finish(nil) // nothing to reply to
	}

	// HIGHEST priority: the agent's DIRECTED, machine-readable ```options block
	// (the brief directive tells it to emit one when offering a choice). Exact,
	// free, instant -- no parsing guesswork, no model. This is the reliable answer
	// to "make LLMs provide options in a format we can select/edit".
	if chips := suggest.OptionBlockChips(msg, n); len(chips) > 0 {
		return finish(chips)
	}

	// A deterministic option MENU (prose bulleted list) wins next: contextual,
	// free, instant, matches the exact choices offered. Only a NON-menu message
	// routes to the model below.
	if chips := suggest.MenuChips(msg, n); len(chips) > 0 {
		return finish(chips)
	}

	// An inline "A or B?" choice is the same idea without a bulleted list: the
	// right reply is one of the named options, so emit them as chips directly.
	// Deterministic + exact, so it beats a small model that would paraphrase the
	// options or answer the choice with a canned "Yes".
	if chips := suggest.OrChoiceChips(msg, n); len(chips) > 0 {
		return finish(chips)
	}

	// An inline ENUMERATED choice ("... (a) ... (b) ... or (c) ...") whose
	// options are long clauses: answer with the letters + "All of the above".
	if chips := suggest.LetterChoiceChips(msg, n); len(chips) > 0 {
		return finish(chips)
	}

	// A yes/no PROPOSAL ("Want me to run the probe?") gets deterministic,
	// ACTION-REFERENCING chips ("Yes, run the probe" / "No" / "Yes, but ...") on
	// the default free path. These are instant AND more specific than a small
	// on-device model, which tends to answer a proposal with a canned
	// "Yes / Maybe / No". An OPEN question ("what do you think?") returns nil
	// here and falls through to the model. An explicit --model (opted-in spend)
	// skips this so a capable model can also give a specific NEGATIVE.
	if model == "" || strings.EqualFold(model, "auto") {
		if chips := suggest.YesNoChips(msg, n); len(chips) > 0 {
			return finish(chips)
		}
	}

	// Otherwise route to a CONTEXTUAL LLM reply (on-device / local free, or an
	// explicit paid --model): the on-device model gives real answers to open
	// questions ("Commit it", "Add tests first") at no cloud spend. The yes/no
	// heuristic is the no-model fallback below.
	var prov llm.Provider
	if model != "" && !strings.EqualFold(model, "auto") {
		p, rerr := llm.Resolve(model) // explicit --model
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
			return 1
		}
		prov = p
	} else {
		// CHEAP-FIRST, not quality-first (owner 2026-09-06): a 2-6 word tap-reply
		// is a trivial task, so pay for the cheapest CAPABLE model (Haiku), never
		// Opus -- and never the weak on-device tier the old free-only cap forced.
		// Order: POLARIS_SUGGEST_MODEL override > Haiku (if claude is available) >
		// the medium route band (local/gemini before the pricier tiers) > a free
		// provider. So it's better than on-device but a fraction of Opus's cost.
		if m := strings.TrimSpace(os.Getenv("POLARIS_SUGGEST_MODEL")); m != "" {
			if p, rerr := llm.Resolve(m); rerr == nil {
				prov = p
			}
		}
		if prov == nil {
			if p, rerr := llm.Resolve("haiku"); rerr == nil && p.Available() {
				prov = p
			} else if p, _, rerr := llm.Route(llm.RoutePref{Quality: "medium"}); rerr == nil {
				prov = p
			} else if p, ok := freeProvider(); ok {
				prov = p
			}
		}
	}

	if prov != nil {
		generation = replyGenerationEvidence{Path: "generated_model", Scorer: prov.Name()}
		// Only the local/on-device paths establish no provider billing. A
		// nominal model price is not measured usage or a billing receipt.
		if prov.Name() == "apple" || prov.Name() == "local" {
			zero := int64(0)
			generation.CostKnown, generation.CostMicros = true, &zero
		}
		reps, err := suggest.SmartReplies(context.Background(), prov, msg, cfg.Name, n)
		if err != nil {
			// A per-turn nicety failing shouldn't be loud: log to stderr and fall
			// through to the deterministic yes/no fallback below.
			fmt.Fprintf(os.Stderr, "commandem: reply suggestions via %s: %v\n", prov.Name(), err)
		} else if len(reps) > 0 {
			return finish(reps)
		}
	}

	// No free model (or the LLM declined/failed): the deterministic yes/no
	// fallback, so a "Should I ...?" proposal still gets chips with zero spend.
	if chips := suggest.YesNoChips(msg, n); len(chips) > 0 {
		// Candidate extraction is deterministic, but a prior model attempt
		// may have consumed tokens. Preserve that uncertainty and latency.
		generation.Path, generation.Scorer = "deterministic", "answer_extract"
		return finish(chips)
	}
	return finish(nil)
}

// readReplyTarget returns the assistant message to reply to: piped stdin wins
// (the menubar passes the exact text on screen), else the last assistant turn
// of the newest session (standalone-CLI + test path).
func readReplyTarget(workingDir string) string {
	if fi, err := os.Stdin.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) == 0 {
		b, _ := io.ReadAll(io.LimitReader(os.Stdin, 64*1024))
		// Strip the harness's paired context blocks (<task-notification>,
		// <system-reminder>, ...) BEFORE chip generation: a session tail ending
		// in a task-notification reached the chips verbatim, so the "suggested
		// messages" echoed raw XML. Only-noise input -> no target -> no chips.
		if s := claude.StripHarnessTags(strings.TrimSpace(string(b))); s != "" {
			return s
		}
	}
	sess, _ := claude.Sessions(workingDir)
	if len(sess) == 0 {
		return ""
	}
	// We only need the LAST assistant turn, which is at the END of the
	// transcript -- so seek-read the tail, never the whole file. Reading all
	// turns (Transcript(path, 0)) turned a long (200MB+) session into a ~1s+
	// stall on the reply path; TailTurns reads just the last few. 16 turns is
	// ample slack for a trailing tool/user exchange after the assistant reply.
	turns := claude.TailTurns(sess[0].Path, 16)
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Role == "assistant" {
			if c := claude.StripHarnessTags(strings.TrimSpace(turns[i].Text)); c != "" {
				return c
			}
		}
	}
	return ""
}

// emitReplies prints reply suggestions as JSON (the same {suggestions:[...]}
// envelope the chips decode) or a terse human list.
func emitReplies(cfg *registry.ProjectConfig, reps []suggest.Suggestion, jsonOut bool, evidence ...replyGenerationEvidence) int {
	if reps == nil {
		reps = []suggest.Suggestion{}
	}
	if jsonOut {
		generation := unknownReplyGeneration()
		if len(evidence) > 0 {
			generation = evidence[0]
		}
		return emitJSON(map[string]any{
			"project":     cfg.Name,
			"reply":       true,
			"suggestions": reps,
			"generation":  generation,
		})
	}
	if len(reps) == 0 {
		fmt.Printf("%s: no reply suggestions.\n", cfg.Name)
		return 0
	}
	fmt.Printf("%s - suggested replies:\n", cfg.Name)
	for _, s := range reps {
		fmt.Printf("  - %s\n", s.Text)
	}
	return 0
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

// suggestFeedbackPath is the local, bounded log of accepted suggestion chips --
// the "help it learn from you" signal. Local-only, no model, no network.
func suggestFeedbackPath() string { return support.Path("suggest_feedback.jsonl") }

// recordAcceptFeedback appends one acceptance record (the user tapped a chip).
// Capped so the log can't grow without bound; the normalized key is stored so a
// reader boosts the SAME candidates Retrieve aggregates.
func recordAcceptFeedback(project, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	rec := struct {
		Project string `json:"project"`
		Text    string `json:"text"`
		Norm    string `json:"norm"`
		TS      string `json:"ts"`
	}{project, text, suggest.Normalize(text), time.Now().UTC().Format(time.RFC3339)}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(suggestFeedbackPath(), b, 0o644, 5000)
}

// loadAcceptFeedback aggregates the acceptance log into normalized-text -> count.
// GLOBAL across projects on purpose: a phrasing you keep tapping ("run the
// tests") transfers to every project's suggestions. Best-effort -- a missing or
// torn log just yields no boosts (nil), leaving retrieval unchanged.
func loadAcceptFeedback() map[string]int {
	f, err := os.Open(suggestFeedbackPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	counts := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var rec struct {
			Norm string `json:"norm"`
			Text string `json:"text"`
		}
		if json.Unmarshal(sc.Bytes(), &rec) != nil {
			continue // skip a torn/partial line
		}
		key := rec.Norm
		if key == "" {
			key = suggest.Normalize(rec.Text)
		}
		if key != "" {
			counts[key]++
		}
	}
	return counts
}
