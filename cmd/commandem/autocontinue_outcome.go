package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
)

// AutoContinueOutcome is ONE continuation, recorded so the loop can be judged
// instead of assumed. The trigger (2026-09-23 audit): auto-continue is a timer
// on turn completion, not a response to a detected state, so it nudges
// sessions that are working, sessions that are done, and sessions that need
// the user -- and nobody could say which, because no outcome was written. The
// GUI half writes the same shape from the app.
//
// Additive-only, like every state file here: new fields are optional, old
// readers ignore unknown keys.
type AutoContinueOutcome struct {
	TS        string `json:"ts"`
	Project   string `json:"project"`
	SessionID string `json:"session_id,omitempty"`
	// Source is which surface sent it: "cli" (`commandem nudge`) or "gui".
	Source string `json:"source"`
	// GUI continuations have an exact correlation ID. Historical/CLI rows do
	// not acquire a guessed ID when read; the JSON inspector preserves it.
	OutcomeID string `json:"outcome_id,omitempty"`
	Account   string `json:"account,omitempty"`
	// Agent is the provider the turn ran on: "claude", "codex", "gemini", or
	// "local" (mission 607 task 8). Additive/omitempty -- every record before
	// this field existed is implicitly claude, since nudge was claude-only.
	Agent string `json:"agent,omitempty"`
	// Composer is where the WORDS came from: "custom" (the user's own text),
	// "composed" (a corpus-pinned template), "consult" (a model PICKED the
	// template; it never writes one -- the LF-2x2 invariant).
	Composer string `json:"composer"`
	// Kind is the continuation template: continuation.Kind, or "custom".
	Kind string `json:"kind"`
	// State is rules.SessionState at the moment of the nudge.
	State string `json:"state"`
	// TurnDidWorkBefore records whether the turn PRECEDING this continuation
	// made any tool calls. Computed and thrown away until now (the dead
	// plumbing the audit found); it is the input to the dry_twice escalation.
	TurnDidWorkBefore bool `json:"turn_did_work_before"`
	// Remaining is the continuation budget left after this one.
	Remaining int `json:"remaining"`
	// Decision / DecisionSource: what was decided and by whom.
	Decision       string  `json:"decision"`
	DecisionSource string  `json:"decision_source"`
	ConsultCostUSD float64 `json:"consult_cost_usd,omitempty"`
	// NextTurn is filled when the FOLLOWING turn completes; null when the
	// user intervened first or the turn failed.
	NextTurn *AutoContinueNextTurn `json:"next_turn,omitempty"`
	// HaltReason is set only on a halting line.
	HaltReason string `json:"halt_reason,omitempty"`
	// ResumedAfter is set on the separate wake record after a known pause.
	ResumedAfter string `json:"resumed_after,omitempty"`
	// EvaluatedAfterIdle and IdleWindowS are GUI-only for now (the CLI
	// `nudge` path has no comparable idle-wait gate to report): true/false
	// says whether THIS decision was reached only after the "Nudge after
	// idle for" window actually elapsed, versus an immediate backstop
	// decided the instant the preceding turn ended; IdleWindowS is the
	// configured threshold at decision time either way. Added 2026-10-12
	// after a halt line logged the instant a turn ended read as "auto-
	// continue fired early" with no way to tell from the line alone that
	// the idle window was never consulted for that decision.
	EvaluatedAfterIdle *bool   `json:"evaluated_after_idle,omitempty"`
	IdleWindowS        float64 `json:"idle_window_s,omitempty"`
}

// AutoContinueNextTurn is the measured RESULT of a continuation -- the half
// that makes the log evidence rather than a record of intent.
type AutoContinueNextTurn struct {
	ToolUses   int     `json:"tool_uses"`
	ResultKind string  `json:"result_kind,omitempty"`
	DurationS  float64 `json:"duration_s,omitempty"`
}

// autoContinueOutcomesMaxLines caps the log the way render_storms.log is
// capped: readers only ever want the recent tail, and an uncapped append-only
// file makes every reader's scan slower forever.
const autoContinueOutcomesMaxLines = 2000

func autoContinueOutcomesPath() string {
	return filepath.Join(stateDir(), "autocontinue_outcomes.jsonl")
}

// appendAutoContinueOutcome writes one line, 0600 (it carries session ids and
// the project names of everything you work on). Best-effort by design: a
// telemetry write must never fail the nudge it is measuring, so an error is
// logged and swallowed.
func appendAutoContinueOutcome(o AutoContinueOutcome) {
	if o.TS == "" {
		o.TS = time.Now().UTC().Format(time.RFC3339)
	}
	b, err := json.Marshal(o)
	if err != nil {
		return
	}
	if err := store.AppendLineCapped(autoContinueOutcomesPath(), b, 0o600, autoContinueOutcomesMaxLines); err != nil {
		log.Debugf("autocontinue outcome: %v", err)
	}
}

// readAutoContinueOutcomes returns the last n lines, oldest-first. A torn or
// unparseable line is skipped, never fatal -- the same discipline as the other
// .jsonl readers.
func readAutoContinueOutcomes(n int) []AutoContinueOutcome {
	data, err := os.ReadFile(autoContinueOutcomesPath())
	if err != nil {
		return nil
	}
	out := []AutoContinueOutcome{}
	for _, l := range store.SplitLines(data) {
		var o AutoContinueOutcome
		if json.Unmarshal(l, &o) == nil && o.TS != "" {
			out = append(out, o)
		}
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}
