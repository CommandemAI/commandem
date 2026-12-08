package contract

import (
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/wiretime"
)

// This file covers the REST (request/response, as opposed to chat.go's
// streamed ChatEvent) half of the chat surface: GET /api/sessions and
// GET /api/session (cmd/commandem/web_chat.go). Both are RELOCATED
// verbatim from their prior cmd/commandem-local definitions (webChatSession,
// webChatMessage, webChatDetail, webSessionMessagesResponse) -- they are
// pure data with no dependency on a heavier internal package, so (unlike
// ChatEvent, which stays a mirror of agents.ChatEvent) these are true
// relocations: cmd/commandem now type-aliases its old names onto these,
// so existing code and tests are unaffected and JSON output is
// byte-identical. See docs/design-web-client.md section "Use the versioned
// API contract types" and docs/design-api-contract.md section 2.

// ChatSession is one entry in a project's chat session list (one real
// Claude/Codex/Gemini/local transcript). Relocated verbatim from
// cmd/commandem/web_chat.go's webChatSession.
type ChatSession struct {
	ID           string     `json:"id"`
	Provider     string     `json:"provider"`
	Title        string     `json:"title,omitempty"`
	LastActivity *time.Time `json:"last_activity,omitempty"`
	Messages     int        `json:"messages"`
	// SourceProject/WorkbenchAgent are additive and present ONLY when this
	// session actually lives under a workbench LANE's own working dir
	// rather than the requested (base) project's -- see webChatSession's
	// original doc comment for the full rationale.
	SourceProject  string `json:"source_project,omitempty"`
	WorkbenchAgent string `json:"workbench_agent,omitempty"`
}

// SessionsResponse is the body of GET /api/sessions.
type SessionsResponse struct {
	Project  string        `json:"project"`
	Provider string        `json:"provider"`
	Sessions []ChatSession `json:"sessions"`
}

// ChatDetail is one collapsible thinking/tool detail attached to a
// ChatMessage. Relocated verbatim from webChatDetail.
type ChatDetail struct {
	Kind          string `json:"kind"` // thinking | tool
	CorrelationID string `json:"correlationID,omitempty"`
	Title         string `json:"title"`
	Text          string `json:"text"`
	Output        string `json:"output,omitempty"`
	FilePath      string `json:"filePath,omitempty"`
	Failed        bool   `json:"failed"`
	// StepCount counts logical thinking steps; omitted/zero retains legacy one.
	StepCount int `json:"stepCount,omitempty"`
}

// ChatMessage is one user/assistant turn in a session's transcript.
// Relocated verbatim from webChatMessage, INCLUDING its custom MarshalJSON
// below -- Go forbids defining a new method on a type alias to an external
// package's type (see contract.InboxItem's identical note), so the
// omitempty-for-a-zero-time.Time override has to live here, where the real
// type is now declared, for cmd/commandem's `type webChatMessage =
// contract.ChatMessage` alias to keep its original wire behavior.
type ChatMessage struct {
	Role    string       `json:"role"` // user | assistant
	Text    string       `json:"text"`
	TS      time.Time    `json:"ts,omitempty"`
	Details []ChatDetail `json:"details,omitempty"`
	// EarlierSteps counts logical activity omitted by display limits.
	EarlierSteps int `json:"earlierSteps,omitempty"`
}

// MarshalJSON omits TS when zero -- the struct tag already says
// `,omitempty`, which never fires for a plain time.Time field.
func (m ChatMessage) MarshalJSON() ([]byte, error) {
	type wire ChatMessage
	return json.Marshal(struct {
		wire
		TS *time.Time `json:"ts,omitempty"`
	}{
		wire: wire(m),
		TS:   wiretime.Ptr(m.TS),
	})
}

// SessionMessagesResponse is the body of GET /api/session. Relocated
// verbatim from webSessionMessagesResponse.
type SessionMessagesResponse struct {
	Project    string        `json:"project"`
	Provider   string        `json:"provider"`
	ID         string        `json:"id"`
	Model      string        `json:"model"`
	Effort     string        `json:"effort"`
	Messages   []ChatMessage `json:"messages"`
	HasMore    bool          `json:"has_more"`
	NextBefore *int          `json:"next_before,omitempty"`
	Truncated  bool          `json:"truncated,omitempty"`
}

// ChatProviderMode describes an available or unavailable picker row.
type ChatProviderMode struct {
	ID        string `json:"id"`
	LabelKey  string `json:"label_key,omitempty"`
	Available bool   `json:"available"`
	Default   bool   `json:"default"`
	Reason    string `json:"reason,omitempty"`
}

// ChatProviderOption is relocated from webChatProviderOption with the existing wire fields unchanged.
type ChatProviderOption struct {
	ID             string              `json:"id"`
	Label          string              `json:"label"`
	Models         []string            `json:"models"`
	Efforts        []string            `json:"efforts"`
	EffortsByModel map[string][]string `json:"efforts_by_model,omitempty"`
	DefaultModel   string              `json:"default_model"`
	DefaultEffort  string              `json:"default_effort"`
	IsDefault      bool                `json:"is_default,omitempty"`
	Modes          []ChatProviderMode  `json:"modes,omitempty"`
}

// ChatTurnRequest is relocated from webChatRequest with the existing wire fields unchanged.
type ChatTurnRequest struct {
	Project        string `json:"project"`
	Agent          string `json:"agent"`
	Resume         string `json:"resume"` // session id to continue; "" starts fresh
	Message        string `json:"message"`
	Mode           string `json:"mode"` // "" -> default
	Autonomy       string `json:"autonomy,omitempty"`
	Model          string `json:"model"` // "" -> claude default
	Effort         string `json:"effort"`
	IdempotencyKey string `json:"idempotency_key"`
	// Approve opts THIS turn into interactive tool-approval so the phone can
	// Allow/Deny a `confirm` event (mobile STEERING, not just converse). It
	// requires idempotency_key (the decision channel key) and default mode.
	// Off (the legacy default) is the exact prior read+converse behavior.
	Approve bool `json:"approve,omitempty"`
	// Steering keeps this request open through explicitly submitted corrections.
	// Legacy clients retain the original single-turn lifecycle.
	Steering bool `json:"steering,omitempty"`
	// PrivacyAck is an explicit human acknowledgement for a reviewable Data
	// Use Gate result. The server never infers it from tool approval.
	PrivacyAck bool `json:"privacy_ack,omitempty"`
	// Incognito requests the provider-aware no-retention adapter. Unsupported
	// providers return a stream error rather than silently retaining history.
	Incognito bool `json:"incognito,omitempty"`
	// PrivacyMode is additive; older mobile clients keep standard behavior.
	PrivacyMode string `json:"privacy_mode,omitempty"`
}

// ChatOptionsResponse is the provider/model/effort catalog from GET /api/chat/options.
type ChatOptionsResponse struct {
	Providers []ChatProviderOption `json:"providers"`
}

// ChatDecisionRequest answers one confirmation from an active chat turn.
type ChatDecisionRequest struct {
	Key       string `json:"key"`
	ConfirmID string `json:"confirm_id"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Pattern   string `json:"pattern,omitempty"` // Accepted for legacy clients; never forwarded.
	Source    string `json:"source,omitempty"`
}

// ChatModeState is the effective mode recorded by the running chat's launcher.
// Optional fields distinguish older launchers from an explicit choice.
type ChatModeState struct {
	Mode         string  `json:"mode"`
	Autonomy     *string `json:"autonomy"`
	Preset       *string `json:"preset"`
	PresetEdited *bool   `json:"preset_edited"`
	YOLO         *bool   `json:"yolo"`
}

type ChatStateResponse struct {
	ChatState ChatModeState `json:"chat_state"`
}
