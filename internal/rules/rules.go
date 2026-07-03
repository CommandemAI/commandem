// Package rules is polaris's attention policy: which bucket a project
// lands in, the one-line suggested next action, the per-source status
// tags, and the ack-invalidation hash. Extracted from cmd/polaris so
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

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/monitor"
	"github.com/example-org/private-repo/internal/project"
)

// defaultFocusWindow is how recently a project must have had Claude
// activity to count as "what you're working on now".
const defaultFocusWindow = 30 * time.Minute

// focusWindow is defaultFocusWindow, overridable via
// POLARIS_FOCUS_WINDOW (a Go duration: 45m, 2h, ...). Invalid /
// non-positive values fall back to the default.
func focusWindow() time.Duration {
	if v := os.Getenv("POLARIS_FOCUS_WINDOW"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return defaultFocusWindow
}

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
		if p.Monitor.ConsecutiveDown > 1 {
			return "  [DOWN " + strconv.Itoa(p.Monitor.ConsecutiveDown) + "x]"
		}
		return "  [DOWN]"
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
	case agents.Running, agents.Planning, agents.Executing:
		ago := "?"
		if !p.Agent.UpdatedAt.IsZero() {
			ago = CompactSince(time.Since(p.Agent.UpdatedAt))
		}
		return "  <agent: " + p.Agent.Phase + " " + ago + ">"
	case agents.Queued:
		return "  <agent: queued>"
	case agents.Planned, agents.AwaitingApproval:
		return "  <agent: plan awaiting approval>"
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
	// attention, never notifies.
	if b == BucketQuiet && p.Claude != nil && p.Claude.WaitingInput {
		return BucketActive
	}
	return b
}

// customAttention checks user-configurable attention rules from the
// [attention] table in polaris.toml. Returns true if any enabled rule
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

// linksBroken: broken links on the last run are actionable. Errored runs
// (the hook couldn't execute) don't alarm.
func linksBroken(p project.Project) bool {
	return p.Links != nil && !p.Links.OK && !p.Links.Errored
}

// reviewRequested: a PR awaiting the user's review is actionable.
func reviewRequested(p project.Project) bool {
	return p.GH != nil && p.GH.AwaitingMyReview > 0
}

// failingChecks: a periodic project whose last check run failed.
func failingChecks(p project.Project) bool {
	return p.IsPeriodic && p.CheckOK != nil && !*p.CheckOK
}

func baseBucket(p project.Project) string {
	if p.Error != "" {
		return BucketAttention
	}
	if monitorDown(p) {
		return BucketAttention
	}
	if linksBroken(p) {
		return BucketAttention
	}
	// A live chat/agent has a tool GATED on your Allow/Deny: the turn is
	// blocked until you answer, so the project needs you now. Checked before
	// the in-motion agent phases below (a running agent that hits a gate is
	// waiting, not making progress).
	if p.PendingApprovals > 0 {
		return BucketAttention
	}
	// Checked before periodic/long-run state so a quiet project with a
	// pending review still surfaces.
	if reviewRequested(p) {
		return BucketAttention
	}
	// agent signal: a plan you asked for (ask) or the runner produced
	// is waiting on your approve — among the most actionable states.
	// A killed run also needs you (review the partial diff).
	if phaseIs(p, agents.Planned, agents.AwaitingApproval, agents.Killed) {
		return BucketAttention
	}
	// queued or in-flight (planning/running/executing) is in motion —
	// active, not actionable yet.
	if phaseIs(p, agents.Running, agents.Planning, agents.Executing, agents.Queued) {
		return BucketActive
	}
	if p.IsPeriodic {
		if p.CheckOK != nil && !*p.CheckOK {
			return BucketAttention
		}
		return BucketQuiet
	}
	if p.RunningPID != nil {
		return BucketActive
	}
	if p.LastCompletion != "" {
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
		return fmt.Sprintf("%d tool %s awaiting Allow/Deny - open the chat or the Approvals inbox",
			p.PendingApprovals, noun)
	}
	if monitorDown(p) {
		return fmt.Sprintf("service is down (check deployment) - `polaris monitor --history %s`", p.Name)
	}
	if linksBroken(p) {
		return fmt.Sprintf("broken links found - `polaris links %s`", p.Name)
	}
	if phaseIs(p, agents.Planned, agents.AwaitingApproval) {
		return fmt.Sprintf("review the agent plan, then `polaris approve %s`", p.Name)
	}
	if phaseIs(p, agents.Killed) {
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
	if p.Error != "" {
		return fmt.Sprintf("debug the error in %s", p.Name)
	}
	if failingChecks(p) {
		var failed []string
		for _, c := range p.CheckResults {
			if !c.OK {
				failed = append(failed, c.Name)
			}
		}
		// Name WHICH checks failed + the command to run them, not just a count.
		if len(failed) > 0 {
			return fmt.Sprintf("investigate failing check(s): %s - `polaris check %s`", strings.Join(failed, ", "), p.Name)
		}
		return fmt.Sprintf("checks are failing - `polaris check %s`", p.Name)
	}
	if p.LastCompletion != "" && p.RunningPID == nil {
		return fmt.Sprintf("review the finished run: `polaris log %s`, then `polaris next %s`", p.Name, p.Name)
	}
	if s := customSuggest(p); s != "" {
		return s
	}
	return "no action suggested"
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
	// service goes down (or recovers), re-surfacing it for review.
	if p.Monitor != nil {
		fmt.Fprintf(h, "monitor=%s:%d\n", p.Monitor.Status, p.Monitor.ConsecutiveDown)
	}
	// pending-approval count folded in so an ack auto-invalidates when a new
	// tool gate appears (or is answered), re-surfacing the blocked chat.
	if p.PendingApprovals > 0 {
		fmt.Fprintf(h, "pending_approvals=%d\n", p.PendingApprovals)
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

// WaitingInputTag returns a "waiting for input" annotation when a
// live chat session is waiting for the user to type. Empty otherwise.
func WaitingInputTag(p project.Project) string {
	if p.Claude != nil && p.Claude.WaitingInput {
		return "  (waiting for input)"
	}
	return ""
}

// Tags concatenates every per-source annotation for one status line.
func Tags(p project.Project) string {
	// FocusTag leads: "working ..." is the at-a-glance "you're on
	// this" cue and should precede the source detail tags.
	// WaitingInputTag follows focus: it's a transient chat-level
	// signal, more specific than the source-detail tags.
	return FocusTag(p) + WaitingInputTag(p) + MonitorTag(p) + LinksTag(p) + GitTag(p) + GhTag(p) + ClaudeTag(p) + AgentTag(p)
}
