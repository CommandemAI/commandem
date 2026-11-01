// Package chathistorywire defines acyclic local display-history JSON values.
// It has no dependency on the agent runtime or a provider transcript parser.
package chathistorywire

// HistoryRow is the historical display-event subset. A row cannot recursively
// carry another page, a live turn, an approval, or an authorization payload.
type HistoryRow struct {
	Event                string `json:"event"`
	Ts                   string `json:"ts"`
	Role                 string `json:"role,omitempty"`
	Text                 string `json:"text,omitempty"`
	Tool                 string `json:"tool,omitempty"`
	ToolID               string `json:"tool_id,omitempty"`
	ToolInput            string `json:"tool_input,omitempty"`
	FilePath             string `json:"file_path,omitempty"`
	ToolError            bool   `json:"tool_error,omitempty"`
	Historical           bool   `json:"historical"`
	SourceID             string `json:"source_id"`
	RecordRevision       string `json:"record_revision"`
	MessageBodyTruncated bool   `json:"message_body_truncated,omitempty"`
	HistoryPartial       bool   `json:"history_partial,omitempty"`
	HistoryActivityKind  string `json:"history_activity_kind,omitempty"`
	StepCount            int    `json:"stepCount,omitempty"`
	EarlierSteps         int    `json:"earlierSteps,omitempty"`
}

// HistoryPage describes source-current display bytes, never model context or
// an immutable transcript snapshot. Producers initialize Rows to an empty
// slice for both an empty endpoint and replay metadata, without resending rows.
type HistoryPage struct {
	SchemaVersion      int               `json:"schema_version"`
	Provider           string            `json:"provider"`
	Account            string            `json:"account"`
	Session            string            `json:"session"`
	Representation     string            `json:"representation"`
	SourceCurrent      bool              `json:"source_current"`
	Rows               []HistoryRow      `json:"rows"`
	NextCursor         string            `json:"next_cursor,omitempty"`
	HasMore            bool              `json:"has_more"`
	BodyPreviewLimited bool              `json:"body_preview_limited"`
	Limits             []HistoryLimit    `json:"limits,omitempty"`
	Accounting         HistoryAccounting `json:"accounting"`
}

type HistoryLimit struct {
	Code   string `json:"code"`
	Offset int64  `json:"offset"`
}

// HistoryAccounting separates bounded selected-source reads from the inherited
// exact-session lookup, whose aggregate candidate count and IO are not bounded.
type HistoryAccounting struct {
	LookupUnbounded    bool  `json:"lookup_unbounded"`
	LookupMicroseconds int64 `json:"lookup_microseconds"`
	SourceBytes        int64 `json:"source_bytes"`
	MetadataBytes      int64 `json:"metadata_bytes"`
	WitnessBytes       int64 `json:"witness_bytes"`
	DiscoveryBytes     int64 `json:"discovery_bytes"`
	DecodedRecords     int   `json:"decoded_records"`
}
