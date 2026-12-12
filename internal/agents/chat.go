package agents

// Chat is the live, bidirectional `claude` proxy backing `commandem chat`
// and the desktop window's Chat pane. It is the streaming sibling of
// Run/Plan/Execute: the SAME safety floor (RiskyToolDenylist,
// MaxBudgetUSD, the single-flight quota lock), but instead of
// one-prompt -> one-result it proxies a long-lived stream-json session.
//
// Doctrine: ALL chat logic lives here in Go. The Swift window is a pure
// renderer — it pipes ChatEvent JSON from this proxy's stdout and
// writes user turns to its stdin. The window owns no claude logic, no
// safety policy, no session state, exactly like the menubar's
// PolarisStream. This keeps the "thin shell, Go core" contract intact
// even for an embedded chat.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agymodel"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	continuationpkg "github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/handoffnote"
	"github.com/CommandemAI/commandem/internal/imagecache"
	"github.com/CommandemAI/commandem/internal/incognito"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/mcpelicitation"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/privacyrecovery"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/stashguard"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// ChatSchemaVersion is carried in the hello event so a consumer can
// detect a protocol change (same discipline as `commandem stream`).
// v2 adds the `confirm` event + the inbound decision line for
// interactive per-tool approval. v3 adds the `ratelimit` event
// (claude's rate_limit_event surfaced as headroom telemetry). v4
// adds `tool` input + the `tool_result` event (resolved tool calls).
// v5 adds the `queued` event (Pending depth) + proxy-side turn
// serialization (messages released one per completed turn). v6 adds the
// `plan` event (ExitPlanMode in plan mode, carrying the plan markdown in
// Text) for the chat plan-approval card. v7 adds prompt/output token +
// context-window fields on the `result` event (the context/token meter).
//
// NO BUMP (2026-07-05, roadmap phases 29+30): the `accepted_mid_turn`
// event (a user turn written THROUGH to claude while a prior turn is still
// running -- see the mid-turn probe note on the turn-serialization block
// below) and the `sidecar_start`/`sidecar_result`/`sidecar_error` events
// (an out-of-band side query answered without forking the live session)
// are all NEW event types with new optional fields. Additive per the
// stream SchemaVersion doctrine (old consumers ignore unknown events and
// unknown keys), so the version stays 7.
//
// NO BUMP (2026-10-13, the transient-network-resume fix): the `Transient`
// field on `error`, and the new `reconnecting` event (Attempt/MaxAttempts/
// RetryInSeconds) emitted while the proxy backs off and respawns claude to
// resume a session a transient infrastructure failure (DNS/connection/5xx)
// interrupted, are additive. An old client ignores the unknown event and the
// unknown field and sees exactly what it saw before: a terminal `error` row
// once the whole chat actually ends (now only when reconnection truly fails).
//
// NO BUMP (2026-10-13, unit G6): the `Capacity` field on `error` narrows
// Transient to the provider-backend-overload cause specifically (vs. a
// generic DNS/network Transient failure). Additive/omitempty; an old client
// ignores it and renders the existing Transient-only error row.
//
// Additive: consumers ignore unknown events/fields and don't gate on the
// hello version.
const ChatSchemaVersion = 7

// toolResultCap bounds a tool_result's text on the proxy side: tool
// output can be megabytes (a big file read, full test output).
// Capping here keeps the stream, the persisted transcript replay, and
// the renderer all bounded. Generous enough that "expand" in the UI
// is still useful; the truly-full output is available via
// `commandem sessions --view`.
const toolResultCap = 8000

// ResumeLatest is the sentinel ResumeID meaning "resume this
// project's most recent session." Resolved cheaply (file mtime, no
// parse) so the window can default to the recent conversation without
// blocking chat startup on a full session-list scan.
const ResumeLatest = "@latest"

// There is deliberately NO size ceiling on resuming a picked or recorded last
// chat. Display never reads the whole transcript (replayHistory and the paged
// reader walk backward from the end of the JSONL), and claude's own context is
// bounded by compaction, not file size. A 150MB gate once refused a session
// whose live context was ~21MB and left the pane blank.

// pickResumable returns the id of the NEWEST session (sessions is newest-first)
// that is not another process's live conversation (see foreignHotWindow). ""
// if none qualify (the caller then opens a fresh session). There is no size
// test: see the resume note above.
// foreignHotWindow: an on-disk session whose transcript was written within
// this window is someone ELSE'S live conversation (a raw `claude` terminal, an
// IDE session, a dev session in this very repo) -- claude refuses to --resume a
// held session, and even when the resume "works" it opens the WRONG
// conversation (the dogfooding bug: the app's Commandem chat resumed the dev
// session actively building commandem, replaying a giant foreign transcript on
// every switch). @latest's on-disk fallback walks past hot sessions; commandem's
// OWN recorded session (step 1) is unaffected, and an EXPLICIT pick still opens
// anything deliberately.
const foreignHotWindow = 90 * time.Second

func pickResumable(sessions []claude.Session) string {
	return pickResumableAt(sessions, time.Now())
}

// pickResumableAt is pickResumable with an injected clock (unit-testable).
func pickResumableAt(sessions []claude.Session, now time.Time) string {
	for _, s := range sessions {
		// Skip a session being actively written right now: it is another
		// process's live conversation, not this project's resumable history.
		if info, err := os.Stat(s.Path); err == nil &&
			now.Sub(info.ModTime()) < foreignHotWindow {
			continue
		}
		return s.ID
	}
	return ""
}

// maxUserTurnBytes caps a single user-turn JSON line on the proxy
// stdin. One turn (text + base64 image attachments) rides one line; a
// few retina screenshots base64-inflate to many MB, hence the generous
// ceiling. A var (not const) only so a test can shrink it without a
// multi-MB allocation; nothing else mutates it.
var maxUserTurnBytes = 32 * 1024 * 1024

// resumePeekTimeout bounds how long the spawn loop waits for claude to
// reject a bad --resume on stdout before assuming the resume is healthy.
// Empirically (claude 2.1.x, --input-format stream-json) a bad resume
// prints "No conversation found" within ~1-2s of startup, BEFORE reading
// any stdin; a healthy resume (and every fresh session) emits NOTHING
// until it receives the first stdin turn. So the peek MUST be bounded:
// block-reading a healthy session here would deadlock (claude waits for
// stdin, but the goroutines that feed it don't start until after the
// peek). It is ALSO the latency a healthy resume pays before hello (a
// fresh session skips the peek and pays nothing), so keep it tight: 3s
// is ~2.5x the observed rejection time. A slow bad resume that misses
// the window simply degrades to a surfaced "couldn't resume" error (the
// pre-peek behavior) rather than the transparent fresh-restart, never a
// hang.
const resumePeekTimeout = 3 * time.Second

// claudeStopRefusal is claude's stream-json stop_reason value for a
// safety-flagged/declined turn. External contract (the claude CLI's wire
// schema), pinned here; re-verify on a claude upgrade alongside the other
// stream-json contracts (see the probe note in CLAUDE.md).
const claudeStopRefusal = "refusal"

// ChatEvent is one commandem-framed line emitted on the proxy stdout.
// A small, stable surface mapped from claude's stream-json so the
// Swift side never parses claude's schema directly.
type ChatEvent struct {
	providerTerminal bool // private native result origin; deliberately absent from JSON
	ownerTerminal    bool // completes an accepted turn, not an unowned duplicate frame
	// Capabilities describes implemented adapter actions, not vendor CLI features.
	Capabilities []string `json:"capabilities,omitempty"`
	// ImagesAvailable is populated on session-scoped capability events only.
	// A pointer preserves explicit false on unsupported or revoked peers.
	ImagesAvailable *bool `json:"images_available,omitempty"`
	// PersonaSlug / PersonaEnforcement / PersonaLabel ride the hello of a tab
	// that picked a Persona (personadelivery.go): which persona, how well this
	// engine on this route enforces it (vocab.json persona_enforcement), and
	// the plain sentence the app shows. Additive: absent when no persona.
	PersonaSlug         string                   `json:"persona,omitempty"`
	PersonaEnforcement  string                   `json:"persona_enforcement,omitempty"`
	PersonaLabel        string                   `json:"persona_label,omitempty"`
	Provider            string                   `json:"provider,omitempty"`
	Account             string                   `json:"account,omitempty"`
	Event               string                   `json:"event"` // hello|delta|thinking|message|tool|tool_result|result|error|confirm|ratelimit|queued|accepted_mid_turn|plan|sidecar_start|sidecar_result|sidecar_error
	Ts                  string                   `json:"ts"`
	Text                string                   `json:"text,omitempty"`    // delta/message/tool_result text
	Role                string                   `json:"role,omitempty"`    // message: assistant|user|system
	Tool                string                   `json:"tool,omitempty"`    // tool/confirm: tool name
	Message             string                   `json:"message,omitempty"` // error: detail
	ErrorClass          string                   `json:"error_class,omitempty"`
	Privacy             *ChatPrivacyIssue        `json:"privacy,omitempty"`
	PrivacyRecovery     *privacyrecovery.Episode `json:"privacy_recovery,omitempty"`
	PrivacyRecoveryItem *privacyrecovery.Item    `json:"privacy_recovery_item,omitempty"`
	PrivacyOverride     *ChatPrivacyOverride     `json:"privacy_override,omitempty"`
	// PrivacyLabel accompanies a `notice` event for an owner-written turn the
	// gate admitted with a label instead of a refusal. Categories only.
	PrivacyLabel *ChatPrivacyLabel `json:"privacy_label,omitempty"`
	// PrivacyAck answers a privacy_ack input line (accepted or refused, why).
	PrivacyAck *ChatPrivacyAck `json:"privacy_ack,omitempty"`
	// confirm: a gated tool is awaiting the user's Allow/Deny. The
	// window answers by writing {"confirm_id":..,"decision":..} back
	// on the proxy stdin. See chatperm.go.
	ConfirmID   string                  `json:"confirm_id,omitempty"`
	ToolInput   string                  `json:"tool_input,omitempty"` // tool/confirm: input preview
	Elicitation *mcpelicitation.Request `json:"elicitation,omitempty"`
	// FilePath is the absolute path a file tool (Read/Edit/Write/NotebookEdit/
	// MultiEdit) touched, extracted structurally from the tool input so the
	// window can make it click-to-open and collect a "files touched this
	// session" list -- without re-parsing the lossy ToolInput preview. Empty
	// for non-file tools. Additive optional field (an old client ignores it;
	// no schema bump). This is the "view files mentioned in chat" surface.
	FilePath string `json:"file_path,omitempty"`
	// Diff is a bounded -/+ preview of an Edit/Write/MultiEdit's proposed
	// change, so an approval card shows WHAT changes, not just the path.
	// confirm-only; empty for Bash and non-edit tools.
	Diff string `json:"diff,omitempty"`
	// confirm-only: this prompt is for a normally-DENIED tool (a liftable
	// RiskyToolDenylist entry) that interactive chat elevated to a human
	// decision because the session opted into elevated approval. The window
	// styles the card as a heightened "normally blocked for agents" prompt.
	// ElevatedNote is the friendly tool label ("git push", "gh", "WebFetch").
	// Additive optional fields -- an old client ignores them (no schema bump).
	Elevated     bool   `json:"elevated,omitempty"`
	ElevatedNote string `json:"elevated_note,omitempty"`
	// Floor marks a HARD-FLOOR override prompt (one-time overrides armed): the
	// card should render its heaviest warning. Additive/omitempty.
	Floor     bool   `json:"floor,omitempty"`
	FloorNote string `json:"floor_note,omitempty"`
	// PolicyAsk marks a confirm card raised by an ASK-TIER fleet-policy rule
	// (vs the standard gate): the user said "ask me first" for this command.
	// Additive fields; older shells ignore them by contract.
	PolicyAsk     bool   `json:"policy_ask,omitempty"`
	PolicyAskNote string `json:"policy_ask_note,omitempty"`
	// Optional provenance for live approval cards.
	ApprovalSource      string `json:"approval_source,omitempty"`
	ApprovalReason      string `json:"approval_reason,omitempty"`
	approvalPresented   bool   // process-local marker, never read from a provider event
	approvalPolicyCause string // Commandem gate result, never inferred from a provider flag
	approvalBuiltin     bool   // the ask came from a shipped protected entry, not an owner rule
	approvalPolicyNote  string
	approvalAuditInput  string // unsummarized arguments for redaction before audit truncation
	// Pattern is the suggested always-allow pattern for a confirm event
	// (friendly form: "git push", "gh", or the tool name) -- what the
	// card's "Always allow" menu writes to policy / the session list.
	Pattern string `json:"pattern,omitempty"`
	// tool / tool_result: a tool call and its outcome, correlated by
	// ToolID (claude's tool_use id). `tool` carries Tool+ToolInput;
	// `tool_result` carries Text (server-capped) + ToolError. The
	// window renders them as one collapsible call/result row.
	ToolID    string `json:"tool_id,omitempty"`
	ToolError bool   `json:"tool_error,omitempty"` // tool_result: is_error
	// FailureKind classifies a failed tool_result (ToolError true) into the
	// closed FailureKind vocabulary (toolfailure.go): exit/blocked/denied/
	// sandbox/timeout/not_found/error. Empty when ToolError is false, or
	// for an adapter that doesn't classify (an old client, or an event
	// this field hasn't reached yet, renders it exactly as before --
	// additive/omitempty by contract). Lets the window tell an ORDINARY
	// non-zero exit from a real blocked/denied/sandboxed/timed-out
	// failure instead of alarm-painting every ToolError red (CLAUDE.md's
	// 2026-10-13 evidence note).
	FailureKind string `json:"failure_kind,omitempty"`
	// Images are bounded, local references materialized from base64 image
	// blocks in a tool_result. The bytes stay out of the transcript protocol;
	// clients that do not understand this additive field still render the
	// [image] marker retained in Text. A temp-cache path can disappear between
	// replay and paint, so the UI must treat every reference as optional.
	Images []ChatImageReference `json:"images,omitempty"`
	// ratelimit: claude's own rate_limit_event, the only live headroom
	// signal Anthropic exposes through the CLI. Hard facts, not
	// estimates — surfaced for the chat banner and persisted (see
	// ratelimit.go) so a later empirical model can learn from them.
	RateStatus string  `json:"rate_status,omitempty"` // e.g. "allowed"
	RateType   string  `json:"rate_type,omitempty"`   // e.g. "five_hour"
	ResetsAt   string  `json:"resets_at,omitempty"`   // RFC3339 UTC
	Overage    bool    `json:"overage,omitempty"`     // isUsingOverage
	CostUSD    float64 `json:"cost_usd,omitempty"`    // result
	// result: token accounting for the context/token meter. PromptTokens
	// is the full context sent this turn (fresh + cached); ContextWindow
	// is the model's max. omitempty so non-result events are unchanged.
	UsageReported *bool `json:"usage_reported,omitempty"`
	PromptTokens  int   `json:"prompt_tokens,omitempty"`
	// PostTokens, on a compact_boundary message, is the context size AFTER
	// compaction (additive). The auto-compaction tracker resets to it.
	PostTokens   int `json:"post_tokens,omitempty"`
	OutputTokens int `json:"output_tokens,omitempty"`
	// CachedTokens is the provider-reported cached-input subset of
	// PromptTokens (nil = not reported, which is unknown, never zero).
	// ActualModel is the model the provider reported running, when it does.
	CachedTokens  *int   `json:"cached_tokens,omitempty"`
	ActualModel   string `json:"actual_model,omitempty"`
	ContextWindow int    `json:"context_window,omitempty"`
	// result: stop_reason == "refusal" means Anthropic's safety system
	// flagged/declined this turn (any assistant text is a refusal, not a
	// real answer). Flagged is the derived boolean the window acts on;
	// StopReason rides along raw for diagnosis. Lets the UI surface the
	// flag and optionally auto-switch models. Additive + omitempty, so a
	// normal turn is byte-identical and old consumers ignore them.
	Flagged    bool   `json:"flagged,omitempty"`
	StopReason string `json:"stop_reason,omitempty"`
	// refusal: emitted alongside the error/result when claude DECLINED the
	// turn (safety refusal, not an ordinary failure). RefusalPath is the
	// on-disk diagnostic record (refusal.go) naming what commandem actually
	// sent; SeedInjected and Resumed tell the client which recovery actions
	// are worth offering ("retry without the carried summary" only makes
	// sense if a summary was carried). Additive + omitempty.
	RefusalPath  string `json:"refusal_path,omitempty"`
	SeedInjected bool   `json:"seed_injected,omitempty"`
	Session      string `json:"session_id,omitempty"` // hello/result
	Schema       int    `json:"schema_version,omitempty"`
	Mode         string `json:"mode,omitempty"`    // hello
	Project      string `json:"project,omitempty"` // hello
	Resumed      string `json:"resumed,omitempty"` // hello (resumed session id)
	// SkippedResume (hello) names the explicitly picked session this spawn
	// DELIBERATELY did not resume (it belongs to another project). An
	// empty Resumed alone reads as a transient failure, which made the app
	// retry the same doomed pick (a second fresh session, a repeated notice);
	// this tells it the skip is policy, so it re-pins to the continuation
	// instead. (Size is no longer a reason: there is no resume ceiling.)
	// Additive + omitempty.
	SkippedResume string `json:"skipped_resume,omitempty"`
	// HistorySession (hello) names the session whose saved history follows as
	// historical rows when it is not the live session: resuming failed and a
	// fresh session took over, but the picked conversation stays on screen
	// (and pageable). Additive + omitempty.
	HistorySession string `json:"history_session,omitempty"`
	Incognito      bool   `json:"incognito,omitempty"` // hello: no Commandem-owned conversational retention
	// Historical marks a `message` replayed from a resumed session's
	// transcript (rendered distinctly) vs. a live turn. claude
	// --resume restores context server-side but never replays prior
	// turns on stdout, so without this the window would look empty on
	// resume even though the model remembers everything.
	Historical bool `json:"historical,omitempty"`
	// HistorySource marks a historical `message` that came from Commandem's own
	// kept copy ("commandem_copy") instead of the agent's session files, so a
	// client may label it. Additive + omitempty.
	HistorySource string `json:"history_source,omitempty"`
	// Stable local source identity for progressive display paging. Neither a
	// provider message id nor an authorization/turn identity.
	SourceID             string `json:"source_id,omitempty"`
	RecordRevision       string `json:"record_revision,omitempty"`
	MessageBodyTruncated bool   `json:"message_body_truncated,omitempty"`
	HistoryPartial       bool   `json:"history_partial,omitempty"`
	HistoryActivityKind  string `json:"history_activity_kind,omitempty"`
	// Optional display counts; absent preserves the legacy one-step/zero-omission shape.
	StepCount      int              `json:"stepCount,omitempty"`
	EarlierSteps   int              `json:"earlierSteps,omitempty"`
	NoticeCategory string           `json:"notice_category,omitempty"`
	HistoryPage    *ChatHistoryPage `json:"history_page,omitempty"`
	// thinkingBlock marks a "thinking" event lifted whole from a completed
	// assistant message (the persisted block), as opposed to a streamed
	// thinking_delta. Wire-invisible: it exists so the live loop can drop the
	// block when the same reasoning already streamed as deltas. See
	// liveThinkingFilter.
	thinkingBlock bool
	// queued / accepted_mid_turn: this user turn was accepted while an
	// in-flight turn was running; Pending is how many turns are ahead of
	// it. `queued` was the hold-back world (the turn WAITED); since the
	// mid-turn probe (2026-07-05) the proxy writes the turn THROUGH to
	// claude immediately and emits `accepted_mid_turn` instead, so the app
	// renders "delivered mid-turn" rather than "queued". Same field.
	Pending int `json:"pending,omitempty"`
	// Codex steering acknowledges an exact client message, not the oldest
	// queued bubble. Empty retains the established positional Claude contract.
	UserMessageID string `json:"user_message_id,omitempty"`
	TurnID        string `json:"turn_id,omitempty"`
	// sidecar_start/result/error: SidecarID is the app-supplied opaque id
	// correlating a side query to its result; Text carries the answer
	// (sidecar_result), Message the failure (sidecar_error). Additive.
	SidecarID string `json:"id,omitempty"`
	// session: the slash commands claude's system/init advertises (built-in
	// + project custom commands from .claude/commands). Lets the window
	// surface the live set instead of a hard-coded guess.
	SlashCommands []string `json:"slash_commands,omitempty"`
	// session: the model claude's system/init RESOLVED for this session. When
	// the user picks "default" (no --model), commandem passes nothing and claude
	// chooses -- so this is the only place the actual model is known. Surfacing
	// it fixes the "the picker says Default but what IS that?" confusion. Additive.
	Model string `json:"model,omitempty"`
	// ContinuityReason names why this hello/message does NOT carry forward
	// the prior turn's history as a cache-eligible prefix (see
	// internal/agents.ContinuityReason's doc comment for the full class
	// list). hello: the effective reason for THIS spawn (fork or the
	// caller's ContinuityHint, resolved by effectiveContinuityReason).
	// message (compact_boundary's synthetic system note): ContinuityCompaction.
	// Omitted (empty string) rather than "none" so the common, continuous
	// case adds no bytes to the wire -- a consumer that cares checks for a
	// non-empty value. Additive/omitempty; an older client ignores it.
	ContinuityReason ContinuityReason `json:"continuity_reason,omitempty"`
	// Transient marks an `error` event as an INFRASTRUCTURE failure (DNS,
	// connection refused/reset, timeout, 5xx/overloaded, a stream drop) rather
	// than anything about the request itself (auth, invalid request, refusal,
	// quota exhaustion, context overflow all stay false). See
	// IsTransientChatError. Additive/omitempty; an older client ignores it and
	// renders the same plain error row it always did.
	Transient bool `json:"transient,omitempty"`
	// Capacity narrows Transient to ONE specific cause: the PROVIDER'S MODEL
	// BACKEND is momentarily overloaded (claude's HTTP 529 / "overloaded",
	// codex's "at capacity" text) -- never the caller's own quota, and
	// disjoint from a generic network/DNS Transient failure. See
	// CapacityError / IsCapacityError (capacityerror.go). The window uses
	// this to show "the model is busy, try again shortly" instead of a flat
	// network-error banner. Additive/omitempty; an older client falls back
	// to the Transient-only rendering it already had.
	Capacity bool `json:"capacity,omitempty"`
	// reconnecting: the proxy is backing off after a Transient failure before
	// respawning claude to resume this same session. Attempt is 1-based;
	// RetryInSeconds is how long THIS wait is (the client may render a
	// countdown); Message is the human-readable reason + attempt count.
	// MaxAttempts additive/omitempty names the bound a give-up will cite.
	Attempt             int    `json:"attempt,omitempty"`
	MaxAttempts         int    `json:"max_attempts,omitempty"`
	RetryInSeconds      int    `json:"retry_in_seconds,omitempty"`
	ReconnectGeneration string `json:"reconnect_generation,omitempty"`
}

// ChatImageReference is the provider-neutral, bounded handoff for an image
// emitted by a tool. Path names a private transient-cache file, never a remote
// URL; MediaType and SizeBytes let the client explain what it is about to load
// without reading untrusted metadata first.
type ChatImageReference struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	MediaType string `json:"media_type"`
	SizeBytes int    `json:"size_bytes"`
}

// ChatOpts configures one proxy session.
type ChatOpts struct {
	codexImageAttachments []string // per-turn base64 input; never persisted in the local chat copy
	acpImages             [][]byte // validated per-turn attachment bytes, never persisted
	acpAllowTextFallback  bool     // first ACP turn with owner-authored text
	onACPAttachedTurnSent func(sessionID string)
	CheckScopeID          string // explicit isolated Mission-check epoch; no ordinary chat default
	approvalConversation  string
	toolGrantProvider     string
	Project               string // display name (lock + hello)
	WorkingDir            string // claude runs here
	AgentHome             string // selected account's vendor state root; empty inherits the process default
	// CarryOverSession (Admiral tab only) lets Chat copy a resume session that
	// lives under a sibling account into this account, instead of only warning.
	CarryOverSession bool
	// LaneRole is the lane's operational role when the caller knows it. The
	// Admiral and coordinator lanes never receive a RECOVERED CONTEXT block.
	LaneRole contract.OperationalLaneRole
	// PriorLaneRole is the role this lane's resumed session ran under before the
	// app restarted the proxy with LaneRole. A difference is a role handoff.
	PriorLaneRole       contract.OperationalLaneRole
	Account             string // non-secret profile name for attribution and slot isolation
	AccountSource       string // admitted selection provenance; absent or unknown cannot bind a remedy
	Mode                string // claude permission mode; "" -> "default"
	YOLO                bool   // explicit owner YOLO opt-in (task 1233.4)
	AllowUnconfinedYOLO bool   // second explicit owner switch for unconfined YOLO
	ResumeID            string // optional: resume a prior claude session id
	// PagedHistoryDisplay declares that this caller can consume source-paged
	// Claude/Codex replay. False keeps the shipped legacy message replay for old
	// clients. Only the CLI entry translates the exact environment version;
	// direct library callers never inherit this display capability implicitly.
	PagedHistoryDisplay bool
	Fork                bool // with ResumeID: branch into a NEW session (--fork-session)
	// FallbackModel is the model (or comma-separated list) Claude falls back to
	// when the chat's model is overloaded (--fallback-model). Empty leaves the
	// owner's policy.toml preference in charge; default off. Disclosed at spawn.
	FallbackModel string
	// Persona is the agent definition applied to this tab (claude only; see
	// ChatPersona). nil = the exact prior argv.
	Persona *ChatPersona
	// PersonaNewConversation is the owner's explicit "start a new conversation
	// with this persona" for engines that fix a persona at creation
	// (Antigravity): a resume id whose conversation carries a different persona
	// is dropped and history is not carried. Never inferred.
	PersonaNewConversation bool
	// personaArgs are the delivery flags a turn adds (set per turn, private).
	personaArgs []string
	// claudePersona carries a Claude persona swap block to the next user turn
	// (personadelivery_claude.go). Private; set once per Chat().
	claudePersona *claudePersonaTracker
	Model         string // claude --model; "" / "default" -> claude default
	Effort        string // claude --effort low|medium|high; "" -> default
	// HandoffFromSession records the source conversation when this fresh chat's
	// first turn succeeds. The context itself remains an ordinary, visible user
	// message; these fields only preserve graph provenance locally.
	HandoffFromSession string
	HandoffFromAgent   string
	// InteractiveApproval opts this session into per-tool Allow/Deny
	// prompts (the chat client proves it can render them). Claude uses its
	// hook gate; Codex uses app-server and Gemini uses ACP in watched/default
	// or guarded modes. Plan, explicit full auto, and unattended agents keep their separate
	// noninteractive semantics. Off -> exact prior
	// behavior, so a raw `commandem chat` / old client never regresses.
	InteractiveApproval bool
	// ApproveAll is the explicit per-session approve-all opt-in (m-84150be4),
	// admitted only for a watched interactive session (approveAllAdmitted).
	ApproveAll        bool
	acpPeerOwner      *acpPeerOwner
	acpCapabilityEmit func(ChatEvent)
	musePeerOwner     *musePeerOwner
	approvalDecisions <-chan decisionLine
	approvalTimeout   time.Duration
	approvalSession   func() string
	codexSteers       <-chan codexSteerRequest
	codexCompaction   *codexCompaction
	codexSubagents    *codexSubagents
	// AllowElevated opts this session into ELEVATED approval: the liftable
	// RiskyToolDenylist entries (git push / gh / curl / wget / WebFetch) are
	// dropped from --disallowedTools so they reach the interactive gate for a
	// per-tool human Allow/Deny, instead of being hard-walled. The hard floor
	// (history rewrite, remote shells, publishers, cloud CLIs) is never lifted.
	// Honored ONLY alongside a live gate (InteractiveApproval && mode
	// "default"); otherwise ignored and the full floor applies (fail-safe).
	// Off -> exact prior behavior.
	AllowElevated bool
	// AllowOverride arms ONE-TIME hard-floor overrides: the ENTIRE floor routes
	// to the live gate, each call prompts the watching human, approvals are
	// logged kind="override". Honored ONLY with a live gate (same fail-safe as
	// AllowElevated); implies elevated approval. Armed via --allow-override,
	// COMMANDEM_CHAT_ALLOW_OVERRIDE=1, or prefs chat_allow_override.
	AllowOverride bool
	// Autonomy is the user's bypass-mode contract (autonomy.go). Honored ONLY
	// when Mode == "bypassPermissions": a Guarded/GuardedWeb tier installs the
	// scoped gate (reversible auto, liftable outward prompts, hard floor walled);
	// Full is true full auto (no gate, nothing walled -- the disclosed opt-in);
	// Standard (the default) keeps the exact prior bypass behavior (full floor
	// walled, no prompts). Ignored in every non-bypass mode.
	Autonomy AutonomyTier
	// MemLimitMB > 0 activates the RSS watchdog (see WatchMemory) for
	// the spawned claude subprocess; 0 means no limit.
	MemLimitMB int
	// Unattended declares that NO human is watching this session (autopilot,
	// runner, orchestrate, conduct). The resume-per-turn adapters then (a) cap
	// the permission mode so the agent's NATIVE sandbox stays on -- codex never
	// gets danger-full-access unattended -- and (b) spawn the agent with the
	// COMMANDEM_AGENT_RUN=1 marker so its own commandem calls hit the same
	// unattended gates a claude child does. Declared by the CALLER on purpose:
	// capUnattendedMode reads that marker from the current process env, but
	// autopilot is the PARENT that sets the marker on its child, so an env
	// read in the parent would see it unset and let bypassPermissions through.
	Unattended bool
	// Incognito disables Commandem-owned conversational persistence and asks a
	// verified provider adapter not to persist its session. Unsupported
	// providers refuse instead of silently degrading.
	Incognito bool
	// PrivacyMode distinguishes ordinary Incognito retention from Strict
	// Privacy, which also requires a local or no-training Profile at the
	// provider-neutral Data Use Gate. Empty means standard for compatibility.
	PrivacyMode   string
	incognitoRoot string
	// PrivacyAcknowledged records a human's explicit approval of a reviewable
	// Data Use Gate decision. It is never honored for Unattended launches.
	PrivacyAcknowledged bool
	// Captured only by the explicit owner stdio entry. Never serialized, loaded
	// from environment, persisted, or reconstructed by an automatic reconnect.
	PrivacyAuthorization  *privacygate.OverrideAuthorization `json:"-"`
	PrivacyProfileHome    string                             `json:"-"`
	PrivacyOverrideOrigin string                             `json:"-"`
	privacyOverridePhase  string
	// privacyAuthorship is the per-turn authorship declared by the chat client
	// (privacygate.Authorship values). It is resolved, never trusted, at the gate.
	privacyAuthorship string
	// privacyCarried is context the client did not compose (the reseed), scanned
	// as its own segment; privacyLabel, when set, receives an admitted label.
	privacyCarried string
	privacyLabel   func(ChatPrivacyLabel)
	// privacyRunID is the run an unattended request belongs to, so a labelled
	// send can be noted on that run's receipt (privacy_run_label.go).
	privacyRunID                string
	privacyRecoveryContinuation bool
	privacyRecoveryNonChat      bool
	privacyOverrideMessageIDs   []string
	privacyOverrideOutput       io.Writer
	privacyOverrideStderr       io.Writer
	privacyClaudeDispatch       *privacyClaudeDispatch
	// NoSeed suppresses BOTH invisible context carries: the compaction
	// re-seed primed from a resumed session's ledger, and the
	// oversize-continue continuation seed. The turn claude receives is then
	// exactly what the user typed. This exists to BISECT a refusal (see
	// refusal.go): a seed is prepended invisibly, so it is otherwise
	// impossible to tell whether the user's own text or the carried summary
	// tripped the safety system. Off -> exact prior behavior.
	NoSeed bool
	// ContinuityHint carries the CALLER's own detection of WHY this start
	// does not continue the same live claude process (see the class list on
	// ContinuityReason's doc comment). Chat()/ChatViaAgent() cannot see this
	// on their own -- a fresh `commandem chat` invocation has no memory of
	// the PREVIOUS invocation's settings -- so the caller that decided to
	// restart (the Swift menubar's CommandemChat.start(), comparing its own
	// prior StartArgs) passes what it already knows. Combined with Fork
	// (which Chat() CAN confirm on its own) by effectiveContinuityReason;
	// an unrecognized/invalid value is dropped rather than trusted (an
	// older/newer binary skew must never mislabel a session). Empty for a
	// CLI-only invocation or an unattended run (RunTurn/autopilot never set
	// it) -- nothing there decides to restart a live session out from under
	// itself, so ContinuityNone is the honest default.
	ContinuityHint ContinuityReason
}

// effectiveContinuityReason resolves the ContinuityReason to stamp on this
// session's hello event. Pure and package-visible so it is unit-tested
// without spawning a process. Fork is the one class Chat()/ChatViaAgent() can
// confirm entirely on their own; every other wired class arrives via
// opts.ContinuityHint (see its doc comment) and is trusted only when it
// validates.
func effectiveContinuityReason(opts ChatOpts) ContinuityReason {
	if opts.Fork && opts.ResumeID != "" {
		return ContinuityFork
	}
	if opts.ContinuityHint != "" && opts.ContinuityHint.Valid() {
		return opts.ContinuityHint
	}
	return ContinuityNone
}

// continuityWireValue maps ContinuityNone to the empty string so the wire
// omits the field (via ChatEvent's `omitempty`) on the common, continuous
// case -- ContinuityNone itself is the non-empty literal "none" (it is a
// real, testable enum value, per ContinuityReason.Valid()), so leaving it as
// -is would put "continuity_reason":"none" on every single hello event.
func continuityWireValue(r ContinuityReason) ContinuityReason {
	if r == ContinuityNone {
		return ""
	}
	return r
}

// failClosedNoGate is the single fail-closed result when a requested
// interactive approval gate cannot be created: one plain visible notice and a
// refusal to start (the provider is never spawned), so nothing the gate would
// have asked about can proceed under static provider permissions.
func failClosedNoGate(emit func(ChatEvent), why string) error {
	msg := "interactive approval is unavailable (" + why + "), so this chat was not started. Nothing was run. Retry, or turn off approval prompts to use the static permission wall."
	emit(ChatEvent{Event: "message", Role: "system", Ts: time.Now().UTC().Format(time.RFC3339), Text: msg})
	emit(ChatEvent{Event: "error", Ts: time.Now().UTC().Format(time.RFC3339), Message: msg})
	return errors.New(msg)
}

// noteGateDemoted tells the user a Guarded tier fell back to the full static
// wall (Standard) because its gate could not be created.
func noteGateDemoted(emit func(ChatEvent), why string) {
	emit(ChatEvent{Event: "message", Role: "system", Ts: time.Now().UTC().Format(time.RFC3339),
		Text: "approval gate unavailable (" + why + "); using the full static permission wall, so outward commands are blocked rather than asked about"})
}

// chatArgs builds the claude argv for the streaming proxy. Pure +
// package-visible so it is unit-tested without spawning claude. The
// CAPABILITY floor (mode + denylist) is identical to claudeArgs: chat
// MUST NOT be able to do anything `ask`/`approve` cannot.
//
// It deliberately does NOT carry --max-budget-usd. The chat proxy is a
// single long-lived claude process, so a dollar cap there bounds the
// CUMULATIVE cost of the whole conversation, not a turn -- a sustained
// or big-context session sums past the cap and then every further turn
// fails with "maximum budget", silently truncating real work. On a flat
// (Max) subscription that dollar figure is notional anyway. The real
// constraints on interactive chat are human pacing, the Stop control,
// the denylist, and server-side quota -- not dollars. The unattended
// agent runtime (claudeArgs) keeps the $5 backstop, where a runaway
// loop genuinely needs one.
func chatArgs(eff policy.Effective, mode, resumeID string, fork bool, model, effort, settingsJSON string, allowElevated, allowOverride bool, tier AutonomyTier) []string {
	return chatArgsFor(eff, mode, resumeID, fork, model, effort, settingsJSON, allowElevated, allowOverride, tier, false)
}

// claudeReconnectKey marks the context of a reconnect respawn.
type claudeReconnectKey struct{}

// chatArgsFor is chatArgs; reconnect marks a respawn after a transient
// failure, which never runs the binary to learn its version.
func chatArgsFor(eff policy.Effective, mode, resumeID string, fork bool, model, effort, settingsJSON string, allowElevated, allowOverride bool, tier AutonomyTier, reconnect bool) []string {
	if mode == "" {
		mode = "default"
	}
	// The --disallowedTools WALL, now built from the FLEET POLICY (the shipped
	// floor is its default content; unsafe_allow lifts apply here too and are
	// disclosed at spawn). gatePresent decides the ask tier's fate: with a live
	// gate ask entries stay OFF the wall (they prompt); without one they fold
	// into it ("ask me first" = "not without me"). In a bypass-mode autonomy
	// tier the wall is the tier's own (hard floor or nothing) OVERLAID with the
	// policy: user deny entries and (gate-less) ask entries stay walled even
	// under Full -- the user's explicit policy outranks the tier's permissiveness.
	gatePresent := settingsJSON != ""
	disallowed := policyChatWall(eff, allowElevated, allowOverride, gatePresent)
	if mode == "bypassPermissions" && tier != AutonomyStandard {
		disallowed = policyTierWall(eff, tier, gatePresent)
	}
	a := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--include-partial-messages",
		"--verbose", // stream-json emits full events only with --verbose
		"--permission-mode", mode,
	}
	// Omit the flag entirely when nothing is walled (AutonomyFull): an empty
	// --disallowedTools value is meaningless and could read as "wall nothing
	// via an empty pattern" ambiguously; not passing it is unambiguous.
	if len(disallowed) > 0 {
		a = append(a, "--disallowedTools", strings.Join(disallowed, " "))
	}
	a = append(a, modelArgs(model)...)
	a = append(a, effortArgs(effort)...)
	// Without this claude -p returns the thinking block with no text (Mission
	// m-63b28826). The CLI falls back to "omitted" if the server rejects it, so
	// missing text is never an error.
	a = append(a, "--thinking-display", "summarized")
	// Interactive approval: a PreToolUse hook injected via --settings.
	// Inline JSON (verified to work in claude 2.1.50). Empty -> not
	// enabled, exact prior argv.
	if settingsJSON != "" {
		a = append(a, "--settings", settingsJSON)
	}
	if resumeID != "" {
		a = append(a, "--resume", resumeID)
		if reconnect {
			a = append(a, claudeAccountSwitchArgsKnown(claudebin.Path())...)
		} else {
			a = append(a, claudeAccountSwitchArgs(claudebin.Path())...)
		}
		// Fork: resume the prior conversation but branch it into a NEW
		// session id, leaving the original untouched (claude's documented
		// --fork-session). Only meaningful alongside --resume.
		if fork {
			a = append(a, "--fork-session")
		}
	}
	return a
}

// userTurn is the commandem-side stdin line the window writes: text and
// optional base64-encoded images (PNG). The proxy wraps it into
// claude's stream-json user envelope so the renderer never has to
// know claude's wire format.
type userTurn struct {
	AntigravityModel *agymodel.AntigravityModelChoice `json:"antigravity_model,omitempty"`
	ID               string                           `json:"id,omitempty"` // opaque client steering identity
	PrivacyOrigin    string                           `json:"privacy_origin,omitempty"`
	PrivacyMessageID string                           `json:"privacy_message_id,omitempty"`
	// Authorship is the client's declaration of who composed this turn, sent on
	// EVERY owner send (not only in override sessions): one of
	// privacygate.AuthorshipValues. Missing or unrecognised means unknown, never
	// owner; the gate forces agent for unattended or agent-env processes.
	Authorship string   `json:"authorship,omitempty"`
	Text       string   `json:"text"`
	Images     []string `json:"images,omitempty"`      // base64 PNG, no data: prefix
	RoadmapRef string   `json:"roadmap_ref,omitempty"` // canonical Project@m-id; local graph metadata only
}

// decisionLine is the other thing the window writes on the proxy
// stdin: an Allow/Deny answer to a `confirm` event. Disambiguated
// from a userTurn purely by a non-empty confirm_id, so the protocol
// stays one line type per direction.
type decisionLine struct {
	// ElicitationContent is used only for a schema-bound MCP response; never a grant.
	ElicitationContent json.RawMessage `json:"elicitation_content,omitempty"`
	ConfirmID          string          `json:"confirm_id"`
	Decision           string          `json:"decision"` // "allow" | "deny"
	Reason             string          `json:"reason,omitempty"`
	// Source is a categorical decision surface. Paired HTTP clients set it to
	// mobile; the desktop leaves it empty and is classified as desktop_chat.
	// It changes telemetry attribution only and grants no authority.
	Source string `json:"source,omitempty"`
	// Always-allow (the no-dead-ends prompt): scope "session" | "project"
	// | "global" with the pattern to allow. Session scope lives in the
	// gate's memory; project/global write through `commandem policy add`
	// (disclosed like every policy edit). Empty scope = a one-time allow.
	Scope   string `json:"scope,omitempty"`
	Pattern string `json:"pattern,omitempty"`
}

// sidecarRequest is a stdin control line asking for a SIDE answer while the
// main chat turn keeps running (roadmap phase 30). Disambiguated by an
// explicit "type":"sidecar" -- checked BEFORE userTurn, because a sidecar
// also carries a `text` field and would otherwise be misread as a normal
// turn. The proxy answers it with a one-shot RunSidecar (no fork of the
// live session) and correlates the reply to the caller by the opaque id.
type sidecarRequest struct {
	Type string `json:"type"` // must be "sidecar"
	ID   string `json:"id"`   // opaque, echoed on every sidecar_* event
	Text string `json:"text"` // the side question
}

// maxTailMsgs / sidecarMsgClip / sidecarPreambleClip define the clip the
// sidecar's context preamble uses. CLIP DECISION (documented per the task):
// the preamble carries the last maxTailMsgs conversation MESSAGES (user or
// assistant, most recent last), each clipped to sidecarMsgClip runes, and
// the WHOLE rendered preamble is capped at sidecarPreambleClip runes so it
// fits comfortably inside even a small on-device context window. Six
// messages is ~three exchanges -- enough for "what did we just decide?"
// without dragging the entire conversation into an off-to-the-side answer.
const (
	maxTailMsgs         = 6
	sidecarMsgClip      = 800
	sidecarPreambleClip = 4000
)

// tailMsg is one clipped conversation message kept for sidecar context.
type tailMsg struct {
	role string // "user" | "assistant" | "system"
	text string
}

// convTail is a bounded, concurrency-safe ring of the most recent
// conversation messages. classifyInput appends the user's turns; pumpOutput
// appends claude's completed `message` events; the resume path seeds it from
// replayed history. The sidecar reads a snapshot to build its preamble --
// the ONLY way it gets conversational context, since it must not fork the
// live claude session.
type convTail struct {
	mu   sync.Mutex
	msgs []tailMsg
}

func (c *convTail) add(role, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.msgs = append(c.msgs, tailMsg{role: role, text: text})
	if len(c.msgs) > maxTailMsgs {
		c.msgs = c.msgs[len(c.msgs)-maxTailMsgs:]
	}
}

// snapshot returns a copy of the current tail (safe to read without the lock).
func (c *convTail) snapshot() []tailMsg {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]tailMsg, len(c.msgs))
	copy(out, c.msgs)
	return out
}

// clipRunes truncates s to at most n runes (rune-safe; appends an ellipsis
// marker when it cuts). Shared by the per-message and whole-preamble clips.
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " [...]"
}

// buildSidecarPrompt renders the side-question prompt from the conversation
// tail. Pure + unit-tested (no I/O), so the preamble shape is pinned without
// spawning claude. A sidecar with no context (fresh session, empty tail)
// degrades to just the framed question.
func buildSidecarPrompt(tail []tailMsg, question string) string {
	var b strings.Builder
	b.WriteString("You are a side assistant to a live coding chat. The user asked a ")
	b.WriteString("quick side question WITHOUT interrupting the main agent's running ")
	b.WriteString("task. Answer concisely, using the recent conversation only for ")
	b.WriteString("context. Do not attempt to run tools or make changes.\n")
	if len(tail) > 0 {
		b.WriteString("\nRecent conversation (most recent last):\n")
		for _, m := range tail {
			role := m.role
			if role == "" {
				role = "assistant"
			}
			b.WriteString("[")
			b.WriteString(role)
			b.WriteString("]: ")
			b.WriteString(clipRunes(m.text, sidecarMsgClip))
			b.WriteString("\n")
		}
	}
	b.WriteString("\nSide question: ")
	b.WriteString(strings.TrimSpace(question))
	b.WriteString("\n")
	return clipRunes(b.String(), sidecarPreambleClip)
}

// maxConcurrentSidecars caps in-flight side queries. Each sidecar spawns its
// OWN claude process (a concurrent quota draw alongside the live chat turn),
// so the cap keeps a burst of side questions from fanning out unbounded. A
// request past the cap is rejected immediately with sidecar_error "busy".
const maxConcurrentSidecars = 2

// sidecarManager owns the in-flight cap + dispatch for side queries. The
// runner is injected (run) so the cap + event contract are unit-tested
// without spawning claude; Chat wires the real RunSidecar closure.
type sidecarManager struct {
	sem  chan struct{} // buffered maxConcurrentSidecars; a token == a slot
	emit func(ChatEvent)
	tail *convTail
	// run answers one side query. It returns the answer text or an error.
	// Injectable for tests; the production closure calls agents.RunSidecar.
	run func(ctx context.Context, prompt string) (string, error)
	wg  sync.WaitGroup // so Chat can drain in-flight sidecars on shutdown
}

func newSidecarManager(emit func(ChatEvent), tail *convTail, run func(ctx context.Context, prompt string) (string, error)) *sidecarManager {
	return &sidecarManager{
		sem:  make(chan struct{}, maxConcurrentSidecars),
		emit: emit,
		tail: tail,
		run:  run,
	}
}

func (m *sidecarManager) evt(event, id, text, message string) {
	m.emit(ChatEvent{
		Event: event, SidecarID: id, Text: text, Message: message,
		Ts: time.Now().UTC().Format(time.RFC3339),
	})
}

// handle dispatches one sidecar request. It reserves a slot (rejecting past
// the cap), emits sidecar_start, then runs the query on its own goroutine and
// emits sidecar_result / sidecar_error. Non-blocking to the caller
// (classifyInput stays responsive to the next stdin line).
func (m *sidecarManager) handle(ctx context.Context, req sidecarRequest) {
	if strings.TrimSpace(req.Text) == "" {
		m.evt("sidecar_error", req.ID, "", "empty side question")
		return
	}
	select {
	case m.sem <- struct{}{}: // reserved a slot
	default:
		m.evt("sidecar_error", req.ID, "",
			"busy (too many side questions in flight; try again in a moment)")
		return
	}
	m.evt("sidecar_start", req.ID, "", "")
	prompt := buildSidecarPrompt(m.tail.snapshot(), req.Text)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() { <-m.sem }()
		out, err := m.run(ctx, prompt)
		if err != nil {
			m.evt("sidecar_error", req.ID, "", err.Error())
			return
		}
		m.evt("sidecar_result", req.ID, out, "")
	}()
}

// wait blocks until every in-flight sidecar has finished. Called on session
// teardown so a late sidecar_result isn't written to a closed stdout.
func (m *sidecarManager) wait() { m.wg.Wait() }

// chatImageDir is the durable home for chat attachments: the support
// directory's chat-images cache (internal/imagecache), not $TMPDIR, which the
// OS purges so an image referenced later failed with "file does not exist"
// (owner report 2026-11-27). Files are not deleted per-turn because the agent
// reads them asynchronously; the cache's own size and age caps bound it.
// Paths already written under the old $TMPDIR/polaris-chat-images are plain
// strings in old transcripts and are read in place while they still exist.
func chatImageDir(scope string) string {
	return imagecache.ScopeDir(scope)
}

// materializeImages decodes base64 image attachments to real files and
// returns their absolute paths. Empirically (claude 2.1.50) the CLI's
// --input-format stream-json stdin does NOT ingest inline base64
// `image` content blocks - the model receives text only and asks for
// a file path. So commandem hands claude what it documents it can read:
// a local image file (its Read tool views images by path). Re-verify
// on a claude upgrade (same discipline as the hook contract). A bad
// single decode is skipped, not fatal to the turn.
func materializeImages(b64s []string) ([]string, error) {
	return materializeImagesAt("", "", b64s)
}

// materializeImagesAt writes into dir, or into the durable cache scope when
// dir is empty. Names are content hashes, so a repeated image is one file.
func materializeImagesAt(dir, scope string, b64s []string) ([]string, error) {
	if dir == "" {
		dir = chatImageDir(scope)
	}
	var paths []string
	for _, b64 := range b64s {
		if b64 == "" {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(data) == 0 {
			continue
		}
		p, err := imagecache.Store(dir, data)
		if err != nil {
			return nil, fmt.Errorf("chat image write: %w", err)
		}
		paths = append(paths, p)
	}
	return paths, nil
}

// claudeUserMessage is the exact stream-json line claude expects on
// stdin for one user turn. Attachments are passed as resolved file
// PATHS (see materializeImages) and appended to the text as an
// explicit read instruction - NOT as base64 image content blocks,
// which claude 2.1.50's stream-json stdin silently ignores. Pure +
// unit-tested.
func claudeUserMessage(text string, imagePaths []string) ([]byte, error) {
	if len(imagePaths) > 0 {
		ref := "[Attached image file(s) - please view them with your " +
			"Read tool: " + strings.Join(imagePaths, ", ") + "]"
		if text == "" {
			text = ref
		} else {
			text = text + "\n\n" + ref
		}
	}
	return json.Marshal(map[string]any{
		"type": "user",
		"message": map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "text", "text": text},
			},
		},
	})
}

// combineUserTurns merges several queued claudeUserMessage lines into ONE
// (their texts joined), so a burst of rapid follow-ups is delivered to
// claude as a single turn instead of one slow serialized turn each -- the
// "I sent another message to update the previous one" case. A single-element
// input is returned unchanged. Image references are already folded into each
// turn's text by claudeUserMessage, so joining texts preserves them.
func combineUserTurns(msgs [][]byte) ([]byte, error) {
	if len(msgs) == 1 {
		return msgs[0], nil
	}
	texts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		if t := extractUserText(m); t != "" {
			texts = append(texts, t)
		}
	}
	return claudeUserMessage(strings.Join(texts, "\n\n"), nil)
}

// extractUserText pulls the concatenated text blocks out of a
// claudeUserMessage line (best-effort; "" on a shape it can't parse).
func extractUserText(msg []byte) string {
	var u struct {
		Message struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(msg, &u) != nil {
		return ""
	}
	var b strings.Builder
	for _, c := range u.Message.Content {
		if c.Type == "text" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// capText bounds a tool result to toolResultCap bytes, rune-safe (a
// multibyte char is never split). Single O(n) pass — walk the string
// by rune and cut at the last rune boundary within budget; the old
// trim-one-rune-and-re-encode loop was O(n^2) on big multibyte output
// on the stream hot path.
func capText(s string) (string, bool) {
	if len(s) <= toolResultCap {
		return s, false
	}
	cut := 0
	for i := range s { // i is a byte index at each rune boundary
		if i > toolResultCap {
			break
		}
		cut = i
	}
	return s[:cut], true
}

const (
	toolResultImageMaxBytes = 8 << 20
	toolResultImageMaxCount = 4
)

func toolResultImageDir() string {
	return filepath.Join(os.TempDir(), "commandem-chat-tool-images")
}

// flattenToolResult renders a tool_result's `content` (a string, or an array
// of typed blocks) to plain text and materializes supported inline images into
// a private transient cache. Best-effort is intentional: every image keeps a
// textual [image] marker, so an unsupported type, invalid payload, missing
// cache file, or old client degrades visibly instead of silently disappearing.
func flattenToolResult(raw json.RawMessage) (string, []ChatImageReference) {
	return flattenToolResultIn(raw, toolResultImageDir())
}

func flattenToolResultIn(raw json.RawMessage, imageDir string) (string, []ChatImageReference) {
	if len(raw) == 0 {
		return "", nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	var arr []struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Source struct {
			Type      string `json:"type"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	if json.Unmarshal(raw, &arr) == nil {
		var parts []string
		var images []ChatImageReference
		for _, a := range arr {
			switch a.Type {
			case "text":
				if a.Text != "" {
					parts = append(parts, a.Text)
				}
			case "image":
				parts = append(parts, "[image]")
				if len(images) >= toolResultImageMaxCount {
					continue
				}
				if ref, ok := materializeToolResultImage(
					a.Source.Type, a.Source.MediaType, a.Source.Data, imageDir); ok {
					images = append(images, ref)
				}
			}
		}
		return strings.Join(parts, "\n"), images
	}
	return string(raw), nil
}

func materializeToolResultImage(sourceType, mediaType, encoded, imageDir string) (ChatImageReference, bool) {
	ext, ok := map[string]string{
		"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif",
	}[strings.ToLower(mediaType)]
	if sourceType != "base64" || !ok || encoded == "" ||
		base64.StdEncoding.DecodedLen(len(encoded)) > toolResultImageMaxBytes {
		return ChatImageReference{}, false
	}
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(b) == 0 || len(b) > toolResultImageMaxBytes ||
		!matchesImageSignature(strings.ToLower(mediaType), b) {
		return ChatImageReference{}, false
	}
	sum := sha256.Sum256(b)
	id := fmt.Sprintf("%x", sum[:12])
	if err := os.MkdirAll(imageDir, 0700); err != nil {
		return ChatImageReference{}, false
	}
	_ = os.Chmod(imageDir, 0700)
	path := filepath.Join(imageDir, id+ext)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(b)) {
		return ChatImageReference{ID: id, Path: path, MediaType: strings.ToLower(mediaType), SizeBytes: len(b)}, true
	}
	tmp, err := os.CreateTemp(imageDir, ".image-*")
	if err != nil {
		return ChatImageReference{}, false
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err = tmp.Chmod(0600); err == nil {
		_, err = tmp.Write(b)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil || os.Rename(tmpPath, path) != nil {
		return ChatImageReference{}, false
	}
	return ChatImageReference{ID: id, Path: path, MediaType: strings.ToLower(mediaType), SizeBytes: len(b)}, true
}

func matchesImageSignature(mediaType string, b []byte) bool {
	switch mediaType {
	case "image/png":
		return len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	case "image/jpeg":
		return len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff
	case "image/gif":
		return len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a")
	default:
		return false
	}
}

// mapClaudeEvent translates one claude stream-json line into zero or
// more commandem ChatEvents. Pure, resilient, table-tested: an
// unrecognized or unparseable line yields nil (skip, never crash) —
// the same forgiving stance as the menubar stream parser.
// knownClaudeTypes are the stream-json top-level `type` values
// mapClaudeEvent recognizes. A line whose type is absent here is
// unrecognized -- a signal claude's output schema may have drifted (a
// CLI upgrade). pumpOutput surfaces that once per session so a silently-
// inert chat ("no deltas, no result, just spinning") is diagnosable
// instead of looking like a hang. Keep in sync with mapClaudeEvent's
// switch.
var knownClaudeTypes = map[string]bool{
	"keep_alive":       true, // transport heartbeat, not turn progress (2.1.333+)
	"system":           true,
	"stream_event":     true,
	"assistant":        true,
	"user":             true,
	"result":           true,
	"rate_limit_event": true,
	// claude 2.1.2xx added tool_progress: an incremental progress ping for a
	// long-running tool. We deliberately render nothing for it (the final
	// tool_result still arrives, so no chat content is lost) -- it is listed
	// here so it does NOT trip the drift alarm, whose "some chat updates may
	// be missing" wording wrongly implied a broken session (owner screenshot
	// 2026-09-06, after upgrading to claude 2.1.263).
	"tool_progress": true,
	// claude 2.1.281 added command_lifecycle: the fate of each queued stdin
	// message (queued/started/completed/cancelled/...). Informational; the
	// turn's own frames already carry the content, so it maps to nothing.
	"command_lifecycle": true,
	// control_response answers a control_request the proxy wrote (set_model,
	// chat_setmodel.go). Ours are consumed before the mapper; anything else
	// maps to nothing and is not schema drift.
	"control_response": true,
}

// claudeEventType returns a line's top-level `type`, or "" if the line
// isn't valid JSON. Cheap (decodes one field); used for drift detection
// alongside mapClaudeEvent.
func claudeEventType(raw []byte) string {
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return ""
	}
	return head.Type
}

// compactBoundaryNote renders the inline note for a compact_boundary event.
func compactBoundaryNote(pre, post int, trigger string) string {
	trig := ""
	switch trigger {
	case "auto", "":
		trig = ""
	default:
		trig = " (" + trigger + ")"
	}
	kt := func(n int) string {
		if n >= 1000 {
			return fmt.Sprintf("%.1fk", float64(n)/1000)
		}
		return fmt.Sprintf("%d", n)
	}
	switch {
	case pre > 0 && post > 0:
		return fmt.Sprintf("Conversation compacted%s: %s -> %s tokens.", trig, kt(pre), kt(post))
	case pre > 0:
		return fmt.Sprintf("Conversation compacted%s (was %s tokens).", trig, kt(pre))
	default:
		return "Conversation compacted to free context" + trig + "."
	}
}

// liveThinkingFilter drops the DUPLICATE reasoning a live claude turn puts on
// the wire. Extended thinking arrives twice: streamed as thinking_delta events
// while the model reasons, then again whole, as a "thinking" content block of
// the completed assistant message (which mapClaudeEvent emits so a RESUMED
// session, whose transcript holds only the blocks, can replay reasoning). On
// a live turn the app appended both to the same buffer, so the active
// thinking indicator showed the reasoning, then showed it again (owner,
// 2026-09-17: "repeats in the active thinking prompts"; introduced with the
// history replay of thinking, 492078c1). The block is dropped ONLY when deltas
// streamed for the current turn; a turn that streams no deltas (summarized
// thinking, older CLIs) keeps its block so nothing is lost. Replay never sees
// deltas and is unaffected. Pure; unit-tested.
type liveThinkingFilter struct{ streamed bool }

func (f *liveThinkingFilter) apply(events []ChatEvent) []ChatEvent {
	out := events[:0:0]
	for _, e := range events {
		switch {
		case e.Event == "thinking" && !e.thinkingBlock:
			f.streamed = true
		case e.Event == "thinking" && e.thinkingBlock && f.streamed:
			continue // already delivered token by token
		case e.Event == "message" || e.Event == "result" || e.Event == "error":
			f.streamed = false // next turn starts clean
		}
		out = append(out, e)
	}
	return out
}

func mapClaudeEvent(raw []byte, now time.Time) []ChatEvent {
	return mapClaudeEventForAccount(raw, now, "default")
}

// mapClaudeEventForAccount keeps the event mapper shared while routing quota
// evidence into the selected profile's cache. Claude exposes exact percentages
// only inside a process running as that account, so preserving the event here
// is what lets Home distinguish multiple subscriptions without a paid probe.
func mapClaudeEventForAccount(raw []byte, now time.Time, account string) []ChatEvent {
	ts := now.UTC().Format(time.RFC3339)
	var head struct {
		Type            string `json:"type"`
		Subtype         string `json:"subtype"`
		Session         string `json:"session_id"`
		ParentToolUseID string `json:"parent_tool_use_id"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil
	}
	// SIDECHAIN (claude's wire name for a background Task/Agent subagent's
	// own turn): an assistant/user message or a token-level delta that
	// belongs to a SUBAGENT's conversation carries a non-null
	// parent_tool_use_id sibling to "type" -- the exact SAME envelope shape
	// as a top-level coordinator turn otherwise, so it mapped identically
	// and rendered as an ordinary (owner request) bubble (owner report 2026-10-15:
	// subagent chatter like "Waiting for the notification" and "Good, still
	// intact. Committing now..." showed up as if the coordinator itself
	// said it; `git grep -i sidechain` found NO handling anywhere). The
	// coordinator's OWN Task tool_use/tool_result -- the dispatch and final
	// summary the user actually needs -- carry no parent_tool_use_id (they
	// belong to the coordinator's turn, not the sidechain), so dropping a
	// sidechain message here loses no information the transcript didn't
	// already surface. Scoped to the conversational event types; "system"/
	// "result"/"rate_limit_event" are per-process, not per-subagent, so
	// they are left alone.
	if head.ParentToolUseID != "" {
		switch head.Type {
		case "assistant", "user", "stream_event":
			return nil
		}
	}
	switch head.Type {
	case "system":
		// init carries the session id; surface it so the window can
		// label / later resume the conversation.
		if head.Subtype == "init" && head.Session != "" {
			// Also surface the slash commands init advertises (built-in +
			// project custom), so the window can offer the live set.
			var sc struct {
				SlashCommands []string `json:"slash_commands"`
				Model         string   `json:"model"`
			}
			_ = json.Unmarshal(raw, &sc)
			// init reports the CLI version; remember it so a reconnect
			// resume needs no `--version` probe of the binary.
			var ver struct {
				Version string `json:"claude_code_version"`
			}
			if json.Unmarshal(raw, &ver) == nil {
				rememberClaudeVersion(claudebin.Path(), ver.Version)
			}
			// Keep the MCP, tool, skill and plugin lists for a session-info
			// panel, and say so when an MCP server failed to connect.
			info := parseClaudeInit(raw)
			rememberClaudeInit(head.Session, info)
			return append([]ChatEvent{{Event: "session", Ts: ts, Session: head.Session,
				SlashCommands: sc.SlashCommands, Model: sc.Model}}, mcpFailureNotes(info, ts)...)
		}
		// compact_boundary: claude (auto-)compacted the conversation to free
		// context. Surface it as an inline system note so the user SEES it
		// happen (it's otherwise invisible) -- the parity gap vs the TUI's
		// compaction marker.
		if head.Subtype == "compact_boundary" {
			var cb struct {
				CompactMetadata struct {
					PreTokens  int    `json:"pre_tokens"`
					PostTokens int    `json:"post_tokens"`
					Trigger    string `json:"trigger"`
				} `json:"compact_metadata"`
			}
			_ = json.Unmarshal(raw, &cb)
			m := cb.CompactMetadata
			// ContinuityReason: claude compacted this session server-side, a
			// confirmed discontinuity class (mission m-b78d462e task 2) --
			// this event mapper is shared by the interactive chat proxy AND
			// the headless RunTurn parser (agents.go's parseAgentRunDetail),
			// so an unattended autopilot/runner turn sees it too.
			return []ChatEvent{{Event: "message", Role: "system", Ts: ts,
				Text:             compactBoundaryNote(m.PreTokens, m.PostTokens, m.Trigger),
				PostTokens:       m.PostTokens,
				ContinuityReason: ContinuityCompaction}}
		}
		// task_progress: a running sub-agent (Task/Agent tool) reports its
		// latest step. Without this the Agent row sat at "..." for the whole
		// run (owner report 2026-12-09, ~50 min). Keyed by the Agent
		// tool_use_id so the window can show it on that row.
		if head.Subtype == "task_progress" {
			return mapTaskProgress(raw, ts)
		}
		// api_retry, hook_started and hook_response show as one compact line
		// (chat_system_events.go); anything else stays dropped but is counted.
		if evs := mapSystemNote(head.Subtype, raw, ts); evs != nil {
			return evs
		}
		noteDroppedSystemSubtype(head.Subtype)
		return nil

	case "stream_event":
		// Token-level deltas (only with --include-partial-messages).
		// These are the documented Anthropic Messages streaming shapes
		// the claude CLI passes through verbatim - the same envelope
		// the text_delta path already consumed. We forward BOTH
		// text_delta (the answer) and thinking_delta (extended-thinking
		// reasoning) so the window shows live progress instead of a
		// frozen "thinking..." while a reasoning-heavy model works. Same
		// caveat as the hook contract: this is a documented surface,
		// not claude internals, but re-verify the delta shapes on a
		// claude upgrade. Unknown delta types degrade to no-ops.
		var se struct {
			Event struct {
				Type  string `json:"type"`
				Delta struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Thinking string `json:"thinking"`
				} `json:"delta"`
			} `json:"event"`
		}
		if err := json.Unmarshal(raw, &se); err != nil {
			return nil
		}
		if se.Event.Type != "content_block_delta" {
			return nil
		}
		switch se.Event.Delta.Type {
		case "text_delta":
			if se.Event.Delta.Text != "" {
				return []ChatEvent{{Event: "delta", Ts: ts, Text: se.Event.Delta.Text}}
			}
		case "thinking_delta":
			if se.Event.Delta.Thinking != "" {
				return []ChatEvent{{Event: "thinking", Ts: ts, Text: se.Event.Delta.Thinking}}
			}
		}
		return nil

	case "assistant", "user":
		// A completed turn. Content is polymorphic: a plain string
		// (common for user turns in the persisted transcript) OR an
		// array of typed blocks (text / tool_use / tool_result).
		// Emit assembled text as `message`, each tool_use as `tool`
		// (with id + input preview), each tool_result as `tool_result`
		// (capped text + is_error), correlated by tool id.
		var m struct {
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil
		}
		role := m.Message.Role
		if role == "" {
			role = head.Type
		}
		var out []ChatEvent
		var b strings.Builder

		var str string
		if json.Unmarshal(m.Message.Content, &str) == nil {
			b.WriteString(str) // string content -> plain message
		} else {
			var blocks []struct {
				Type      string          `json:"type"`
				Text      string          `json:"text"`
				Thinking  string          `json:"thinking"`
				Name      string          `json:"name"`
				ID        string          `json:"id"`
				Input     json.RawMessage `json:"input"`
				ToolUseID string          `json:"tool_use_id"`
				Content   json.RawMessage `json:"content"`
				IsError   bool            `json:"is_error"`
			}
			_ = json.Unmarshal(m.Message.Content, &blocks) // malformed content degrades gracefully to empty blocks
			for _, c := range blocks {
				switch c.Type {
				case "text":
					b.WriteString(c.Text)
				case "thinking":
					// Extended-thinking blocks persist in the transcript, so a
					// resumed session replays them too -- the reasoning is part
					// of the conversation record, not stream-only ephemera
					// (owner: owner decision). Capped like tool results; the
					// full text lives in the session file.
					if c.Thinking != "" {
						capped, _ := capText(c.Thinking)
						out = append(out, ChatEvent{Event: "thinking", Ts: ts, Text: capped, thinkingBlock: true})
					}
				case "tool_use":
					if c.Name == "ExitPlanMode" {
						// Plan mode finished: surface the plan for an
						// approval card (Approve & proceed / keep planning)
						// rather than a generic tool row. The full plan
						// markdown is in input.plan. Verified empirically:
						// headless `--permission-mode plan` ends a turn with
						// an ExitPlanMode tool_use carrying the plan.
						var pin struct {
							Plan string `json:"plan"`
						}
						_ = json.Unmarshal(c.Input, &pin)
						// Audit #14: an uncapped plan laid out in one pass
						// Swift-side (the plan card). Same budget as tool
						// results; the full plan lives in the session file.
						capped, _ := capText(pin.Plan)
						out = append(out, ChatEvent{Event: "plan", Ts: ts, Text: capped})
					} else if c.Name != "" {
						out = append(out, ChatEvent{
							Event: "tool", Ts: ts, Tool: c.Name,
							ToolID:    c.ID,
							ToolInput: previewToolInput(c.Name, c.Input),
							FilePath:  toolFilePath(c.Name, c.Input),
						})
					}
				case "tool_result":
					txt, images := flattenToolResult(c.Content)
					txt, truncated := capText(txt)
					if truncated {
						txt += "\n... (preview truncated; complete output remains in the local provider transcript)"
					}
					fk := ""
					if c.IsError {
						fk = classifyToolFailure(txt, nil)
					}
					out = append(out, ChatEvent{
						Event: "tool_result", Ts: ts,
						ToolID: c.ToolUseID, ToolError: c.IsError, FailureKind: fk, Text: txt, Images: images,
					})
					// A --disallowedTools denial lands here as an opaque claude
					// error with no why and no next step (the gate tiers get
					// Allow/Deny UI; pre-emptive denials got nothing). Classify
					// it and answer inline.
					if c.IsError {
						if note := explainDenial(txt); note != "" {
							out = append(out, ChatEvent{Event: "message", Ts: ts,
								Role: "system", Text: note})
						}
					}
				}
			}
		}
		if txt := strings.TrimSpace(b.String()); txt != "" {
			out = append(out, ChatEvent{Event: "message", Ts: ts, Role: role, Text: txt})
		}
		return out

	case "result":
		var r struct {
			TotalCostUSD float64  `json:"total_cost_usd"`
			IsError      bool     `json:"is_error"`
			Subtype      string   `json:"subtype"`
			Result       string   `json:"result"`
			StopReason   string   `json:"stop_reason"` // "end_turn" | "refusal" | ...
			Errors       []string `json:"errors"`      // e.g. ["No conversation found with session ID: ..."]
			Usage        struct {
				Input       int `json:"input_tokens"`
				Output      int `json:"output_tokens"`
				CacheRead   int `json:"cache_read_input_tokens"`
				CacheCreate int `json:"cache_creation_input_tokens"`
			} `json:"usage"`
			ModelUsage map[string]struct {
				ContextWindow int `json:"contextWindow"`
			} `json:"modelUsage"`
			PermissionDenials []struct {
				ToolName  string          `json:"tool_name"`
				ToolInput json.RawMessage `json:"tool_input"`
			} `json:"permission_denials"`
		}
		_ = json.Unmarshal(raw, &r) // partial decode; zero values are safe defaults
		// One line per turn naming what claude blocked. It precedes the
		// result/error event so the turn terminator stays last.
		var denialNote []ChatEvent
		if note := permissionDenialsNote(r.PermissionDenials); note != "" {
			denialNote = []ChatEvent{{Event: "message", Role: "system", Ts: ts, Text: note}}
		}
		if r.IsError {
			// Prefer claude's own diagnostic. On a failed --resume the
			// `result` field is empty and the real reason lives in
			// `errors`; without this the user saw only a generic
			// "reported an error result" with no cause.
			msg := r.Result
			if msg == "" && len(r.Errors) > 0 {
				msg = strings.Join(r.Errors, "; ")
			}
			if msg == "" {
				msg = "claude reported an error result"
			}
			if r.Subtype != "" {
				// Suffix, not prefix: the classifiers match the message start.
				msg += " (" + r.Subtype + ")"
			}
			return append(denialNote, ChatEvent{Event: "error", Ts: ts, Message: msg})
		}
		// Prompt size = the whole context sent this turn (fresh input +
		// cached prefix). contextWindow is the model's max; together they
		// drive the chat's context-fullness meter.
		promptTokens := r.Usage.Input + r.Usage.CacheRead + r.Usage.CacheCreate
		ctxWindow := 0
		for _, mu := range r.ModelUsage {
			if mu.ContextWindow > ctxWindow {
				ctxWindow = mu.ContextWindow
			}
		}
		return append(denialNote, ChatEvent{
			Event: "result", Ts: ts, CostUSD: r.TotalCostUSD, Session: head.Session,
			PromptTokens: promptTokens, OutputTokens: r.Usage.Output, ContextWindow: ctxWindow,
			// "refusal" is claude's stop_reason for a safety-flagged/declined
			// turn (external contract, pinned here; re-verify on upgrade).
			Flagged: r.StopReason == claudeStopRefusal, StopReason: r.StopReason,
		})

	case "tool_progress":
		// Incremental progress for an in-flight tool (claude 2.1.2xx+). Not
		// rendered: the transcript shows the tool row on tool_use and its output
		// on tool_result, so a progress ping adds churn without content. If live
		// progress is ever wanted, CAPTURE a real event first and map its fields
		// -- do not guess the payload shape.
		return nil

	case "rate_limit_event":
		// The only live headroom signal Anthropic exposes through the
		// CLI. resetsAt is unix seconds; surface it as RFC3339 so the
		// renderer shows it in the user's local time.
		var rl struct {
			Info struct {
				Status         string `json:"status"`
				ResetsAt       int64  `json:"resetsAt"`
				RateLimitType  string `json:"rateLimitType"`
				IsUsingOverage bool   `json:"isUsingOverage"`
				// unifiedWindows carries the REAL per-window subscription
				// utilization (0..1). Added by claude at some point before
				// 2.1.263 and re-probed 2026-09-08: the long-standing
				// "real usage is statusLine-only" finding is now OBSOLETE --
				// headless stream-json exposes it, which matters because
				// commandem drives claude headlessly and the statusLine only
				// fires in an interactive terminal (the harvest had gone ten
				// days stale for exactly that reason).
				UnifiedWindows map[string]UnifiedWindowWire `json:"unifiedWindows"`
			} `json:"rate_limit_info"`
		}
		if json.Unmarshal(raw, &rl) != nil || rl.Info.Status == "" {
			return nil
		}
		resets := ""
		if rl.Info.ResetsAt > 0 {
			resets = time.Unix(rl.Info.ResetsAt, 0).UTC().Format(time.RFC3339)
		}
		// Persist real usage on every turn, so the Usage view / composer ring
		// stay fresh from ordinary chat instead of depending on the user
		// opening an interactive claude. Best-effort: a write failure must
		// never break a turn.
		if len(rl.Info.UnifiedWindows) > 0 && account != "history-replay" {
			// A window without a utilization is dropped, not stored as 0%
			// (ParseUnifiedWindows), and the same payload feeds the
			// account-bound window-shape evidence (windowshape.go).
			w, malformed := ParseUnifiedWindows(rl.Info.UnifiedWindows)
			PersistRealUsageForAccount(w, account)
			ObserveClaudeWindows(account, w, malformed, time.Now())
		}
		return []ChatEvent{{
			Event: "ratelimit", Ts: ts,
			RateStatus: rl.Info.Status, RateType: rl.Info.RateLimitType,
			ResetsAt: resets, Overage: rl.Info.IsUsingOverage,
		}}
	}
	return nil
}

// Chat runs the proxy until ctx is cancelled or claude exits. It reads
// commandem user-turn lines ({"text":"..."}) from `in`, forwards each as
// a claude stream-json user message, and writes ChatEvent JSON lines to
// `out`. It holds the single-flight quota lock for the whole session —
// a live chat draws the user's Claude quota exactly like any agent, so
// it must not run concurrently with `ask`/`approve` or another chat.
// resolveChatArm decides the two gate-arming booleans for an interactive chat
// spawn. The env var (seeded by support.ApplyEnv at app startup, or set
// per-invocation) WINS; the on-disk pref is the FALLBACK consulted only when
// the env is unset -- so a Settings toggle takes effect on the next chat spawn
// without a full app relaunch. Pure for testability.
func resolveChatArm(powerEnv, overrideEnv string, prefs support.Preferences) (powerMode, allowOverride bool) {
	powerMode = powerEnv == "1" || prefs.PowerMode
	allowOverride = overrideEnv == "1" || prefs.ChatAllowOverride
	return
}

// resumeCandidateDirs is the set of directories a resume for workingDir is
// allowed to belong to: the project's own dir, plus every registered
// workbench worktree of that project (`commandem workbench new` registers
// each as its own project with its OWN working_dir, but a session recorded
// against the base project while viewing a merged/cross-workbench history
// should still resolve as owned, not foreign -- the cross-project resume
// guard's edge case). workingDir itself may already BE a workbench dir
// (the `--workbench` flag routes opts.WorkingDir there before Chat ever
// sees it); `git worktree list` still reports every worktree of that repo
// from any one of them, so this is correct either way. Best-effort: a repo
// workingDir isn't inside git (a non-coding "blank"/"documents" starter) or
// any other `git worktree list` failure just means no extra candidates --
// never an error, since the ownership check already has workingDir itself.
func resumeCandidateDirs(workingDir string) []string {
	dirs := []string{workingDir}
	// Dirs intentionally returns agent/* lanes only, so a pick made in the
	// primary checkout needs its own candidate when chat starts in a workbench.
	if primary, err := workbench.PrimaryDir(workingDir); err == nil {
		dirs = append(dirs, primary)
	}
	if more, err := workbench.Dirs(workingDir); err == nil {
		dirs = append(dirs, more...)
	}
	return dirs
}

// verifyResumeOwnership is the cross-project resume guard (2026-10-13): claude's
// own --resume looks a session id up GLOBALLY across every project's
// transcripts, not scoped to the cwd it is launched in, so an unverified
// explicit pick can silently load a FOREIGN project's conversation instead
// of being rejected. It runs once, at the point opts.ResumeID is finalized
// -- before the FIRST spawn attempt -- so every retry/reconnect that reuses
// the already-resolved opts.ResumeID (never a fresh external id) inherits
// the same verdict without re-checking.
//
// On OwnershipForeign it clears opts.ResumeID (refusing the resume) and
// returns a user-facing notice plus the cleared id (for a caller to persist
// an oversize-style redirect-away marker, mirroring the existing oversize
// skip's bookkeeping). On Allowed/Unknown/Missing it returns ("", "") and
// leaves opts.ResumeID untouched -- Missing already degrades via the
// existing "No conversation found" peek-reject + resumeFellBack path
// (its own, differently-worded notice), so this guard does not duplicate
// that handling.
func verifyResumeOwnership(opts *ChatOpts) (note string, clearedID string) {
	if opts.ResumeID == "" {
		return "", ""
	}
	ownership, ownerDir := claude.CheckOwnership(opts.AgentHome, resumeCandidateDirs(opts.WorkingDir), opts.ResumeID)
	id := opts.ResumeID
	short := id[:min(8, len(id))]
	foundNote := "none"
	if ownerDir != "" {
		foundNote = "found"
	}
	if ownership != claude.OwnershipForeign {
		log.Debugf("RESUME-SOURCE project=%s provider=claude session=%s ownership=%s owner-dir=%s",
			opts.Project, short, ownership, foundNote)
		return "", ""
	}
	log.Warnf("RESUME-SOURCE project=%s provider=claude session=%s ownership=%s owner-dir=%s refused",
		opts.Project, short, ownership, foundNote)
	opts.ResumeID = ""
	note = fmt.Sprintf(
		"The saved session for this chat belonged to a different project, so I "+
			"started a new chat instead of loading someone else's conversation "+
			"(session %s). If this keeps happening, use History to pick %s's own "+
			"session explicitly.", short, opts.Project)
	return note, id
}

// spawnClaudeAttempt starts one claude subprocess for a Chat() session,
// peeking its first stdout line when resuming so a dead --resume target
// ("No conversation found with session ID", e.g. the user's live Claude Code
// session, or a session this very spawn is about to replace) degrades to a
// fresh session instead of surfacing as a startup crash. Factored out of
// Chat()'s body so the SAME spawn logic (resume-peek, fresh-session
// fallback, tiering, the safety floor) serves both the session's initial
// spawn and a later reconnect respawn after a Transient failure (see the
// retry loop in Chat()) -- one spawn path, used twice, rather than a second
// one that could drift from the first's hard-won edge cases.
//
// *resumeID is read AND, on a failed-resume fallback, cleared to "" so the
// caller's own copy reflects what was actually resumed (exactly as the
// inline loop this replaced did to opts.ResumeID).
func spawnClaudeAttempt(ctx context.Context, opts ChatOpts, resumeID *string, stderr *strings.Builder, claudeBin string, eff policy.Effective, settingsJSON string, allowElevated, allowOverride bool, tlog func(string)) (cmd *exec.Cmd, stdin io.WriteCloser, stdoutReader io.Reader, resumeFellBack bool, err error) {
	if err := eff.ReadError(); err != nil {
		return nil, nil, nil, false, err
	}
	writableRoots, confined := sandbox.ApprovedSpawnRoots(ctx)
	if confined && (!opts.InteractiveApproval || opts.Unattended || settingsJSON == "") {
		return nil, nil, nil, false, errors.New("chat: Claude write confinement requires a watched approval hook")
	}
	profile, launcherConfined := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
	if launcherConfined && !confined && !profile.lifted {
		writableRoots, confined = profile.roots, true
	} else {
		launcherConfined = false
	}
	for peekAttempt := 0; ; peekAttempt++ {
		tierEnv, tierCommand, tierErr := TierSpawn(opts.WorkingDir, opts.Model)
		if tierErr != nil {
			return nil, nil, nil, false, tierErr
		}
		argv := chatArgsFor(eff, opts.Mode, *resumeID, opts.Fork, opts.Model, opts.Effort, settingsJSON, allowElevated, allowOverride, opts.Autonomy, ctx.Value(claudeReconnectKey{}) != nil)
		if opts.Incognito {
			argv = append(argv, "--no-session-persistence")
		}
		argv = append(argv, personaArgs(opts.Persona)...)
		extraArgs, _ := claudeSessionExtras(opts)
		argv = append(argv, extraArgs...)
		argv, hookErr := watermarkChatArgs(opts, TierHookArgs(argv, tierCommand))
		if hookErr != nil {
			return nil, nil, nil, false, hookErr
		}
		name := claudeBin
		if confined {
			protected, protectedRequested := protectedFiles(ctx)
			if protectedRequested && len(protected) == 0 {
				return nil, nil, nil, false, errors.New("chat: Claude write confinement requires canonical protected file paths")
			}
			var files []string
			if launcherConfined {
				files = profile.files
				protected = append(protected, profile.protected...)
			}
			var wrapErr error
			var reads []string
			if launcherConfined {
				reads = profile.readDenials
			}
			loopbackOnly := launcherConfined && profile.proxyAddr != ""
			var entries, patterns, allows []string
			if launcherConfined {
				entries, patterns, allows = profile.entries, profile.patterns, profile.allows
			}
			// The approval hook runs inside the sandbox and must reach this
			// chat's own gate socket; nothing else is opened.
			var sockets []string
			if loopbackOnly {
				for _, m := range gateSockPattern.FindAllStringSubmatch(settingsJSON, -1) {
					if real, err := filepath.EvalSymlinks(m[1]); err == nil {
						sockets = append(sockets, real)
					}
				}
			}
			name, argv, wrapErr = sandbox.WrapWithApprovedSockets(name, argv, nil, writableRoots, files, protected, entries, patterns, sockets, allows, loopbackOnly, reads...)
			if wrapErr != nil {
				return nil, nil, nil, false, fmt.Errorf("chat: Claude write confinement: %w", wrapErr)
			}
		}
		c := exec.CommandContext(ctx, name, argv...)
		c.Dir = opts.WorkingDir
		c.Env = append(claudebin.CleanEnvAt(opts.AgentHome), tierEnv...) // strip nested-session markers and select account
		if launcherConfined {
			c.Env = withEnvVar(c.Env, "TMPDIR", profile.temp)
			// zsh writes here-document temp files under TMPPREFIX (default
			// /tmp/zsh), ignoring TMPDIR, so heredocs failed with EPERM in a
			// confined chat (Mission m-f3cedb8a).
			c.Env = withEnvVar(c.Env, "TMPPREFIX", claudeChatTmpPrefix(profile.temp))
			if profile.proxyAddr != "" {
				px := "http://commandem:" + profile.proxyCred + "@" + profile.proxyAddr
				for _, key := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
					c.Env = withEnvVar(c.Env, key, px)
				}
				c.Env = withEnvVar(c.Env, "NO_PROXY", "")
				c.Env = withEnvVar(c.Env, "no_proxy", "")
			}
			if profile.goCache != "" {
				c.Env = withEnvVar(c.Env, "GOCACHE", profile.goCache)
				c.Env = withEnvVar(c.Env, "GOMODCACHE", profile.goModCache)
			}
		}
		applyRunID(c, ctx)  // privacy of this chat reaches tool calls it makes
		reapProcessGroup(c) // group-reap claude + MCP grandchildren on teardown
		stderr.Reset()
		c.Stderr = stderr
		if opts.PrivacyAuthorization != nil {
			check := opts
			check.privacyOverridePhase = "startup"
			check.privacyOverrideMessageIDs = nil
			if err := privacyPreflight(check, "claude", "", true, privacyRecoveryStartup); err != nil {
				return nil, nil, nil, false, err
			}
		}
		si, serr := c.StdinPipe()
		if serr != nil {
			return nil, nil, nil, false, fmt.Errorf("chat: stdin pipe: %w", serr)
		}
		so, oerr := c.StdoutPipe()
		if oerr != nil {
			si.Close()
			return nil, nil, nil, false, fmt.Errorf("chat: stdout pipe: %w", oerr)
		}
		prepareProviderChild(ctx, c, "claude", opts.Unattended)
		if serr := startReapedProcess(ctx, c); serr != nil {
			si.Close()
			so.Close()
			return nil, nil, nil, false, fmt.Errorf("chat: start claude: %w", serr)
		}
		if tlog != nil {
			tlog("claude spawned")
		}

		// Peek the first stdout line ONLY when resuming, with a deadline:
		// a failed --resume reports "No conversation found" here at
		// startup, ahead of any stdin; a healthy resume stays silent until
		// it gets the first turn, so the deadline (not a line) is the
		// normal exit and we proceed with an empty firstLine. A fresh
		// session is skipped entirely -- it is silent until stdin, so there
		// is nothing to peek and block-reading it would deadlock. The same
		// goroutine does the peek and then hands `br` to the pump, so there
		// is no concurrent-reader race on the deadline path.
		br := bufio.NewReaderSize(so, 64*1024)
		firstLine := ""
		// Peek ONLY when we can BOUND the read. block-reading a healthy
		// resume here would deadlock (the bug ea35b4c fixed), so the
		// ReadString must run only after a read deadline is actually
		// armed. If the stdout pipe isn't an *os.File (so no deadline) or
		// SetReadDeadline errors (e.g. the fd isn't registered with the
		// poller), skip the peek entirely -- a bad resume then degrades to
		// surfacing its error via the pump, never a hang. Doing the peek
		// unconditionally on a nil/failed deadline was a latent re-entry
		// of that same deadlock.
		if *resumeID != "" {
			if sf, ok := so.(*os.File); ok &&
				sf.SetReadDeadline(time.Now().Add(resumePeekTimeout)) == nil {
				firstLine, _ = br.ReadString('\n')  // deadline -> ("", err); buffered bytes preserved
				_ = sf.SetReadDeadline(time.Time{}) // clear: the pump needs blocking reads
			}
		}
		if *resumeID != "" && peekAttempt == 0 && strings.Contains(firstLine, "No conversation found") {
			log.Debugf("chat: resume %s not loadable (%s); restarting fresh",
				*resumeID, strings.TrimSpace(firstLine))
			_ = c.Process.Kill()
			_ = c.Wait()
			si.Close()
			*resumeID = ""
			resumeFellBack = true
			continue
		}
		// Hand the pump the full stream: the peeked first line plus
		// whatever br already buffered after it.
		return c, si, io.MultiReader(strings.NewReader(firstLine), br), resumeFellBack, nil
	}
}

func Chat(ctx context.Context, opts ChatOpts, in io.Reader, out io.Writer) error {
	return chat(ctx, opts, in, out, nil)
}

// ChatWithOwnedInput consumes a request-local reader whose Close unblocks
// Read. It drains input classification before returning to the caller.
func ChatWithOwnedInput(ctx context.Context, opts ChatOpts, in io.ReadCloser, out io.Writer) error {
	closeInput := sync.OnceFunc(func() { _ = in.Close() })
	defer closeInput()
	return chat(ctx, opts, in, out, closeInput)
}

func chat(ctx context.Context, opts ChatOpts, in io.Reader, out io.Writer, closeInput func()) (retErr error) {
	ctx = WithPrivacy(ctx, ChatPrivacy(opts)) // exported to every provider child (applyRunID)
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("claude")
	if maintenanceErr != nil {
		return maintenanceErr
	}
	defer releaseMaintenance()

	opts, out = preparePrivacyOverrideOutput(opts, out)
	// Optional phase timing for chat-resume perf diagnosis. Enabled
	// with COMMANDEM_CHAT_TIMING=1; writes one line per phase boundary
	// to stderr with cumulative ms since Chat() entry. Cheap when
	// disabled (a single env lookup at start).
	timing := os.Getenv("COMMANDEM_CHAT_TIMING") == "1"
	chatStart := time.Now()
	tlog := func(phase string) {
		if !timing {
			return
		}
		fmt.Fprintf(os.Stderr,
			"polaris-chat-timing: %6dms  %s\n",
			time.Since(chatStart).Milliseconds(), phase)
	}
	tlog("entered Chat")
	if err := privacyPreflight(opts, "claude", "", true, privacyRecoveryStartup); err != nil {
		// No provider or stdin owner exists yet, so publish the refusal directly
		// without inventing the later hello/ready handshake.
		if json.NewEncoder(out).Encode(privacyRecoveryChatEvent(ChatEvent{Event: "error", Ts: nowRFC()}, err, "startup")) == nil {
			return &emittedPrivacyChatError{cause: err}
		}
		return err
	}
	if opts.Incognito && (opts.ResumeID != "" || opts.Fork) {
		return errors.New("incognito chat must start fresh; resume and fork would load or retain prior conversation state")
	}
	if opts.Incognito {
		privateSession, err := incognito.Begin("claude")
		if err != nil {
			return err
		}
		opts.incognitoRoot = privateSession.Root()
		defer func() {
			purgeErr := privateSession.EndAndPurge()
			decision, rule := "purged", "verified End and Purge removed the ephemeral artifact inventory"
			retention := opts.PrivacyMode
			if retention == "" {
				retention = "incognito"
			}
			if purgeErr != nil {
				decision, rule = "purge_failed", "End and Purge could not verify artifact deletion"
				retErr = errors.Join(retErr, fmt.Errorf("incognito End & Purge: %w", purgeErr))
			}
			if err := privacyreceipt.Append(privacyreceipt.Receipt{
				TriggerKind: "incognito_end", Project: opts.Project, Provider: "claude", Account: opts.Account,
				Posture: "not_re_evaluated", Retention: retention,
				Decision: decision, Rule: rule,
			}); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("incognito purge receipt: %w", err))
			}
		}()
	}

	claudeBin := claudebin.Path()
	if claudeBin == "" {
		return errors.New(claudebin.NotFoundMsg)
	}
	if opts.Mode == "" {
		opts.Mode = "default"
	}
	if opts.approvalConversation == "" {
		opts.approvalConversation = approvalConversation()
	}
	// Load the agent store once: it drives @latest resolution (below),
	// the WaitingInput sidebar flag, and recording this session as the
	// next @latest target (after Wait). Non-fatal if unavailable -- but a
	// PARSE failure has a user-visible symptom (@latest silently resolves
	// to nothing, so chat opens a fresh session instead of resuming the
	// last one), so warn rather than drop the error entirely.
	var agentStore *Store
	defer func() {
		if agentStore != nil {
			_ = agentStore.SetChatWaitingInput(opts.Project, "claude", false, opts.approvalConversation)
		}
	}()
	if !opts.Incognito {
		var storeErr error
		agentStore, storeErr = LoadStore()
		if storeErr != nil {
			log.Warnf("chat: agent store unavailable (@latest resume disabled): %v", storeErr)
		}
	}

	// "@latest" resolution, in priority order:
	//  1. The chat session Commandem itself last ran for this project
	//     (recorded in agents.json) -- preferred because it is one commandem
	//     owns, so it is not the user's actively-held interactive session.
	//  2. Otherwise the NEWEST session on disk (claude.Sessions is sorted
	//     newest-first). This is the fix for projects you use claude in
	//     DIRECTLY (Claude Code / a terminal): commandem never ran a chat
	//     there, so step 1 finds nothing and @latest used to resolve to a
	//     fresh session every time -- never your actual last conversation.
	//
	// Resuming the newest on-disk file was historically avoided because it is
	// often the user's LIVE interactive session, which claude rejects with
	// "No conversation found with session ID". That is now SAFE to attempt:
	// the resume-peek retry below catches that exact rejection and degrades
	// cleanly to a fresh session (it no longer crashes or loops). So we get
	// your real last chat when it is resumable, and a fresh session when it
	// is live -- the same end state as before, never worse.
	//
	// (Explicit session picks arrive as a concrete id and skip this branch.)
	// skippedPickNote records WHY a picked session was not resumed (it belongs
	// to another project), emitted as a system message once the stream is up.
	var skippedPickNote string
	// carry is the account-switch carry-over decision for this chat start; its
	// one notice replaces the re-seed ledger and fresh-seed notices.
	var carry carryPlan
	// oversizeRedirectFrom is the PICKED session id refused for belonging to
	// another project; once the fresh session's id is known it is recorded as
	// that pick's redirect (Store.SetOversizeRedirect).
	var oversizeRedirectFrom string
	if opts.ResumeID == ResumeLatest {
		opts.ResumeID = ""
		// Which conversation does @latest mean? Two honest answers, and the
		// right one depends on how you work (pref chat_resume_pick):
		//
		//   "commandem" (default) -- the session commandem itself last ran.
		//       Predictable, and it never reattaches to a chat you were
		//       holding elsewhere.
		//   "recent" -- the newest session on disk whoever wrote it, so the
		//       app continues where you actually left off. For a project used
		//       mostly in an IDE or terminal, commandem's own record is stale
		//       and step 1 resumes a conversation from days ago.
		//
		// "recent" simply skips step 1; step 2 already walks sessions
		// newest-first and still refuses ones being written right now.
		preferRecentSession := resumePickPrefersRecent()
		if agentStore != nil && !preferRecentSession {
			storeProject := opts.Project
			if opts.Account != "" && opts.Account != "default" {
				storeProject += "#claude-account:" + opts.Account
			}
			if id, ok := agentStore.LastChatSession(storeProject); ok {
				_, exists := claude.SessionPathAt(opts.AgentHome, opts.WorkingDir, id)
				// Always resume the recorded last chat. No byte-size gate: see
				// the note at the top of this file's resume constants.
				if exists {
					opts.ResumeID = id
				}
			}
		}
		if opts.ResumeID == "" {
			if sessions, serr := claude.SessionsAt(opts.AgentHome, opts.WorkingDir); serr == nil {
				// No size gate (see the resume note above): the newest session
				// that is not someone else's live conversation.
				opts.ResumeID = pickResumable(sessions)
			}
		}
	} else if opts.ResumeID != "" {
		// EXPLICIT pick: always honored (subject to the ownership guard
		// below). No size ceiling and no redirect to a fresh continuation.
		picked := opts.ResumeID
		// A pick refused as foreign was recorded as redirecting to the fresh
		// session that replaced it; follow that so the notice does not repeat
		// on every spawn. Redirects recorded by the removed size gate are
		// stale and ignored: a pick that belongs here always resumes itself.
		if agentStore != nil {
			probe := opts
			if note, _ := verifyResumeOwnership(&probe); note != "" {
				if to, ok := agentStore.OversizeRedirect(ChatSessionStoreKey(opts.Project, "claude", opts.Account), picked); ok {
					if _, exists := claude.SessionPathAt(opts.AgentHome, opts.WorkingDir, to); exists {
						opts.ResumeID = to
						tlog("followed foreign-pick redirect")
					}
				}
			}
		}
		// OWNERSHIP GUARD (2026-10-13 cross-project resume incident): verify the resolved
		// pick actually belongs to this project before it ever reaches
		// chatArgs' --resume.
		if note, clearedID := verifyResumeOwnership(&opts); note != "" {
			oversizeRedirectFrom = picked
			skippedPickNote = note
			tlog("refused foreign resume " + clearedID[:min(8, len(clearedID))])
		}
		// ACCOUNT SWITCH CARRY-OVER: a pick the active account cannot see but a
		// sibling account holds is copied and forked (or resumed from its
		// summary), never dropped silently (see planAccountResume).
		if opts.ResumeID != "" && skippedPickNote == "" {
			if profiles, perr := agentaccount.StorageProfiles("claude"); perr == nil {
				carry = planAccountResume(&opts, profiles, loadCarryConfig())
				if carry.Handled {
					tlog("account-switch carry-over")
				}
			}
		}
	}
	tlog("resolved @latest")
	// The owner's explicit (owner request): a persona
	// cannot replace a resumed Claude session's system prompt, so the clean
	// route is a NEW session (history is not carried over).
	if opts.PersonaNewConversation && opts.Persona != nil && opts.ResumeID != "" {
		opts.ResumeID = ""
	}
	enc := json.NewEncoder(out)
	// emit is now called from >1 goroutine (the stdout pump AND the
	// stdin classifier, which emits `queued`). Serialize so two
	// ChatEvents never interleave on the wire.
	var emitMu sync.Mutex
	emit := func(e ChatEvent) {
		e = classifyChatError("claude", e, nil)
		emitMu.Lock()
		_ = enc.Encode(e)
		emitMu.Unlock()
	} // write failure means consumer gone; session ends naturally
	// Refused egress hosts become one chat line each (sandbox review
	// 2026-12-09, finding 5); denials before this point were buffered.
	if sb, ok := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox); ok && sb.netDenied != nil {
		sb.netDenied.attach(func(text string) { emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text}) })
	}

	// Single-flight: a live chat is a quota draw like any agent run. But a
	// SESSION SWITCH within one project races: the menubar stop()s the old proxy
	// then immediately start()s a new one for a different session, and the old
	// proxy hasn't released the per-project lock yet -- so the new one would
	// wrongly report "an agent is already running for <this project>" on a plain
	// session switch. Retry briefly on a SAME-PROJECT (per-project, not global)
	// busy: the prior proxy exits within ~1s of SIGTERM and the lock frees (its
	// now-dead pid is pruned on the next Acquire). A global-cap busy (a genuinely
	// different project) is surfaced immediately -- that's a real concurrent run.
	var release func()
	var lerr error
	for attempt := 0; ; attempt++ {
		release, lerr = Acquire(opts.WorkingDir, opts.Project, "chat")
		if lerr == nil {
			break
		}
		var busy *ErrBusy
		if attempt >= 12 || !errors.As(lerr, &busy) || busy.Global {
			break // not a same-project handoff (or gave it ~1.8s); surface it
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
	if lerr != nil {
		emit(ChatEvent{Event: "error", Ts: time.Now().UTC().Format(time.RFC3339),
			Message: lerr.Error()})
		return lerr
	}
	defer release()
	tlog("acquired single-flight lock")

	// Interactive per-tool approval: honored in "default" AND "acceptEdits"
	// mode (owner decision 2026-07-27: a human at an acceptEdits chat is
	// PRESENT -- auto-accepting edits is not consent to unattended-class
	// treatment for gated commands; the old default-only condition made
	// plan approval, which flips to acceptEdits, silently demote the
	// session to the gateless wall with unattended-flavored denials).
	// plan/bypassPermissions keep their explicit non-interactive intent.
	// If the gate cannot be created for a requested interactive-approval
	// chat we FAIL CLOSED (failClosedNoGate): refuse to start rather than run
	// with provider permissions and no live callback. The Guarded/GuardedWeb
	// branch demotes to the full static wall instead, with a visible notice.
	var gate *permGate
	settingsJSON := ""
	// allowElevated is honored ONLY inside the successful-gate branch below,
	// so a dropped denylist entry always has a live gate to catch it. If the
	// gate can't come up (any reason), it stays false and the full floor
	// applies -- fail-safe.
	// FLEET POLICY: one read per session. Lifts are disclosed on STDERR at
	// every spawn (the doctrine invariant) -- deliberately NOT a transcript
	// banner: per-switch transcript spam was a recorded complaint, and stderr
	// + `policy ls` keep the lift visible without it.
	eff := policyEffectiveFor(opts.WorkingDir)
	if err := eff.ReadError(); err != nil {
		return err
	}
	for _, line := range eff.DisclosureLines() {
		fmt.Fprintln(os.Stderr, line)
	}
	if line := stashguard.DisclosureLine(); line != "" {
		fmt.Fprintln(os.Stderr, line)
	}

	// Power mode implies the ELEVATED lift when a gate is live: the liftable
	// floor (git push/gh/curl/wget/WebFetch) routes to the gate instead of
	// the argv wall, so nothing dead-ends -- and the gate approves it under
	// your policy. The HARD floor still needs an explicit override arm.
	// Gate-arming postures resolve from the env (the per-invocation hatch,
	// seeded by ApplyEnv at app startup) with the on-disk prefs as the
	// FALLBACK. The proxy previously read only os.Getenv, so a Settings toggle
	// on an already-running app never reached the gate until a full relaunch
	// (owner report: (owner request) after toggling).
	// Consulting the pref here makes a toggle take effect on the next chat
	// spawn (project switch / new chat), no relaunch needed.
	prefsForGate, _ := support.LoadPreferences()
	powerMode, prefOverride := resolveChatArm(
		os.Getenv("COMMANDEM_POWER_MODE"),
		os.Getenv("COMMANDEM_CHAT_ALLOW_OVERRIDE"), prefsForGate)
	if prefOverride {
		opts.AllowOverride = true // env, on-disk pref, or the flag already set it
	}
	allowElevated := powerMode
	allowOverride := false
	// bypassPermissions had NO gate, so a floor denial hit the argv wall
	// with no possible prompt -- the reported "denials with no override
	// option" (2026-07-28). With power mode or overrides armed, the gate
	// comes up in EVERY mode: non-gated calls auto-approve (autoApproveDefault
	// below), and a floor call can actually ask.
	// Explicit Ask rules need a live decision channel even in watched Full.
	// Arming this channel does not enable either elevated or floor overrides.
	watchedFullAsk := codexFullAuto(opts) && len(eff.Ask) > 0 &&
		sharedGrantCanAsk(opts.InteractiveApproval, opts.Unattended)
	// Watched Full also arms a Bash-only gate so the protected floor entries
	// are judged by the candidate-aware matcher (wrappers, paths, chains)
	// instead of only the argv wall (Mission m-f3cedb8a).
	watchedFullFloor := codexFullAuto(opts)
	if opts.InteractiveApproval &&
		(opts.Mode == "default" || opts.Mode == "acceptEdits" || opts.Mode == "auto" || watchedFullAsk || watchedFullFloor ||
			((powerMode || opts.AllowOverride) && opts.Mode == "bypassPermissions")) {
		if exe, err := os.Executable(); err != nil {
			return failClosedNoGate(emit, "cannot resolve commandem path")
		} else if g, err := newPermGate(emit, opts.Project, opts.Incognito, sharedApprovalPosture{interactive: opts.InteractiveApproval, unattended: opts.Unattended}); err != nil {
			return failClosedNoGate(emit, err.Error())
		} else {
			gate = g
			g.bindWorkingDir(opts.WorkingDir)
			g.conversation = opts.approvalConversation
			g.provider, g.account, g.session = "claude", opts.Account, opts.ResumeID
			g.fullOrdinaryAuto = opts.Mode == "bypassPermissions" && opts.Autonomy == AutonomyFull
			// Claude Auto: the gate answers owner rules and the hard floor and
			// defers the rest to Claude's classifier (autogate.Decide).
			g.claudeAuto = opts.Mode == "auto"
			g.yolo = newChatYOLOState(opts, support.Dir()) // off until the owner's stdin line
			defer g.yolo.endChat()
			g.autoApproveDefault = opts.Mode == "acceptEdits" ||
				opts.Mode == "bypassPermissions" || powerMode
			g.policy = eff
			allowElevated = opts.AllowElevated // gate is live in this branch
			allowOverride = opts.AllowOverride // same fail-safe: gate required
			if allowOverride {
				allowElevated = true // override implies elevated (superset)
			}
			g.allowOverride = allowOverride
			g.ownerlessMode = ownerlessPosture(opts.Mode, opts.Autonomy)
			if opts.ApproveAll {
				if approveAllAdmitted(opts) {
					g.approveAll = true
					emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(),
						Text: "Approve-all is ON for this session: approval cards are approved automatically and logged, except the hard floor, going public, posture or permission file changes, hook changes and destructive commands, which still ask or refuse. The OS sandbox is unchanged. It ends with this session."})
				} else {
					emit(ChatEvent{Event: "message", Role: "system", Ts: nowRFC(),
						Text: "Approve-all was requested but refused: it needs a watched interactive session and is never allowed for agent runs, plugins or unattended work."})
				}
			}
			settingsJSON = g.settingsJSON(exe, allowElevated)
			go gate.serve(ctx)
			defer gate.close()
			// No per-start "elevated approval ON" banner: the proxy restarts on
			// every project switch/relaunch, so the transcript accumulated one
			// banner per switch (a repeated-spam complaint). The disclosure
			// surfaces where it matters instead: the Settings toggle text, and
			// the approval card's heightened "normally blocked" label when an
			// elevated tool actually prompts (plus the logged escalation on
			// approve). Silent here is not silent escalation.
		}
	} else if opts.Mode == "bypassPermissions" && opts.Autonomy.isBypassTier() {
		// AUTONOMY CONTRACT (Guarded / GuardedWeb): in Full-auto mode, install
		// the scoped gate so reversible/local work auto-runs while a LIFTABLE
		// OUTWARD call (git push / gh / curl / wget / WebFetch, minus the web
		// reads under GuardedWeb) prompts for a human Allow/Deny. The hard floor
		// stays walled via chatArgs' --disallowedTools = tier.blockedTools().
		// Fail-safe: if the gate can't come up, we fall through with Autonomy
		// still set -- but chatArgs walls only the hard floor, so a gate-less
		// Guarded session would let the liftable set run un-prompted. Guard
		// against that by DEMOTING to Standard (full floor walled) when the gate
		// fails, so a setup failure can never widen permissions.
		if exe, err := os.Executable(); err != nil {
			opts.Autonomy = AutonomyStandard
			noteGateDemoted(emit, "cannot resolve commandem path")
		} else if g, err := newPermGate(emit, opts.Project, opts.Incognito, sharedApprovalPosture{interactive: opts.InteractiveApproval, unattended: opts.Unattended}); err != nil {
			opts.Autonomy = AutonomyStandard
			noteGateDemoted(emit, err.Error())
		} else {
			g.tier = opts.Autonomy
			g.policy = eff
			gate = g
			g.bindWorkingDir(opts.WorkingDir)
			g.conversation = opts.approvalConversation
			g.provider, g.account, g.session = "claude", opts.Account, opts.ResumeID
			g.autoApproveDefault = opts.Mode == "acceptEdits" ||
				opts.Mode == "bypassPermissions" || powerMode
			g.ownerlessMode = ownerlessPosture(opts.Mode, opts.Autonomy)
			settingsJSON = g.settingsJSON(exe, false)
			go gate.serve(ctx)
			defer gate.close()
		}
	}
	// No per-start "elevated approval not active" banner either (the same
	// spam problem as the removed "elevated approval ON" one): a user with the
	// Settings toggle on but a non-default mode (e.g. Full auto) got this
	// warning on EVERY session start/switch -- and it then vanished when the
	// replay reconciliation rebuilt the transcript, reading as a glitchy
	// flash. The mode/toggle mismatch is a Settings-surface concern, not a
	// per-session transcript message; the safety behavior itself is unchanged
	// (non-default modes always run the full floor).

	log.Debugf("chat: spawning claude for %s", opts.Project)

	// Spawn claude, retrying ONCE without --resume if the resume target
	// can't be loaded. A held session (most often the user's live Claude
	// Code session, which claude refuses to resume concurrently) or a
	// removed one makes claude print "No conversation found with session
	// ID" and exit immediately. Surfacing that left a dead chat that
	// looked like a crash (and could take the app down). We peek claude's
	// first stdout line BEFORE telling the client anything, so a failed
	// resume transparently becomes a fresh session instead.
	//
	// CRITICAL ordering: the peek is RESUME-ONLY and DEADLINE-BOUNDED.
	// claude with --input-format stream-json emits nothing until it reads
	// its first stdin turn -- EXCEPT a bad --resume, which it rejects at
	// startup before touching stdin. The goroutines that write claude's
	// stdin don't start until after this block, so an unconditional
	// block-read here would wait for output that a healthy/fresh session
	// will never volunteer: claude waits for stdin, we wait for claude,
	// deadlock (the chat hangs with no hello/ready -- looks like a crash).
	// So: skip the peek entirely for a fresh session, and bound it with a
	// read deadline when resuming.
	discloseClaudeSandbox := func() {
		_, extraNotices := claudeSessionExtras(opts)
		for _, text := range extraNotices {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text})
		}
		for _, text := range claudeSandboxSpawnNotices(ctx, opts, gate != nil) {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: text})
		}
	}
	var stderr strings.Builder
	requestedResume := opts.ResumeID
	cmd, stdin, stdoutReader, resumeFellBack, serr := spawnClaudeAttempt(
		ctx, opts, &opts.ResumeID, &stderr, claudeBin, eff, settingsJSON, allowElevated, allowOverride, tlog)
	if serr != nil {
		var privacyFailure *privacyPreflightFailure
		if errors.As(serr, &privacyFailure) {
			if json.NewEncoder(out).Encode(privacyRecoveryChatEvent(ChatEvent{Event: "error", Ts: nowRFC()}, serr, "startup")) == nil {
				return &emittedPrivacyChatError{cause: serr}
			}
		}
		return serr
	}

	// Start the memory watchdog if a limit is configured.
	if opts.MemLimitMB > 0 {
		go WatchMemory(ctx, cmd.Process.Pid, opts.MemLimitMB, nil)
	}

	// Display is decoupled from resume: when claude could not resume the
	// picked session and a fresh one took over, that conversation's history
	// still shows (read from its own transcript; claude is not involved).
	displayID := opts.ResumeID
	if displayID == "" && resumeFellBack {
		displayID = requestedResume
	}

	// Live model switch (chat_setmodel.go): advertised only when this spawn
	// carries no tier hook bound to the spawn model, so an older app (or a
	// hooked session) keeps the restart path.
	liveOK, liveWhy := liveModelSwitchAvailability(opts.WorkingDir)
	switcher := newModelSwitcher(opts.Model, liveOK, liveWhy)

	// Persona delivery: a swap on an existing session also travels as a framed
	// conversation block (claude ignores a changed system prompt on resume).
	personaPlan := PersonaDeliveryFor("claude", personaRouteFor("claude", opts, opts.ResumeID), opts.Persona)
	opts.claudePersona = newClaudePersonaTracker(personaPlan, opts.Persona, opts.ResumeID)
	emit(ChatEvent{
		Event: "hello", Ts: time.Now().UTC().Format(time.RFC3339),
		Schema: ChatSchemaVersion, Mode: opts.Mode,
		// Provider names the engine actually launched, matching the turn
		// proxy's hello -- so the desktop's actual-provider attribution
		// (395.1) covers every backend, and its silence means agreement.
		Provider: "claude", Account: opts.Account,
		PersonaSlug: personaSlug(opts.Persona), PersonaEnforcement: personaPlan.Enforcement,
		PersonaLabel: personaPlan.Label,
		// These names are the negotiated rich-action contract consumed by
		// every client. Keep them explicit even though older desktop builds
		// treated a missing Claude list as full legacy support.
		Capabilities: claudeChatCapabilities(switcher.available()),
		Project:      opts.Project, Resumed: opts.ResumeID, Incognito: opts.Incognito,
		SkippedResume: oversizeRedirectFrom,
		HistorySession: func() string {
			if displayID != opts.ResumeID {
				return displayID
			}
			return ""
		}(),
		// ContinuityReason names why THIS spawn does not carry forward the
		// prior turn's cache-eligible prefix (mission m-b78d462e task 2).
		ContinuityReason: continuityWireValue(effectiveContinuityReason(opts)),
	})
	discloseClaudeSandbox()
	tlog("emitted hello")

	// convTail keeps a bounded rolling window of the conversation for the
	// sidecar's context preamble (it cannot fork the live session, so its
	// only context is what the proxy has seen stream by). Seeded from
	// replayed history below and appended to live by classifyInput +
	// pumpOutput.
	tail := &convTail{}

	// On resume, replay the prior transcript so the window shows the
	// conversation it's continuing. claude --resume restores context
	// internally but emits nothing for past turns; we read them from
	// the session's own JSONL (the same parser `commandem sessions`
	// uses) and emit them as historical messages before live events.
	histCount := 0
	if displayID != "" {
		shown := opts
		shown.ResumeID = displayID
		events, page, replayErr := replayClaudeDisplay(shown)
		if replayErr != nil {
			emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: "Claude transcript could not be loaded locally. The saved session itself was not replaced."})
		}
		for _, e := range events {
			emit(e)
			if e.Event == "message" {
				tail.add(e.Role, e.Text) // seed sidecar context from history
			}
			histCount++
		}
		if page != nil {
			emit(ChatEvent{Event: "history_page", Ts: nowRFC(), HistoryPage: page})
		}
	}
	tlog(fmt.Sprintf("replayed %d historical events", histCount))
	// Boundary between the (possibly bulk) replayed transcript and
	// live events: lets the renderer apply history as ONE batch and
	// scroll to the bottom exactly once, instead of chasing every
	// streamed historical message. Always emitted (even with no
	// replay) so the client has a deterministic "initial load done".
	emit(ChatEvent{Event: "ready", Ts: time.Now().UTC().Format(time.RFC3339)})
	tlog("emitted ready")

	// If we couldn't resume and fell back to a fresh session, tell the
	// user (after ready, so it lands as the first message of the new
	// chat) rather than silently dropping their prior conversation.
	if resumeFellBack {
		emit(ChatEvent{Event: "message", Role: "system",
			Ts:   time.Now().UTC().Format(time.RFC3339),
			Text: "Continuing in a new session; earlier messages above."})
	}

	if carry.Notice != "" {
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: carry.Notice, NoticeCategory: carry.Category})
	}

	// Disclosure when a pick was deliberately not resumed (foreign project).
	if skippedPickNote != "" {
		emit(ChatEvent{Event: "message", Role: "system",
			Ts:   time.Now().UTC().Format(time.RFC3339),
			Text: skippedPickNote})
	}

	// Tracks whether the user ever sent a turn. A fresh (non-resumed)
	// session that received none is an abandoned spawn — claude still
	// wrote a <id>.jsonl with only its system/init line, which would
	// otherwise pollute the resume picker forever. Cross-goroutine
	// (set in the stdin pump, read after Wait) so it's atomic.
	var sentUserTurn atomic.Bool

	// Turn dispatch (WRITE-THROUGH -- roadmap phase 29). claude processes
	// one user turn at a time, and TestProbeMidTurnStdin (2026-07-05, claude
	// 2.1.165) PINNED the mid-turn behavior: a second user message written to
	// claude's stdin WHILE a turn is generating is not incorporated into that
	// turn and does NOT corrupt the stream -- claude AUTO-QUEUES it and runs
	// it as the very next turn (two clean `result` events, no error). Verdict
	// (b) "auto-queue".
	//
	// So the proxy no longer HOLDS a turn back until the prior one completes
	// (the old semaphore world); it writes every turn straight through and
	// lets claude serialize. sendTurns is now just the single ordered stdin
	// writer (still batching truly-concurrent arrivals into one turn, which
	// is harmless and matches the "I sent a follow-up to correct that"
	// case). classifyInput emits `accepted_mid_turn` (not `queued`) when a
	// turn lands while another is still running, so the app renders
	// "delivered mid-turn" instead of a hold-back spinner.
	//
	//   turns  - FIFO of encoded claude user messages, written in order
	//   pending - turns accepted but not yet completed (UI depth + the
	//             mid-turn signal; decremented by the pump on each result).
	turns := make(chan []byte, 64)
	var pending atomic.Int32
	// senderDone is closed by sendTurns when it exits (any path), so
	// classifyInput stops enqueuing instead of parking forever on a full
	// `turns` after the sender is gone (claude died, ctx cancel).
	senderDone := make(chan struct{})

	// stdinMu serializes the two writers to claude's stdin: sendTurns (user
	// turns) and classifyInput (an out-of-band {"type":"interrupt"} written
	// the moment the user hits stop, even while a turn is in flight).
	var stdinMu sync.Mutex

	// Sidecar (roadmap phase 30): answer a side question WHILE the main turn
	// runs, without forking the live session. Runner is a one-shot RunSidecar
	// (default mode, the session's own model/effort) seeded with the recent
	// conversation tail; capped at maxConcurrentSidecars in flight.
	var sidecar *sidecarManager
	if !opts.Incognito {
		sidecar = newSidecarManager(emit, tail, func(sctx context.Context, prompt string) (string, error) {
			out, _, rerr := RunSidecar(sctx, opts.WorkingDir, prompt, opts.Model, opts.Effort, opts.MemLimitMB)
			return out, rerr
		})
	}

	// agentStore (loaded above) also backs WaitingInput: the chat
	// session signals "waiting for user input" when Claude finishes a
	// turn (result/error) and clears it on a user turn or session end.

	// Compaction-boundary re-seeding (roadmap phase 31): the pump detects a
	// compaction and distills the dropped window into rs; classifyInput prepends
	// it to the next turn. Shared across the two goroutines. P4: if we're
	// RESUMING a session that compacted before, prime rs from its persisted
	// ledger so the first turn restores those facts too.
	// rec remembers each outgoing turn so a refusal can name what we sent.
	var rec *refusalRecorder
	if !opts.Incognito {
		rec = newRefusalRecorder(opts)
	}

	rs := &reseedHolder{disabled: opts.Incognito, suppressRecovered: LaneSuppressesRecoveredContext(opts.LaneRole)}
	if !opts.NoSeed {
		ledgerEmit := emit
		if carry.Handled {
			ledgerEmit = nil // the carry-over notice is the one disclosure
		}
		rs.primeFromResume(opts.ResumeID, ledgerEmit)
		// Resume failed: carry where the picked conversation left off into the
		// fresh session (its own summary + ledger, no model call) with the
		// first turn.
		if resumeFellBack && requestedResume != "" {
			if p, ok := claude.SessionPathAt(opts.AgentHome, opts.WorkingDir, requestedResume); ok {
				if seed := reseed.ContinuationSeed(requestedResume, p); seed != "" {
					rs.prependSeed(seed)
				}
			}
		}
	}
	if carry.Seed != "" {
		rs.prependSeed(carry.Seed)
	}
	// A fresh start (new tab, or a resume that fell back to fresh) carries a
	// capped project seed so the chat is not blind (mission m-ee802714). A
	// carry-over plan already decided this chat's context and notice.
	if seed, note := freshStartSeed("claude", opts, !carry.Handled && (requestedResume == "" || resumeFellBack), requestedResume); seed != "" {
		rs.appendSeed(seed)
		emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: note})
	}
	var roadmap *sessionRoadmapRecorder
	if !opts.Incognito {
		roadmap = newSessionRoadmapRecorder(opts.Project, "claude", opts.Account)
		roadmap.checkScopeID = opts.CheckScopeID
	}
	// claudeWriter indirects classifyInput's out-of-band interrupt write
	// target so it survives a reconnect respawn (see spawnClaudeAttempt and
	// the retry loop below): classifyInput and the `turns` channel it feeds
	// are started ONCE for the whole Chat() call, but `stdin` is a NEW pipe
	// each time claude is respawned.
	if opts.PrivacyAuthorization != nil {
		opts.privacyClaudeDispatch = &privacyClaudeDispatch{reseed: rs, recorder: rec, tail: tail, roadmap: roadmap, owner: opts.approvalConversation}
	}
	claudeWriter := &swappableWriter{w: stdin}
	var retryNow reconnectRetryGate
	inputCtx := ctx
	var inputDone chan struct{}
	if closeInput != nil {
		var stopInput context.CancelFunc
		inputCtx, stopInput = context.WithCancel(ctx)
		inputDone = make(chan struct{})
		defer func() {
			stopInput()
			closeInput()
			<-inputDone
		}()
	}
	go func(inputOpts ChatOpts) {
		if inputDone != nil {
			defer close(inputDone)
		}
		classifyInput(inputCtx, in, gate, emit, &pending, turns, agentStore, inputOpts, senderDone, claudeWriter, &stdinMu, tail, sidecar, rs, rec, roadmap, &retryNow, switcher)
	}(opts)

	// senderCtx/senderCancel own the CURRENTLY-LIVE sendTurns goroutine's
	// lifetime. A reconnect respawn starts a NEW sendTurns bound to the new
	// stdin, and MUST stop the old one first: the old one only exits on a
	// write error, `turns` closing, or ctx cancel -- none of which a dead
	// process sitting idle in its `select` triggers on its own, so without
	// an explicit stop TWO senders race to read the same `turns` channel.
	// The loser of that race either writes to an already-closed stdin (a
	// tagged turn surfaces as steer_failed; an untagged one is silently
	// dropped) or, worse, wins and delivers correctly while the other still
	// thinks it owns the channel. Cancelling via ctx reuses sendTurns'
	// EXISTING `case <-ctx.Done(): return` path -- zero new plumbing in
	// sendTurns itself. (Bug found by an Opus audit of the first version of
	// this fix, 2026-10-13: the old sender was never stopped at all.)
	// senderCancel holds whichever sender is CURRENT, so an early, explicit
	// call (on reconnect, before anything else touches `turns`) can stop it
	// right away; each `context.WithCancel` call site below ALSO defers its
	// own freshly-returned cancel func immediately (satisfies go vet's
	// lostcancel check, which cannot trace a cancel func reassigned into a
	// shared variable and deferred only once, elsewhere) as a safety net so
	// nothing leaks even on a path that returns without an explicit call.
	var senderCancel context.CancelFunc
	senderCtx, cancel := context.WithCancel(ctx)
	senderCancel = cancel
	defer cancel()
	// Each sendTurns gets its OWN senderDone: it unconditionally
	// `defer close()`s whatever it's given on every exit path, so reusing
	// one channel across the initial launch and every respawn (an earlier
	// draft of this fix did exactly that) panics with "close of closed
	// channel" the moment a SECOND sendTurns also exits. classifyInput
	// still takes the original `senderDone` param for its signature, but no
	// longer reads it (see the ctx.Done() fix above), so which channel
	// reaches classifyInput is immaterial -- only sendTurns' own channel per
	// call matters.
	go sendTurns(senderCtx, stdin, turns, emit, &sentUserTurn, &pending, &stdinMu, make(chan struct{}), opts)

	var handoff *sessionHandoffRecorder
	if !opts.Incognito {
		handoff = newSessionHandoffRecorder(opts, "claude")
	}
	approvalAwareEmit := emit
	if gate != nil {
		approvalAwareEmit = func(event ChatEvent) {
			if event.Event == "session" && event.Session != "" {
				gate.setSession(event.Session)
			}
			emit(event)
		}
	}
	if oversizeRedirectFrom != "" && agentStore != nil {
		inner := approvalAwareEmit
		key := ChatSessionStoreKey(opts.Project, "claude", opts.Account)
		var recorded atomic.Bool
		approvalAwareEmit = func(event ChatEvent) {
			if event.Event == "session" && event.Session != "" && recorded.CompareAndSwap(false, true) {
				_ = agentStore.SetOversizeRedirect(key, oversizeRedirectFrom, event.Session)
			}
			inner(event)
		}
	}
	// reconnLoop runs the claude subprocess to completion, and -- when it
	// ends in a Transient infrastructure failure (DNS/connection/timeout/5xx,
	// see IsTransientChatError) with a session worth resuming -- backs off,
	// optionally probes reachability, respawns claude resuming that SAME
	// session, and sends a continuation turn instead of ending the whole
	// chat. Trigger: a real ~80-minute DNS outage (2026-10-13) stranded every
	// live session this way, each ending in a dead proxy process that never
	// recovered even after connectivity returned. Bounded by
	// reconnectPolicy.MaxAttempts and by ctx (the user closing the chat, or
	// `commandem kill`, ends the wait immediately) -- an outage that never
	// clears still ends in the SAME honest terminal error this replaced.
	reconnPolicy := reconnectPolicyFromEnv()
	var liveSessionID string
	var scanErr error
	// Rolling handoff note (mission m-ee802714): refreshed at compaction, at
	// idle and when the session ends. handoffSession tracks the id the stream
	// reported so a compaction event (which carries none) can name it.
	var handoffSession atomic.Value
	defer func() {
		if sentUserTurn.Load() && liveSessionID != "" {
			recordHandoffNote(opts, liveSessionID, handoffnote.KindSessionEnd)
		}
	}()
	subagentEnroll := newSubagentEnroller(opts, emit, func() string { sid, _ := handoffSession.Load().(string); return sid })
	defer subagentEnroll.Close()
	reconnectAttempt := 0
	// Auto-compaction: this lane sends a disclosed bare /compact between turns
	// when its context passes the owner's thresholds (prefs compact_*). The
	// tracker only decides at a turn end or after idle, never mid tool chain.
	compactTrk := newCompactTracker(compactPolicyFromPrefs(prefsForGate))
	compactTrk.measured = func(summed, last int) {
		// Instrument: the result's summed usage vs the last call's context size.
		line := fmt.Sprintf("%s  COMPACT-MEASURE project=%q summed=%d last_call=%d\n",
			time.Now().UTC().Format(time.RFC3339), opts.Project, summed, last)
		_ = store.AppendLine(support.Path("chat_events.log"), []byte(line), 0600)
	}
	// A role or account handoff of a session that already has context restarts
	// with the brief at the first turn end past the boundary size.
	if why, ok := noteStartHandoff(compactTrk, opts, carry); ok {
		tlog("handoff (" + why + "): restart-with-brief armed")
	}
	sendAutoCompact := func(d compactDecision) {
		if !d.Send {
			return
		}
		session, _ := handoffSession.Load().(string)
		kind, restartEv := restartAction(d, pending.Load(), session, func() string {
			return restartBriefBuilder(gatherRestartInput(opts, tail.snapshot(), defaultRestartSourcesFor(opts, session)))
		})
		switch kind {
		case "restart":
			// The app starts a fresh session with the brief and discloses it.
			// Gathering reads files, so it never runs on the stream pump: the
			// event is built and emitted from a goroutine.
			go func() {
				ev := restartEv
				emit(ev)
				compactTrk.RestartRequested() // no result of ours is coming; the count stays reset
			}()
			return
		case "none":
			compactTrk.Unsent()
			return
		}
		if ctx.Err() != nil {
			compactTrk.Unsent()
			return
		}
		msg, merr := claudeUserMessage("/compact", nil)
		if merr != nil {
			compactTrk.Unsent()
			return
		}
		if !claimCompactSlot(&pending) {
			compactTrk.Unsent() // a turn is queued or arrived: not between turns
			return
		}
		select {
		case turns <- msg:
			emit(ChatEvent{Event: "message", Ts: nowRFC(), Role: "system", Text: d.Disclosure()})
		default:
			pending.Add(-1) // the queue is full: skip this time, the next turn end decides again
			compactTrk.Unsent()
		}
	}
	for {
		var finalTerminal *ChatEvent
		lastTerminalNotified := false
		finalOwnerEmit := func(e ChatEvent) {
			terminal := e.Event == "error" || e.Event == "result"
			if terminal {
				traceClaudeTurn(opts, "terminal_mapped", "", e.Event, pending.Load())
				if e.ownerTerminal {
					lastTerminalNotified = false
				}
				if e.Event == "error" && e.providerTerminal && ctx.Err() == nil {
					lastTerminalNotified = emitFinalAuthFailure("claude", opts, e.Message) != nil
				}
				copy := e
				finalTerminal = &copy
			}
			// A provider result ends its observed turn even if it absorbed
			// multiple writes. Keep pending for reconnect bookkeeping only.
			if (e.Event == "result" || terminal && pending.Load() == 0) &&
				sentUserTurn.Load() && ctx.Err() == nil && agentStore != nil {
				if err := agentStore.SetChatWaitingInput(opts.Project, "claude", true, opts.approvalConversation); err == nil {
					traceClaudeTurn(opts, "waiting_input_written", "", e.Event, pending.Load())
				} else {
					traceClaudeTurn(opts, "waiting_input_write_failed", "", e.Event, pending.Load())
				}
			}
			if e.Event == "session" {
				opts.claudePersona.noteSession(e.Session)
				handoffSession.Store(e.Session)
			}
			if sid, _ := handoffSession.Load().(string); sid != "" && !opts.Incognito {
				switch {
				case e.ContinuityReason == ContinuityCompaction:
					go recordHandoffAfterCompaction(opts, sid)
				case e.Event == "result":
					go recordHandoffNote(opts, sid, handoffnote.KindIdle)
				}
			}
			approvalAwareEmit(e)
			if terminal {
				traceClaudeTurn(opts, "terminal_emit_returned", "", e.Event, pending.Load())
			}
			if d := compactTrk.Observe(e); d.Send {
				sendAutoCompact(d) // claimCompactSlot refuses while any turn is outstanding
			}
			if e.Event == "result" {
				if epoch, after, ok := compactTrk.IdleDue(); ok {
					time.AfterFunc(after, func() {
						sendAutoCompact(compactTrk.IdleFired(epoch))
					})
				}
			}
		}
		observeRaw := func(raw []byte) {
			compactTrk.ObserveRaw(raw)
			subagentEnroll.Observe(raw)
		}
		liveSessionID, scanErr = pumpOutputObserved(stdoutReader, opts.WorkingDir, opts.Project, opts.Account, ChatPrivacy(opts), finalOwnerEmit, &pending, agentStore, tail, rs, rec, handoff, roadmap, observeRaw, switcher)
		// Freeze the accepted-work state at this disconnect. Input accepted
		// later during backoff must not manufacture a recovery continuation.
		hadPendingAtDisconnect := pending.Load() > 0
		switcher.setEnabled(false, "provider process is reconnecting")
		for _, ev := range switcher.failPending(time.Now(), "claude exited before confirming the model switch") {
			emit(ev)
		}

		// Drain any in-flight sidecar so a late sidecar_result/error isn't
		// written to a torn-down stdout after the main loop returns.
		if sidecar != nil {
			sidecar.wait()
		}

		werr := cmd.Wait()

		// Chat session ending (THIS attempt, which may still reconnect): clear
		// the waiting-for-input flag so the sidebar dot doesn't stick yellow.
		if agentStore != nil {
			_ = agentStore.SetWaitingInput(opts.Project, false)
			_ = agentStore.SetChatWaitingInput(opts.Project, "claude", false, opts.approvalConversation)
		}

		// Record this session as the project's @latest target so the next
		// "Most recent" open resumes THIS conversation (Commandem's own),
		// never the user's live IDE session. Only when a real user turn was
		// sent: an abandoned spawn has nothing worth resuming and is pruned
		// below. liveSessionID is whatever claude actually ran as (it may
		// fork to a new id on resume), so we always chase the real
		// continuation.
		if sentUserTurn.Load() && liveSessionID != "" && agentStore != nil {
			storeProject := opts.Project
			if opts.Account != "" && opts.Account != "default" {
				storeProject += "#claude-account:" + opts.Account
			}
			_ = agentStore.SetLastChatSessionPrivacy(storeProject, liveSessionID, ChatPrivacy(opts))
		}

		// Prune the transcript claude just created if no user turn was ever
		// sent. Done after Wait so the process is fully reaped and its
		// session file (a separate FD from stdout) is flushed and closed —
		// no writer race. PruneIfEmpty re-parses the file and only unlinks
		// one with zero user/assistant turns, so real history is never at
		// risk even if the bookkeeping above were wrong. The ResumeID
		// guard is intentionally absent: a failed resume spawns a NEW empty
		// session (a fresh id, distinct from the resumed transcript), and
		// pruning that zero-turn litter is correct cleanup.
		if liveSessionID != "" && !sentUserTurn.Load() {
			claude.PruneIfEmptyAt(opts.AgentHome, opts.WorkingDir, liveSessionID)
		}

		if ctx.Err() != nil {
			return nil
		}

		var failureDetail string
		readFailure := scanErr != nil
		switch {
		case readFailure:
			failureDetail = scanErr.Error()
		case werr != nil:
			failureDetail = strings.TrimSpace(stderr.String())
			if failureDetail == "" {
				failureDetail = werr.Error()
			}
		default:
			if finalTerminal != nil && finalTerminal.Event == "error" && !lastTerminalNotified {
				emitFinalAuthFailure("claude", opts, finalTerminal.Message)
			}
			return nil // clean exit: the user ended the chat normally
		}

		// Classify the TAIL of a possibly-noisy multi-line stderr capture
		// (claude's own fatal diagnostic is reliably last), not the whole
		// blob -- see ChatFailureClassificationText's doc comment. The
		// user-facing message below still carries the FULL failureDetail.
		classifiedTail := ChatFailureClassificationText(failureDetail)
		transient := IsTransientChatError(classifiedTail)
		// capacity narrows transient to the specific "the model itself is
		// overloaded" cause (unit G6) so the UI can say "try again in a
		// moment" rather than a generic network-error banner. This loop is
		// claude's OWN process (claude's capacity wording -- 529/overloaded
		// -- is already in transientChatErrorPatterns), so in practice
		// capacity is a subset of transient here; the two classifiers stay
		// independent on purpose so neither has to special-case the other.
		capacity := IsCapacityError(classifiedTail)
		// OWNERSHIP SAFETY (the cross-project resume guard, verifyResumeOwnership
		// above): resumeTarget never needs its own ownership check. The common
		// case, liveSessionID, is claude's OWN system/init report from THIS
		// Chat() call's own run in opts.WorkingDir -- not an externally-
		// supplied pick, so it is owned by this project by construction (claude
		// writes a session's transcript under the cwd it ran in). The fallback,
		// opts.ResumeID, only reaches here already verified: verifyResumeOwnership
		// runs once, before the FIRST spawn attempt, and clears opts.ResumeID to
		// "" on a Foreign verdict -- so a cleared pick falls through to the
		// resumeTarget == "" branch below ("no session to resume"), never gets
		// reused as a resume target.
		resumeTarget := liveSessionID
		if resumeTarget == "" {
			resumeTarget = opts.ResumeID
		}
		if !transient || resumeTarget == "" || reconnectAttempt >= reconnPolicy.MaxAttempts {
			if !readFailure && !lastTerminalNotified {
				emitFinalAuthFailure("claude", opts, classifiedTail)
			}
			prefix := "claude exited: "
			if readFailure {
				prefix = "chat: reading claude output: "
			}
			msg := prefix + failureDetail
			switch {
			case transient && resumeTarget == "":
				msg += " (no session to resume)"
			case transient:
				msg += fmt.Sprintf(" (gave up after %d reconnect attempts)", reconnectAttempt)
			}
			if capacity {
				msg += " -- this is transient: the model is temporarily at capacity, not a quota limit; try again shortly."
			}
			emit(ChatEvent{Event: "error", Ts: time.Now().UTC().Format(time.RFC3339),
				Message: msg, Transient: transient, Capacity: capacity})
			if readFailure {
				return fmt.Errorf("chat: read claude output: %w", scanErr)
			}
			return fmt.Errorf("chat: claude: %s", failureDetail)
		}

		// Transient, resumable, attempts remain: stop the dead process's
		// sendTurns before anything else can touch `turns` again (see the
		// senderCtx comment above -- this is the fix for the audited "two
		// senders race the channel" bug), then retry. An INNER cycle loop
		// so a respawn that fails to START (TierSpawn errors, the claude
		// binary vanished) retries the SPAWN itself: falling through to
		// re-run pumpOutput/cmd.Wait() on the stale, already-waited cmd/
		// stdoutReader from the dead attempt (the first version of this fix)
		// returns an opaque "file already closed" / "Wait was already
		// called" error that no transient pattern matches, ending the chat
		// after one attempt with a confusing message instead of actually
		// retrying up to the bound.
		senderCancel()
		opts.ResumeID = resumeTarget
		opts.Model = switcher.current(opts.Model)
		var fellBack bool
		for {
			reconnectAttempt++
			delay := reconnectBackoff(reconnectAttempt, reconnPolicy, nil)
			generation, skipAhead := retryNow.begin()
			// Past the nominal ceiling the give-up check below is still the
			// real, enforced bound (reconnectAttempt >= MaxAttempts) -- this
			// only avoids showing a confusing "attempt 91 of 90" once the
			// default's generous ceiling (see reconnect.go) is in its final
			// stretch.
			maxAttemptsForEvent := reconnPolicy.MaxAttempts
			if reconnectAttempt > reconnPolicy.MaxAttempts {
				maxAttemptsForEvent = 0
			}
			emit(ChatEvent{
				Event:               "reconnecting",
				Ts:                  time.Now().UTC().Format(time.RFC3339),
				Message:             failureDetail,
				Attempt:             reconnectAttempt,
				MaxAttempts:         maxAttemptsForEvent,
				RetryInSeconds:      int((delay + time.Second/2) / time.Second),
				ReconnectGeneration: generation,
			})
			waitCompleted := reconnectWait(ctx, delay, skipAhead)
			retryNow.end()
			if !waitCompleted {
				return nil // ctx ended the chat while waiting
			}
			_ = reconnectProbe(ctx) // best-effort; a probe failure doesn't block the attempt -- the respawn itself is the real test

			var newCmd *exec.Cmd
			var newStdin io.WriteCloser
			var newStdoutReader io.Reader
			var serr error
			if opts.PrivacyAuthorization != nil {
				automatic := privacyAutomaticOpts(opts, "startup")
				if err := privacyPreflight(automatic, "claude", "", true, privacyRecoveryStartup); err != nil {
					emit(privacyRecoveryChatEvent(ChatEvent{Event: "error", Ts: nowRFC()}, err, "startup"))
					return err
				}
			}
			newCmd, newStdin, newStdoutReader, fellBack, serr = spawnClaudeAttempt(
				context.WithValue(ctx, claudeReconnectKey{}, true), privacyAutomaticOpts(opts, "startup"), &opts.ResumeID, &stderr, claudeBin, eff, settingsJSON, allowElevated, allowOverride, tlog)
			if serr != nil {
				var privacyFailure *privacyPreflightFailure
				if errors.As(serr, &privacyFailure) {
					emit(privacyRecoveryChatEvent(ChatEvent{Event: "error", Ts: nowRFC()}, serr, "startup"))
					return serr
				}
				if reconnectAttempt >= reconnPolicy.MaxAttempts {
					emit(ChatEvent{Event: "error", Ts: time.Now().UTC().Format(time.RFC3339),
						Message:   fmt.Sprintf("chat: reconnect: %s (gave up after %d reconnect attempts)", serr.Error(), reconnectAttempt),
						Transient: true})
					return fmt.Errorf("chat: reconnect: %w", serr)
				}
				// Spawning itself failed (not claude's own run -- e.g. the
				// binary vanished, or a tiering error). Loop back for
				// ANOTHER backoff + spawn attempt -- never fall through to
				// pumpOutput/cmd.Wait() on the dead attempt's stale state.
				continue
			}
			cmd, stdin, stdoutReader = newCmd, newStdin, newStdoutReader
			discloseClaudeSandbox()
			switcher.setEnabled(liveModelSwitchAvailability(opts.WorkingDir))
			break
		}
		claudeWriter.swap(stdin)
		if opts.MemLimitMB > 0 {
			go WatchMemory(ctx, cmd.Process.Pid, opts.MemLimitMB, nil)
		}

		// A fresh sendTurns bound to the new stdin, draining the SAME
		// `turns` channel classifyInput has been feeding the whole time
		// (any turn queued during the gap, buffered there, is delivered
		// now). A fresh local cancel func, deferred immediately (same
		// go-vet-satisfying reason as the first launch above), and also
		// recorded as the CURRENT senderCancel so a LATER reconnect can stop
		// this one early.
		var localCancel context.CancelFunc
		senderCtx, localCancel = context.WithCancel(ctx)
		senderCancel = localCancel
		defer localCancel()
		// A FRESH senderDone per call -- see the comment on the first
		// sendTurns launch above (reusing one across calls double-closes it
		// the moment a second sendTurns also exits).
		go sendTurns(senderCtx, stdin, turns, emit, &sentUserTurn, &pending, &stdinMu, make(chan struct{}), opts)

		if fellBack {
			// The session id we tried to resume no longer loads (claude
			// reported "No conversation found" -- most likely nothing was
			// flushed to disk before the network dropped). spawnClaudeAttempt
			// already fell back to a FRESH session, so there is no prior
			// context for claude to continue: no continuation turn, and an
			// honest notice instead of claiming a resume that didn't happen.
			pending.Store(0)
			emit(ChatEvent{Event: "message", Role: "system", Ts: time.Now().UTC().Format(time.RFC3339),
				Text: "Connection restored, but the previous session could not be resumed (nothing was saved before the connection dropped); started a new chat instead."})
			continue
		}

		if !hadPendingAtDisconnect {
			// Keep newly queued real input and its pending count intact; the
			// replacement sender owns delivery, not this automatic branch.
			emit(ChatEvent{Event: "message", Role: "system", Ts: time.Now().UTC().Format(time.RFC3339),
				Text: "Connection restored. No unfinished turn was pending when the connection ended, so no automatic continuation was sent."})
			continue
		}

		// Never resend the user's original message -- the resumed session's
		// own history already has it (that's what --resume restores). Ask
		// claude to continue instead, exactly as the Swift quota-hold resume
		// (CommandemChat.autoContinuePrompt) and the CLI autopilot quota-wait
		// resume (quotaResumePrompt) already do for the same reason.
		continuationText := continuationpkg.AutomaticEnvelope(continuationpkg.AutomaticReconnect, reconnectContinuationPrompt)
		if opts.PrivacyAuthorization != nil {
			automatic := privacyAutomaticOpts(opts, "turn")
			if err := privacyPreflight(automatic, "claude", continuationText, true, privacyRecoveryContinuation); err != nil {
				continuationFailure := &privacyContinuationFailure{cause: err}
				emit(privacyRecoveryChatEvent(ChatEvent{Event: "error", Ts: nowRFC()}, continuationFailure, "turn"))
				return continuationFailure
			}
		}
		if continuationMsg, cerr := claudeUserMessage(continuationText, nil); cerr == nil {
			stdinMu.Lock()
			_, cwerr := stdin.Write(append(continuationMsg, '\n'))
			stdinMu.Unlock()
			if cwerr == nil {
				sentUserTurn.Store(true)
				// Exactly ONE turn is outstanding now: the continuation.
				// Never Add(1) here -- any turn that was in flight when the
				// connection died is ABANDONED (it will never get its own
				// result/error; the continuation stands in for it), so
				// adding to whatever `pending` already held left it
				// permanently one too high once the continuation's own
				// result decremented it back down (the audited bug).
				pending.Store(1)
			} else {
				pending.Store(0)
			}
		} else {
			pending.Store(0)
		}
		emit(ChatEvent{Event: "message", Role: "system", Ts: time.Now().UTC().Format(time.RFC3339),
			Text: "Connection restored. Resuming the unfinished turn automatically after the connection failed."})
	}
}

// classifyInput reads commandem control/user lines from in and routes each:
// decision lines (Allow/Deny answers) to the gate; interrupts to claude's
// stdin; sidecar requests to the sidecar manager; and user turns onto the
// turns channel. Closing turns on EOF lets the sender drain then close
// claude's stdin for a clean exit.
func classifyInput(ctx context.Context, in io.Reader, gate *permGate, emit func(ChatEvent), pending *atomic.Int32, turns chan<- []byte, agentStore *Store, opts ChatOpts, senderDone <-chan struct{}, claudeIn io.Writer, stdinMu *sync.Mutex, tail *convTail, sidecar *sidecarManager, rs *reseedHolder, rec *refusalRecorder, roadmap *sessionRoadmapRecorder, retryNow *reconnectRetryGate, switchers ...*modelSwitcher) {
	var switcher *modelSwitcher
	if len(switchers) > 0 {
		switcher = switchers[0]
	}
	defer close(turns)
	sc := bufio.NewScanner(in)
	// One user turn (text + base64 image attachments) rides a single JSON
	// line. A few retina screenshots base64-inflate to many MB, so the
	// max line is generous (32MB) -- the old 4MB cap was tripped by a
	// single ~3MB image, which made Scan() fail with ErrTooLong and the
	// loop exit indistinguishably from clean EOF, silently ending the
	// session. The sc.Err() check below now surfaces that instead.
	sc.Buffer(make([]byte, 0, 64*1024), maxUserTurnBytes)
	contextOwner := opts.approvalConversation
	if contextOwner == "" && opts.ResumeID != ResumeLatest {
		contextOwner = opts.ResumeID
	}
	contextTurn := contextmanifest.NextSequence(contextOwner) - 1
	for sc.Scan() {
		// The caller owns the reader. A blocked Scan may finish after Chat
		// canceled, so do not process or persist a newly returned line.
		if ctx.Err() != nil {
			return
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if handleYOLOLine([]byte(line), opts, gate, emit) {
			continue
		}
		var d decisionLine
		if json.Unmarshal([]byte(line), &d) == nil && d.ConfirmID != "" {
			if gate != nil {
				answer := gate.decidePending(d.ConfirmID, pendingAnswer{decision: d.Decision,
					reason: d.Reason, source: d.Source, scope: d.Scope, pattern: d.Pattern})
				if answer.Decision == "deny" {
					emit(ChatEvent{Event: "notice", Ts: nowRFC(), Text: answer.Reason})
				}
			}
			continue
		}
		// Out-of-band interrupt: the user hit stop. Forward claude's stdin
		// {"type":"interrupt"} immediately (under the shared write lock, so
		// it can land mid-turn while a turn is in flight) to cancel the
		// in-flight turn WITHOUT killing + respawning the session.
		var ctl struct {
			Interrupt bool `json:"interrupt"`
		}
		if json.Unmarshal([]byte(line), &ctl) == nil && ctl.Interrupt {
			stdinMu.Lock()
			_, _ = claudeIn.Write([]byte("{\"type\":\"interrupt\"}\n"))
			stdinMu.Unlock()
			continue
		}
		// Out-of-band "Retry now": the user clicked through a reconnect
		// backoff (see the `reconnecting` event + the retry loop in Chat()).
		var rn reconnectRetryControl
		if json.Unmarshal([]byte(line), &rn) == nil && rn.RetryNow {
			retryNow.offer(rn.Generation)
			continue
		}
		// Live model switch (chat_setmodel.go): forward as claude's
		// set_model control_request between turns; the ack (model_set /
		// model_set_failed) comes back through pumpOutput. A refusal is
		// answered here so the app never waits on an ack that cannot come.
		if sm, ok := parseSetModelLine(line); ok {
			ctlLine, why := switcher.request(sm, pending.Load() > 0)
			if why != "" {
				emit(ChatEvent{Event: "model_set_failed", Ts: time.Now().UTC().Format(time.RFC3339),
					SidecarID: sm.ID, Model: sm.Model, Message: why})
				continue
			}
			stdinMu.Lock()
			n, err := claudeIn.Write(ctlLine)
			stdinMu.Unlock()
			if err != nil || n != len(ctlLine) {
				for _, ev := range switcher.failPending(time.Now(), "model-switch write failed") {
					emit(ev)
				}
			}
			continue
		}
		// Sidecar request: answer a side question without touching the live
		// turn. Checked BEFORE userTurn because it also carries a `text`
		// field (a bare userTurn has no "type").
		// Owner answer to a refused privacy occurrence. Checked before userTurn
		// because it is not a message and must never be sent to the provider.
		var pa struct {
			Type       string `json:"type"`
			Occurrence string `json:"occurrence_id"`
		}
		if json.Unmarshal([]byte(line), &pa) == nil && pa.Type == "privacy_ack" {
			emit(privacyAckEvent(pa.Occurrence))
			continue
		}
		var sr sidecarRequest
		if json.Unmarshal([]byte(line), &sr) == nil && sr.Type == "sidecar" {
			if sidecar != nil {
				sidecar.handle(ctx, sr)
			} else if opts.Incognito {
				emit(ChatEvent{Event: "sidecar_error", Ts: time.Now().UTC().Format(time.RFC3339), SidecarID: sr.ID, Message: "sidecar replies are unavailable in Incognito because they use a separate provider session"})
			}
			continue
		}
		var t userTurn
		if json.Unmarshal([]byte(line), &t) != nil ||
			(!continuationpkg.HasMeaningfulAutomaticInput(t.Text) && len(t.Images) == 0) {
			continue
		}
		// Recovered context supplements real input. Keep materialization inside
		// the checked transaction so refused context writes no attachment files,
		// and unusable input cannot consume a pending seed or manufacture a turn.
		noMeaningfulInput := errors.New("chat input has no meaningful text or usable attachments")
		var paths []string
		var perr error
		materializeTurn := func() error {
			imageDir := ""
			if opts.Incognito {
				imageDir = filepath.Join(opts.incognitoRoot, "attachments")
			}
			paths, perr = materializeImagesAt(imageDir, opts.Project, t.Images)
			if !continuationpkg.HasMeaningfulAutomaticInput(t.Text) && len(paths) == 0 {
				return noMeaningfulInput
			}
			return nil
		}
		// Gate the same carried context the provider will receive. Checking
		// only t.Text let an otherwise clean turn carry restricted facts from
		// a resumed ledger, continuation, or compaction without review.
		var injectedSeed string
		var privacyErr error
		if opts.PrivacyAuthorization == nil {
			injectedSeed, privacyErr = rs.takeAfterCheck(func(seed string) error {
				po := privacyAuthorshipOpts(opts, t)
				po.privacyCarried = seed
				po.privacyLabel = privacyLabelEmitter(emit, firstNonEmpty(t.ID, t.PrivacyMessageID))
				if err := privacyPreflight(po, "claude", t.Text, true, privacyRecoveryInputScope(t)); err != nil {
					return err
				}
				return materializeTurn()
			})
		} else {
			// Authorized turns still gate meaningful input here; their existing
			// writer performs the final privacy check and commits the seed later.
			privacyErr = materializeTurn()
		}
		if perr != nil {
			emit(ChatEvent{Event: "error",
				Ts:      time.Now().UTC().Format(time.RFC3339),
				Message: "attachment failed: " + perr.Error()})
			// Retain genuine text after an image failure, but never fall back
			// to a seed-only turn when no original input survived.
		}
		if errors.Is(privacyErr, noMeaningfulInput) {
			continue
		}
		if !opts.Incognito {
			contextTurn++
		}
		if privacyErr != nil {
			captureDeniedContext(opts, "claude", contextOwner, opts.ResumeID, t.Text, contextTurn)
			kind := "error"
			phase := "turn"
			if t.ID != "" {
				kind = "steer_failed"
				phase = "steer"
			}
			emit(privacyRecoveryChatEvent(ChatEvent{Event: kind, Ts: time.Now().UTC().Format(time.RFC3339), UserMessageID: t.ID}, privacyErr, phase))
			continue
		}
		// The admitted seed is consumed once and kept separate from the user's
		// display text. A refusal above leaves it available for a later turn.
		turnText := continuationpkg.ComposeAutomaticInput(t.Text, injectedSeed)
		// A persona swapped on this session is delivered once, here.
		turnText = opts.claudePersona.compose(turnText)
		// Remember what this turn actually carried, so a refusal arriving
		// from the pump can name it (seed kept separate from the user's
		// own text -- that separation IS the bisect).
		if opts.PrivacyAuthorization == nil {
			rec.recordTurn(t.Text, injectedSeed)
		}
		if !opts.Incognito && opts.PrivacyAuthorization == nil {
			captureClaudeContext(opts, contextOwner, contextTurn, t.Text, turnText, injectedSeed)
		}
		msg, err := claudeUserMessage(turnText, paths)
		if err != nil {
			continue
		}
		// Local queue metadata is stripped by sendTurns before the provider
		// write. It identifies delivery without changing Claude's wire format.
		if opts.PrivacyAuthorization != nil {
			msg, _ = json.Marshal(privacyQueuedClaudeInput{Input: msg, ID: t.ID, Privacy: &privacyQueuedOrigin{Origin: t.PrivacyOrigin, MessageID: t.PrivacyMessageID, Authorship: t.Authorship, Text: t.Text, RoadmapRef: t.RoadmapRef, Sequence: contextTurn}})
		} else if t.ID != "" {
			msg, _ = json.Marshal(struct {
				Input json.RawMessage `json:"commandem_input"`
				ID    string          `json:"commandem_id"`
			}{msg, t.ID})
		}
		// User is sending a turn: no longer waiting for input.
		if agentStore != nil {
			_ = agentStore.SetWaitingInput(opts.Project, false)
			_ = agentStore.SetChatWaitingInput(opts.Project, "claude", false, opts.approvalConversation)
		}
		// Record for the sidecar's context tail (before dispatch, so a
		// sidecar fired right after sees this turn).
		if opts.PrivacyAuthorization == nil {
			if tail != nil {
				tail.add("user", t.Text)
			}
			roadmap.enqueue(t.RoadmapRef)
		}
		// >1 means a prior turn is still in flight, so this one lands
		// mid-turn. Write-through (roadmap phase 29): the turn is sent to
		// claude immediately (sendTurns writes it, claude auto-queues it);
		// tell the UI it was DELIVERED mid-turn, not held back.
		depth := pending.Add(1)
		traceClaudeTurn(opts, "input_accepted", t.ID, "", depth)
		if depth > 1 && opts.PrivacyAuthorization == nil {
			emit(ChatEvent{
				Event:         "accepted_mid_turn",
				Ts:            time.Now().UTC().Format(time.RFC3339),
				Pending:       int(depth - 1),
				UserMessageID: t.ID,
			})
		}
		// Bail only on true session end (ctx cancel), not merely because
		// THIS attempt's sendTurns exited: a transient-failure reconnect (see
		// the retry loop in Chat()) tears down and restarts sendTurns around
		// a claude respawn while classifyInput keeps running for the whole
		// Chat() call -- it is the one reader of the external `in` and can't
		// safely be restarted per attempt. `turns` is buffered and never
		// closed mid-session, so this blocks (harmless backpressure) rather
		// than drops when no sendTurns is draining it between attempts; a
		// new one picks the backlog up as soon as it starts. senderDone is
		// still accepted as a parameter for sendTurns' own lifecycle (it
		// closes it on every exit) but no longer gates this enqueue -- using
		// it here raced with the channel-close "always ready" case (select
		// picks randomly among ready cases), so a single message arriving in
		// the instant after ANY sendTurns exit had a coin-flip chance of
		// permanently ending input handling for the rest of the session.
		select {
		case turns <- msg:
		case <-ctx.Done():
			return
		}
	}
	// A scanner error (most often a single line past the 32MB cap)
	// otherwise looks exactly like clean EOF: the deferred close(turns)
	// ends the session with no explanation. Surface it so an oversized
	// message reads as an error, not a vanished chat.
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		emit(ChatEvent{Event: "error",
			Ts:      time.Now().UTC().Format(time.RFC3339),
			Message: "chat: could not read your message (" + err.Error() + "); it may be too large"})
	}
}

func captureClaudeContext(opts ChatOpts, owner string, turnSeq int, userText, requestText, injectedSeed string) {
	if owner == "" || turnSeq < 1 {
		return
	}
	sessionID := opts.ResumeID
	if sessionID == ResumeLatest {
		sessionID = ""
	}
	m := contextmanifest.New(owner, sessionID, turnSeq, "claude", opts.Model, opts.Effort,
		opts.Project, opts.Account, len([]byte(requestText)))
	if turnSeq == 1 {
		appendManifestContinuity(&m, effectiveContinuityReason(opts), m.CapturedAt)
	}
	for _, observation := range ClaimContinuityForManifest(sessionID) {
		appendManifestContinuity(&m, observation.Reason, observation.ObservedAt)
	}
	m.Entries = append(m.Entries, contextmanifest.TextEntry("delivered", "task",
		fmt.Sprintf("turn:%d", turnSeq), userText, opts.Project, opts.Account, "user",
		&contextmanifest.Ref{Kind: "transcript", ID: owner}))
	if injectedSeed != "" {
		m.Entries = append(m.Entries, contextmanifest.TextEntry("delivered", "prior_summary",
			fmt.Sprintf("compaction-seed:%d", turnSeq), injectedSeed, opts.Project, opts.Account, "mission", nil))
		for i, unknown := range m.Unknown {
			if unknown == "compaction_summary" {
				m.Unknown = append(m.Unknown[:i], m.Unknown[i+1:]...)
				break
			}
		}
	}
	m.Entries = append(m.Entries, contextmanifest.ProjectEntries(opts.WorkingDir, opts.Project, opts.Account)...)
	if _, err := contextmanifest.Write(m); err != nil {
		contextmanifest.RecordFailure(owner, turnSeq, err)
	}
}

func appendManifestContinuity(m *contextmanifest.Manifest, reason ContinuityReason, observedAt time.Time) {
	if m == nil || reason == ContinuityNone || !reason.Valid() {
		return
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	for _, existing := range m.Continuity {
		if existing.Reason == string(reason) && existing.ObservedAt.Equal(observedAt) {
			return
		}
	}
	m.Continuity = append(m.Continuity, contextmanifest.ContinuityEvidence{
		Reason: string(reason), ObservedAt: observedAt.UTC(),
	})
}

// sendTurns is the single ordered writer of user turns to claude's stdin.
// WRITE-THROUGH (roadmap phase 29): it no longer waits on a completion
// signal before writing the next turn -- TestProbeMidTurnStdin pinned that
// claude AUTO-QUEUES a mid-turn stdin message and runs it as the next turn
// (verdict (b)), so the proxy hands turns straight through and lets claude
// serialize. It still BATCHES truly-concurrent arrivals (drains any turns
// already waiting and folds them into one), which is harmless -- one
// combined turn is one claude turn -- and matches the "I sent a follow-up
// to correct that" case; the folded turns, already counted in `pending` by
// classifyInput, are subtracted so the mid-turn depth stays honest. ctx.Done
// exits promptly on shutdown so the goroutine can't leak waiting on `turns`.
func sendTurns(ctx context.Context, stdin io.WriteCloser, turns <-chan []byte, emit func(ChatEvent), sentUserTurn *atomic.Bool, pending *atomic.Int32, stdinMu *sync.Mutex, senderDone chan<- struct{}, privacyOpts ...ChatOpts) {
	defer close(senderDone) // signal classifyInput to stop enqueuing on any exit path
	for {
		var msg []byte
		select {
		case m, ok := <-turns:
			if !ok {
				// Locked like every other write to this stdin (a reconnect
				// respawn's direct continuation write races this close
				// otherwise -- `turns` can already be closed, from `in`
				// reaching true EOF, by the time a POST-RECONNECT sendTurns
				// starts, since classifyInput now outlives any one attempt).
				stdinMu.Lock()
				_ = stdin.Close() // EOF to claude -> clean exit; error means pipe already closed
				stdinMu.Unlock()
				return
			}
			msg = m
		case <-ctx.Done():
			return
		}
		// Drain any turns already waiting behind this one (non-blocking) and
		// fold them into a single turn.
		batch := [][]byte{msg}
	drain:
		for !isSlashTurn(msg) {
			select {
			case more, ok := <-turns:
				if !ok {
					break drain
				}
				batch = append(batch, more)
			default:
				break drain
			}
		}
		var ids []string
		hasPrivacy := len(privacyOpts) > 0 && privacyOpts[0].PrivacyAuthorization != nil
		var origins []privacyQueuedOrigin
		for i, input := range batch {
			var local struct {
				Input   json.RawMessage      `json:"commandem_input"`
				ID      string               `json:"commandem_id"`
				Privacy *privacyQueuedOrigin `json:"commandem_privacy,omitempty"`
			}
			if json.Unmarshal(input, &local) == nil && len(local.Input) > 0 && (local.ID != "" || hasPrivacy) {
				batch[i] = local.Input
				if local.ID != "" {
					ids = append(ids, local.ID)
				}
				if hasPrivacy && local.Privacy != nil {
					o := *local.Privacy
					if local.ID != "" {
						o.MessageID = local.ID
						o.steering = true
					}
					origins = append(origins, o)
				} else if hasPrivacy {
					origins = append(origins, privacyQueuedOrigin{})
				}
			} else if hasPrivacy {
				origins = append(origins, privacyQueuedOrigin{})
			}
		}
		out := batch[0]
		if len(batch) > 1 {
			if combined, err := combineUserTurns(batch); err == nil {
				out = combined
				if hasPrivacy {
					decrementPrivacyPending(pending, int32(len(batch)-1))
				} else {
					pending.Add(int32(-(len(batch) - 1)))
				}
				emit(ChatEvent{Event: "inputs_merged", Ts: nowRFC(), Pending: len(batch) - 1})
			}
		}
		var werr error
		if hasPrivacy {
			stdinMu.Lock()
			seed, err := privacyClaudeWrite(privacyOpts[0], origins, out, stdin)
			stdinMu.Unlock()
			werr = err
			if err == nil {
				privacyClaudeCapture(privacyOpts[0], origins, seed, extractUserText(out))
			}
			var failure *privacyPreflightFailure
			if errors.As(werr, &failure) {
				decrementPrivacyPending(pending, 1)
				if len(origins) == 0 {
					emit(privacyRecoveryChatEvent(ChatEvent{Event: "error", Ts: nowRFC()}, werr, "turn"))
				}
				for _, o := range origins {
					kind, phase := "error", "turn"
					if o.steering {
						kind, phase = "steer_failed", "steer"
					}
					id := ""
					if privacyMessageIdentity(o.MessageID) {
						id = o.MessageID
					}
					emit(privacyRecoveryChatEvent(ChatEvent{Event: kind, Ts: nowRFC(), UserMessageID: id}, werr, phase))
				}
				continue
			}
		} else {
			stdinMu.Lock()
			wire := append(out, '\n')
			n, err := stdin.Write(wire)
			werr = err
			if werr == nil && n != len(wire) {
				werr = io.ErrShortWrite
			}
			stdinMu.Unlock()
		}
		if werr != nil && hasPrivacy {
			// This attempt's pipe is unusable/uncertain. Closing only our stdin also
			// releases a peer that finishes stdout before attempting to drain input.
			stdinMu.Lock()
			_ = stdin.Close()
			stdinMu.Unlock()
			for _, o := range origins {
				kind := "error"
				if o.steering {
					kind = "steer_failed"
				}
				id := ""
				if privacyMessageIdentity(o.MessageID) {
					id = o.MessageID
				}
				emit(ChatEvent{Event: kind, Ts: nowRFC(), UserMessageID: id, Message: "Privacy override attempt could not be delivered completely. Delivery is unknown; check the transcript before resending. The send channel was closed."})
			}
			return
		}
		if werr != nil {
			for _, id := range ids {
				emit(ChatEvent{Event: "steer_failed", Ts: nowRFC(), UserMessageID: id, Message: "Claude input write failed; delivery is unknown. Do not retry automatically."})
			}
			return
		}
		sentUserTurn.Store(true)
		for _, id := range ids {
			emit(ChatEvent{Event: "input_delivered", Ts: nowRFC(), UserMessageID: id})
		}
	}
}

// pumpOutput reads claude's stream-json stdout and emits commandem
// ChatEvents. It captures the session id from the system/init line
// (for post-exit pruning), persists ratelimit telemetry, decrements the
// mid-turn `pending` depth on each turn-terminal event, and records
// claude's completed messages into the sidecar context tail. Returns the
// live session id and any scanner error.
func pumpOutput(stdout io.Reader, workingDir, project, account, privacy string, emit func(ChatEvent), pending *atomic.Int32, agentStore *Store, tail *convTail, rs *reseedHolder, rec *refusalRecorder, handoff *sessionHandoffRecorder, roadmap *sessionRoadmapRecorder, switchers ...*modelSwitcher) (string, error) {
	return pumpOutputObserved(stdout, workingDir, project, account, privacy, emit, pending, agentStore, tail, rs, rec, handoff, roadmap, nil, switchers...)
}

// pumpOutputObserved is pumpOutput plus a raw-line observer: it sees every
// stream line before mapping and must not block (the sub-agent enroller only
// parses and queues).
func pumpOutputObserved(stdout io.Reader, workingDir, project, account, privacy string, emit func(ChatEvent), pending *atomic.Int32, agentStore *Store, tail *convTail, rs *reseedHolder, rec *refusalRecorder, handoff *sessionHandoffRecorder, roadmap *sessionRoadmapRecorder, observe func([]byte), switchers ...*modelSwitcher) (string, error) {
	var switcher *modelSwitcher
	if len(switchers) > 0 {
		switcher = switchers[0]
	}
	var thinkFilter liveThinkingFilter // per proxy session: live turns only (replay never runs through here)
	var liveSessionID string
	storeProject := project
	if account != "" && account != "default" {
		storeProject += "#claude-account:" + account
	}
	unknownReported := false // emit the drift warning at most once per session
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), maxStreamLineBytes)
	for sc.Scan() {
		raw := sc.Bytes()
		if observe != nil {
			observe(raw)
		}
		if ev, ok := switcher.handleResponse(raw, time.Now()); ok {
			emit(ev)
			continue
		}
		// Compaction re-seed (roadmap phase 31): claude just (auto-)compacted.
		// Distill the dropped window in the background and stash it for the next
		// turn; the session id is already known (the session event precedes any
		// compaction). Fire-and-forget: best-effort, zero cloud quota.
		if rs != nil && isCompactBoundary(raw) {
			go rs.distillAsync(workingDir, project, liveSessionID, emit)
		}
		// Drift telemetry: a top-level type mapClaudeEvent doesn't know
		// means claude's stream-json vocabulary changed under us. Warn
		// once so "the chat just spins" becomes a legible "claude CLI
		// upgrade?" instead of a silent inert session.
		if !unknownReported {
			if typ := claudeEventType(raw); typ != "" && !knownClaudeTypes[typ] {
				unknownReported = true
				// A NOTICE, not an error: consumers treat "error" as turn-
				// terminal, so an informational unknown frame mid-turn used
				// to clear the app's busy state while claude kept working.
				emit(ChatEvent{
					Event: "notice",
					Ts:    time.Now().UTC().Format(time.RFC3339),
					Text: fmt.Sprintf("claude emitted an unrecognized event type %q "+
						"(CLI upgrade?); the turn continues, but that event is not shown", typ),
				})
			}
		}
		for _, e := range thinkFilter.apply(mapClaudeEventForAccount(raw, time.Now(), account)) {
			// A native result error that completes an accepted turn is final
			// while this long-lived process remains open. Model/tool/system
			// diagnostics are not result frames and cannot acquire this proof.
			e.ownerTerminal = (e.Event == "error" || e.Event == "result") && pending.Load() > 0
			if e.Event == "error" && claudeEventType(raw) == "result" && e.ownerTerminal {
				e.providerTerminal = true
			}
			if e.Event == "session" && e.Session != "" {
				liveSessionID = e.Session
				rec.noteSession(e.Session)
				// Record the last-chat session EARLY -- as soon as the id is
				// known, not only on proxy exit (below). An abrupt restart (a
				// version-update relaunch mid-session, a crash) never reaches the
				// exit-time write, so without this @latest step 1 finds no
				// recorded id, falls to the on-disk guess, and that skips the
				// just-written session as "hot" (foreignHotWindow) -- landing on
				// an older session or nothing ("chat sessions don't auto-resume
				// after restart"). Recording here makes step 1 resume it directly.
				// Idempotent (one session event per run); a never-used session
				// that gets pruned on exit simply dangles and step 1's exists
				// check falls through harmlessly.
				if agentStore != nil {
					_ = agentStore.SetLastChatSessionPrivacy(storeProject, e.Session, privacy)
				}
			}
			if e.ContinuityReason != "" && e.ContinuityReason != ContinuityNone &&
				e.ContinuityReason.Valid() && liveSessionID != "" {
				observedAt, _ := time.Parse(time.RFC3339Nano, e.Ts)
				RecordContinuityObservation(liveSessionID, e.ContinuityReason, observedAt)
			}
			// Refusal diagnostics: claude DECLINED this turn, either as a
			// flagged result (stop_reason "refusal") or as an error whose
			// text is the generic Usage-Policy notice. Their message names
			// no cause by design, so record OUR half -- resume id, the
			// invisible seed, the user's turn -- and hand the client an
			// actionable event instead of a bare wall. Best-effort: a
			// failed write costs the record, never the error itself.
			if isRefusalEvent(e) {
				reason := e.Message
				if reason == "" {
					reason = "claude declined this turn (stop_reason: refusal)"
				}
				path := rec.note(reason, e.StopReason, time.Now())
				emit(ChatEvent{
					Event:        "refusal",
					Ts:           time.Now().UTC().Format(time.RFC3339),
					Message:      reason,
					StopReason:   e.StopReason,
					Flagged:      true,
					RefusalPath:  path,
					SeedInjected: rec.seedWasInjected(),
					Resumed:      rec.resumeTarget(),
					Session:      liveSessionID,
				})
			}
			// Record claude's completed messages into the sidecar context
			// tail (assistant answers + inline system notes), so a side
			// question sees what the main agent just said.
			if e.Event == "message" && tail != nil {
				tail.add(e.Role, e.Text)
			}
			// A handoff becomes an edge only after the destination completes its
			// first real turn. A fresh provider process emits a session id before
			// input; recording there would leave phantom graph nodes whenever the
			// user previewed the capsule and backed out.
			if e.Event == "result" && handoff != nil {
				handoff.record(liveSessionID)
			}
			if e.Event == "result" || e.Event == "error" {
				roadmap.complete(liveSessionID, e.Event == "result")
			}
			// Persist headroom telemetry for the future empirical
			// model. Off the caller goroutine so a slow/stalled disk
			// cannot freeze emitting subsequent events. rate_limit
			// events are infrequent so an unbounded go is fine; e is
			// a value copy, the strings are immutable.
			if e.Event == "ratelimit" && (account == "" || account == "default") {
				go recordRateLimitEvent(project, liveSessionID, e)
			}
			// Turn-terminal: a user turn just finished (normally with
			// result, or error when claude failed it). Drop the mid-turn
			// pending depth. Clamped so a stray/extra terminal event
			// cannot push pending negative. (No longer replenishes a
			// hold-back semaphore -- write-through, phase 29.)
			if e.Event == "result" || e.Event == "error" {
				if p := pending.Add(-1); p < 0 {
					pending.Store(0)
				}
				// Claude finished its turn: signal that the session
				// is waiting for the user to type next.
				if agentStore != nil {
					_ = agentStore.SetWaitingInput(project, true)
				}
			}
			emit(e)
		}
	}
	if err := sc.Err(); err != nil {
		// Scanner failed mid-stream (e.g. a stream-json line past the 8MB
		// cap). Drain the rest so claude can finish writing and exit
		// instead of blocking on a full pipe -- ctx-cancel also rescues
		// cmd.Wait() in chat, but draining makes the shutdown deterministic
		// and mirrors the runner's parseAgentRun fix.
		_, _ = io.Copy(io.Discard, stdout)
		return liveSessionID, err
	}
	return liveSessionID, nil
}

// replayReturnTurns caps how many prior turns the window shows on
// resume. claude --resume restores the FULL conversation server-side
// regardless; this is only the visible scrollback, so a modest tail
// keeps continuity without parsing/emitting/rendering thousands of
// historical messages (the dominant open-a-conversation cost).
const replayReturnTurns = 150

// replayHistory returns the resumed session's last turns as
// historical ChatEvents. It feeds the transcript's own user/assistant
// JSONL lines through the SAME mapClaudeEvent the live stream uses --
// so a resumed conversation renders identically to a live one,
// including resolved tool calls/results, with one renderer (no drift,
// no "[tool_use]" placeholders). Path resolved via claude.SessionPath
// (an os.Stat) -- NOT claude.Sessions (which would parse every
// session file). Best-effort: unreadable transcript -> no events
// (resume still works server-side; the window just won't show
// backlog).
//
// Read strategy: reverse-chunk. Session JSONLs grow to 50MB+ for
// long-running projects (16k+ lines); reading forward and keeping
// only the last replayReturnTurns means parsing the entire file just
// to discard 99% of it. tailLines scans backward from EOF in 64KB
// chunks until it has enough complete raw lines, then we forward-
// parse only that suffix. Empirically ~100x faster on the largest
// sessions, no behavior change for small ones.
func replayHistory(configDir, workingDir, sessionID string) []ChatEvent {
	path, ok := claude.SessionPathAt(configDir, workingDir, sessionID)
	if !ok {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	// Pull more raw lines than we need: replayReturnTurns is the
	// conversational-line target, but the JSONL also carries
	// rate_limit_event / system / etc. that we skip. 4x is generous
	// for any realistic conversation density.
	raws, err := tailLines(f, replayReturnTurns*4)
	if err != nil {
		return nil
	}

	type rawTurn struct {
		line []byte
		ts   time.Time
	}
	var tail []rawTurn
	for _, line := range raws {
		var head struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
		}
		if json.Unmarshal(line, &head) != nil {
			continue
		}
		if head.Type != "user" && head.Type != "assistant" {
			continue
		}
		t, perr := time.Parse(time.RFC3339Nano, head.Timestamp)
		if perr != nil {
			t = time.Now()
		}
		tail = append(tail, rawTurn{append([]byte(nil), line...), t})
		if len(tail) > replayReturnTurns {
			tail = tail[1:]
		}
	}
	var out []ChatEvent
	for _, rt := range tail {
		// Replaying a historical transcript must never rewrite live quota state.
		for _, e := range mapClaudeEventForAccount(rt.line, rt.ts, "history-replay") {
			e.Historical = true
			if visible, ok := historicalDisplayEvent(e); ok {
				out = append(out, visible)
			}
		}
	}
	return out
}

// tailLines returns up to n complete raw lines from the end of f, in
// chronological (file) order. Reads backward in chunks via ReadAt so
// a 50MB JSONL where we only want the last few hundred lines costs
// ~hundreds of KB of I/O, not the whole file. Pure-ish (reads from
// the passed file handle), unit-testable against any *os.File.
func tailLines(f *os.File, n int) ([][]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	if size == 0 {
		return nil, nil
	}
	const chunkSize = int64(64 * 1024)
	// Chunks are collected newest-first and joined ONCE. Prepending into one
	// growing buffer and recounting it each pass was quadratic: a tail of large
	// tool-output lines allocated GBs to return a few hundred rows. The byte
	// budget bounds memory by the tail, never by the file.
	const maxTailBytes = int64(32 << 20)
	var chunks [][]byte
	newlines := 0
	var read int64
	pos := size
	for pos > 0 && read < maxTailBytes {
		readSize := chunkSize
		if pos < readSize {
			readSize = pos
		}
		pos -= readSize
		buf := make([]byte, readSize)
		if _, err := f.ReadAt(buf, pos); err != nil {
			return nil, err
		}
		read += readSize
		chunks = append(chunks, buf)
		newlines += bytes.Count(buf, []byte{'\n'})
		// n+1 newlines means at least n complete lines plus possibly
		// a partial at the very start (which we discard below).
		if newlines >= n+1 {
			break
		}
	}
	accumulated := make([]byte, 0, read)
	for k := len(chunks) - 1; k >= 0; k-- {
		accumulated = append(accumulated, chunks[k]...)
	}
	lines := store.SplitLines(accumulated)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// resumePickPrefersRecent reports whether @latest should mean "the newest
// session on disk" rather than "the session commandem last ran".
//
// Read from the env (seeded from settings.toml by support.ApplyEnv, so the
// menubar -- a GUI process that never sees your shell -- agrees with the CLI).
// Anything unrecognized keeps the long-standing default rather than guessing.
func resumePickPrefersRecent() bool {
	return strings.EqualFold(strings.TrimSpace(
		os.Getenv("COMMANDEM_CHAT_RESUME_PICK")), "recent")
}

// claudeChatCapabilities is the hello capability list for the persistent
// claude proxy. set_model is advertised only when a live switch is safe
// for this spawn (chat_setmodel.go).
func claudeChatCapabilities(liveModelSwitch bool) []string {
	caps := []string{"interrupt", "images", "compact", "fork", "quick_answer"}
	if liveModelSwitch {
		caps = append(caps, "set_model")
	}
	return caps
}

// claudeSandboxDisclosure is the spawn disclosure for a confined Claude chat.
// gateLive says whether this spawn has a live PreToolUse approval gate.
func claudeSandboxDisclosure(mode string, roots []string, gateLive bool) sandbox.SpawnDisclosure {
	return sandbox.SpawnDisclosure{
		Mode: mode, Profile: "seatbelt-write-confined", WritableRoots: roots,
		ApprovalGate: sandbox.ApprovalGateLabel("Commandem PreToolUse", gateLive),
	}
}
