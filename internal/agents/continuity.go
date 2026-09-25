package agents

// ContinuityReason names why a turn or session did NOT carry forward the
// prior turn's message history as a literal prefix Anthropic's servers
// already have cached. A cache HIT is cheap: internal/tokens prices a
// cache read at ~0.1x fresh input (internal/tokens/tokens.go's pricing
// table), because the provider does not have to re-process tokens it has
// already seen in that exact position. A broken prefix means the next
// shared-history tokens bill as fresh input instead of a cache read --
// the cost jump this mission exists to explain.
//
// This type only NAMES the category; nothing in this file detects one.
// Detection (task 2 of mission m-b78d462e) will decide, per spawn/restart,
// which of these applies and stamp it onto the run/session record.
//
// Known resets today, per the mission note:
//   - ContinuityFork: --fork-session branches a NEW session id off an
//     existing one (see ChatOpts.Fork in chat.go), so the new session has
//     no prior turns of its own to share a prefix with.
//   - ContinuityAgentSwitch: the underlying agent CLI changed (claude,
//     codex, gemini, local, ...). Per-provider session tracking means
//     there is no shared prefix across providers by construction.
//   - ContinuityModeFlip: a mode change respawns the session process.
//
// One case is deliberately NOT asserted as a reset here, per the mission's
// own caveat: the quota-hold teardown (the Swift menubar's
// freezeQueuedIntoHold, via its stop()) kills the wrapper process and its
// claude/codex/gemini child, but the session id is retained and the next
// start() resumes with --resume <sessionID> -- the SAME session id. Whether
// Anthropic's server-side prompt cache (a short TTL) survives the wait in
// between is genuinely unknown from here; it is not asserted to be
// ContinuityNone either. Confirming it -- by correlating the cache-read/
// fresh-input ratio across the gap -- is task 2's job, not this one's.
type ContinuityReason string

const (
	// ContinuityNone means the turn is continuous: no reset observed on
	// this turn/session, so the prior history remains a valid cache prefix.
	ContinuityNone ContinuityReason = "none"

	// ContinuityFork means --fork-session minted a new session id from an
	// existing one (ChatOpts.Fork, chat.go).
	ContinuityFork ContinuityReason = "fork"

	// ContinuityAgentSwitch means the underlying agent CLI changed
	// (claude/codex/gemini/local/...); per-provider session tracking
	// (tierSessions) means no shared prefix across providers.
	ContinuityAgentSwitch ContinuityReason = "agent_switch"

	// ContinuityModeFlip means a mode change respawned the session process.
	ContinuityModeFlip ContinuityReason = "mode_flip"
)

// Future discontinuity classes, named here only as a placeholder for task 2
// (mission m-b78d462e) -- NOT new constants yet, deliberately out of scope
// for this task: model switch, Profile/account switch (AgentRun.Account,
// runs.go), tool-definition change, system-context change, compaction, and
// resume of a session whose cache TTL has already lapsed.

// AllContinuityReasons returns the defined continuity reasons in declaration order.
func AllContinuityReasons() []ContinuityReason {
	return []ContinuityReason{ContinuityNone, ContinuityFork, ContinuityAgentSwitch, ContinuityModeFlip}
}

// Valid reports whether r is one of the defined continuity reasons.
func (r ContinuityReason) Valid() bool {
	for _, known := range AllContinuityReasons() {
		if r == known {
			return true
		}
	}
	return false
}
