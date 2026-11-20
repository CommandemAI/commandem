// Package rules is commandem's attention policy: which bucket a project
// lands in, the one-line suggested next action, the per-source status
// tags, and the ack-invalidation hash. Extracted from cmd/commandem so
// the policy fed by four augmentation sources has one home (cohesion-
// motivated, slightly ahead of the strict >10-branch trigger).
package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/project"
)

// defaultFocusWindow is how recently a project must have had Claude
// activity to count as "what you're working on now".
const defaultFocusWindow = 30 * time.Minute

// focusWindow is defaultFocusWindow, overridable via
// COMMANDEM_FOCUS_WINDOW (a Go duration: 45m, 2h, ...). Invalid /
// non-positive values fall back to the default.
func focusWindow() time.Duration {
	if v := os.Getenv("COMMANDEM_FOCUS_WINDOW"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return defaultFocusWindow
}

// Stall policy. A "stalled" Claude session is one that is genuinely STUCK -- YOU
// spoke last and the agent went silent past its window (see stalledSession). A
// PARKED session (agent finished, waiting on your reply) is deliberately NOT
// stalled: flagging those flooded the attention view for a heavy Claude user
// (the audit's #1 finding). It rides the existing attention pipeline (Bucket ->
// notify/triggers) rather than a new event source. defaultStallWindow is >= the
// focus window on purpose: a normal mid-conversation pause must NOT alarm (that
// stays ambient-active), only an aged silence escalates.
const defaultStallWindow = 30 * time.Minute

// stallMaxAge bounds the stall signal above: a session quiet longer than this
// is abandoned/forgotten (yesterday's work), not "stuck needing a nudge now",
// so it drops out of attention rather than nagging forever. Matches the
// snapshot parse gate (stallParseMaxAge).
const stallMaxAge = 12 * time.Hour

// stallWindow is defaultStallWindow, overridable via COMMANDEM_STALL_WINDOW (a Go
// duration). Clamped to >= 1m so a misconfigured value can't make attention
// hair-trigger.
func stallWindow() time.Duration {
	if v := os.Getenv("COMMANDEM_STALL_WINDOW"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Minute {
			return d
		}
	}
	return defaultStallWindow
}

// MinStallWindow is the SMALLEST idle at which any session could be flagged
// stalled -- the (clamped) stall window on its most aggressive tier (haiku,
// base/2). The snapshot stall pass sizes its transcript-parse gate from this so
// the parse band always covers the flag band, even under a small
// COMMANDEM_STALL_WINDOW override (otherwise a sub-4m window would flag below the
// parse floor and silently under-report). Exported to keep one source of truth
// for the window math.
func MinStallWindow() time.Duration { return stallWindow() / 2 }

// stallWindowForModel tiers the idle threshold for the "you spoke, the agent
// should be responding but has gone silent" case by the session's model: a fast
// model (haiku) that produces nothing is suspicious sooner, while a deep model
// (opus at high effort) legitimately thinks/tool-loops longer and gets more
// grace. The other case ("agent finished, waiting on you") uses the flat
// stallWindow() instead -- a human pause is model-independent, so the floor
// stays >= focus there.
func stallWindowForModel(model string) time.Duration {
	base := stallWindow()
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "haiku"):
		return base / 2 // fast: silence is suspicious sooner
	case strings.Contains(m, "opus"):
		return base * 3 / 2 // deep: legitimately silent longer
	default:
		return base // sonnet / unknown
	}
}

// inFlightAgent reports whether an agent run is actively in motion, so the
// session is making progress and is NOT stalled.
func inFlightAgent(p project.Project) bool {
	return phaseIs(p, agents.Running, agents.Planning, agents.Executing, agents.WaitingQuota, agents.Queued)
}

// stallElapsed is how long the session has been stalled-eligible (0 if the
// inputs are absent). Owned-wait measures from WaitingSince (the exact
// wait-start), the abandoned case from the last parsed turn.
func stallElapsed(p project.Project, now time.Time) time.Duration {
	if p.Claude == nil {
		return 0
	}
	if p.Claude.WaitingInput {
		since := p.Claude.WaitingSince
		if since.IsZero() {
			since = p.Claude.LastActivity
		}
		if since.IsZero() {
			return 0
		}
		return now.Sub(since)
	}
	if !p.Claude.LastTurnAt.IsZero() {
		return now.Sub(p.Claude.LastTurnAt)
	}
	return 0
}

// stalledSession reports whether a Claude session is genuinely STUCK and needs a
// push. A session is stalled ONLY when YOU spoke last and the agent -- which
// should be responding -- has gone silent past the model-tiered window: it may
// be wedged or crashed, and `commandem nudge` can restart it.
//
// What is DELIBERATELY NOT stalled: a PARKED session, where the turn is complete
// and the ball is in your court. Two shapes of parked, both excluded:
//   - WaitingInput: an owned chat proxy that finished a turn and is waiting for
//     your next message.
//   - LastRole == "assistant": any session where the agent spoke last.
//
// These were the old "owned wait" / flat-floor cases. Flagging them as "needs
// you" was the audit's #1 finding: a heavy Claude user parks many sessions after
// reading a reply, so the flagship attention view -- "here are the 3 things that
// need you" -- was majority false-positive on the morning open (parked sessions
// even sorted to the TOP at urgency 90). Parked sessions stay fully visible in
// `sessions` and the sidebar; they simply don't claim urgent attention. (A
// blocked Allow/Deny gate is a separate, higher-urgency signal: PendingApprovals.)
//
// Inputs are stamped by snapshot.mergeStallInputs; the predicate is pure (now
// injected) for testing.
func stalledSession(p project.Project, now time.Time) bool {
	if p.Claude == nil {
		return false
	}
	// Parked: waiting for YOUR input, or the agent spoke last. Not stalled.
	if p.Claude.WaitingInput || p.Claude.LastRole != "user" {
		return false
	}
	if p.Claude.LastTurnAt.IsZero() || inFlightAgent(p) {
		return false
	}
	d := now.Sub(p.Claude.LastTurnAt)
	if d < 0 || d >= stallMaxAge {
		return false
	}
	// You spoke last -> the agent should be responding -> tiered by model (a fast
	// model's silence is suspicious sooner than a deep one's).
	return d > stallWindowForModel(p.Claude.LastModel)
}

// Stalled reports whether the project's Claude session needs a push (see
// stalledSession). Exported for `commandem stalled` + the stuck-session panel.
func Stalled(p project.Project) bool { return stalledSession(p, time.Now()) }

// StallElapsed is how long the session has been stalled (0 when not). Exported
// for the verb's display.
func StallElapsed(p project.Project) time.Duration { return stallElapsed(p, time.Now()) }

// Focus reports whether a project is "what you're working on now":
// currently open in VS Code, OR recent enough Claude activity. UNION
// by design - either signal alone means you're on it. AMBIENT only:
// it deliberately does NOT influence Bucket / Suggest / Hash, and
// nothing notifies on it - it only annotates the status row (see
// FocusTag). The small Claude future-skew grace (an hour) tolerates
// clock/mtime skew without letting a garbage far-future timestamp
// stick "focused" forever.
func Focus(p project.Project, now time.Time) bool {
	if p.VSCodeOpen {
		return true
	}
	if p.Claude == nil || p.Claude.LastActivity.IsZero() {
		return false
	}
	d := now.Sub(p.Claude.LastActivity)
	return d < focusWindow() && d > -time.Hour
}

// FocusTag is the inline "what you're working on" marker, reason-
// aware so it works even with zero Claude history (VS Code-open).
// Plain text, no glyph (a glyph collided with the sidebar's status
// dot). Empty when the project is not in focus.
func FocusTag(p project.Project) string {
	if p.VSCodeOpen {
		return "  working (vs code)"
	}
	if Focus(p, time.Now()) { // here: Claude-recency (VSCodeOpen handled above)
		return fmt.Sprintf("  working %s ago", CompactSince(time.Since(p.Claude.LastActivity)))
	}
	return ""
}

func GitTag(p project.Project) string {
	if p.Git == nil {
		return ""
	}
	if !p.Git.Dirty && p.Git.Ahead == 0 && p.Git.Behind == 0 {
		return ""
	}
	// strings.Builder rather than []string + strings.Join: avoids the throwaway
	// slice + join in this per-project, per-tick path. Output is identical to the
	// old space-joined form ("  [main +A -B dirty]").
	var b strings.Builder
	b.WriteString("  [")
	b.WriteString(p.Git.Branch)
	if p.Git.Ahead > 0 {
		b.WriteString(" +")
		b.WriteString(strconv.Itoa(p.Git.Ahead))
	}
	if p.Git.Behind > 0 {
		b.WriteString(" -")
		b.WriteString(strconv.Itoa(p.Git.Behind))
	}
	if p.Git.Dirty {
		b.WriteString(" dirty")
	}
	b.WriteByte(']')
	return b.String()
}

func GhTag(p project.Project) string {
	if p.GH == nil {
		return ""
	}
	if p.GH.AwaitingMyReview == 0 && p.GH.MyOpenPRs == 0 && p.GH.OpenPRs == 0 {
		return ""
	}
	var parts []string
	if p.GH.AwaitingMyReview > 0 {
		parts = append(parts, strconv.Itoa(p.GH.AwaitingMyReview)+" review")
	}
	if p.GH.MyOpenPRs > 0 {
		parts = append(parts, strconv.Itoa(p.GH.MyOpenPRs)+" mine")
	}
	if p.GH.OpenPRs > 0 && (p.GH.AwaitingMyReview == 0 && p.GH.MyOpenPRs == 0) {
		parts = append(parts, strconv.Itoa(p.GH.OpenPRs)+" open")
	}
	if len(parts) == 0 {
		return ""
	}
	return "  [PR: " + strings.Join(parts, ", ") + "]"
}

func ClaudeTag(p project.Project) string {
	if p.Claude == nil || p.Claude.SessionCount == 0 {
		return ""
	}
	noun := "sessions"
	if p.Claude.SessionCount == 1 {
		noun = "session"
	}
	ago := "?"
	if !p.Claude.LastActivity.IsZero() {
		ago = CompactSince(time.Since(p.Claude.LastActivity))
	}
	// Neutral session/recency detail. The "what you're working on"
	// marker is FocusTag's job now (it also covers VS Code-open with
	// no Claude history) - keeping it out of here avoids a duplicate
	// "<ago>" and the prior glyph/dot collision.
	return "  {claude: " + strconv.Itoa(p.Claude.SessionCount) + " " + noun + ", " + ago + " ago}"
}

func MonitorTag(p project.Project) string {
	if p.Monitor == nil {
		return ""
	}
	switch p.Monitor.Status {
	case "up":
		return "  [up " + strconv.FormatInt(p.Monitor.Latency, 10) + "ms]"
	case "down":
		// "attention names the environment" (CLAUDE.md phase 4): a project
		// with no declared [[environment]] blocks leaves Environment ""
		// and the tag is byte-identical to before environments existed.
		label := "DOWN"
		if p.Monitor.Environment != "" {
			label = "DOWN " + p.Monitor.Environment
		}
		if p.Monitor.ConsecutiveDown > 1 {
			return "  [" + label + " " + strconv.Itoa(p.Monitor.ConsecutiveDown) + "x]"
		}
		return "  [" + label + "]"
	case "unknown":
		return "  [monitor: unchecked]"
	}
	return ""
}

// LinksTag annotates a project whose last link-check found broken links.
func LinksTag(p project.Project) string {
	if p.Links == nil || p.Links.OK || p.Links.Errored {
		return ""
	}
	if p.Links.BrokenCount > 0 {
		return "  [" + strconv.Itoa(p.Links.BrokenCount) + " broken links]"
	}
	return "  [broken links]"
}

func AgentTag(p project.Project) string {
	if p.Agent == nil || p.Agent.Phase == "" {
		return ""
	}
	switch agents.Phase(p.Agent.Phase) {
	case agents.Running, agents.Planning, agents.Executing, agents.WaitingQuota:
		ago := "?"
		if !p.Agent.UpdatedAt.IsZero() {
			ago = CompactSince(time.Since(p.Agent.UpdatedAt))
		}
		return "  <agent: " + p.Agent.Phase + " " + ago + ">"
	case agents.Queued:
		return "  <agent: queued>"
	case agents.Planned, agents.AwaitingApproval:
		return "  <agent: plan awaiting approval>"
	case agents.AwaitingContextReview:
		return "  <agent: quota context awaiting review>"
	case agents.Executed, agents.Done:
		return "  <agent: executed>"
	case agents.Failed:
		return "  <agent: failed>"
	case agents.Killed:
		return "  <agent: killed>"
	default:
		return ""
	}
}

func CompactSince(d time.Duration) string {
	// strconv + concat rather than fmt.Sprintf: this runs per project on every
	// status/stream tick (via ClaudeTag/AgentTag), and Sprintf's reflection +
	// int boxing is the densest allocator in that path.
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + "d"
	}
}

// Urgency ranks an attention project by the SAME reason chain Suggest walks,
// so the attention view can answer "which needs me MOST" instead of listing in
// registry order. Higher = more urgent; the scale mirrors Suggest's if-order
// exactly (a blocked-on-approval chat is the top, a finished run to review the
// floor). A non-attention project scores 0. Keep this in lockstep with Suggest:
// a new reason added there gets a rank here.
func Urgency(p project.Project) int {
	now := time.Now()
	switch {
	case p.PendingApprovals > 0:
		return 100 // blocked mid-turn on your Allow/Deny -- most urgent
	case stalledSession(p, now):
		return 90 // mid-work, needs a push
	case asksOwner(p, now):
		// Below waiting_on_agent on purpose: the agent is waiting on an
		// answer from you, not wedged.
		return 85
	case monitorDown(p):
		return 80 // a service is down
	case vulnCritical(p):
		return 78 // a critical/high CVE in a shipped dependency
	case codeScanHighSeverity(p):
		return 77 // a critical/high dangerous pattern in the project's OWN code
	case linksBroken(p):
		return 75
	case instructionAlerts(p):
		return 74 // an instruction or memory file changed during an agent run, install or third-party clone
	case budgetExceeded(p):
		return 72 // configured project ceiling reached; intervene before provider quota
	case phaseIs(p, agents.Planned, agents.AwaitingApproval, agents.AwaitingContextReview):
		return 70 // an agent plan awaiting your approval
	case killedNeedsAttention(p):
		return 65 // a killed run to review (aged out past KilledAttentionMaxAge)
	case reviewRequested(p):
		return 60 // a PR requesting your review
	case budgetWarning(p):
		return 58 // early warning; lower than an explicit human review request
	case p.Error != "":
		return 55
	case failingChecks(p):
		return 50
	case finishedRunNeedsAttention(p, now):
		return 45 // a finished run to review
	case workbenchNeedsLand(p):
		return 40 // an agent workbench with commits to land
	case customAttention(p):
		return 30
	default:
		return 10 // attention for some reason, no specific rank
	}
}

// Bucket is the attention policy. "active" is deliberately
// presence-inclusive (a conscious broadening from purely-operational):
// a project you're working on RIGHT NOW - open in VS Code or recent
// Claude/chat activity (rules.Focus) - is "active", not "quiet", even
// if it's a healthy periodic project with nothing operationally
// running. Actionable still wins: a focused project that also needs
// attention stays "attention" (baseBucket returns before the focus
// promotion). Still ambient: this changes the bucket only, never
// notifications or the ack hash.
func Bucket(p project.Project) string {
	// A project excluded by tag (p.AttentionExcluded, resolved upstream at
	// snapshot assembly from attention_exclude_tags -- see the field's doc
	// comment) never enters attention, full stop: every attention-eligible
	// condition below -- baseBucket's checks AND customAttention -- is
	// skipped entirely, not just downgraded in priority. It still resolves
	// to its normal non-attention bucket (excludedBucket), so a research-
	// fixture project with a run genuinely in flight still reads "active";
	// one that is not shows "quiet" even while carrying an Error string or a
	// failing check that would otherwise page. The exclusion mutes the
	// ALERT, not the project's existence.
	if p.AttentionExcluded {
		b := excludedBucket(p)
		if b == BucketQuiet && Focus(p, time.Now()) {
			return BucketActive
		}
		if b == BucketQuiet && hasWaitingChat(p) {
			return BucketActive
		}
		return b
	}
	b := baseBucket(p)
	// Custom attention rules add to (never replace) built-in rules.
	// If baseBucket already returned "attention", skip the custom
	// check (it's already in the highest bucket).
	if b != BucketAttention && customAttention(p) {
		return BucketAttention
	}
	if b == BucketQuiet && Focus(p, time.Now()) {
		return BucketActive
	}
	// A live chat waiting for the user to type is "active" (you're
	// in a conversation), not "quiet". Ambient, like Focus: never
	// attention, never notifies. Provider-neutral (Mission 111 follow-up):
	// p.Claude.WaitingInput covers claude; p.ChatWaitingInput covers every
	// agent including claude (codex/gemini/local have no commandem-parsed
	// transcript the way claude does, so it is their ONLY path here).
	if b == BucketQuiet && hasWaitingChat(p) {
		return BucketActive
	}
	return b
}

// excludedBucket is baseBucket's non-attention-eligible twin, used only for
// a project with p.AttentionExcluded set: it reuses the SAME "is it in
// motion" signals (an in-flight agent phase, a running long-run PID) to
// decide active vs quiet, while skipping every condition that would
// otherwise raise attention (a failing check, an Error string, a finished
// run awaiting review, ...). This is deliberately a SEPARATE, narrower
// function rather than a flag threaded through baseBucket: baseBucket's own
// branches return early the moment any attention condition holds, so
// reusing it here would require either duplicating its early-return shape
// anyway or risking a future attention branch silently leaking through.
func excludedBucket(p project.Project) string {
	if phaseIs(p, agents.Running, agents.Planning, agents.Executing, agents.WaitingQuota, agents.Queued) {
		return BucketActive
	}
	if p.IsPeriodic {
		return BucketQuiet
	}
	if p.RunningPID != nil {
		return BucketActive
	}
	return BucketQuiet
}

// workbenchNeedsLand reports whether an agent workbench for this project has
// unlanded commits (snapshot.mergeWorkbenchState fills UnlandedWorkbenches).
// It is the ONE workbench state that needs the user -- committed work waiting
// to reach trunk, or a land blocked by a conflict -- so it surfaces on the
// base project through the normal attention bucket rather than a sidebar badge
// (owner, 2026-09-17). A clean or absent workbench contributes nothing.
func workbenchNeedsLand(p project.Project) bool { return len(p.UnlandedWorkbenches) > 0 }

// customAttention checks user-configurable attention rules from the
// [attention] table in commandem.toml. Returns true if any enabled rule
// fires. Zero/empty values mean "disabled" (no trigger).
func customAttention(p project.Project) bool {
	r := p.AttentionRules
	if r.StaleBranchDays > 0 && p.Git != nil && !p.Git.LastCommitTime.IsZero() {
		if time.Since(p.Git.LastCommitTime) > time.Duration(r.StaleBranchDays)*24*time.Hour {
			return true
		}
	}
	if r.MaxUncommittedFiles > 0 && p.Git != nil && p.Git.DirtyFileCount > r.MaxUncommittedFiles {
		return true
	}
	if r.RequireRecentCommit != "" && p.Git != nil && !p.Git.LastCommitTime.IsZero() {
		if d, err := time.ParseDuration(r.RequireRecentCommit); err == nil && d > 0 {
			if time.Since(p.Git.LastCommitTime) > d {
				return true
			}
		}
	}
	return false
}

// Bucket values: the attention groups Bucket returns. They are emitted
// per project on the stream `snapshot` event and rendered by the Swift
// shell, and they back the MCP/--json surfaces -- a cross-boundary
// contract. Asserted against contract/vocab.json by both a Go and a
// Swift test, so a rename can't drift silently.
const (
	BucketAttention = "attention"
	BucketActive    = "active"
	BucketQuiet     = "quiet"
)

// phaseIs reports whether the project's agent phase equals one of the
// given typed agents.Phase consts. Centralizes the string(...) bridge so
// baseBucket reads against the phase vocabulary's source of truth
// (internal/agents) rather than re-literaling it.
func phaseIs(p project.Project, phases ...agents.Phase) bool {
	if p.Agent == nil {
		return false
	}
	for _, ph := range phases {
		if p.Agent.Phase == string(ph) {
			return true
		}
	}
	return false
}

// KilledAttentionMaxAge is how long a killed agent run stays in the
// attention bucket (and so in status/the sidebar/Home/stream, plus
// Suggest/SuggestAction/Urgency's own agents.Killed branches, which this
// package only reaches for a project baseBucket already decided needs
// attention). It is the SAME window `commandem inbox` already applies to a
// killed run's EndedAt (cmd/commandem/inbox.go's reviewQueueDefaultCutoff,
// which now reuses this constant directly rather than re-declaring its own
// 48h) -- reused here, not re-derived, because the asymmetry between the
// two was exactly the bug: a 2026-10-29 demo-readiness audit found two
// killed runs 16-18 days old still headlining "Needs attention" on status/
// the sidebar/Home/Notification Center while `inbox --json` correctly
// showed 0, because this bucket never aged them out at all.
const KilledAttentionMaxAge = 48 * time.Hour

// killedNeedsAttention reports whether a killed-phase project is still
// recent enough to need a look (see KilledAttentionMaxAge). An unknown
// timestamp (p.Agent.UpdatedAt zero -- older state predating the field, or
// a source that never stamped it) stays visible rather than silently
// aging out: unknown must never read as "resolved".
func killedNeedsAttention(p project.Project) bool {
	if !phaseIs(p, agents.Killed) {
		return false
	}
	if p.Agent == nil || p.Agent.UpdatedAt.IsZero() {
		return true
	}
	return time.Since(p.Agent.UpdatedAt) < KilledAttentionMaxAge
}

// FinishedRunAttentionMaxAge is how long a finished long-running run stays in
// the attention bucket, the same 48h window a killed run gets
// (KilledAttentionMaxAge). Before it, a finished run headlined attention
// forever (2026-11-19: finished runs were most of the noise in the group).
const FinishedRunAttentionMaxAge = 48 * time.Hour

// finishedRunNeedsAttention reports whether a finished run (a completion log
// and no running PID) is recent enough to review. An unknown or unparsable
// timestamp stays visible: unknown must never read as "resolved".
func finishedRunNeedsAttention(p project.Project, now time.Time) bool {
	if p.LastCompletion == "" || p.RunningPID != nil {
		return false
	}
	if p.LastCompletionAt == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, p.LastCompletionAt)
	if err != nil {
		return true
	}
	return now.Sub(t) < FinishedRunAttentionMaxAge
}

// The attention-condition predicates. Each was inlined (identically) in
// BOTH baseBucket and Suggest -- the "decide-and-explain computed twice"
// smell. Named here once so the (error-prone) multi-clause checks live in a
// single place and read as the signal they represent. baseBucket and
// Suggest still walk their OWN orders (baseBucket is an order-independent
// OR; Suggest is an intentional message priority), so behavior is unchanged.

// monitorDown: a service down for 3+ consecutive checks is actionable.
// Fewer than 3 avoids alerting on transient blips.
func monitorDown(p project.Project) bool {
	return p.Monitor != nil && p.Monitor.Status == string(monitor.StatusDown) && p.Monitor.ConsecutiveDown >= 3
}

// vulnCritical: the last dependency scan found a CRITICAL or HIGH severity
// vulnerability in a declared dependency. Modeled on monitorDown, NOT on
// health findings (which never raise attention): a known critical/high CVE
// in a shipped dependency is page-worthy the way a down service is. Medium/
// low/unknown severities stay in the report but never raise attention -- the
// burst-vs-storm discipline: don't cry wolf on noise.
func vulnCritical(p project.Project) bool {
	return p.Vuln != nil && (p.Vuln.Critical > 0 || p.Vuln.High > 0)
}

// codeScanHighSeverity: the last code-content security pattern scan
// (`commandem codescan`) found a CRITICAL or HIGH severity pattern (eval/exec
// injection, unsafe deserialization, shell injection, an XSS sink, disabled
// TLS verification, a hardcoded credential, ...) in the project's OWN
// source. Modeled directly on vulnCritical -- same severity-gated,
// burst-vs-storm posture (medium/low findings are reported but never raise
// attention).
func codeScanHighSeverity(p project.Project) bool {
	return p.CodeScan != nil && (p.CodeScan.Critical > 0 || p.CodeScan.High > 0)
}

// linksBroken: broken links on the last run are actionable. Errored runs
// (the hook couldn't execute) don't alarm.
func linksBroken(p project.Project) bool {
	return p.Links != nil && !p.Links.OK && !p.Links.Errored
}

// instructionAlerts: an agent's instruction or memory file changed from an
// agent run, a dependency install or a third-party clone and nobody has
// accepted it. Owner and chat edits never set the count (deterministic Go).
func instructionAlerts(p project.Project) bool { return p.InstructionAlerts > 0 }

func budgetWarning(p project.Project) bool {
	return p.TokenBudget != nil && p.TokenBudget.Limit > 0 && p.TokenBudget.Percent >= 80
}

func budgetExceeded(p project.Project) bool {
	return p.TokenBudget != nil && p.TokenBudget.Limit > 0 && p.TokenBudget.Percent >= 100
}

// reviewRequested: a PR awaiting the user's review is actionable.
func reviewRequested(p project.Project) bool {
	return p.GH != nil && p.GH.AwaitingMyReview > 0
}

// failingChecks: a periodic project whose last check run failed. A check
// currently stamped Acknowledged (cmd/commandem's per-check ack, see
// project.CheckResult.Acknowledged) doesn't count toward this -- but only
// when there is per-check detail to filter by; a project with no
// CheckResults breakdown keeps the old all-or-nothing behavior, and a
// DIFFERENT, unacknowledged failing check still raises attention.
func failingChecks(p project.Project) bool {
	if !p.IsPeriodic || p.CheckOK == nil || *p.CheckOK {
		return false
	}
	if len(p.CheckResults) == 0 {
		return true
	}
	for _, c := range p.CheckResults {
		if !c.OK && !c.Acknowledged {
			return true
		}
	}
	return false
}

// FailingChecks reports whether a periodic project's last check run failed
// (see failingChecks). Exported for `inbox --next`; attention policy and
// Urgency are unchanged.
func FailingChecks(p project.Project) bool { return failingChecks(p) }

func baseBucket(p project.Project) string {
	if p.Error != "" {
		return BucketAttention
	}
	if monitorDown(p) {
		return BucketAttention
	}
	if vulnCritical(p) {
		return BucketAttention
	}
	if codeScanHighSeverity(p) {
		return BucketAttention
	}
	if linksBroken(p) {
		return BucketAttention
	}
	if instructionAlerts(p) {
		return BucketAttention
	}
	if budgetWarning(p) {
		return BucketAttention
	}
	// A live chat/agent has a tool GATED on your Allow/Deny: the turn is
	// blocked until you answer, so the project needs you now. Checked before
	// the in-motion agent phases below (a running agent that hits a gate is
	// waiting, not making progress).
	if p.PendingApprovals > 0 {
		return BucketAttention
	}
	// A Claude session that stalled -- an owned chat left waiting on you, or a
	// recently-quiet session abandoned mid-turn -- needs a push. Self-contained
	// (excludes in-flight runs), so its position here is safe even before the
	// agent-phase checks below.
	if stalledSession(p, time.Now()) {
		return BucketAttention
	}
	// The agent finished a step and nothing moved -- the shape auto-continue
	// targets. Narrower than the old "parked" class that flooded attention:
	// it requires a standing goal, a stamped tail that is neither a question
	// nor an options fence nor a done declaration, and idle past the tiered
	// window. Absent inputs mean parked, so this can only fire on evidence.
	if asksOwner(p, time.Now()) {
		return BucketAttention
	}
	// Checked before periodic/long-run state so a quiet project with a
	// pending review still surfaces.
	if reviewRequested(p) {
		return BucketAttention
	}
	// agent signal: a plan you asked for (ask) or the runner produced
	// is waiting on your approve — among the most actionable states.
	if phaseIs(p, agents.Planned, agents.AwaitingApproval, agents.AwaitingContextReview) {
		return BucketAttention
	}
	// A killed run also needs you (review the partial diff) -- but only
	// while it's recent. See killedNeedsAttention's doc comment: this ages
	// out on the SAME window `commandem inbox` already applies, which this
	// bucket previously never mirrored (a killed run stayed in attention/
	// status/the sidebar/Home forever).
	if killedNeedsAttention(p) {
		return BucketAttention
	}
	// An agent workbench with commits to land needs the user regardless of
	// the project's own mode (a healthy periodic project can still have a
	// workbench waiting to land), so it is checked before the mode-specific
	// branches below -- unlike its Urgency rank (40), which only orders the
	// attention list.
	if workbenchNeedsLand(p) {
		return BucketAttention
	}
	// queued or in-flight (planning/running/executing) is in motion —
	// active, not actionable yet.
	if phaseIs(p, agents.Running, agents.Planning, agents.Executing, agents.WaitingQuota, agents.Queued) {
		return BucketActive
	}
	// The agent finished its reply and asked nothing: a quiet "your turn",
	// Active rather than attention (owner decision 2026-11-19).
	if idleAfterReply(p, time.Now()) {
		return BucketActive
	}
	if p.IsPeriodic {
		if failingChecks(p) {
			return BucketAttention
		}
		return BucketQuiet
	}
	if p.RunningPID != nil {
		return BucketActive
	}
	if finishedRunNeedsAttention(p, time.Now()) {
		return BucketAttention
	}
	return BucketQuiet
}

// Suggest returns the one opinionated next-step string for an attention
// project. It walks its OWN priority order -- which is a deliberate MESSAGE
// ranking (e.g. "service is down" outranks "debug the error" when both
// hold), distinct from baseBucket's order-independent OR -- using the same
// shared condition predicates so the checks can't drift from the bucket's.
func Suggest(p project.Project) string {
	// A blocked-on-approval chat is the most urgent state: you're mid-session,
	// the turn can't proceed until you answer. Headline it above everything.
	if p.PendingApprovals > 0 {
		noun := "approvals"
		if p.PendingApprovals == 1 {
			noun = "approval"
		}
		return fmt.Sprintf("%d tool %s waiting for your answer. Open the chat or the Approvals inbox.",
			p.PendingApprovals, noun)
	}
	// A stalled session is high-priority: you're mid-work and it needs a push.
	// Owned (a commandem chat we can nudge) vs external (adopt/open only) -- the
	// honest capability boundary, rendered in the suggestion text.
	if stalledSession(p, time.Now()) {
		ago := CompactSince(stallElapsed(p, time.Now()))
		if p.Claude != nil && p.Claude.OwnedSession != "" {
			return fmt.Sprintf("session stalled %s - `commandem nudge %s` to continue it (or reopen the chat)", ago, p.Name)
		}
		return fmt.Sprintf("session idle %s mid-task - `commandem chat %s` to adopt (see `commandem stalled`)", ago, p.Name)
	}
	if asksOwner(p, time.Now()) {
		ago := CompactSince(stallElapsed(p, time.Now()))
		return fmt.Sprintf("agent asked you something %s ago - `commandem chat %s` to answer it", ago, p.Name)
	}
	if monitorDown(p) {
		return fmt.Sprintf("service is down (check deployment) - `commandem monitor --history %s`", p.Name)
	}
	if vulnCritical(p) {
		n := p.Vuln.Critical + p.Vuln.High
		noun := "vulnerabilities"
		if n == 1 {
			noun = "vulnerability"
		}
		return fmt.Sprintf("%d critical/high dependency %s - `commandem vulns %s`", n, noun, p.Name)
	}
	if codeScanHighSeverity(p) {
		n := p.CodeScan.Critical + p.CodeScan.High
		noun := "findings"
		if n == 1 {
			noun = "finding"
		}
		return fmt.Sprintf("%d critical/high code-content security %s - `commandem codescan %s`", n, noun, p.Name)
	}
	if linksBroken(p) {
		return fmt.Sprintf("broken links found - `commandem links %s`", p.Name)
	}
	if instructionAlerts(p) {
		noun := "changes"
		if p.InstructionAlerts == 1 {
			noun = "change"
		}
		return fmt.Sprintf("%d instruction or memory file %s to review - `commandem instructions check %s`", p.InstructionAlerts, noun, p.Name)
	}
	if budgetExceeded(p) {
		return fmt.Sprintf("tracked weekly tokens reached %d%% of the project budget - pause or raise budget_tokens_week after review",
			p.TokenBudget.Percent)
	}
	if phaseIs(p, agents.AwaitingContextReview) {
		return fmt.Sprintf("choose task-only, reviewed Matrix context, or cancel for run %s", p.Agent.RunID)
	}
	if phaseIs(p, agents.Planned, agents.AwaitingApproval) {
		return fmt.Sprintf("review the agent plan, then `commandem approve %s`", p.Name)
	}
	if killedNeedsAttention(p) {
		return fmt.Sprintf("agent run was killed - review the partial diff in %s", p.Name)
	}
	if reviewRequested(p) {
		noun := "PRs"
		if p.GH.AwaitingMyReview == 1 {
			noun = "PR"
		}
		return fmt.Sprintf("review %d %s requesting your review in %s",
			p.GH.AwaitingMyReview, noun, p.Name)
	}
	if budgetWarning(p) {
		return fmt.Sprintf("tracked weekly tokens reached %d%% of the project budget - review usage before it reaches the ceiling",
			p.TokenBudget.Percent)
	}
	if p.Error != "" {
		return fmt.Sprintf("debug the error in %s", p.Name)
	}
	if failingChecks(p) {
		var failed []string
		for _, c := range p.CheckResults {
			if !c.OK && !c.Acknowledged {
				failed = append(failed, c.Name)
			}
		}
		// Name WHICH checks failed + the command to run them, not just a count.
		if len(failed) > 0 {
			return fmt.Sprintf("investigate failing check(s): %s - `commandem check %s`", strings.Join(failed, ", "), p.Name)
		}
		return fmt.Sprintf("checks are failing - `commandem check %s`", p.Name)
	}
	if finishedRunNeedsAttention(p, time.Now()) {
		return fmt.Sprintf("review the finished run: `commandem log %s`, then `commandem next %s`", p.Name, p.Name)
	}
	if workbenchNeedsLand(p) {
		return fmt.Sprintf("land the %s workbench: `commandem workbench land %s %s` (resolve a conflict if it refuses)",
			strings.Join(p.UnlandedWorkbenches, ", "), p.UnlandedWorkbenches[0], p.Name)
	}
	if s := customSuggest(p); s != "" {
		return s
	}
	return "no action suggested"
}

// Structured suggestion-action kinds: a closed vocabulary (pinned in
// contract/vocab.json's suggestion_action_kinds, asserted against
// AllSuggestActionKinds by cmd/commandem/contract_test.go and against a
// Swift enum by WireVocabTests) a client maps to its own dispatch button
// instead of parsing Suggest's embedded CLI command. Each maps to an
// EXISTING commandem dispatch verb (see CLAUDE.md's verb index) except
// "none" (no dispatchable action -- an advisory-only suggestion) and
// "custom" (a user-configured attention_rules.* message with no fixed
// verb).
const (
	SuggestActionNone          = "none"
	SuggestActionOpen          = "open"
	SuggestActionNudge         = "nudge"
	SuggestActionApprove       = "approve"
	SuggestActionMonitor       = "monitor"
	SuggestActionVulns         = "vulns"
	SuggestActionLinks         = "links"
	SuggestActionCheck         = "check"
	SuggestActionLog           = "log"
	SuggestActionReview        = "review"
	SuggestActionWorkbenchLand = "workbench_land"
	SuggestActionCustom        = "custom"
	// Standing affordances every attention card offers regardless of the
	// specific reason (see docs/design-api-contract.md's "Structured
	// suggestion actions" addendum) -- SuggestAction below never RETURNS
	// these (they are not reason-specific recommendations), but they are
	// part of the closed vocabulary because a client renders them as
	// always-available buttons alongside whatever SuggestAction recommends.
	SuggestActionAck    = "ack"
	SuggestActionSnooze = "snooze"
	SuggestActionKill   = "kill"
)

// AllSuggestActionKinds is the closed set, for the vocab lockstep test.
func AllSuggestActionKinds() []string {
	return []string{
		SuggestActionNone, SuggestActionOpen, SuggestActionNudge,
		SuggestActionApprove, SuggestActionMonitor, SuggestActionVulns,
		SuggestActionLinks, SuggestActionCheck, SuggestActionLog,
		SuggestActionReview, SuggestActionWorkbenchLand, SuggestActionCustom,
		SuggestActionAck, SuggestActionSnooze, SuggestActionKill,
	}
}

// SuggestAction is the structured, closed-vocabulary counterpart to
// Suggest: {kind, ref, label} a client renders as a button/chip instead of
// parsing Suggest's free-text, CLI-command-embedding string (the Android
// P0 screenshot, 2026-10-14, showed `commandem approve catalyst-ui`
// rendered verbatim on a phone -- the trigger for this function). It walks
// the EXACT SAME priority chain as Suggest, branch for branch, using the
// same shared predicates -- so the two can never disagree about which
// reason applies to a given project. This is the same lockstep discipline
// Urgency already follows against Suggest ("Keep this in lockstep with
// Suggest: a new reason added there gets a rank here" -- the same rule
// applies to a new branch here).
//
// Kind is never empty (SuggestActionNone when nothing is actionable); Ref
// is the dispatch target (almost always the project name/pattern, exactly
// what a client would already pass to `commandem <action> <ref>`), empty
// for SuggestActionNone. Suggest's own text remains the source of the
// Label where one exists, so the two surfaces read consistently.
func SuggestAction(p project.Project) contract.SuggestionAction {
	if p.PendingApprovals > 0 {
		return contract.SuggestionAction{Kind: SuggestActionOpen, Ref: p.Name, Label: "Open chat"}
	}
	if stalledSession(p, time.Now()) {
		if p.Claude != nil && p.Claude.OwnedSession != "" {
			return contract.SuggestionAction{Kind: SuggestActionNudge, Ref: p.Name, Label: "Nudge"}
		}
		return contract.SuggestionAction{Kind: SuggestActionOpen, Ref: p.Name, Label: "Adopt session"}
	}
	if asksOwner(p, time.Now()) {
		return contract.SuggestionAction{Kind: SuggestActionOpen, Ref: p.Name, Label: "Answer in chat"}
	}
	if monitorDown(p) {
		return contract.SuggestionAction{Kind: SuggestActionMonitor, Ref: p.Name, Label: "View monitor history"}
	}
	if vulnCritical(p) {
		return contract.SuggestionAction{Kind: SuggestActionVulns, Ref: p.Name, Label: "View vulnerabilities"}
	}
	if linksBroken(p) {
		return contract.SuggestionAction{Kind: SuggestActionLinks, Ref: p.Name, Label: "View broken links"}
	}
	if instructionAlerts(p) {
		return contract.SuggestionAction{Kind: SuggestActionLog, Ref: p.Name, Label: "Review instruction changes"}
	}
	if budgetExceeded(p) {
		// Advisory only: Suggest's text is "pause or raise budget_tokens_week
		// after review" -- no single dispatch verb does that.
		return contract.SuggestionAction{Kind: SuggestActionNone}
	}
	if phaseIs(p, agents.AwaitingContextReview) {
		return contract.SuggestionAction{Kind: SuggestActionOpen, Ref: p.Name, Label: "Resolve context review"}
	}
	if phaseIs(p, agents.Planned, agents.AwaitingApproval) {
		return contract.SuggestionAction{Kind: SuggestActionApprove, Ref: p.Name, Label: "Approve plan"}
	}
	if killedNeedsAttention(p) {
		return contract.SuggestionAction{Kind: SuggestActionReview, Ref: p.Name, Label: "Review killed run"}
	}
	if reviewRequested(p) {
		return contract.SuggestionAction{Kind: SuggestActionReview, Ref: p.Name, Label: "Review PRs"}
	}
	if budgetWarning(p) {
		return contract.SuggestionAction{Kind: SuggestActionNone}
	}
	if p.Error != "" {
		return contract.SuggestionAction{Kind: SuggestActionLog, Ref: p.Name, Label: "View log"}
	}
	if failingChecks(p) {
		return contract.SuggestionAction{Kind: SuggestActionCheck, Ref: p.Name, Label: "Run checks"}
	}
	if finishedRunNeedsAttention(p, time.Now()) {
		return contract.SuggestionAction{Kind: SuggestActionLog, Ref: p.Name, Label: "Review finished run"}
	}
	if workbenchNeedsLand(p) {
		return contract.SuggestionAction{Kind: SuggestActionWorkbenchLand, Ref: p.Name, Label: "Land workbench"}
	}
	if s := customSuggest(p); s != "" {
		return contract.SuggestionAction{Kind: SuggestActionCustom, Ref: p.Name, Label: s}
	}
	return contract.SuggestionAction{Kind: SuggestActionNone}
}

// customSuggest returns a suggestion for the first custom attention
// rule that fires. Returns "" if none fire (caller falls through to
// "no action suggested").
func customSuggest(p project.Project) string {
	r := p.AttentionRules
	if r.StaleBranchDays > 0 && p.Git != nil && !p.Git.LastCommitTime.IsZero() {
		age := time.Since(p.Git.LastCommitTime)
		if age > time.Duration(r.StaleBranchDays)*24*time.Hour {
			return fmt.Sprintf("branch %s has no commits in %d days (threshold: %d)",
				p.Git.Branch, int(age.Hours()/24), r.StaleBranchDays)
		}
	}
	if r.MaxUncommittedFiles > 0 && p.Git != nil && p.Git.DirtyFileCount > r.MaxUncommittedFiles {
		return fmt.Sprintf("%d uncommitted files exceeds threshold of %d",
			p.Git.DirtyFileCount, r.MaxUncommittedFiles)
	}
	if r.RequireRecentCommit != "" && p.Git != nil && !p.Git.LastCommitTime.IsZero() {
		if d, err := time.ParseDuration(r.RequireRecentCommit); err == nil && d > 0 {
			age := time.Since(p.Git.LastCommitTime)
			if age > d {
				return fmt.Sprintf("no commit in %s (threshold: %s)",
					CompactSince(age), r.RequireRecentCommit)
			}
		}
	}
	return ""
}

func Hash(p project.Project) string {
	h := sha256.New()
	if p.IsPeriodic {
		fmt.Fprint(h, "periodic\n")
		names := make([]string, 0, len(p.CheckResults))
		ok := make(map[string]bool, len(p.CheckResults))
		for _, c := range p.CheckResults {
			names = append(names, c.Name)
			ok[c.Name] = c.OK
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(h, "%s:%t\n", n, ok[n])
		}
	} else {
		fmt.Fprint(h, "longrun\n")
		fmt.Fprintf(h, "last_completion=%s\n", p.LastCompletion)
		fmt.Fprintf(h, "error=%s\n", p.Error)
		if p.RunningPID != nil {
			fmt.Fprintf(h, "running_pid=%d\n", *p.RunningPID)
		}
	}
	// gh state is folded in so an ack invalidates when review-request
	// counts change. MyOpenPRs is excluded — pushing a new PR shouldn't
	// re-surface an acked beacon-completion item.
	if p.GH != nil {
		fmt.Fprint(h, "gh\n")
		fmt.Fprintf(h, "awaiting_review=%d\n", p.GH.AwaitingMyReview)
	}
	// agent phase folded in so an ack auto-invalidates when a new plan
	// appears (or its phase changes), re-surfacing it for review.
	if p.Agent != nil {
		fmt.Fprintf(h, "agent=%s:%s\n", p.Agent.Phase, p.Agent.Task)
	}
	// monitor status folded in so an ack auto-invalidates when the
	// service goes down (or recovers), re-surfacing it for review. The
	// environment name is folded in too (additive) so an ack on a
	// multi-environment project's staging-down episode doesn't silently
	// also suppress a LATER, different environment going down.
	if p.Monitor != nil {
		fmt.Fprintf(h, "monitor=%s:%s:%d\n", p.Monitor.Status, p.Monitor.Environment, p.Monitor.ConsecutiveDown)
	}
	// vuln counts folded in so an ack auto-invalidates when a new
	// critical/high finding appears (or is resolved), re-surfacing it.
	if p.Vuln != nil {
		fmt.Fprintf(h, "vuln=%d:%d\n", p.Vuln.Critical, p.Vuln.High)
	}
	// codescan counts folded in so an ack auto-invalidates when a new
	// critical/high code-content finding appears (or is resolved).
	if p.CodeScan != nil {
		fmt.Fprintf(h, "codescan=%d:%d\n", p.CodeScan.Critical, p.CodeScan.High)
	}
	// pending-approval count folded in so an ack auto-invalidates when a new
	// tool gate appears (or is answered), re-surfacing the blocked chat.
	if p.PendingApprovals > 0 {
		fmt.Fprintf(h, "pending_approvals=%d\n", p.PendingApprovals)
	}
	if p.TokenBudget != nil {
		fmt.Fprintf(h, "token_budget=%d:%d:%d\n", p.TokenBudget.Limit,
			p.TokenBudget.Used, p.TokenBudget.Percent)
	}
	// Stalled folds in as a BOOLEAN (never the elapsed time), so a non-stalled
	// project's hash stays byte-identical, a stalled ack holds across ticks, and
	// it auto-invalidates the moment the session un-stalls (you reply / it runs).
	if asksOwner(p, time.Now()) {
		fmt.Fprint(h, "asks_owner\n")
	}
	if stalledSession(p, time.Now()) {
		fmt.Fprint(h, "stalled\n")
	}
	// Custom attention rule inputs folded in so an ack auto-invalidates
	// when the underlying state changes (e.g., a commit lands and
	// clears a stale-branch trigger).
	if p.Git != nil && !p.Git.LastCommitTime.IsZero() {
		fmt.Fprintf(h, "last_commit=%s\n", p.Git.LastCommitTime.Truncate(time.Minute).Format(time.RFC3339))
	}
	if p.Git != nil && p.Git.DirtyFileCount > 0 {
		fmt.Fprintf(h, "dirty_count=%d\n", p.Git.DirtyFileCount)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// hasWaitingChat covers ambient waiting metadata only. Claude transcript
// stall detection intentionally keeps its separate, provider-specific inputs.
func hasWaitingChat(p project.Project) bool {
	return p.ChatWaitingInput || (p.Claude != nil && p.Claude.WaitingInput)
}

// WaitingInputTag returns the chat-level status annotation: "(stalled Nm)" when
// the session has stalled (aged past the window), else "(waiting for input)"
// for a fresh live chat waiting on you. Empty otherwise. Stall takes precedence
// so an aged wait reads as stuck, not merely waiting.
func WaitingInputTag(p project.Project) string {
	now := time.Now()
	if stalledSession(p, now) {
		return "  (stalled " + CompactSince(stallElapsed(p, now)) + ")"
	}
	if hasWaitingChat(p) {
		return "  (waiting for input)"
	}
	return ""
}

// ExcludedTag annotates a project excluded from the attention bucket by a
// configured attention_exclude_tags match (see project.Project.
// AttentionExcluded), so the reason is self-describing instead of a project
// just silently never alarming. Empty when not excluded.
func ExcludedTag(p project.Project) string {
	if !p.AttentionExcluded {
		return ""
	}
	if p.AttentionExcludedTag != "" {
		return "  [excluded from attention: " + p.AttentionExcludedTag + "]"
	}
	return "  [excluded from attention]"
}

// Tags concatenates every per-source annotation for one status line.
func Tags(p project.Project) string {
	// FocusTag leads: "working ..." is the at-a-glance "you're on
	// this" cue and should precede the source detail tags.
	// WaitingInputTag follows focus: it's a transient chat-level
	// signal, more specific than the source-detail tags. ExcludedTag trails
	// everything else -- it is advisory ("here's why this never alarms"),
	// not a live status signal like the others.
	return FocusTag(p) + WaitingInputTag(p) + TokenBudgetTag(p) + MonitorTag(p) + LinksTag(p) + GitTag(p) + GhTag(p) + ClaudeTag(p) + AgentTag(p) + ExcludedTag(p)
}

func TokenBudgetTag(p project.Project) string {
	if p.TokenBudget == nil || p.TokenBudget.Limit <= 0 {
		return ""
	}
	return fmt.Sprintf("  [tracked 7d tokens %d%%]", p.TokenBudget.Percent)
}
