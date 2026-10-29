package contract

import "time"

// ProjectNewsEvent is a documented subset of activity.Event, PLUS two
// deliberate, DOCUMENTED EXCEPTIONS (GroupCount/GroupOldestTS below) that
// have no same-shape home on activity.Event itself -- see TestProjectNews
// ContractIsActivitySubset's explicit allowlist. ID correlates a source
// record; it is not guaranteed unique. Ordered duplicate rows survive.
// Detail and local comments are deliberately outside this compact projection.
type ProjectNewsEvent struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Project string    `json:"project"`
	TS      time.Time `json:"ts"`
	Title   string    `json:"title"`
	OK      *bool     `json:"ok,omitempty"`
	URL     string    `json:"url,omitempty"`
	// Significance is the shared feature/maintenance/attention classification
	// (internal/activity.ClassifySignificance), additive and omitempty; left
	// unset when the classifier can't place the event with confidence.
	Significance string `json:"significance,omitempty"`
	// GroupCount/GroupOldestTS carry internal/activity.GroupEvents' fold
	// metadata (internal/activity.GroupedRow.Count/OldestTS, Mission:
	// m-6719091c), which Project News applies by default (see
	// ProjectNewsResponse.StaleRunsDropped). 0/"" means this row is
	// ungrouped; when GroupCount>1 this row is the newest folded member and
	// GroupOldestTS (RFC3339) names the oldest member's timestamp.
	//
	// DELIBERATELY NOT a literal activity.Event field (the usual subset
	// contract this type otherwise holds): GroupedRow keeps the fold
	// metadata OFF Event on purpose, because Event is the shared, FROZEN
	// wire type the general cross-project `activity --json` also emits
	// byte-identical, and these two fields have no shape that is correct
	// for both surfaces at once. Keeping them off Event and only on this
	// projection resolves that conflict with zero coupling.
	//
	// `,omitempty` + `wire:"default"` (CLAUDE.md "Contract resilience":
	// additive-only, decoders degrade rather than blank -- coordinator
	// review, Mission m-6719091c follow-up): an OLDER Go producer never
	// emits these keys at all, so a NEWER app decoding its response must
	// default to the zero value instead of throwing/blanking the whole
	// response. The Swift generator (internal/contract/swift.go) honors
	// `wire:"default"` with a `values.contains(...) ? decode(...) : 0`-
	// shaped decode that keeps the Swift PROPERTY non-optional (callers
	// read a plain Int64/String, never an Optional) while tolerating
	// absence on the wire -- see swiftDefaultLiteral. TypeScript/C# already
	// tolerate a missing key by their own runtime defaults; Kotlin's
	// generator already emits every property optional
	// (--all-properties-optional, see the Makefile's generate-contract-
	// kotlin target), so all four clients degrade consistently.
	GroupCount    int    `json:"group_count,omitempty" wire:"default"`
	GroupOldestTS string `json:"group_oldest_ts,omitempty" wire:"default"`
}

// ProjectNewsResponse is a recent retained snapshot, not a history page or an
// atomic cross-source observation. SnapshotID is an equality token only: it is
// neither a source checkpoint nor authorization. Rows may be keyed by this
// snapshot plus their array index while the displayed snapshot stays frozen.
type ProjectNewsResponse struct {
	Project        string             `json:"project"`
	SnapshotID     string             `json:"snapshot_id"`
	ObservedFrom   time.Time          `json:"observed_from"`
	ObservedAt     time.Time          `json:"observed_at"`
	RefreshMS      int64              `json:"refresh_ms"`
	Coverage       string             `json:"coverage"`
	Older          string             `json:"older"`
	Limit          int                `json:"limit"`
	GitCommitLimit int                `json:"git_commit_limit"`
	Count          int                `json:"count"`
	Events         []ProjectNewsEvent `json:"events"`
	// StaleRunsDropped discloses how many finished-run events older than the
	// project-news staleness window (7 days) were excluded from Events before
	// Count/grouping -- the "useful and smaller" default (committee audit,
	// Mission: m-6719091c): a long-idle project's news used to repeat the
	// same stale run completion indefinitely. `,omitempty` + `wire:"default"`
	// for the same forward/backward-compatibility reason as GroupCount
	// above: an older producer never sends this key, so it must decode as
	// 0 ("nothing dropped," the honest default) rather than erroring.
	StaleRunsDropped int `json:"stale_runs_dropped,omitempty" wire:"default"`
}

// ProjectNewsUnavailable is distinct from an empty successful snapshot. All
// reasons and messages are server-owned constants, never raw source errors.
type ProjectNewsUnavailable struct {
	Project    string    `json:"project"`
	CheckedAt  time.Time `json:"checked_at"`
	ReasonCode string    `json:"reason_code"`
	Error      string    `json:"error"`
}
