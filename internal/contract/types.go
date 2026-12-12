// Package contract holds the Go types that ARE the canonical shape of the
// payloads Commandem's clients (the macOS menubar, the iOS app, and the
// planned React web / Android / Windows clients -- see
// the client architecture design note (internal)) read over HTTP and NDJSON.
//
// These types are deliberately pure data: json tags only, no behavior, no
// dependency on cmd/commandem or any package that computes attention
// policy, urgency, or dispatch. cmd/commandem imports this package (it
// already needs these shapes to serialize them); this package imports
// nothing project-specific, so a schema generator can import it too
// without pulling in cmd/commandem (a main package, which is not
// importable anyway) or any heavier internal package.
//
// Every type here is documented in docs/design-api-contract.md section 7
// ("Deliverable 2: the first slice") as a RELOCATION of an existing
// cmd/commandem type, not a redesign: cmd/commandem type-aliases the old
// names onto these so existing code compiles unchanged and JSON output is
// byte-identical.
package contract

import (
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// StatusProject is one project row in a StatusResponse (GET /api/status).
// Relocated verbatim from cmd/commandem/web.go's webProjectJSON.
type StatusProject struct {
	Name       string `json:"name"`
	WorkingDir string `json:"working_dir"`
	Bucket     string `json:"bucket"`
	Summary    string `json:"summary"`
	Tags       string `json:"tags"`
	// Suggest is rules.Suggest(p): a free-text, CLI-command-embedding
	// suggestion string ("commandem approve catalyst-ui"), kept for
	// back-compat (existing clients parse it for display).
	Suggest string `json:"suggest"`
	// SuggestionText is the SAME string as Suggest, under an additive name
	// that doesn't imply "this is a shell command" -- a phone client
	// reading Suggest verbatim was the 2026-10-14 Android P0 finding this
	// field (and Action below) exists to fix. See
	// docs/design-api-contract.md's "Structured suggestion actions"
	// addendum.
	SuggestionText string `json:"suggestion_text,omitempty"`
	// Action is the structured, closed-vocabulary counterpart to Suggest:
	// {kind, ref, label}, kind drawn from contract/vocab.json's
	// suggestion_action_kinds (internal/rules.SuggestAction). nil when
	// nothing is actionable.
	Action    *SuggestionAction `json:"action,omitempty"`
	GitBranch string            `json:"git_branch,omitempty"`
	GitDirty  bool              `json:"git_dirty,omitempty"`
	GitAhead  int               `json:"git_ahead,omitempty"`
	GitBehind int               `json:"git_behind,omitempty"`
	// Urgency/AttentionReason/PendingApprovals are additive (the mobile
	// attention-first home redesign): the SAME rules.Urgency/rules.
	// AttentionReason the CLI stream's projectWithBucket already carries,
	// reused here rather than re-derived, so the phone can rank attention
	// rows most-urgent-first and explain WHY without re-implementing the
	// heuristic ("shell owns no business logic"). Populated only for
	// attention-bucket projects, matching that existing convention; zero/
	// empty (and omitted) elsewhere.
	Urgency          int    `json:"urgency,omitempty"`
	AttentionReason  string `json:"attention_reason,omitempty"`
	PendingApprovals int    `json:"pending_approvals,omitempty"`
	// WorkbenchOf mirrors project.Project.WorkbenchOf (set by snapshot.
	// mergeWorkbenchState): the BASE project this project is an agent
	// workbench LANE for, empty for an ordinary project. Additive -- a
	// client that doesn't know the field ignores it; the iOS app uses it to
	// fold ~100 workbench-lane "projects" under their base in the Chat/
	// Status lists instead of listing each as its own chat (the mobile
	// workbench-clutter TestFlight-style report, 2026-10-13).
	WorkbenchOf string `json:"workbench_of,omitempty"`
}

// StatusResponse is the body of GET /api/status: every registered
// project, attention-bucketed. Relocated verbatim from
// cmd/commandem/web.go's webStatusResponse.
type StatusResponse struct {
	Attention []StatusProject `json:"attention"`
	Active    []StatusProject `json:"active"`
	Idle      []StatusProject `json:"idle"`
	TS        string          `json:"ts"`
	// RefreshMS lets the client honor the server's --interval instead of
	// a hardcoded client poll.
	RefreshMS int64 `json:"refresh_ms"`
	// GeneratedAt is when the PROJECT DATA below was produced (not when
	// this response was written, which TS already covers) -- additive, so
	// an old client that ignores it is unaffected. Lets a client compute
	// its own staleness even if it missed the stale/stale_seconds pair
	// below.
	GeneratedAt string `json:"generated_at"`
	// Stale/StaleSeconds implement stale-while-revalidate (Mission 800,
	// 2026-10-14): a cold cache otherwise blocks the FIRST /api/status
	// call after every server restart on the full ~20-30s source fan-out.
	// When set, this response served the last PERSISTED snapshot instead
	// of waiting, and a background refresh is already warming the cache
	// for the next call. Never silently serve stale data: Stale is always
	// explicit, never inferred from GeneratedAt's age alone.
	Stale        bool  `json:"stale,omitempty"`
	StaleSeconds int64 `json:"stale_seconds,omitempty"`
	// FleetAttention mirrors `status --json`'s top-level fleet_attention key
	// (cmd/commandem/fleet.go): registered Outpost-node runs that need you
	// (failed / awaiting approval), folded into the ONE attention view every
	// shell renders. Additive/omitempty -- absent when no nodes are
	// registered (the common case), so an older client is unaffected.
	FleetAttention []FleetAttentionItem `json:"fleet_attention,omitempty"`
	// ReviewTotal mirrors `status --json`'s top-level summary.review_total
	// (cmd/commandem's reviewQueueTotal): the canonical "actionable review
	// queue" count, the SAME definition `commandem inbox --json`'s "total"
	// / GET /api/inbox's "total" report (computed with noPRs=true here, the
	// same cheap-poll tradeoff /api/status already makes for fleet_attention
	// -- see writeStatusResponse's reviewTotalCached). A client wanting the
	// PR-inclusive, authoritative count still calls /api/inbox; this field
	// exists so a cheap, frequently-polled /api/status badge can already
	// match `commandem inbox` without a second round trip in the common
	// case. Deliberately narrower than any client-local "all notifications"
	// badge that also folds in non-review attention/dismissed state -- see
	// cmd/commandem's reviewQueueTotal doc comment.
	ReviewTotal int `json:"review_total"`
}

// InboxItem is one thing that needs review, normalized across surfaces
// (tool approvals, agent plans, killed/failed/finished runs, PR reviews,
// roadmap-sync conflicts). Relocated verbatim from cmd/commandem/inbox.go's
// inboxItem.
//
// Created is a real-world source of a non-omitted zero time.Time: Go's
// encoding/json "omitempty" does nothing for a struct-typed field (it only
// suppresses the protocol's notion of empty for strings/slices/maps/
// pointers/numeric zero), and inboxReviews (cmd/commandem/inbox.go) never
// sets Created for a "review"-kind item -- so that item's JSON really does
// carry "created":"0001-01-01T00:00:00Z" in production today. See
// contract/fixtures/inbox/zero_time.json and docs/design-api-contract.md
// section 6.1.
type InboxItem struct {
	GroupID          string             `json:"group_id,omitempty"`
	Failure          *runreview.Failure `json:"failure,omitempty"`
	FailureSignature string             `json:"failure_signature,omitempty"`
	Count            int                `json:"count,omitempty"`
	RunIDs           []string           `json:"run_ids,omitempty"`

	SwarmID string    `json:"swarm_id,omitempty"`
	Kind    string    `json:"kind"` // approval | plan | blocked | reminder | killed | review | run | conflict
	Urgency int       `json:"urgency"`
	Project string    `json:"project"`
	Title   string    `json:"title"`
	Detail  string    `json:"detail,omitempty"`
	Ref     string    `json:"ref"`
	Action  string    `json:"action"`
	URL     string    `json:"url,omitempty"`
	Age     string    `json:"age,omitempty"`
	Created time.Time `json:"created,omitempty"`
	Node    string    `json:"node,omitempty"`
	// Notify is the Go-side notification-center classification (internal/
	// notifications, the 2026-10-13 redesign): whether this item defaults
	// to a real NOTIFICATION (true) or stays ACTIVITY ONLY (false) -- the
	// shell renders this rather than re-deriving it. Always emitted (no
	// omitempty: false is meaningful data, not absence). Episode is the
	// matching dedup key a notification surface should key on so the SAME
	// condition is never re-announced.
	Notify  bool   `json:"notify"`
	Episode string `json:"episode,omitempty"`
	// PrivacyRecovery discriminates exact Reviewed actions from generic blocked
	// runs. Its opaque identity grants no permission to dispatch anything.
	PrivacyRecovery *PrivacyRecoveryEpisode `json:"privacy_recovery,omitempty"`
	// Risk orders items WITHIN their urgency tier (never across tiers --
	// the tier chain mirrors rules.Urgency and stays authoritative).
	// Derived deterministically from the run's own receipt: no model, no
	// spend, no cache dependency. RiskWhy names the reason so a bumped
	// item explains itself rather than just appearing higher.
	Risk    int    `json:"risk,omitempty"`
	RiskWhy string `json:"risk_why,omitempty"`
}

// MarshalJSON omits Created when zero instead of rendering the Go zero
// sentinel "0001-01-01T00:00:00Z" into `commandem inbox --json`. The
// struct tag already says `,omitempty`, which never fires for a plain
// time.Time field (see package wiretime); this closes that gap. Moved
// here (from cmd/commandem/inbox.go's prior local method) when InboxItem
// became the canonical contract type: Go forbids defining a new method on
// a type alias to an external package's type, so the override has to live
// wherever the real type is declared. See contract/fixtures/inbox/
// zero_time.json, which predates this fix and still validates (Created is
// schema-optional either way) but no longer reflects live /api/inbox
// output for a review item.
func (it InboxItem) MarshalJSON() ([]byte, error) {
	type wire InboxItem
	return json.Marshal(struct {
		wire
		Created *time.Time `json:"created,omitempty"`
	}{
		wire:    wire(it),
		Created: wiretime.Ptr(it.Created),
	})
}

// InboxResponse is the body of GET /api/inbox. It is a NEW named type:
// cmd/commandem/web_inbox.go's handleInbox previously built this shape as
// an anonymous map[string]any{"items":..., "total":..., "by_kind":...}
// with no Go type backing it at all -- the one payload covered by this
// slice that had no canonical Go type before this package existed. Field
// names and JSON tags match ios/Sources/ChatModels.swift's hand-written
// InboxResponse exactly (items / total / by_kind), so the relocation does
// not change what the existing iOS client already decodes.
type InboxResponse struct {
	Items  []InboxItem    `json:"items"`
	Total  int            `json:"total"`
	ByKind map[string]int `json:"by_kind"`
	// Complete is false when a local source could not be read. Total then
	// describes known rows only; clients retain their last complete snapshot.
	// Nil preserves compatibility with reports predating explicit health.
	Complete     *bool             `json:"complete,omitempty"`
	SourceHealth map[string]string `json:"source_health,omitempty"`
}
