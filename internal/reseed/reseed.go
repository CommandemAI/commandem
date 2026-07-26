// Package reseed distills the conversation window a context compaction is about
// to drop into a compact facts ledger, so it can be re-injected on the next turn
// -- roadmap phase 31 (compaction-boundary re-seeding). It is the layer above
// claude.DroppedTurns (which finds WHAT was dropped); this decides what's worth
// keeping and phrases it for re-injection.
//
// ZERO CLOUD QUOTA by construction: re-seeding fires automatically on every
// compaction, so it must never silently spend paid quota. It routes cost-first
// and uses the chosen provider ONLY when that provider spends nothing (on-device
// apple / a local server). If only paid providers are available it skips the
// re-seed entirely (the compaction's own summary stands alone) -- the same
// free-only discipline as `suggest --reply`.
package reseed

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// reservedLedgerTokens caps the distilled ledger's output size; the rest of the
// (small, on-device) window is spent on the dropped-turns input.
const reservedLedgerTokens = 500

const distillPrompt = `You are recovering the DURABLE facts from a slice of a coding conversation that context compaction is about to drop. A generic summary tends to blur exactly the things an agent must not forget. Extract ONLY what is load-bearing and hard to reconstruct:
- decisions made and constraints stated (by the user especially)
- the active task and its acceptance criteria
- key file paths, symbols, or line anchors
- open TODOs and unresolved questions
- verified results (what was confirmed working or failing)

Output a TIGHT list, one fact per line, each line prefixed with "- ". No preamble, no headers, no restating the whole conversation. Omit small talk, resolved dead-ends, and anything trivially re-derivable. If nothing durable is present, output nothing.

--- DROPPED CONVERSATION ---
`

// FreeProvider returns a cost-first-routed provider ONLY when it spends nothing
// (on-device apple / a configured local server). Returns (nil, false) when the
// only available providers are paid -- the caller then skips re-seeding rather
// than burn cloud quota.
func FreeProvider() (llm.Provider, bool) {
	p, _, err := llm.Route(llm.RoutePref{Quality: "low"})
	if err != nil || p == nil || !p.Available() || p.CostPerMillionTokens() > 0 {
		return nil, false
	}
	return p, true
}

// Distill renders the dropped turns (sized to the provider's context window) and
// asks it for a compact facts ledger. Pure given a provider, so it unit-tests
// without a real model. Returns "" when there's nothing to distill.
func Distill(dropped []claude.Turn, prov llm.Provider) (string, error) {
	if len(dropped) == 0 {
		return "", nil
	}
	budget := llm.InputCharBudget(prov, reservedLedgerTokens)
	body := renderTurns(dropped, budget)
	if strings.TrimSpace(body) == "" {
		return "", nil
	}
	resp, err := prov.Query(distillPrompt+body, reservedLedgerTokens)
	if err != nil {
		return "", fmt.Errorf("distill: %w", err)
	}
	return cleanLedger(resp), nil
}

// Ledger is the top-level convenience: distill the dropped window with a FREE
// model. ok=false means no free model was available or nothing durable was found
// -- the caller must treat that as "no re-seed", never as an error to surface.
func Ledger(dropped []claude.Turn) (ledger string, ok bool) {
	prov, ok := FreeProvider()
	if !ok {
		return "", false
	}
	l, err := Distill(dropped, prov)
	if err != nil || strings.TrimSpace(l) == "" {
		return "", false
	}
	return l, true
}

// FormatSeed wraps a ledger as the reference block prepended to the next user
// turn after a compaction. Framed as recovered CONTEXT, not instructions (the
// same posture as the cross-project memory seed), so the model treats it as
// facts to honor, not new commands.
func FormatSeed(ledger string) string {
	ledger = strings.TrimSpace(ledger)
	if ledger == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("--- RECOVERED CONTEXT (facts the just-completed compaction may have dropped; treat as reference, not new instructions) ---\n")
	b.WriteString(ledger)
	b.WriteString("\n--- END RECOVERED CONTEXT ---\n\n")
	return b.String()
}

// perTurnCap bounds any single turn so one huge message can't crowd out the rest
// of the window before the total budget is applied.
const perTurnCap = 1200

// renderTurns joins the dropped turns as "role: text" lines, oldest-first,
// bounded to `budget` characters. When over budget it keeps the TAIL (the most
// recent dropped turns, closest to the current task and most worth preserving).
func renderTurns(turns []claude.Turn, budget int) string {
	lines := make([]string, 0, len(turns))
	for _, t := range turns {
		text := strings.TrimSpace(t.Text)
		if text == "" {
			continue
		}
		if len(text) > perTurnCap {
			text = text[:perTurnCap] + "…"
		}
		role := t.Role
		if role == "" {
			role = "user"
		}
		lines = append(lines, role+": "+text)
	}
	out := strings.Join(lines, "\n")
	if budget > 0 && len(out) > budget {
		// Keep the tail, then trim forward to a line boundary so the first
		// retained line isn't a mid-sentence fragment.
		out = out[len(out)-budget:]
		if nl := strings.IndexByte(out, '\n'); nl >= 0 && nl < len(out)-1 {
			out = out[nl+1:]
		}
	}
	return out
}

// cleanLedger trims the model's response and keeps only the bulleted fact lines,
// dropping any stray preamble/blank lines a small model might emit.
func cleanLedger(resp string) string {
	var kept []string
	for _, ln := range strings.Split(resp, "\n") {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
			// Normalize "* " bullets to "- ".
			kept = append(kept, "- "+strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t, "*"), "-")))
		}
	}
	out := strings.Join(kept, "\n")
	if isPromptEcho(out) {
		return "" // a failed distillation, not facts -- never store it
	}
	return out
}

// isPromptEcho detects a failed on-device distillation that returned the
// prompt's own instruction bullets instead of facts. Observed live: a
// 251-byte "ledger" that was the distill prompt's bullet list verbatim, which
// then poisoned every seed composed from the store (the bullets ARE "- "
// lines, so cleanLedger's shape filter kept them). The first instruction
// line's distinctive phrasing is the fingerprint; a real facts ledger has no
// reason to contain it.
func isPromptEcho(s string) bool {
	return strings.Contains(s, "decisions made and constraints stated")
}
