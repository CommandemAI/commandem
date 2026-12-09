package agents

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// compactPolicy is the owner's auto-compaction setting (prefs compact_*).
type compactPolicy struct {
	Boundary int           // context tokens past which a work boundary compacts
	Ceiling  int           // context tokens at which any turn end compacts
	Idle     time.Duration // idle past Boundary that counts as a work boundary
}

func compactPolicyFromPrefs(p support.Preferences) compactPolicy {
	return compactPolicy{
		Boundary: p.CompactBoundaryTokensResolved(),
		Ceiling:  p.CompactCeilingTokensResolved(),
		Idle:     time.Duration(p.CompactIdleMinutesResolved()) * time.Minute,
	}
}

// compactDecision says whether the chat should send a bare /compact now.
type compactDecision struct {
	Send   bool
	Reason string // "ceiling", "boundary", "idle" or "handoff"
	Tokens int
	// Action is compactActionCompact or compactActionRestart. A restart builds
	// a deterministic brief and starts a fresh session instead of compacting a
	// second time.
	Action string
}

const (
	compactActionCompact = "compact"
	compactActionRestart = "restart"
)

// compactRestartIdleTokens is the context size above which an idle past the
// prompt-cache TTL restarts the chat instead of compacting it (the cache is
// cold anyway, so a rebuilt context costs the same as a compaction).
const compactRestartIdleTokens = 300000

// NoteHandoff records a role or account handoff: at the next turn end a chat
// whose context is past the boundary size restarts with the brief.
func (t *compactTracker) NoteHandoff() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handoff = true
}

// decide picks the action for a send and updates the restart count. Callers
// hold t.mu. A second compaction since the last restart becomes a restart.
func (t *compactTracker) decide(reason string, forceRestart bool) compactDecision {
	t.prevCompacts = t.compacts
	action := compactActionCompact
	if forceRestart || t.compacts > 0 {
		action = compactActionRestart
		t.compacts = 0
	} else {
		t.compacts++
	}
	t.awaiting = true
	return compactDecision{Send: true, Reason: reason, Tokens: t.tokens, Action: action}
}

// Disclosure is the system line the chat shows when it compacts on its own.
func (d compactDecision) Disclosure() string {
	switch d.Reason {
	case "ceiling":
		return fmt.Sprintf("Auto-compacting: context reached %dk tokens (the hard ceiling).", d.Tokens/1000)
	case "idle":
		return fmt.Sprintf("Auto-compacting: context is %dk tokens and the chat has been idle.", d.Tokens/1000)
	}
	return fmt.Sprintf("Auto-compacting: context is %dk tokens and a unit of work just finished.", d.Tokens/1000)
}

var compactBoundaryCommands = []*regexp.Regexp{
	regexp.MustCompile(`(^|[;&|]\s*)git\s+commit\b`),
	regexp.MustCompile(`\bcommandem\s+workbench\s+land\b`),
	regexp.MustCompile(`\bcommandem\s+squadron\s+(done|leave|close)\b`),
	regexp.MustCompile(`\bcommandem\s+roadmap\b.*--status\s+done\b`),
}

// isCompactBoundaryCommand reports whether a Bash command is a work boundary
// when it succeeds: a commit, a workbench landing, a squadron done/leave/close,
// or a Mission set done.
func isCompactBoundaryCommand(cmd string) bool {
	for _, re := range compactBoundaryCommands {
		if re.MatchString(cmd) {
			return true
		}
	}
	return false
}

// compactTracker watches one lane's own stream. Everything it reads is
// deterministic: tool_use commands, tool_result errors and result usage.
type compactTracker struct {
	mu       sync.Mutex
	pol      compactPolicy
	calls    map[string]bool // tool id -> a boundary command awaiting its result
	boundary bool            // a boundary command succeeded in the current turn
	awaiting bool            // our own /compact turn is in flight
	tokens   int             // context size at the last turn end
	epoch    int             // bumps on any activity so a stale idle timer does nothing

	compacts     int  // compactions since the last restart
	prevCompacts int  // the count before the latest decision, restored by Unsent
	postKnown    bool // a compaction note set the post-compaction size
	handoff      bool // a role or account handoff is waiting for the next turn end

	// bg holds background tasks (Agent or Bash with run_in_background) that
	// were launched and have not reported a terminal task-notification. A
	// decision never fires while any is outstanding: the turn's result arrives
	// before the sub-agents' own work does.
	bg      map[string]time.Time // tool-use id -> launch time
	bgAlias map[string]string    // task id -> tool-use id
	now     func() time.Time

	lastCall int                // context size of the latest API call this turn (0 = unseen)
	measured func(old, new int) // instrument: summed turn usage vs last-call size
}

// bgMaxAge bounds how long an outstanding background task can hold a decision
// back. A completion notification that was lost (a dropped line, a restart of
// the chat process) would otherwise block auto-compaction and restart forever;
// past this age the task is assumed finished or abandoned and is ignored.
const bgMaxAge = 3 * time.Hour

func newCompactTracker(pol compactPolicy) *compactTracker {
	return &compactTracker{pol: pol, calls: map[string]bool{}, now: time.Now}
}

// Observe feeds one stream event. It only ever returns Send at a turn end
// (a result event), never in the middle of a tool chain.
func (t *compactTracker) Observe(e ChatEvent) compactDecision {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.epoch++
	switch e.Event {
	case "tool":
		if e.Tool == "Bash" && isCompactBoundaryCommand(e.ToolInput) {
			t.calls[e.ToolID] = true
		}
	case "tool_result":
		if t.calls[e.ToolID] {
			delete(t.calls, e.ToolID)
			// A zero exit is a non-error result: Bash reports a failed
			// command as an error result.
			if !e.ToolError {
				t.boundary = true
			}
		}
	case "message":
		// claude's compaction note carries the size AFTER compaction: the
		// tracked size resets to it, whoever asked for the compaction.
		if e.ContinuityReason == ContinuityCompaction && e.PostTokens > 0 {
			t.tokens = e.PostTokens
			t.postKnown = true
		}
	case "result":
		if t.awaiting {
			// The result of our own /compact turn: its usage is the
			// PRE-compaction request, so it never updates the size or arms
			// idle. The compaction note (above) already set the real size;
			// without one the size is unknown and idle stays disarmed.
			if !t.postKnown {
				t.tokens = 0
			}
			t.postKnown = false
			t.lastCall = 0
			t.awaiting = false
			t.boundary = false
			t.calls = map[string]bool{}
			return compactDecision{}
		}
		// The result's usage sums every API call in the turn, so a turn of
		// three 300k calls reads as 900k. The context size is the LAST call's
		// request; use it when the raw stream showed one.
		t.tokens = e.PromptTokens
		if t.lastCall > 0 {
			if t.measured != nil && t.lastCall != e.PromptTokens {
				t.measured(e.PromptTokens, t.lastCall)
			}
			t.tokens = t.lastCall
		}
		t.lastCall = 0
		t.calls = map[string]bool{}
		if t.bgOutstandingLocked() > 0 {
			// Work is still running in the background. Keep the boundary and
			// handoff signals (remembered, not dropped) and decide at the next
			// turn end or idle with none outstanding. A ceiling is re-derived
			// from the size, so it needs no memory.
			return compactDecision{}
		}
		atBoundary := t.boundary
		t.boundary = false
		handoff := t.handoff
		t.handoff = false
		switch {
		case handoff && t.tokens >= t.pol.Boundary:
			return t.decide("handoff", true)
		case t.tokens >= t.pol.Ceiling:
			return t.decide("ceiling", false)
		case atBoundary && t.tokens >= t.pol.Boundary:
			return t.decide("boundary", false)
		}
	}
	return compactDecision{}
}

// IdleDue says how long to wait before checking idle, after a turn end that
// left the context past the boundary size.
func (t *compactTracker) IdleDue() (epoch int, after time.Duration, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.awaiting || t.tokens < t.pol.Boundary {
		return 0, 0, false
	}
	after = t.pol.Idle
	if t.bgOutstandingLocked() > 0 {
		// Check again once the oldest outstanding task would be ignored, so a
		// lost completion cannot leave the chat without a pending idle check.
		oldest := t.now()
		for _, at := range t.bg {
			if at.Before(oldest) {
				oldest = at
			}
		}
		if wait := oldest.Add(bgMaxAge).Sub(t.now()) + time.Second; wait > after {
			after = wait
		}
	}
	return t.epoch, after, true
}

// IdleFired is called when an idle timer started at `epoch` expires with the
// chat still idle. Any activity since then (a new event) cancels it.
func (t *compactTracker) IdleFired(epoch int) compactDecision {
	t.mu.Lock()
	defer t.mu.Unlock()
	if epoch != t.epoch || t.awaiting || t.tokens < t.pol.Boundary || t.bgOutstandingLocked() > 0 {
		return compactDecision{}
	}
	t.epoch++
	return t.decide("idle", t.tokens >= compactRestartIdleTokens)
}

// Unsent tells the tracker a decided /compact was not sent (a queued turn was
// waiting, or the queue was full), so it must not swallow the next result.
func (t *compactTracker) Unsent() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.awaiting {
		t.compacts = t.prevCompacts // the skipped send was never a compaction
	}
	t.awaiting = false
}

// claimCompactSlot reserves the right to send an automatic /compact: it takes
// the pending count from 0 to 1 in one atomic step, so it fails whenever any
// turn is outstanding or arrives at the same moment (no check-then-act gap).
func claimCompactSlot(pending *atomic.Int32) bool {
	return pending.CompareAndSwap(0, 1)
}

// isSlashTurn reports whether a queued stdin line is a slash command, which
// the writer must send alone and never fold into another turn.
func isSlashTurn(msg []byte) bool {
	var wrapped struct {
		Input json.RawMessage `json:"commandem_input"`
	}
	if json.Unmarshal(msg, &wrapped) == nil && len(wrapped.Input) > 0 {
		msg = wrapped.Input
	}
	return strings.HasPrefix(strings.TrimSpace(extractUserText(msg)), "/")
}

// RestartRequested tells the tracker a restart decision was emitted. The
// restart consumed the decision (the count stays reset) and no result of ours
// is coming, so awaiting clears without a rollback.
func (t *compactTracker) RestartRequested() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.awaiting = false
}
