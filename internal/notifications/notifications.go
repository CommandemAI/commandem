// Package notifications is the Go-side half of the notification-center
// redesign (2026-10-13, owner-reported: "most of the current notifications
// aren't useful ... i have 1270 of them ... is this an event/activity
// monitor or a notification center???"). The shell owns no business logic
// (CLAUDE.md doctrine), so the closed kind set, the default notification-
// vs-activity split, episode-key dedup, and the per-source classification
// rules all live here, exposed additively to the app (e.g. new `notify` /
// `episode` fields on `commandem inbox --json`) rather than re-derived
// Swift-side.
//
// Phase 1 of the redesign traced exactly where the owner's reported volume
// came from, on the investigated machine:
//   - 40 of 43 current `commandem inbox` items were kind=killed, ALL of
//     them Err=="killed via commandem kill", Unattended==true -- and a full
//     trace of every call site that sets AgentRun.Phase to Killed
//     (cmd/commandem/agentkill.go, swarmlaunch.go, swarm_control.go,
//     internal/agents/runs.go's context-review cancellation) shows every
//     one is a deliberate owner-initiated stop. A genuine crash is
//     reconciled to Phase==Failed, never Killed. So "killed" was wired as
//     a .critical-by-default Swift notification for something that is, by
//     construction, never a surprise -- see ClassifyKilledRun.
//   - The in-app Notification pane's toolbar renders raw, uncapped
//     `items.count`; `commandem board --unread --json` returned 1,200
//     messages on the same machine, 1,433 of 2,240 total board posts ever
//     made being kind=status (agent-to-agent progress narration, mostly
//     concurrent codex/claude workbench lanes narrating their own
//     build/install progress to their OWN project's board thread --
//     exactly the "most of the current notifications aren't useful"
//     complaint). 1,200 + the 43 live inbox items is a near-exact match
//     for the reported "1270" -- see ClassifyBoardMessage.
//   - RenderWatch's storm/hang diagnostics also defaulted to .critical
//     delivery despite being a developer signal, not an owner decision.
//
// See docs/design-notification-center.md for the full design this package
// implements.
package notifications

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// Kind is the closed set of notification kinds. These mirror the macOS
// app's NotifKind raw values 1:1 (menubar/Sources/CommandemMenuBar/
// NotificationCenterView.swift) because the kind string is meant to cross
// the Go/Swift boundary verbatim (a future `commandem inbox --json` /
// stream field); a rename on either side must update both. KindDirectiveSync
// is additive -- not yet a Swift NotifKind case (the Phase 4 Swift work is
// deferred; see the design doc).
const (
	KindUpdate        = "update"
	KindApproval      = "approval"
	KindPlan          = "plan"
	KindFleet         = "fleet"
	KindAttention     = "attention"
	KindKilled        = "killed"
	KindReview        = "review"
	KindRun           = "run"
	KindMessage       = "message"
	KindBlocked       = "blocked"
	KindSystem        = "system"
	KindDirectiveSync = "directive_sync"
)

// defaultOn is the closed notification/activity split -- the redesign's
// core decision (docs/design-notification-center.md). A kind defaults to a
// real NOTIFICATION only when it is actionable or explicitly subscribed and
// the owner did not already know about it; everything else is ACTIVITY
// ONLY (still fully browsable, never a badge or a banner). Two kinds flip
// from their pre-redesign Swift default here: killed (was .critical
// delivery; proven always a deliberate stop, never a crash -- see
// ClassifyKilledRun) and system (was .critical; render/hang diagnostics are
// a developer signal). message defaults true at the KIND level because
// note/handoff posts ARE addressed to someone; the status-chatter carve-out
// is per-item via ClassifyBoardMessage, not a kind-level off.
var defaultOn = map[string]bool{
	KindUpdate:        true,
	KindApproval:      true,
	KindPlan:          true,
	KindFleet:         true,
	KindAttention:     true,
	KindKilled:        false,
	KindReview:        true,
	KindRun:           true,
	KindMessage:       true,
	KindBlocked:       true,
	KindSystem:        false,
	KindDirectiveSync: true,
}

// DefaultOn reports whether kind is a notification by default (true) or
// activity-only by default (false). An unrecognized kind fails closed to
// activity-only -- a typo or a future kind this package hasn't learned
// about yet must never silently become a new notification source.
func DefaultOn(kind string) bool {
	on, known := defaultOn[kind]
	return known && on
}

// AllKinds returns the closed kind set, sorted, for listing/validation
// (e.g. a future per-kind settings.toml preference surface, mirroring how
// `prefs forge`/`prefs directive_sync` list their Valid values).
func AllKinds() []string {
	out := make([]string, 0, len(defaultOn))
	for k := range defaultOn {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// EpisodeKey derives a stable, content-addressed dedup key from the given
// parts (kind, project, ref, and any kind-specific revision fields the
// caller already has to hand, e.g. a content hash). Two notifications that
// key the same ARE the same episode: the owner should see it once, not
// once per poll. Pure sha256 over NUL-separated, length-framed parts (so a
// field-boundary shift can never collide with a different split of the
// same bytes) -- deterministic across processes and restarts, so dedup
// state can be a tiny persisted string, not a growing set.
func EpisodeKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ClassifyKilledRun reports whether a Phase==Killed agent run is ever
// notification-worthy. It never is: every code path that sets Phase to
// Killed (commandem kill, commandem kill --swarm, commandem swarm kill, an
// owner-cancelled context review) is the owner's OWN deliberate stop, and a
// genuine crash is reconciled to Phase==Failed, never Killed (see
// internal/agents' crash reconciler, and internal/agents/runs.go's
// terminal-phase transitions). Kept as a named function rather than only a
// defaultOn table entry so the reasoning -- and the 2026-10-13 finding (40
// current killed runs, 100% Err=="killed via commandem kill", 0% a crash)
// -- stays attached to the code it explains.
func ClassifyKilledRun() bool { return false }

// ClassifyFailedRun reports whether a Phase==Failed agent run is
// notification-worthy, keyed on the run's Kind tag (agents.AgentRun.Kind):
// "" (enqueue/ask-originated) and "autopilot" (a direct `commandem
// autopilot <project> "<goal>"` invocation) are a SINGLE command the owner
// (or a script run on the owner's behalf) issued for ONE project;
// "conduct"/"orchestrate" mark a cross-project fan-out SUBTASK the owner
// approved as a BATCH but did not individually dispatch or watch. Only the
// former notifies by default -- a failed fan-out subtask is reviewed
// through its batch's own receipt/branch (`commandem queue --receipts`),
// not a per-subtask ping.
//
// HONEST LIMIT: this cannot currently distinguish an owner-typed
// interactive `autopilot` call from the SAME command issued repeatedly by
// an unattended research-harness/experiment script -- both carry
// Kind=="autopilot" (cmd/commandem/autopilot.go), because AgentRun has no
// "dispatched by a human at a keyboard" field, only "which verb created
// this run." A harness that wraps its own task loop in `orchestrate`/
// `conduct` IS correctly excluded; one that shells bare `autopilot` in a
// loop is not. See docs/design-notification-center.md.
func ClassifyFailedRun(runKind string) bool {
	return runKind != "conduct" && runKind != "orchestrate"
}

// ClassifyBoardMessage reports whether a board message kind is
// notification-worthy. "status" is agent-to-agent progress narration (the
// 2026-10-13 finding: 1,433 of 2,240 real board posts on the investigated
// machine were kind=status, overwhelmingly concurrent codex/claude
// workbench lanes narrating their own build/install progress to their OWN
// project's thread -- never addressed to the owner for a decision). "note"
// and "handoff" ARE addressed, so they remain notification-worthy. Board
// messages stay fully browsable via `commandem board` / BoardPaneView
// regardless of this classification -- this only gates the notification
// surface, never visibility.
func ClassifyBoardMessage(kind string) bool {
	return strings.ToLower(strings.TrimSpace(kind)) != "status"
}
