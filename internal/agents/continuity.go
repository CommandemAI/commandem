package agents

import (
	"sync"
	"time"
)

// ContinuityReason names why a turn or session did NOT carry forward the
// prior turn's message history as a literal prefix Anthropic's servers
// already have cached. A cache HIT is cheap: internal/tokens prices a
// cache read at ~0.1x fresh input (internal/tokens/tokens.go's pricing
// table), because the provider does not have to re-process tokens it has
// already seen in that exact position. A broken prefix means the next
// shared-history tokens bill as fresh input instead of a cache read --
// the cost jump this mission exists to explain.
//
// This type only NAMES the category. Task 1 (mission m-b78d462e) defined
// fork/agent_switch/mode_flip as placeholders with nothing detecting them;
// task 2 wires detection for those three plus model_switch, profile_switch,
// and compaction, at the specific decision points named on each constant
// below. Detection lives in two places, by necessity:
//   - Chat() (chat.go) and ChatViaAgent() (agentproxy.go) can confirm Fork
//     and Compaction entirely on their own (they see opts.Fork/ResumeID and
//     the claude stream's compact_boundary event directly).
//   - AgentSwitch, ModeFlip, ModelSwitch, and ProfileSwitch are decided by
//     the CALLER (the Swift menubar's CommandemChat.start(), which alone
//     knows whether a restart is a deliberate settings-driven respawn of an
//     otherwise-live resumed session, vs. an ordinary resume of a picked
//     conversation) and arrive via ChatOpts.ContinuityHint. A CLI-only
//     invocation (a human typing `commandem chat`, or an unattended
//     `commandem ask`/autopilot turn) never sets the hint, so it is
//     ContinuityNone by default -- honest, since nothing there decides to
//     restart a live session out from under itself.
//
// Known resets, per the mission note:
//   - ContinuityFork: --fork-session branches a NEW session id off an
//     existing one (see ChatOpts.Fork in chat.go), so the new session has
//     no prior turns of its own to share a prefix with. Detected in
//     effectiveContinuityReason (chat.go).
//   - ContinuityAgentSwitch: the underlying agent CLI changed (claude,
//     codex, gemini, local, ...). Per-provider session tracking means
//     there is no shared prefix across providers by construction. Detected
//     in CommandemChat.start() (menubar/Sources/CommandemMenuBar/
//     CommandemChat.swift): the PREVIOUS launch's agent differs from this
//     one's, on a restart of the SAME already-live session.
//   - ContinuityModeFlip: a permission-mode (or bypass-autonomy-tier /
//     elevated-arm) change respawns the session process -- CommandemChatPane's
//     `.task(id: chatKey)` restart, since `mode` (and the bypass tier/arm
//     flags folded into it) is part of chatKey's identity. Detected the
//     same way as AgentSwitch: previous vs. current settings on a restart
//     of the same live session.
//   - ContinuityModelSwitch: the user picked a different model mid-session
//     (ChatActions.queueModelSwitch -> restartOnCurrentSettings), which
//     restarts the proxy resuming the SAME session id under a NEW --model.
//     Deliberately excluded from chatKey (a mid-session model change is
//     applied lazily, see CommandemChatPane's chatKey comment), so it is
//     detected the same previous-vs-current way, just at a different
//     Swift call site.
//   - ContinuityProfileSwitch: the user picked a different named provider
//     Profile (account) mid-session, restarting the proxy resuming the same
//     session under a new --account. Same detection shape as ModelSwitch.
//   - ContinuityCompaction: claude's own compact_boundary event (already
//     parsed by mapClaudeEventForAccount for the compact-boundary inline
//     note) fired for this session -- claude compacted the conversation
//     server-side to free context. Detected directly in
//     mapClaudeEventForAccount (chat.go); shared by both the interactive
//     chat proxy and the headless RunTurn parser (agents.go), since both
//     read the same event mapper.
//
// One case is deliberately NOT asserted as a reset here, per the mission's
// own caveat: the quota-hold teardown (the Swift menubar's
// freezeQueuedIntoHold, via its stop()) kills the wrapper process and its
// claude/codex/gemini child, but the session id is retained and the next
// start() resumes with --resume <sessionID> -- the SAME session id, SAME
// model, SAME everything (releaseQuotaHold/resumeInterruptedTurn reuse
// lastStartArgs verbatim). Whether Anthropic's server-side prompt cache (a
// short TTL) survives the wait in between is genuinely unknown from here;
// it is not asserted to be ContinuityNone either -- it is simply not
// detected as anything, honestly, because nothing in this codebase measures
// it. Confirming it -- by correlating the cache-read/fresh-input ratio
// across the gap -- is a later task's job (the mission note's own "measure
// before shipping the explanation"), not this one's.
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

	// ContinuityModelSwitch means a mid-session model change respawned the
	// session process resuming the same session id under a new --model.
	ContinuityModelSwitch ContinuityReason = "model_switch"

	// ContinuityProfileSwitch means a mid-session named-Profile (account)
	// change respawned the session process resuming the same session id
	// under a new --account.
	ContinuityProfileSwitch ContinuityReason = "profile_switch"

	// ContinuityCompaction means claude's own compact_boundary fired for
	// this session (server-side auto-compaction), reported via the
	// system/compact_boundary stream event.
	ContinuityCompaction ContinuityReason = "compaction"
)

// Discontinuity classes named only as a documented placeholder -- NOT
// constants, deliberately, because nothing in this codebase can confirm them
// at a single decision point yet (wiring one wrong would misinform the exact
// cost-jump explanation this mission exists to give):
//   - Tool-definition change: no single point diffs the MCP/tool list a
//     resumed session receives against what it received before.
//   - System-context change: no single point tracks the system prompt/
//     CLAUDE.md content a session started with across a resume.
//   - Resume of a session whose cache TTL has already lapsed: this needs
//     real measurement (the mission note's own instruction) against
//     Anthropic's actual, undocumented cache TTL, not a guess -- see the
//     quota-hold caveat above, which is the concrete open instance of it.
//
// AllContinuityReasons returns the defined continuity reasons in declaration order.
func AllContinuityReasons() []ContinuityReason {
	return []ContinuityReason{
		ContinuityNone, ContinuityFork, ContinuityAgentSwitch, ContinuityModeFlip,
		ContinuityModelSwitch, ContinuityProfileSwitch, ContinuityCompaction,
	}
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

// ContinuityObservation is durable, content-free evidence that Commandem
// observed a cache-prefix discontinuity. It records the named mechanism and
// when the provider/app boundary reported it; it does NOT claim a cache miss or
// a particular billing effect (those remain provider-owned and unmeasured).
type ContinuityObservation struct {
	Reason     ContinuityReason `json:"reason"`
	ObservedAt time.Time        `json:"observed_at"`
}

const maxContinuityObservations = 32

// continuityObservations bridges the stream parser to the later context-
// manifest and receipt writers. The stream knows the reset when it sees it;
// those writers own the durable records. A per-session manifest cursor lets a
// compaction appear on exactly the turn that observed it while the full bounded
// list remains available for the one terminal receipt.
var continuityObservations = struct {
	sync.Mutex
	records        map[string][]ContinuityObservation
	manifestCursor map[string]int
}{
	records:        make(map[string][]ContinuityObservation),
	manifestCursor: make(map[string]int),
}

// RecordContinuityObservation records only recognized discontinuities. "none"
// and unknown future wire values are deliberately ignored: neither is evidence
// of a reset this binary understands.
func RecordContinuityObservation(sessionID string, reason ContinuityReason, observedAt time.Time) {
	if sessionID == "" || reason == ContinuityNone || !reason.Valid() {
		return
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	continuityObservations.Lock()
	defer continuityObservations.Unlock()
	records := append(continuityObservations.records[sessionID], ContinuityObservation{
		Reason: reason, ObservedAt: observedAt.UTC(),
	})
	if len(records) > maxContinuityObservations {
		drop := len(records) - maxContinuityObservations
		records = append([]ContinuityObservation(nil), records[drop:]...)
		cursor := continuityObservations.manifestCursor[sessionID] - drop
		if cursor < 0 {
			cursor = 0
		}
		continuityObservations.manifestCursor[sessionID] = cursor
	}
	continuityObservations.records[sessionID] = records
}

// ClaimContinuityForManifest returns observations not yet attached to a
// context manifest. Receipt evidence remains intact until the run finishes.
func ClaimContinuityForManifest(sessionID string) []ContinuityObservation {
	if sessionID == "" {
		return nil
	}
	continuityObservations.Lock()
	defer continuityObservations.Unlock()
	records := continuityObservations.records[sessionID]
	from := continuityObservations.manifestCursor[sessionID]
	if from < 0 || from > len(records) {
		from = 0
	}
	out := append([]ContinuityObservation(nil), records[from:]...)
	continuityObservations.manifestCursor[sessionID] = len(records)
	return out
}

// TakeContinuityForReceipt returns all bounded observations for a completed
// session and releases the process-local bridge state.
func TakeContinuityForReceipt(sessionID string) []ContinuityObservation {
	if sessionID == "" {
		return nil
	}
	continuityObservations.Lock()
	defer continuityObservations.Unlock()
	out := append([]ContinuityObservation(nil), continuityObservations.records[sessionID]...)
	delete(continuityObservations.records, sessionID)
	delete(continuityObservations.manifestCursor, sessionID)
	return out
}
