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
