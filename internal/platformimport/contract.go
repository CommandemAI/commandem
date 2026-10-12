// Package platformimport admits bounded, inert external archives and explicitly
// selected source snapshots. It never registers projects, activates rules or
// resumes native sessions; Validate itself does not read source files.
package platformimport

const (
	Format        = "commandem.portable-import"
	SchemaVersion = 1
	ArchiveKind   = "external_archive"
	MaxChatBytes  = 2 << 20
	MaxRuleBytes  = 64 << 10
	MaxTotalBytes = 8 << 20
	MaxTurns      = 10_000
	MaxDepth      = 32
	MaxEntries    = 256
)

type Artifact struct {
	Format        string         `json:"format"`
	SchemaVersion int            `json:"schema_version"`
	Origin        Origin         `json:"origin"`
	Parser        Parser         `json:"parser"`
	Conversations []Conversation `json:"conversations"`
	Rules         []Rule         `json:"rules"`
}

// Origin identifies the caller-selected source ownership, not a native account.
// IDs are opaque import-local labels, never credential values or login names.
type Origin struct {
	Platform    string `json:"platform"`
	OwnerID     string `json:"owner_id"`
	WorkspaceID string `json:"workspace_id"`
}

type Parser struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// SourceRef is a declaration. Validate does not read a path or verify its hash.
type SourceRef struct {
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	Bytes      int64  `json:"bytes"`
	OriginalID string `json:"original_id,omitempty"`
}

type Conversation struct {
	ID             string          `json:"id"`
	Kind           string          `json:"kind"`
	Source         SourceRef       `json:"source"`
	Title          string          `json:"title"`
	Representation string          `json:"representation"`
	Turns          []Turn          `json:"turns,omitempty"`
	Document       string          `json:"document,omitempty"`
	Fidelity       []FieldFidelity `json:"fidelity"`
}

type Turn struct {
	Role        string          `json:"role"`
	Text        string          `json:"text"`
	Timestamp   string          `json:"timestamp,omitempty"`
	SourceID    string          `json:"source_id,omitempty"`
	Attachments []AttachmentRef `json:"attachments,omitempty"`
}

// AttachmentRef is an inert reference. Bodies and implicit fetching are absent.
type AttachmentRef struct {
	Label     string `json:"label"`
	Reference string `json:"reference"`
}

type Rule struct {
	ID               string          `json:"id"`
	Source           SourceRef       `json:"source"`
	Content          string          `json:"content"`
	Scope            Scope           `json:"scope"`
	SourceActivation string          `json:"source_activation"`
	Active           bool            `json:"active"`
	Fidelity         []FieldFidelity `json:"fidelity"`
}

type Scope struct {
	Kind  string   `json:"kind"`
	Path  string   `json:"path,omitempty"`
	Globs []string `json:"globs,omitempty"`
}

// FieldFidelity describes the parser's declared retention, not certification.
// Grade is preserved, partial, missing or unknown; losses are categorical codes.
type FieldFidelity struct {
	Field  string   `json:"field"`
	Grade  string   `json:"grade"`
	Losses []string `json:"losses"`
}

type ValidationError struct {
	Code  string `json:"code"`
	Field string `json:"field"`
}

func (e *ValidationError) Error() string {
	return "portable import: " + e.Code + " at " + e.Field
}

func invalid(code, field string) error {
	return &ValidationError{Code: code, Field: field}
}
