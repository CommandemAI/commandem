package contract

import (
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// This file covers the `commandem stream` NDJSON protocol
// (internal/stream, priority 3 in docs/design-api-contract.md section 3):
// hello / snapshot / attention_enter / attention_leave / error, plus the
// additive fleet_attention and smart_groups snapshot keys. Unlike the
// status/inbox HTTP payloads (whose bodies are a single flat struct), every
// stream line is an ENVELOPE: the real wire object is the event's own
// fields PLUS "event" and "ts", stamped by stream.Encoder.Emit on every
// call (internal/stream/stream.go). So each event type here carries its
// own Event/TS fields rather than being wrapped by a separate envelope
// type -- that is the actual shape a consumer decodes, byte for byte.
//
// project.Project is imported directly (not re-mirrored) because it is
// ALREADY pure data (internal/project imports only "time", same as this
// package) -- unlike internal/agents (see chat.go's doc comment), there is
// no heavier internal package or circular-import hazard pulled in by using
// the real type.

// StreamProject is one row of a `snapshot` event's "projects" array.
// Relocated verbatim from cmd/commandem/status.go's projectWithBucket,
// which embeds project.Project WITHOUT a json tag -- so on the wire, every
// Project field is PROMOTED to this object's top level, not nested under a
// "Project" key. See addStructFields in schema.go for how the generator
// reproduces that promotion.
type StreamProject struct {
	project.Project
	Bucket string `json:"bucket"`
	// Suggest is rules.Suggest(p): a free-text, CLI-command-embedding
	// suggestion string, kept for back-compat (existing clients parse it
	// for display). SuggestionText/Action below are the additive,
	// client-renderable replacement -- see docs/design-api-contract.md's
	// "Structured suggestion actions" addendum and
	// internal/rules.SuggestAction.
	Suggest string `json:"suggest,omitempty"`
	// SuggestionText is the SAME string as Suggest, under an additive name
	// that does not imply "this is a shell command" the way a bare
	// "suggest" key read verbatim on a phone did (the Android P0 2026-10-14
	// screenshot this field exists to fix). A future client migrates to
	// this field + Action and can eventually drop Suggest; both are
	// populated identically today so neither client breaks mid-migration.
	SuggestionText string `json:"suggestion_text,omitempty"`
	// Action is the structured, closed-vocabulary counterpart to Suggest:
	// {kind, ref, label}, kind drawn from contract/vocab.json's
	// suggestion_action_kinds. nil when Suggest has no actionable dispatch
	// (e.g. "no action suggested", or an advisory-only budget warning).
	Action *SuggestionAction `json:"action,omitempty"`
	// Urgency is rules.Urgency for an attention project (higher = more
	// urgent). 0 for non-attention.
	Urgency int `json:"urgency,omitempty"`
	// SmartGroups: filter-defined group names this project matches.
	SmartGroups []string `json:"smart_groups,omitempty"`
	// Stalled: a Claude session commandem owns went quiet past its window.
	Stalled bool `json:"stalled,omitempty"`
}

// SuggestionAction is the structured dispatch action a client can render as
// a button/chip instead of parsing Suggest's free-text CLI command. Kind is
// a closed vocabulary pinned in contract/vocab.json's
// suggestion_action_kinds (asserted against internal/rules' consts by
// cmd/commandem/contract_test.go, and against a Swift enum by
// WireVocabTests). Ref is the dispatch target (almost always the project
// name/pattern, exactly what a client would already pass to `commandem
// <action>`); Label is a short human button caption. All three empty/zero
// is never emitted -- a nil *SuggestionAction means "nothing actionable",
// not a present-but-empty action.
type SuggestionAction struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref,omitempty"`
	Label string `json:"label,omitempty"`
}

// FleetAttentionItem is one entry in a `snapshot` event's additive
// "fleet_attention" array: a remote Outpost node run that needs the user
// (failed or awaiting approval). Relocated verbatim from
// cmd/commandem/fleet.go's fleetAttnItem.
type FleetAttentionItem struct {
	Run     string `json:"run"` // namespaced <node>:<run_id>
	Node    string `json:"node"`
	Project string `json:"project"`
	Task    string `json:"task,omitempty"`
	Phase   string `json:"phase"`  // failed | awaiting-approval | planned
	Reason  string `json:"reason"` // human phrase for the status line
	Err     string `json:"err,omitempty"`
}

// SmartGroupMembership is one entry in a `snapshot` event's additive
// "smart_groups" array: a filter-defined group and the project names it
// currently matches. Relocated verbatim from
// cmd/commandem/status.go's smartGroupMembership.
type SmartGroupMembership struct {
	Name    string   `json:"name"`
	Expr    string   `json:"expr"`
	Matches []string `json:"matches"`
}

// StreamHelloEvent is the first line on every stream connection.
type StreamHelloEvent struct {
	Event         string    `json:"event"`
	TS            time.Time `json:"ts"`
	SchemaVersion int       `json:"schema_version"`
}

// SourceAvailability reports an OBSERVED interruption of the polaris project
// aggregate. nil/absent means not reported, never measured complete. Polaris
// names sources.polaris (registry plus augmentations), not GitHub alone.
type SourceAvailability struct {
	Source SourceAvailabilitySource `json:"source"`
	State  SourceAvailabilityState  `json:"state"`
	Reason SourceAvailabilityReason `json:"reason"`
}

type SourceAvailabilitySource string
type SourceAvailabilityState string
type SourceAvailabilityReason string

const (
	SourceAvailabilityPolaris         SourceAvailabilitySource = "polaris"
	SourceAvailabilityIncomplete      SourceAvailabilityState  = "incomplete"
	SourceAvailabilityFanoutDeadline  SourceAvailabilityReason = "fanout_deadline"
	SourceAvailabilityFanoutCancelled SourceAvailabilityReason = "fanout_cancelled"
)

// StreamSnapshotEvent is the full project list with merged source state,
// re-emitted whenever it changes (or the keepalive floor elapses).
// Offline/FleetAttention/SmartGroups/Stale/AsOf are all additive and
// omitted in the common case (see internal/stream.Encoder's
// SnapshotOffline/SnapshotFleet/SnapshotFull/SnapshotStale doc comments
// for exactly when each is set).
type StreamSnapshotEvent struct {
	Event              string                 `json:"event"`
	TS                 time.Time              `json:"ts"`
	Projects           []StreamProject        `json:"projects"`
	Offline            bool                   `json:"offline,omitempty"`
	SourceAvailability *SourceAvailability    `json:"source_availability,omitempty"`
	FleetAttention     []FleetAttentionItem   `json:"fleet_attention,omitempty"`
	SmartGroups        []SmartGroupMembership `json:"smart_groups,omitempty"`
	// Stale + AsOf: this snapshot was sourced from a PERSISTED prior fetch
	// (the cold-start first-paint path), not the live fan-out. See
	// internal/stream.Encoder.SnapshotStale.
	Stale bool      `json:"stale,omitempty"`
	AsOf  time.Time `json:"as_of,omitempty"`
	// ReviewTotal is the canonical Go-computed "actionable review queue"
	// count -- the SAME definition `commandem inbox --json`'s "total"
	// reports (cmd/commandem's reviewQueueTotal). Only set by
	// internal/stream.Encoder.SnapshotWithReview, so it is absent (not
	// zero) on a snapshot emitted by an older code path; omitempty reflects
	// that absence, not "zero pending review items" (which IS a real,
	// present value of 0 when SnapshotWithReview was used).
	ReviewTotal int `json:"review_total,omitempty"`
}

// StreamAttentionEnterEvent fires when a project enters the attention
// bucket between two ticks.
type StreamAttentionEnterEvent struct {
	Event   string    `json:"event"`
	TS      time.Time `json:"ts"`
	Project string    `json:"project"`
}

// StreamAttentionLeaveEvent is the symmetric event.
type StreamAttentionLeaveEvent struct {
	Event   string    `json:"event"`
	TS      time.Time `json:"ts"`
	Project string    `json:"project"`
}

// StreamErrorEvent reports a source-level failure during a tick; the
// stream continues and the next tick retries.
type StreamErrorEvent struct {
	Event   string    `json:"event"`
	TS      time.Time `json:"ts"`
	Message string    `json:"message"`
}

// ApprovalEntry is one pending interactive tool approval (a live chat
// proxy gated a consequential tool and is waiting for Allow/Deny).
// Relocated verbatim from internal/approvals.Entry; see that package's doc
// comment for the Socket/Nonce rendezvous mechanism this type does not
// need to know about to describe the wire shape.
type ApprovalEntry struct {
	ID            string    `json:"id"`
	Project       string    `json:"project"`
	PreferenceKey string    `json:"preference_key,omitempty"` // navigation only
	Tool          string    `json:"tool"`
	Preview       string    `json:"preview"`
	Diff          string    `json:"diff,omitempty"`
	Socket        string    `json:"socket"`
	Nonce         string    `json:"nonce,omitempty"`
	OwnerPID      int       `json:"owner_pid"`
	ProcStarted   string    `json:"proc_started,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	Pattern       string    `json:"pattern,omitempty"`
	Kind          string    `json:"kind,omitempty"`
	ArgsHash      string    `json:"args_hash,omitempty"`
	Incognito     bool      `json:"incognito,omitempty"`
	RunID         string    `json:"run_id,omitempty"`
	ArgvHash      string    `json:"argv_hash,omitempty"`
	ExpiresAt     time.Time `json:"expires_at,omitempty"`

	ApprovalSource string `json:"approval_source,omitempty"`
	ApprovalReason string `json:"approval_reason,omitempty"`
}

// MarshalJSON omits ExpiresAt when zero (most approvals never expire) --
// the struct tag already says `,omitempty`, which never fires for a plain
// time.Time field. Moved here (from internal/approvals' prior local
// method) when ApprovalEntry became the canonical contract type: Go
// forbids defining a new method on a type alias to an external package's
// type, so the override has to live wherever the real type is declared
// (the same move InboxItem's MarshalJSON needed -- see types.go).
func (e ApprovalEntry) MarshalJSON() ([]byte, error) {
	type wire ApprovalEntry
	return json.Marshal(struct {
		wire
		ExpiresAt *time.Time `json:"expires_at,omitempty"`
	}{
		wire:      wire(e),
		ExpiresAt: wiretime.Ptr(e.ExpiresAt),
	})
}

// StreamApprovalsEvent is the full list of pending tool approvals, emitted
// wholesale at startup and whenever the set changes.
type StreamApprovalsEvent struct {
	Event string          `json:"event"`
	TS    time.Time       `json:"ts"`
	Items []ApprovalEntry `json:"items"`
}
