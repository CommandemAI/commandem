// Package extract converts explicit frozen behavioral evidence into metadata-only
// weak-label candidates. It never reads live ledgers, transcripts, HOME or models.
package extract

import (
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/handoff"
	core "github.com/CommandemAI/commandem/internal/matrixtraining"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

const JoinLastOriginFirstTarget = "last_origin_before_first_target_after_v1"

type Snapshot struct {
	Left            core.SessionRef      `json:"left"`
	Right           core.SessionRef      `json:"right"`
	Features        core.FeatureSnapshot `json:"features"`
	BaselineAtOffer *core.BaselineOffer  `json:"baseline_at_offer,omitempty"`
}

type ManifestEvidence struct {
	ID         string                   `json:"id"`
	Manifest   contextmanifest.Manifest `json:"manifest"`
	Candidates map[string]Snapshot      `json:"candidates"`
}

type TransitionEvidence struct {
	ID       string                   `json:"id"`
	Manifest contextmanifest.Manifest `json:"manifest"`
	Plan     *transitionplan.Plan     `json:"plan,omitempty"`
	Snapshot Snapshot                 `json:"snapshot"`
}

type HandoffEvidence struct {
	ID        string           `json:"id"`
	Briefing  handoff.Briefing `json:"briefing"`
	Broadcast bool             `json:"broadcast"`
	Snapshot  Snapshot         `json:"snapshot"`
}

type JoinRule struct {
	Name          string `json:"name"`
	WindowSeconds int64  `json:"window_seconds"`
}

type Input struct {
	Manifests   []ManifestEvidence   `json:"manifests"`
	Transitions []TransitionEvidence `json:"transitions"`
	Handoffs    []HandoffEvidence    `json:"handoffs"`
	Inventory   []core.Session       `json:"inventory"`
	Join        JoinRule             `json:"join"`
}

type Drop struct {
	EvidenceID string `json:"evidence_id"`
	Signal     string `json:"signal"`
	Reason     string `json:"reason"`
}

type Result struct {
	Weak  []core.WeakRow `json:"weak"`
	Drops []Drop         `json:"drops"`
}

// Extract reads only the supplied frozen records. Its output is candidate
// evidence, not training admission: callers must still run core.Admit.
func Extract(input Input) Result {
	result := Result{Weak: []core.WeakRow{}, Drops: []Drop{}}
	for _, evidence := range input.Manifests {
		extractW1(&result, evidence, input.Inventory)
	}
	for _, evidence := range input.Transitions {
		extractW2(&result, evidence, input.Inventory)
	}
	for _, evidence := range input.Handoffs {
		extractW3(&result, evidence, input.Inventory, input.Join)
	}
	return result
}

func (r *Result) drop(id, signal, reason string) {
	r.Drops = append(r.Drops, Drop{EvidenceID: id, Signal: signal, Reason: reason})
}

func ref(provider, account, native, matrix string) core.SessionRef {
	return core.SessionRef{Provider: provider, Account: account, NativeID: native, MatrixID: matrix}
}

func sessionRef(session core.Session) core.SessionRef {
	return ref(session.Provider, session.Account, session.NativeID, session.MatrixID)
}

func sameIdentity(a, b core.Session) bool {
	return a.Provider == b.Provider && a.Account == b.Account && a.NativeID == b.NativeID
}

// A feature vector belongs to one explicit pair. A handoff's time join cannot
// silently attach the vector of a different nearest-session interpretation.
// ResolvePair is shared with admission so aliases/Profile boundaries agree.
func attachSnapshot(row core.WeakRow, snapshot Snapshot, inventory []core.Session) (core.WeakRow, string) {
	actual, err := core.ResolvePair(row.Left, row.Right, inventory)
	if err != nil {
		return row, "unknown_or_ambiguous_session_identity"
	}
	bound, err := core.ResolvePair(snapshot.Left, snapshot.Right, inventory)
	if err != nil || !sameIdentity(actual.A, bound.A) || !sameIdentity(actual.B, bound.B) {
		return row, "missing_or_mismatched_snapshot_pair"
	}
	if snapshot.Features.Revision == "" || snapshot.Features.Hash == "" || snapshot.Features.Values == nil {
		return row, "missing_feature_snapshot"
	}
	row.Features = snapshot.Features
	row.Features.Values = make(map[string]float64, len(snapshot.Features.Values))
	for name, value := range snapshot.Features.Values {
		row.Features.Values[name] = value
	}
	if snapshot.BaselineAtOffer != nil {
		baseline := *snapshot.BaselineAtOffer
		row.BaselineAtOffer = &baseline
	}
	row.Reads = append(row.Reads, inventoryReads()...)
	return row, ""
}

func inventoryReads() []core.ReadField {
	return fields("inventory", "provider", "account", "native_id", "matrix_id", "aliases", "project")
}

func fields(source string, names ...string) []core.ReadField {
	reads := make([]core.ReadField, 0, len(names))
	for _, name := range names {
		reads = append(reads, core.ReadField{Source: source, Field: name})
	}
	return reads
}

func manifestReads() []core.ReadField {
	return fields("contextmanifest.Manifest", "schema_version", "captured_at", "session_id", "agent", "account", "project", "turn_seq", "run_id",
		"transition.transition_id", "transition.plan_revision", "transition.preview_revision", "transition.payload_revision", "transition.matrix_revision",
		"entries.state", "entries.precedence", "entries.permission", "entries.exclusion", "entries.identity", "entries.matrix_node_id", "entries.native_session_id", "entries.provider", "entries.account", "entries.project")
}

func targetRef(manifest contextmanifest.Manifest) core.SessionRef {
	// RunID is an owner/run artifact identity and must never become a session.
	return ref(manifest.Agent, manifest.Account, manifest.SessionID, "")
}

func entryRef(entry contextmanifest.Entry) core.SessionRef {
	// Entry.ID and Entry.Identity identify artifacts/candidates, not sessions.
	return ref(entry.Provider, entry.Account, entry.NativeSessionID, entry.MatrixNodeID)
}

func matchesProject(reference core.SessionRef, project string, inventory []core.Session) bool {
	session, err := core.ResolveSession(reference, inventory)
	return err == nil && project != "" && session.Project == project
}

// Label-field provenance must stay distinct from feature metadata. The helper
// only compares session identity here; it never consults feature values/rank.
func sameReference(a, b core.SessionRef, inventory []core.Session) bool {
	left, err := core.ResolveSession(a, inventory)
	if err != nil {
		return false
	}
	right, err := core.ResolveSession(b, inventory)
	return err == nil && sameIdentity(left, right)
}

// Both signals can describe one sealed bridge. Its canonical content revision
// identifies that event independently of evidence wrappers or attached features.
// The digest binds integrity, including fields that the label predicate never
// reads (content and retrieval metadata); no such source value is exported.
func sealedJudgmentEventID(revision string) string {
	return "contextmanifest:" + revision
}
