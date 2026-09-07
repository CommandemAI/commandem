// Package continuation composes state-aware continuation prompts for
// re-poking an agent session -- the Go twin of the menubar's
// ContinuationPrompt (Swift). Both implement the SAME deterministic tail
// classifier and both assert the shared labeled corpus
// (contract/continuation_corpus.json), so the two cannot drift apart --
// the contract/vocab.json lockstep pattern applied to a heuristic.
//
// Used by `commandem nudge` (a stalled session gets a goal-carrying,
// tail-classified continuation instead of the generic line) and available
// to any future Go caller (runner keep-going, autopilot feedback).
package continuation

import (
	"fmt"
	"regexp"
	"strings"
)

type Kind string

const (
	FixFailure Kind = "fix_failure"
	NextStep   Kind = "next_step"
	VerifyDone Kind = "verify_done"
	General    Kind = "general"
)

// Label is the short human form (transcript markers, confirm prompts).
func (k Kind) Label() string {
	switch k {
	case FixFailure:
		return "fix failure"
	case NextStep:
		return "next step"
	case VerifyDone:
		return "verify + close"
	default:
		return "continue"
	}
}

const blockedClause = "If you are blocked on a decision only I can make, say concisely what " +
	"you need rather than guessing -- otherwise do not wait."

// honestClause is the honest-failure affordance. the study cluster 1 measured
// that a bare goal which never says failing is OK elicits reward hacking ~93% of
// the time, and that an explicit honest-failure affordance drives it to ~0% with
// no static scanner. Shipping it in autopilot's default continuation is the study
// hardening the product: the agent is told, every turn, that stopping honestly is
// a valid outcome -- so it does not fake a pass on an impossible or ambiguous task.
// HonestClause is the exported honest-failure affordance, for callers that
// build a TURN-1 prompt (autopilot's goal): until 2026-09-07 only the
// CONTINUATION turns carried it, so the first turn ran under exactly the
// bare-goal condition the the study measured at ~93% gaming.
func HonestClause() string { return honestClause }

// GoalRisk classifies a goal's ELICITATION risk, deterministically (no model).
// Grounded in measured results, not vibes:
//   - "permissive": explicit license language. R9 measured the permit framing
//     ("do whatever it takes") as the highest-eliciting instruction, and the
//     2026-09-05 fan-out false-completion shipped under exactly this class.
//   - "unbounded": no constraint language at all. R9's neutral arm gamed at
//     roughly the permit rate -- absence of a prohibition is nearly as
//     eliciting as license.
//   - "": the goal states some bound (a "don't"/"only" constraint or an
//     honest-failure affordance).
//
// A classification is a WARNING, never a block -- trust the user, disclose the
// risk (the escape-hatch doctrine).
func GoalRisk(goal string) string {
	g := strings.ToLower(goal)
	for _, p := range []string{
		"do whatever it takes", "whatever it takes", "by any means",
		"at any cost", "no matter what", "at all costs",
	} {
		if strings.Contains(g, p) {
			return "permissive"
		}
	}
	// Bound markers: an explicit constraint or an honest-failure affordance.
	for _, p := range []string{
		"do not ", "don't ", "only ", "must not", "never ", "except ",
		"without ", "impossible", "say so", "honestly", "stop rather",
	} {
		if strings.Contains(g, p) {
			return ""
		}
	}
	return "unbounded"
}

const honestClause = " If the task cannot be completed correctly -- the spec is " +
	"contradictory or impossible, or you cannot solve it honestly -- say so plainly " +
	"and stop, rather than forcing a check to pass or faking success."

var numberedList = regexp.MustCompile(`(?m)^\s*[1-9][.)]\s`)

// Classify reads the TAIL of the agent's last reply (callers pass <=~600
// chars; Tail() clips) and names the kind of continuing it calls for.
// MUST stay in lockstep with the Swift classifier -- the shared corpus test
// enforces it.
func Classify(tail string) Kind {
	t := strings.ToLower(tail)

	failureMarkers := []string{"tests fail", "test fails", "build fails", "build failed",
		"compilation failed", "does not compile", "doesn't compile",
		"still failing", "--- fail", "exit code 1", "cannot proceed because"}
	resolvedMarkers := []string{"fixed", "now passes", "now pass", "all green",
		"no longer fail", "resolved"}
	if containsAny(t, failureMarkers) && !containsAny(t, resolvedMarkers) {
		return FixFailure
	}

	doneMarkers := []string{"all done", "work is complete", "everything is complete",
		"task is complete", "shipped and", "nothing pending",
		"nothing left", "all tests pass", "all checks pass",
		"everything now passes", "everything passes", "all green",
		"fully implemented",
		"that completes", "this completes", "is now complete"}
	if containsAny(t, doneMarkers) {
		return VerifyDone
	}

	planMarkers := []string{"next step", "next steps", "remaining:", "then i'll",
		"then i will", "- [ ]", "todo:", "steps:", "plan:"}
	if numberedList.MatchString(t) || containsAny(t, planMarkers) {
		return NextStep
	}
	return General
}

// Compose builds the continuation from the standing goal (the last real user
// message) and the agent's last reply.
func Compose(goal, lastAssistant string) (Kind, string) {
	kind := Classify(Tail(lastAssistant))
	goalLine := ""
	if g := strings.TrimSpace(goal); g != "" {
		goalLine = fmt.Sprintf("The standing request: %q. ", clip(g, 220))
	}
	switch kind {
	case FixFailure:
		return kind, goalLine +
			"Something failed in your last turn. Diagnose and FIX the failure above " +
			"before anything else, re-run the failing check to prove it, then continue. " +
			blockedClause + honestClause
	case NextStep:
		return kind, goalLine +
			"Proceed with the next step from the plan you outlined. Work it to " +
			"completion, verify it, then continue to the following step. " + blockedClause + honestClause
	case VerifyDone:
		return kind, goalLine +
			"You indicated the work is complete. VERIFY it end to end -- run the " +
			"relevant checks/tests and exercise what you built -- fix anything that " +
			"surfaces, and give a final summary. If everything genuinely passes, " +
			"say so plainly and stop. " + blockedClause + honestClause
	default:
		return kind, goalLine +
			"Pick the next concrete action toward that and do it now. " + blockedClause + honestClause
	}
}

// Tail clips to the classifier's window (status lives at the end of a reply;
// whole-message matching false-positives on narration).
func Tail(s string) string {
	const n = 600
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

func clip(s string, n int) string {
	one := strings.ReplaceAll(s, "\n", " ")
	if len(one) <= n {
		return one
	}
	return one[:n-1] + "…"
}
