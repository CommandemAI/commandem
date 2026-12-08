// Package stream is the NDJSON-over-stdout/TCP protocol commandem emits
// to long-lived consumers (the menubar, watch loops, jq pipelines).
//
// It owns the wire format: schema version, the envelope (event + ts),
// and the small typed event set (hello/snapshot/attention_enter/
// attention_leave/error). The polling loop that decides WHEN to emit
// stays in cmd/commandem because it depends on commandem-internal pieces
// (fetchSnapshot, the rules package, ack/snooze state) -- this package
// only owns HOW the wire looks.
//
// Migration trigger from CLAUDE.md fired (the menubar is the second
// always-on consumer); extracted now so a future per-source `change`
// delta or any other new event lands as a typed method here and the
// SchemaVersion bump is one-line, not scattered.
package stream

import (
	"encoding/json"
	"io"
	"net"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
)

// SchemaVersion is the format version emitted in the hello event.
//
// The bump rule (single source of truth -- CLAUDE.md points here):
// bump ONLY on a BREAKING change -- a renamed/removed event, or a
// changed payload SHAPE an existing consumer parses. Additive changes
// (a new event type, a new optional field on an existing event) do NOT
// bump: consumers ignore unknown events and unknown keys by contract.
//
// Changelog (so additive history is visible without a version bump):
//   - v1: hello, snapshot, attention_enter, attention_leave, error.
//   - v2: added the `approvals` event. This was additive and under the
//     rule above would NOT bump today; it bumped under an earlier
//     "bump when a new event lands" reading and the number stuck.
//   - (no bump) added the per-project `bucket` field on `snapshot`
//     (2026-06) -- additive, correctly did not bump.
//   - (no bump) added the per-project visual-identity fields on
//     `snapshot` (2026-07): icon_emoji / icon_image / icon_color /
//     monogram (internal/identity) -- additive, did not bump.
//   - (no bump) added `stale` + `as_of` on `snapshot` (2026-10-13, the
//     cold-start first-paint fix): an EARLY `snapshot` emitted from a
//     persisted PRIOR fetch, before the real fan-out completes. Additive
//     and omitted on a normal (fresh) snapshot; a consumer that ignores
//     unknown keys renders it exactly like any other snapshot, just one
//     tick sooner and honestly marked old.
//   - (no bump) added `review_total` on `snapshot` via SnapshotWithReview
//     (2026-10-15, the bell-vs-inbox count-mismatch fix): the canonical
//     Go-computed review-queue count, mirroring `commandem inbox --json`'s
//     "total". Additive and only present when the caller uses
//     SnapshotWithReview; older/simpler emitters are unaffected.
const SchemaVersion = 2

// Event names emitted on the stream. Exported as the contract surface a
// consumer matches against; the literal values are asserted against
// contract/vocab.json so a rename can't drift from the Swift shell.
const (
	EventHello           = "hello"
	EventSnapshot        = "snapshot"
	EventAttentionEnter  = "attention_enter"
	EventAttentionLeave  = "attention_leave"
	EventApprovals       = "approvals"
	EventMonitorSnapshot = "monitor_snapshot"
	EventMonitorDelta    = "monitor_delta"
	EventDeployFailed    = "deploy_failed"
	EventError           = "error"
	EventYOLO            = "yolo" // a YOLO grant changed state (package YO-1)
)

// Encoder serializes events to the underlying writer. One Encoder per
// stream consumer (per stdout, or per TCP conn under --listen) so a
// dropped client ends its own loop instead of blocking the others.
//
// All Emit calls are best-effort: the first write error is captured
// and subsequent calls become no-ops. Callers check Err() at
// convenient checkpoints (tick boundaries, before sleeping). This
// matches the prior inline behavior; the typed helpers preserve it
// exactly so consumers see byte-identical output.
type Encoder struct {
	enc *json.Encoder
	err error
}

// NewEncoder wraps w. Each emit produces one line of JSON followed by
// '\n' (json.Encoder.Encode appends the newline), which is the NDJSON
// contract callers and parsers expect.
func NewEncoder(w io.Writer) *Encoder {
	return &Encoder{enc: json.NewEncoder(w)}
}

// Err returns the first write error, if any. A non-nil Err means every
// subsequent Emit was a no-op; the connection should be dropped.
func (e *Encoder) Err() error { return e.err }

// Emit writes one envelope-wrapped event. The escape hatch for any
// event the typed helpers don't yet cover; new event shapes should
// gain a typed helper here so consumers have a one-line contract to
// read against.
func (e *Encoder) Emit(event string, payload map[string]any) {
	if e.err != nil {
		return
	}
	if payload == nil {
		payload = map[string]any{}
	}
	payload["event"] = event
	payload["ts"] = time.Now().UTC().Format(time.RFC3339Nano)
	e.err = e.enc.Encode(payload)
}

// Hello is the first event every stream connection sees. It carries
// the schema version so a consumer can refuse to parse a stream it
// was not built against (the contract is forward-compatible only for
// additive event types, not for payload-shape changes).
func (e *Encoder) Hello() {
	e.Emit(EventHello, map[string]any{"schema_version": SchemaVersion})
}

// SnapshotOffline is like Snapshot but includes an "offline" field
// when the flag is true, signaling that network sources were
// unavailable. When offline is false, the wire format is identical
// to Snapshot (the field is omitted for backward compat).
func (e *Encoder) SnapshotOffline(projects any, offline bool) {
	e.SnapshotFleet(projects, offline, nil)
}

// SnapshotFleet is SnapshotOffline plus an additive "fleet_attention" field:
// the execution-surface runs (fleet nodes today; a Cowork/Design surface when
// one exists) that need review, so a LIVE consumer (the menubar, iOS) mirrors
// the SAME cross-surface attention `commandem status` already folds in --
// WITHOUT each consumer doing its own per-tick node pull (the stream process
// pulls once, throttled, and broadcasts). Additive + omitted when empty, so an
// older consumer ignores the key and the wire format is unchanged; no schema
// bump. This is the "one attention view" milestone realized for the live feed.
func (e *Encoder) SnapshotFleet(projects any, offline bool, fleet any) {
	e.SnapshotFull(projects, offline, fleet, nil)
}

// SnapshotFull is SnapshotFleet plus an additive "smart_groups" field: the
// user's filter-defined project sections (roadmap phase 148), computed
// Go-side so a LIVE consumer renders the SAME sidebar sections `commandem
// status` folds in -- without its own evaluator. Additive + omitted when
// empty, so an older consumer ignores the key and the wire format is
// unchanged; no schema bump (the fleet_attention precedent).
func (e *Encoder) SnapshotFull(projects any, offline bool, fleet, smartGroups any) {
	e.SnapshotWithAvailability(projects, offline, fleet, smartGroups, nil)
}

// SnapshotWithAvailability adds only an observed source interruption. An absent
// report preserves every legacy key/value; it does not claim completeness.
func (e *Encoder) SnapshotWithAvailability(projects any, offline bool, fleet, smartGroups any, availability *contract.SourceAvailability) {
	payload := map[string]any{"projects": projects}
	if availability != nil {
		payload["source_availability"] = availability
	}
	if offline {
		payload["offline"] = true
	}
	if fleet != nil {
		payload["fleet_attention"] = fleet
	}
	if smartGroups != nil {
		payload["smart_groups"] = smartGroups
	}
	e.Emit(EventSnapshot, payload)
}

// SnapshotWithReview is SnapshotFull plus an additive "review_total" field:
// the canonical Go-computed count of items in the fleet-wide review queue
// (cmd/commandem's reviewQueueTotal -- the SAME aggregation `commandem
// inbox --json`'s "total" reports, computed with noPRs=true for the same
// per-tick cost reason fleet_attention is throttled). This is deliberately
// NARROWER than the menubar notification bell's count (which additionally
// folds in non-review project attention, fleet runs, and update/denial
// sources, then filters by locally dismissed/seen state and per-category
// preferences no Go process can see) -- see NotificationCenterView.swift's
// doc comment for that superset. review_total gives every consumer
// (sidebar, web, iOS) ONE canonical "review queue" number without
// re-deriving the merge, so a client badge showing review work can match
// `commandem inbox` exactly instead of drifting from it independently.
//
// Additive: SnapshotFull/SnapshotFleet/SnapshotOffline never set this key
// at all (not even to 0), so an older/simpler caller's wire is unchanged;
// no schema bump. Unlike fleet/smartGroups, review_total is NOT omitted
// when zero -- zero pending review items is a real, meaningful count, not
// an absent-field sentinel.
func (e *Encoder) SnapshotWithReview(projects any, offline bool, fleet, smartGroups any, reviewTotal int) {
	e.SnapshotWithReviewAndAvailability(projects, offline, fleet, smartGroups, reviewTotal, nil)
}

func (e *Encoder) SnapshotWithReviewAndAvailability(projects any, offline bool, fleet, smartGroups any, reviewTotal int, availability *contract.SourceAvailability) {
	payload := map[string]any{"projects": projects, "review_total": reviewTotal}
	if availability != nil {
		payload["source_availability"] = availability
	}
	if offline {
		payload["offline"] = true
	}
	if fleet != nil {
		payload["fleet_attention"] = fleet
	}
	if smartGroups != nil {
		payload["smart_groups"] = smartGroups
	}
	e.Emit(EventSnapshot, payload)
}

// SnapshotStale emits a `snapshot` event sourced from a PERSISTED prior
// fetch rather than the live fan-out, for the cold-start first paint: a
// consumer that otherwise sits blank through an ~80+ project source
// fan-out gets something to render within milliseconds, honestly marked
// old via two additive fields -- "stale":true and "as_of" (when that
// snapshot was captured). SchemaVersion is NOT bumped (see the changelog
// above): an old consumer that doesn't recognize the fields still renders
// the projects correctly, just without the "this is stale" affordance.
//
// Deliberately NOT folded into SnapshotFull/SnapshotFleet/SnapshotOffline:
// those carry fleet_attention/smart_groups/offline, which the caller does
// not yet have for a persisted-only snapshot (no live fleet pull, no live
// gh-offline detection happened to produce it) -- a separate, narrower
// method keeps this honest rather than passing placeholder zero values
// that would look like real (if empty) live data.
//
// Callers must NOT treat this emission as an attention-diff baseline: the
// stream's enter/leave bookkeeping is seeded from the first FRESH
// snapshot, exactly as before this method existed, so a project whose
// attention state only looks different because the data is old never
// fires a spurious attention_enter/leave.
func (e *Encoder) SnapshotStale(projects any, asOf time.Time) {
	e.Emit(EventSnapshot, map[string]any{
		"projects": projects,
		"stale":    true,
		"as_of":    asOf.UTC().Format(time.RFC3339Nano),
	})
}

// AttentionEnter is emitted when a project enters the attention
// bucket between two ticks. The consumer is expected to keep its own
// last-known set; this package's Diff is the canonical helper.
func (e *Encoder) AttentionEnter(project string) {
	e.Emit(EventAttentionEnter, map[string]any{"project": project})
}

// AttentionLeave is the symmetric event.
func (e *Encoder) AttentionLeave(project string) {
	e.Emit(EventAttentionLeave, map[string]any{"project": project})
}

// Approvals is the full list of pending tool approvals (the
// cross-project inbox). Emitted at startup and whenever the set changes,
// so a consumer replaces its list wholesale (no enter/leave bookkeeping,
// trivial reconnect). The caller passes whatever the approvals registry
// produces so this package doesn't import internal/approvals.
func (e *Encoder) Approvals(items any) {
	e.Emit(EventApprovals, map[string]any{"items": items})
}

// DeployFailed announces ONE new failed deploy receipt (additive event, no
// schema bump). The payload names the project and what failed; it is an
// edge, not state, so a consumer must not re-derive "failed" from it later.
func (e *Encoder) DeployFailed(project, version, environment string, forced bool, ts string) {
	e.Emit(EventDeployFailed, map[string]any{
		"project": project, "version": version, "environment": environment,
		"forced": forced, "receipt_ts": ts,
	})
}

func (e *Encoder) MonitorSnapshot(generation string, snapshot any) {
	e.Emit(EventMonitorSnapshot, map[string]any{"generation": generation, "snapshot": snapshot})
}

func (e *Encoder) MonitorDelta(delta any) {
	e.Emit(EventMonitorDelta, map[string]any{"delta": delta})
}

// Error reports a source-level failure during a tick. The stream
// continues; the next tick retries. This is NOT for fatal stream
// errors -- those drop the connection (Err() goes non-nil).
func (e *Encoder) Error(message string) {
	e.Emit(EventError, map[string]any{"message": message})
}

// IsLoopback reports whether host:port binds only the loopback
// interface. Security-relevant: the local-first default for the
// stream `--listen` bind and any future control-surface bind.
//
// Empty host and the explicit all-interface sentinels ("0.0.0.0",
// "::") return false on purpose: net.Listen treats them as binds to
// every interface, which is the opposite of loopback. The prior
// inline impl classified "" as loopback, which let a bare ":port"
// silently bypass the non-loopback warning. Calls into the warning
// path are the security-critical use; preserving an incorrect
// classification there is worse than the small risk of a behavior
// change for a degenerate input.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	switch host {
	case "127.0.0.1", "::1", "localhost":
		return true
	case "", "0.0.0.0", "::":
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// Diff returns the projects that entered (in next but not prev) and
// left (in prev but not next) between two attention sets. Pure;
// independent of the encoder so the polling loop can call it without
// holding the writer.
func Diff(prev, next map[string]struct{}) (enter, leave []string) {
	for k := range next {
		if _, was := prev[k]; !was {
			enter = append(enter, k)
		}
	}
	for k := range prev {
		if _, still := next[k]; !still {
			leave = append(leave, k)
		}
	}
	return enter, leave
}
