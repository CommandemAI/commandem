package rules

import (
	"time"

	"github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/project"
)

// The three session states. They answer ONE question -- "does this session
// need something to happen, and from whom?" -- and replace the old boolean's
// blind spot: `stalledSession` only ever saw "you spoke, the agent went
// silent", so the case auto-continue actually targets (the agent finished a
// step and nobody moved) was classified parked and therefore invisible.
const (
	// StateWaitingOnAgent is today's stalled: YOU spoke last and the agent,
	// which should be responding, has gone silent past its model-tiered
	// window. It may be wedged or crashed; `commandem nudge` restarts it.
	StateWaitingOnAgent = "waiting_on_agent"
	// StateIdleAfterReply is the new one: the AGENT spoke last, its parting
	// words were neither a question nor an options fence nor a declaration
	// that nothing remains, a standing goal exists, nothing is in flight, and
	// the session has been idle past the window. This is the shape
	// auto-continue exists to un-stick.
	StateIdleAfterReply = "idle_after_reply"
	// StateParked is everything else -- including the two shapes that are
	// deliberately NOT attention: the agent asked YOU something, and the
	// agent declared it is finished. Flagging those was the audit's #1
	// false-positive source, so they stay visible in `sessions` without
	// claiming urgency.
	StateParked = "parked"
)

// SessionState names the project's Claude-session state at `now`. Pure (now
// injected) so the three arms are testable without a live session, matching
// stalledSession's contract.
//
// The inputs are stamped by snapshot.mergeStallInputs. Everything it cannot
// stamp is absent rather than guessed: an unstamped tail yields parked, so a
// project whose transcript was unreadable is never flagged on inference.
func SessionState(p project.Project, now time.Time) string {
	if p.Claude == nil {
		return StateParked
	}
	// waiting_on_agent is checked first and wins: if YOU are the one being
	// waited on, that outranks anything the agent's older words said.
	if stalledSession(p, now) {
		return StateWaitingOnAgent
	}
	if inFlightAgent(p) {
		return StateParked // making progress; nothing is stuck
	}
	c := p.Claude
	// The agent must have spoken last. WaitingInput is the owned-chat form of
	// exactly that (the proxy finished Claude's turn), so both count.
	if !c.WaitingInput && c.LastRole != "assistant" {
		return StateParked
	}
	// Nothing to continue toward, or nothing to read -- absent evidence, not
	// weak evidence.
	if c.StandingGoal == "" || c.LastAssistantTail == "" {
		return StateParked
	}
	// The tail must not be a hand-back or a declaration of completion. This
	// is the SHARED classifier the GUI auto-continue loop halts on, so the
	// two surfaces cannot disagree about what a tail means.
	if continuation.HaltReason(c.LastAssistantTail) != "" {
		return StateParked
	}
	d := stallElapsed(p, now)
	if d <= 0 || d >= stallMaxAge {
		return StateParked
	}
	// Tiered like waiting_on_agent: a fast model's silence after finishing a
	// step is suspicious sooner than a deep one's.
	if d <= stallWindowForModel(c.LastModel) {
		return StateParked
	}
	return StateIdleAfterReply
}

// idleAfterReply is the internal predicate the attention policy uses, so
// Bucket/Urgency/Suggest read one function rather than re-deriving the state.
func idleAfterReply(p project.Project, now time.Time) bool {
	return SessionState(p, now) == StateIdleAfterReply
}

// IdleAfterReply reports whether the agent finished a step and nothing moved.
// Exported for `commandem stalled` and the Home stalled widget.
func IdleAfterReply(p project.Project) bool { return idleAfterReply(p, time.Now()) }

// agentSpokeIdle reports whether the AGENT spoke last, nothing is in flight,
// and the session has been quiet past the model-tiered window but inside
// stallMaxAge. It is the shared first half of idle_after_reply and
// asksOwner, so the two read one definition of "the agent's turn is over".
func agentSpokeIdle(p project.Project, now time.Time) bool {
	if p.Claude == nil || stalledSession(p, now) || inFlightAgent(p) {
		return false
	}
	c := p.Claude
	if !c.WaitingInput && c.LastRole != "assistant" {
		return false
	}
	d := stallElapsed(p, now)
	if d <= 0 || d >= stallMaxAge {
		return false
	}
	return d > stallWindowForModel(c.LastModel)
}

// asksOwner reports whether the agent's last turn actually asks something of
// the owner: a question or hand-back phrase, an options block, or a turn that
// ended early (limit, error, or a stop before the final result). A complete
// final reply is NOT an ask: it is a quiet "your turn" (see idleAfterReply),
// which is why the old rule flagged finished agents as needing attention
// (2026-11-19: 5 of 7 "Needs attention" projects had simply finished).
// Deterministic and transcript-only; no model output feeds it.
func asksOwner(p project.Project, now time.Time) bool {
	if !agentSpokeIdle(p, now) {
		return false
	}
	c := p.Claude
	if c.EndedEarly {
		return true
	}
	switch continuation.HaltReason(c.LastAssistantTail) {
	case continuation.HaltOptions, continuation.HaltAwaitingDecision:
		return true
	}
	return false
}

// AsksOwner is the exported form for the inbox and status surfaces.
func AsksOwner(p project.Project) bool { return asksOwner(p, time.Now()) }
