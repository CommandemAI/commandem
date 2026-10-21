package contract

import "time"

// ProjectNewsEvent is a documented subset of activity.Event. ID correlates a
// source record; it is not guaranteed unique. Ordered duplicate rows survive.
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
}

// ProjectNewsUnavailable is distinct from an empty successful snapshot. All
// reasons and messages are server-owned constants, never raw source errors.
type ProjectNewsUnavailable struct {
	Project    string    `json:"project"`
	CheckedAt  time.Time `json:"checked_at"`
	ReasonCode string    `json:"reason_code"`
	Error      string    `json:"error"`
}
