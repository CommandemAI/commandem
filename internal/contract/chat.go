package contract

import (
	"github.com/CommandemAI/commandem/internal/chathistorywire"
	"github.com/CommandemAI/commandem/internal/mcpelicitation"
	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

// ChatEvent mirrors internal/agents.ChatEvent (chat.go): one
// commandem-framed NDJSON line emitted by the chat proxy (served live by
// the native macOS/iOS chat panes and by POST /api/chat --
// cmd/commandem/web_chat.go). It is a MIRROR, not a type alias: unlike
// StatusResponse/InboxResponse (relocated from cmd/commandem, a thin verb
// layer), agents.ChatEvent lives in internal/agents -- a package with a
// heavy subprocess/business-logic dependency graph (os/exec, claudebin,
// contextmanifest, ...) that this package deliberately does not pull in
// (see this package's doc comment in types.go: "imports nothing
// project-specific"). Aliasing would also need ContinuityReason itself
// relocated (agents.ChatEvent's ContinuityReason field has underlying type
// agents.ContinuityReason, a distinct named type from plain string, so a
// field of a different package's type can't be assigned without either an
// explicit cast at every call site or importing agents here -- the exact
// cycle this package exists to avoid).
//
// Given that, correctness here rests on TestChatEventMirrorsAgentsType
// (cmd/commandem/contract_chatevent_test.go) rather than the compiler: a
// reflection-based structural-parity test asserting every exported field
// (name, JSON tag, kind) matches agents.ChatEvent 1:1 in both directions,
// run from cmd/commandem (which already imports both packages). This is
// the SAME "honest duplication, named rather than hidden" call this unit's
// design doc already made once for the minimal JSON Schema validator
// (section 1): internal/agents/chat.go is a large, actively-evolving file
// (continuity reasons, failure-kind classification, and the elevated/
// floor/policy_ask confirm fields were all added recently per CLAUDE.md's
// own changelog), and a parallel lane may be editing it concurrently with
// this unit -- so this mirrors rather than relocates, and a reflection
// test closes the drift gap a type alias would have closed for free.
// Revisit (replace this mirror with a real relocation + alias, like
// StatusResponse/InboxResponse) once ChatEvent's package has settled and
// ContinuityReason itself is a good next extraction into this package.
//
// ContinuityReason's wire values are plain string here (not a named type),
// matching how every other enum-like field in this package is represented
// (StatusProject.Bucket, InboxItem.Kind, ...): the ALLOWED values are
// pinned separately in contract/vocab.json's continuity_reasons array
// (already asserted against agents.AllContinuityReasons() by
// cmd/commandem/contract_test.go's TestContinuityReasonsMatchContract), so
// this package does not need its own copy of the enum to describe the wire
// shape -- shape is the whole contract (see schema.go's doc comment).
type ChatEvent struct {
	Capabilities        []string                `json:"capabilities,omitempty"`
	ImagesAvailable     *bool                   `json:"images_available,omitempty"`
	Provider            string                  `json:"provider,omitempty"`
	Account             string                  `json:"account,omitempty"`
	Event               string                  `json:"event"`
	Ts                  string                  `json:"ts"`
	Text                string                  `json:"text,omitempty"`
	Role                string                  `json:"role,omitempty"`
	Tool                string                  `json:"tool,omitempty"`
	Message             string                  `json:"message,omitempty"`
	ErrorClass          string                  `json:"error_class,omitempty"`
	Privacy             *ChatPrivacyIssue       `json:"privacy,omitempty"`
	PrivacyRecovery     *PrivacyRecoveryEpisode `json:"privacy_recovery,omitempty"`
	PrivacyRecoveryItem *privacyrecovery.Item   `json:"privacy_recovery_item,omitempty"`
	PrivacyOverride     *ChatPrivacyOverride    `json:"privacy_override,omitempty"`
	PrivacyLabel        *ChatPrivacyLabel       `json:"privacy_label,omitempty"`
	PrivacyAck          *ChatPrivacyAck         `json:"privacy_ack,omitempty"`
	ConfirmID           string                  `json:"confirm_id,omitempty"`
	ApprovalSource      string                  `json:"approval_source,omitempty"`
	ApprovalReason      string                  `json:"approval_reason,omitempty"`
	ToolInput           string                  `json:"tool_input,omitempty"`
	Elicitation         *mcpelicitation.Request `json:"elicitation,omitempty"`
	FilePath            string                  `json:"file_path,omitempty"`
	Diff                string                  `json:"diff,omitempty"`
	Elevated            bool                    `json:"elevated,omitempty"`
	ElevatedNote        string                  `json:"elevated_note,omitempty"`
	Floor               bool                    `json:"floor,omitempty"`
	FloorNote           string                  `json:"floor_note,omitempty"`
	PolicyAsk           bool                    `json:"policy_ask,omitempty"`
	PolicyAskNote       string                  `json:"policy_ask_note,omitempty"`
	Pattern             string                  `json:"pattern,omitempty"`
	ToolID              string                  `json:"tool_id,omitempty"`
	ToolError           bool                    `json:"tool_error,omitempty"`
	// FailureKind classifies a failed tool_result (ToolError true) into the
	// closed FailureKind vocabulary (contract/vocab.json's
	// tool_failure_kinds: exit/blocked/denied/sandbox/timeout/not_found/
	// error). Empty when ToolError is false or for an adapter that doesn't
	// classify. See CLAUDE.md's 2026-10-13 evidence note.
	FailureKind   string               `json:"failure_kind,omitempty"`
	Images        []ChatImageReference `json:"images,omitempty"`
	RateStatus    string               `json:"rate_status,omitempty"`
	RateType      string               `json:"rate_type,omitempty"`
	ResetsAt      string               `json:"resets_at,omitempty"`
	Overage       bool                 `json:"overage,omitempty"`
	CostUSD       float64              `json:"cost_usd,omitempty"`
	UsageReported *bool                `json:"usage_reported,omitempty"`
	PromptTokens  int                  `json:"prompt_tokens,omitempty"`
	OutputTokens  int                  `json:"output_tokens,omitempty"`
	// CachedTokens is the provider-reported cached-input subset of the
	// turn's input, when reported; ActualModel is the model the provider
	// says ran. Both feed only the display cost estimate.
	CachedTokens   *int   `json:"cached_tokens,omitempty"`
	ActualModel    string `json:"actual_model,omitempty"`
	ContextWindow  int    `json:"context_window,omitempty"`
	Flagged        bool   `json:"flagged,omitempty"`
	StopReason     string `json:"stop_reason,omitempty"`
	RefusalPath    string `json:"refusal_path,omitempty"`
	SeedInjected   bool   `json:"seed_injected,omitempty"`
	Session        string `json:"session_id,omitempty"`
	Schema         int    `json:"schema_version,omitempty"`
	Mode           string `json:"mode,omitempty"`
	Project        string `json:"project,omitempty"`
	Resumed        string `json:"resumed,omitempty"`
	SkippedResume  string `json:"skipped_resume,omitempty"`
	HistorySession string `json:"history_session,omitempty"`
	Incognito      bool   `json:"incognito,omitempty"`
	Historical     bool   `json:"historical,omitempty"`
	HistorySource  string `json:"history_source,omitempty"`
	// Shared display-history values are deliberately acyclic: page rows do
	// not contain another ChatEvent or history page. No runtime import is needed.
	SourceID             string `json:"source_id,omitempty"`
	RecordRevision       string `json:"record_revision,omitempty"`
	MessageBodyTruncated bool   `json:"message_body_truncated,omitempty"`
	HistoryPartial       bool   `json:"history_partial,omitempty"`
	HistoryActivityKind  string `json:"history_activity_kind,omitempty"`
	// Optional display counts; absent preserves the legacy one-step/zero-omission shape.
	StepCount      int                          `json:"stepCount,omitempty"`
	EarlierSteps   int                          `json:"earlierSteps,omitempty"`
	NoticeCategory string                       `json:"notice_category,omitempty"`
	HistoryPage    *chathistorywire.HistoryPage `json:"history_page,omitempty"`
	Pending        int                          `json:"pending,omitempty"`
	UserMessageID  string                       `json:"user_message_id,omitempty"`
	TurnID         string                       `json:"turn_id,omitempty"`
	SidecarID      string                       `json:"id,omitempty"`
	SlashCommands  []string                     `json:"slash_commands,omitempty"`
	Model          string                       `json:"model,omitempty"`
	// ContinuityReason: see the package-level doc comment above for why
	// this is a plain string rather than a named ContinuityReason type.
	ContinuityReason string `json:"continuity_reason,omitempty"`
	// Persona fields ride the hello of a tab that picked a Persona; the grade
	// values are pinned in contract/vocab.json's persona_enforcement.
	PersonaSlug         string `json:"persona,omitempty"`
	PersonaEnforcement  string `json:"persona_enforcement,omitempty"`
	PersonaLabel        string `json:"persona_label,omitempty"`
	Transient           bool   `json:"transient,omitempty"`
	Capacity            bool   `json:"capacity,omitempty"`
	Attempt             int    `json:"attempt,omitempty"`
	MaxAttempts         int    `json:"max_attempts,omitempty"`
	RetryInSeconds      int    `json:"retry_in_seconds,omitempty"`
	ReconnectGeneration string `json:"reconnect_generation,omitempty"`
	// PostTokens is the context size after a compact_boundary event.
	PostTokens int `json:"post_tokens,omitempty"`
}

// ChatPrivacyIssue mirrors agents.ChatPrivacyIssue without importing the
// runtime. Kind is blocked/review_required/check_failed; Phase is
// startup/turn/steer. No prompt, path or raw error details belong here.
// AuditFailed does not authorize a request and is present even when false.
type ChatPrivacyIssue struct {
	Kind         string   `json:"kind"`
	Phase        string   `json:"phase"`
	AuditFailed  bool     `json:"audit_failed"`
	OccurrenceID string   `json:"occurrence_id,omitempty"`
	Ackable      bool     `json:"ackable,omitempty"`
	Categories   []string `json:"categories,omitempty"`
	RuleID       string   `json:"rule_id,omitempty"`
	RuleSource   string   `json:"rule_source,omitempty"`
	Authorship   string   `json:"authorship,omitempty"`
	Cause        string   `json:"cause,omitempty"`
}

// ChatPrivacyAck mirrors agents.ChatPrivacyAck, the reply to a privacy_ack input line.
type ChatPrivacyAck struct {
	OccurrenceID string `json:"occurrence_id"`
	Accepted     bool   `json:"accepted"`
	Reason       string `json:"reason,omitempty"`
}

// PrivacyRecoveryDescriptor and PrivacyRecoveryEpisode use the canonical pure
// recovery wire values. They carry no provider or dispatch authority.
type PrivacyRecoveryDescriptor = privacyrecovery.Descriptor
type PrivacyRecoveryEpisode = privacyrecovery.Episode

// ChatImageReference mirrors internal/agents.ChatImageReference: a
// bounded, local reference to an image emitted by a tool (never the raw
// bytes, never a remote URL).
type ChatImageReference struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	MediaType string `json:"media_type"`
	SizeBytes int    `json:"size_bytes"`
}

// ChatPrivacyLabel mirrors agents.ChatPrivacyLabel: the content-free label on
// a notice for an owner-written turn admitted with personal data. Categories
// are finding kinds (email_address), never values, lines or paths.
type ChatPrivacyLabel struct {
	MessageID       string   `json:"message_id,omitempty"`
	Categories      []string `json:"categories"`
	InsertedContent bool     `json:"inserted_content,omitempty"`
	RuleID          string   `json:"rule_id"`
	RuleSource      string   `json:"rule_source"`
	Authorship      string   `json:"authorship"`
	Covered         bool     `json:"covered,omitempty"`
}

// ChatPrivacyOverride mirrors the closed agents per-attempt disclosure. It does
// not assert that the following provider write succeeded.
type ChatPrivacyOverride struct {
	OccurrenceID   string   `json:"occurrence_id"`
	Route          string   `json:"route"`
	Classification string   `json:"classification"`
	Phase          string   `json:"phase"`
	MessageIDs     []string `json:"message_ids,omitempty"`
}
