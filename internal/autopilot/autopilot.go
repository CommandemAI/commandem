// Package autopilot drives a claude session toward a goal without a human
// in the loop: it auto-approves tool use (via the agent runtime's
// bypassPermissions mode, under the non-overridable RiskyToolDenylist
// egress floor) and auto-sends a continuation prompt whenever the model
// reaches a stopping point, until a stop condition is met.
//
// The doctrine is the same as the rest of the agent runtime -- guardrails
// before autonomy, no silent execution:
//
//   - It stops on ANY of: the model emitting the completion Sentinel, an
//     external goal-check (--until) passing, a turn cap, a cumulative
//     budget cap, or the `polaris kill` stop sentinel / a cancelled ctx.
//   - Every turn is logged (the caller's Log hook), so the run is
//     reviewable rather than invisible.
//   - The loop itself is pure: claude execution, the goal-check, and the
//     stop signal are all injected, so it is unit-testable without
//     spawning claude.
package autopilot

import (
	"context"
	"fmt"
	"strings"
)

// Sentinel is the exact line the model is instructed to emit when the goal
// is fully complete. A turn whose result contains it (on its own line)
// ends the run.
const Sentinel = "AUTOPILOT_DONE"

const defaultMaxTurns = 25

const sentinelInstruction = "Work autonomously toward this goal, using your tools as needed. " +
	"When it is FULLY complete, output exactly the line " + Sentinel + " on its own and stop. " +
	"If you reach a natural stopping point but the goal is not done, briefly note progress and keep going."

const defaultContinue = "Continue toward the goal. When it is fully complete, output exactly the line " +
	Sentinel + " on its own and stop; otherwise keep working."

// Config parameterizes one autopilot run.
type Config struct {
	Goal           string  // the goal prompt (turn 1)
	ContinuePrompt string  // continuation prompt (default if empty)
	MaxTurns       int     // hard cap on turns (default 25)
	MaxBudgetUSD   float64 // cumulative cost cap across turns (0 = no cap)
}

// TurnFunc runs ONE claude turn. The first call gets an empty resumeID;
// every later call gets the sessionID returned by the first so the
// conversation continues. Returns the result text, the session id, and the
// turn's cost in USD.
type TurnFunc func(ctx context.Context, task, resumeID string) (result, sessionID string, costUSD float64, err error)

// Hooks are the injected side-effects, kept out of the loop so it stays
// pure. All are optional (a nil hook is a no-op / never-true).
type Hooks struct {
	Log        func(string) // progress line per turn
	GoalMet    func() bool  // external goal-check (--until); nil = never
	ShouldStop func() bool  // kill-switch poll (agents.StopRequested); nil = never
}

// Outcome reports why the loop stopped.
type Outcome struct {
	Reason    string  // sentinel | until | max-turns | budget | stopped | error
	Turns     int     // turns actually run
	CostUSD   float64 // cumulative cost across turns
	LastText  string  // the final turn's result text
	SessionID string  // the claude session id (for inspection / resume)
	Err       error   // set iff Reason == "error"
}

// Run drives the loop. It returns when a stop condition is met; it never
// blocks beyond the turns it runs (each TurnFunc call is one bounded
// claude invocation).
func Run(ctx context.Context, cfg Config, turn TurnFunc, h Hooks) Outcome {
	if cfg.MaxTurns <= 0 {
		cfg.MaxTurns = defaultMaxTurns
	}
	cont := strings.TrimSpace(cfg.ContinuePrompt)
	if cont == "" {
		cont = defaultContinue
	}

	var out Outcome
	session := ""
	for out.Turns < cfg.MaxTurns {
		// Pre-turn stop checks (cheap; avoid spending a turn we'd discard).
		if ctx.Err() != nil {
			out.Reason = "stopped"
			return out
		}
		if h.ShouldStop != nil && h.ShouldStop() {
			out.Reason = "stopped"
			return out
		}
		// An --until that is ALREADY satisfied ends before turn 1 -- don't
		// spend a turn proving an already-true goal.
		if h.GoalMet != nil && h.GoalMet() {
			out.Reason = "until"
			return out
		}

		task := cont
		if out.Turns == 0 {
			task = strings.TrimSpace(cfg.Goal) + "\n\n" + sentinelInstruction
		}

		result, sid, cost, err := turn(ctx, task, session)
		out.Turns++
		out.CostUSD += cost
		if err != nil {
			out.Err = err
			out.Reason = "error"
			return out
		}
		if sid != "" {
			session = sid
		}
		out.LastText = result
		out.SessionID = session
		if h.Log != nil {
			h.Log(fmt.Sprintf("turn %d complete (cumulative $%.2f)", out.Turns, out.CostUSD))
		}

		// Post-turn stop checks.
		if ContainsSentinel(result) {
			out.Reason = "sentinel"
			return out
		}
		if h.GoalMet != nil && h.GoalMet() {
			out.Reason = "until"
			return out
		}
		if cfg.MaxBudgetUSD > 0 && out.CostUSD >= cfg.MaxBudgetUSD {
			out.Reason = "budget"
			return out
		}
	}
	out.Reason = "max-turns"
	return out
}

// ContainsSentinel reports whether text contains the completion Sentinel on
// its own (trimmed) line. Line-based to avoid a false positive when the
// model merely MENTIONS the token mid-sentence (e.g. explaining the rule).
func ContainsSentinel(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == Sentinel {
			return true
		}
	}
	return false
}
