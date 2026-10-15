package managedagents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/CommandemAI/commandem/internal/wiretime"
)

// Session status values (session-operations.md "Session statuses").
const (
	SessionStatusIdle         = "idle"
	SessionStatusRunning      = "running"
	SessionStatusRescheduling = "rescheduling"
	SessionStatusTerminated   = "terminated"
)

// Idle stop-reason types (events-and-streaming.md "Respond when the session
// goes idle"), carried on a session.status_idle event's stop_reason.type
// and echoed on the Session resource's StopReason.
const (
	StopReasonEndTurn        = "end_turn"
	StopReasonRequiresAction = "requires_action"
	StopReasonBudgetReached  = "budget_reached"
)

// MonetaryAmount is an amount in whole minor units (cents for USD), written
// as a decimal string on the wire so no floating-point rounding is ever
// applied to money (sessions.md "Set a session budget": "amount is a whole
// number of US cents written as a string ... so no floating-point rounding
// is ever applied"). USD is the only Currency the API currently accepts.
type MonetaryAmount struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

// Budget is a session's spend cap (sessions.md "Set a session budget").
// CORRECTION vs the design doc's first draft (design-agent-builder.md
// section 5.1 said "budget.max_list_cost in integer USD cents"): the real
// wire shape nests max_list_cost under {type, max_list_cost: {amount,
// currency}}, and amount is a decimal STRING of cents, not an integer. This
// type matches the verified shape; see the section 5.1 correction note.
type Budget struct {
	Type        string         `json:"type"` // always "limit" today
	MaxListCost MonetaryAmount `json:"max_list_cost"`
}

// NewUSDBudget builds a Budget capping list cost at cents US cents (e.g.
// 1000 for $10.00), matching the --max-budget-usd dollars the design's
// section 5.2 run-loop takes (callers convert dollars to cents before
// calling this).
func NewUSDBudget(cents int64) Budget {
	return Budget{Type: "limit", MaxListCost: MonetaryAmount{Amount: strconv.FormatInt(cents, 10), Currency: "USD"}}
}

// ErrBudgetRequired is returned by CreateSession when Params.Budget is nil.
//
// This is a COMMANDEM POLICY, not an Anthropic API requirement: the API
// itself treats budget as optional on session creation (sessions.md shows
// a plain create with no budget object at all). Design-agent-builder.md
// section 5.2 commits commandem to a stronger invariant -- "budget.max_list_cost
// from the run's --max-budget-usd (default 10). It is always set and never
// removed" -- because a Managed Agents session is real spend against the
// owner's API credits with no local kill switch once it's running, and
// "guardrails before autonomy" (CLAUDE.md) says no unattended-execution
// surface in this project gets an unbounded one. CreateSession enforces
// that invariant CLIENT-SIDE: it returns this error and makes no HTTP
// request at all when Budget is nil, so a caller that forgets a budget
// never reaches the network, let alone spends.
var ErrBudgetRequired = errors.New("managedagents: a session budget is required by commandem policy (CLAUDE.md guardrails before autonomy); the Anthropic API itself allows an unbounded session, commandem refuses to create one")

// SessionAgentRef is the "agent" field of a session create request. Pass a
// bare string for "run the agent's latest version" (sessions.md "Creating a
// session"); use SessionAgentRef for a pinned version or session-local
// overrides.
type SessionAgentRef struct {
	Type    string `json:"type"` // "agent" (pinned version) or "agent_with_overrides"
	ID      string `json:"id"`
	Version *int   `json:"version,omitempty"`

	// Override fields, valid only when Type is "agent_with_overrides"
	// (sessions.md "Override agent configuration for a session"). Each
	// is included on the wire only when explicitly set via the
	// corresponding Set* helper, because omit/null/value are three
	// different instructions here (omit = inherit, null = clear,
	// value = replace) and Go's zero value can't distinguish the first
	// two. Callers that need the null-to-clear form should set the
	// field directly in a map and bypass this struct (CreateSession
	// accepts Agent as `any`, marshaled verbatim).
	Model      any `json:"model,omitempty"`
	System     any `json:"system,omitempty"`
	Tools      any `json:"tools,omitempty"`
	MCPServers any `json:"mcp_servers,omitempty"`
	Skills     any `json:"skills,omitempty"`
}

// CreateSessionParams is the request body for CreateSession.
type CreateSessionParams struct {
	// Agent selects the agent and version to run: a bare agent-id
	// string, a *SessionAgentRef, or any value that marshals to the
	// shapes sessions.md documents (a map[string]any works too, e.g. for
	// the null-clearing override form).
	Agent any

	// EnvironmentID is required by the API (sessions.md: "A session
	// requires an agent ID and an environment ID"). The design doc's
	// first draft never named environments at all; see the section 5.1
	// correction note.
	EnvironmentID string

	// Budget is required by COMMANDEM policy, not the API; see
	// ErrBudgetRequired.
	Budget *Budget

	// InitialEvents seeds the session with up to 50 user.message /
	// user.define_outcome events, processed at creation
	// (sessions.md "Seed the session with initial events"). Optional;
	// a non-empty list starts the session directly in "running".
	InitialEvents []map[string]any

	// VaultIDs references stored OAuth credentials for MCP tools that
	// need them (sessions.md "MCP authentication through vaults").
	VaultIDs []string

	// Metadata is arbitrary caller tracking data, e.g.
	// {"commandem_run_id": "..."} per design section 5.2 step 3.
	Metadata map[string]string
}

// Session is a Managed Agents session resource.
type Session struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	// StopReason is derived by GetSessionState from session.status_idle events.
	// The real GET resource omits this field (M4 sample, 2026-10-15).
	StopReason    *StopReason     `json:"stop_reason,omitempty"`
	Agent         json.RawMessage `json:"agent,omitempty"`
	EnvironmentID string          `json:"environment_id,omitempty"`
	Budget        *Budget         `json:"budget,omitempty"`
	// Usage is the session's cumulative token/cost snapshot, present once the
	// session has gone idle at least once (session-observability.md "Track
	// usage"). M2 ADDITION (internal/execsurface/managed.go): M1's original
	// Session type omitted this field entirely; without it a caller cannot
	// read the session's own list-price cost at all. See SessionUsage's doc
	// comment for why that matters.
	Usage     *SessionUsage     `json:"usage,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	CreatedAt time.Time         `json:"created_at,omitempty"`
	UpdatedAt time.Time         `json:"updated_at,omitempty"`
}

// MarshalJSON omits CreatedAt/UpdatedAt when zero -- both struct tags
// already said `,omitempty`, which never fires for a plain time.Time field.
func (s Session) MarshalJSON() ([]byte, error) {
	type wire Session
	return json.Marshal(struct {
		wire
		CreatedAt *time.Time `json:"created_at,omitempty"`
		UpdatedAt *time.Time `json:"updated_at,omitempty"`
	}{
		wire:      wire(s),
		CreatedAt: wiretime.Ptr(s.CreatedAt),
		UpdatedAt: wiretime.Ptr(s.UpdatedAt),
	})
}

// SessionUsage is a session's cumulative usage and tracked list cost
// (session-observability.md "Track usage", exact shape verified
// 2026-10-13: https://platform.claude.com/docs/en/managed-agents/session-observability#track-usage).
// M2 ADDITION, and a correction to design-agent-builder.md section 5.2's
// first draft ("Receipts() derives cost as tokens at list price, plus
// active_seconds x $0.08/h, plus searches x $0.01" -- implying Commandem must
// replicate Anthropic's per-model pricing table itself): the platform
// already computes this and reports it directly on the session resource and
// on every session.usage event. ListCost is that authoritative figure;
// ManagedSurface.Receipts (internal/execsurface/managed.go) reads it rather
// than re-deriving cost from token counts, which would duplicate pricing
// logic Commandem doesn't own and could get wrong as models/rates change.
type SessionUsage struct {
	InputTokens          int64          `json:"input_tokens"`
	OutputTokens         int64          `json:"output_tokens"`
	CacheReadInputTokens int64          `json:"cache_read_input_tokens"`
	CacheCreation        *CacheCreation `json:"cache_creation,omitempty"`
	// ListCost is the session's cumulative consumption priced at public list
	// rates: a whole number of cents, written as a decimal string (same
	// shape as Budget.MaxListCost, and for the same reason -- see
	// MonetaryAmount's doc comment).
	ListCost      MonetaryAmount `json:"list_cost"`
	ActiveSeconds float64        `json:"active_seconds"`
	ServerToolUse *ServerToolUse `json:"server_tool_use,omitempty"`
}

// CacheCreation is SessionUsage's cache-creation token breakdown, by cache
// lifetime (session-observability.md "Track usage").
type CacheCreation struct {
	Ephemeral5mInputTokens int64 `json:"ephemeral_5m_input_tokens"`
	Ephemeral1hInputTokens int64 `json:"ephemeral_1h_input_tokens"`
}

// ServerToolUse is SessionUsage's server-executed tool request counts.
// WebSearchRequests is priced into list cost per request; WebFetchRequests
// carries no per-request charge and always reads 0 (session-observability.md
// "Track usage").
type ServerToolUse struct {
	WebSearchRequests int64 `json:"web_search_requests"`
	WebFetchRequests  int64 `json:"web_fetch_requests"`
}

// StopReason explains why an idle session stopped
// (events-and-streaming.md "Respond when the session goes idle").
type StopReason struct {
	Type     string   `json:"type"` // end_turn | requires_action | budget_reached
	EventIDs []string `json:"event_ids,omitempty"`
}

// CreateSession sends POST /v1/sessions. It refuses (ErrBudgetRequired,
// client-side, no request sent) when Params.Budget is nil; see that
// error's doc comment.
func (c *Client) CreateSession(ctx context.Context, p CreateSessionParams) (*Session, error) {
	if p.Budget == nil {
		return nil, ErrBudgetRequired
	}
	if p.Agent == nil {
		return nil, errors.New("managedagents: session agent is required")
	}
	if p.EnvironmentID == "" {
		return nil, errors.New("managedagents: session environment_id is required")
	}
	body := map[string]any{
		"agent":          p.Agent,
		"environment_id": p.EnvironmentID,
		"budget":         p.Budget,
	}
	if len(p.InitialEvents) > 0 {
		body["initial_events"] = p.InitialEvents
	}
	if len(p.VaultIDs) > 0 {
		body["vault_ids"] = p.VaultIDs
	}
	if len(p.Metadata) > 0 {
		body["metadata"] = p.Metadata
	}
	var s Session
	if err := c.do(ctx, http.MethodPost, "/v1/sessions", body, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ListSessionsOptions filters ListSessions.
type ListSessionsOptions struct {
	// AgentID scopes the listing to one agent's sessions
	// (session-operations.md "Listing sessions"). Empty lists every session
	// in the organization.
	AgentID string
	// Limit bounds the page size fetched per request (the docs' own example
	// uses limit=1 to demonstrate pagination; a real caller wants a larger
	// page). Zero uses the API's default.
	Limit int
}

type listSessionsResponse struct {
	Data     []Session `json:"data"`
	NextPage *string   `json:"next_page"`
}

// ListSessions returns sessions in the organization (optionally scoped to
// one agent id), auto-following next_page (session-operations.md "Listing
// sessions": GET /v1/sessions, paginated, newest-first by default). M2
// ADDITION (internal/execsurface/managed.go): M1 shipped no way to enumerate
// sessions at all -- CreateSession/GetSession/ArchiveSession/DeleteSession
// each need an id the caller already has. ManagedSurface.Runs cannot fold
// Managed Agents sessions into the unified queue/attention view without
// discovering which sessions exist, so this method is the minimum addition
// that makes design-agent-builder.md section 5.2's "Runs() lists sessions
// carrying commandem_run_id" implementable at all.
//
// Unlike ListEvents/ListAgentVersions this is NOT scoped to one resource --
// with no AgentID it can enumerate every session in the organization,
// including ones Commandem never created. No metadata filter is documented
// on this endpoint (verified 2026-10-13: the only query parameters shown
// anywhere in session-operations.md are agent_id, limit, page, and order),
// so this package makes no such claim; a caller that wants only its own
// sessions filters the result afterward (ManagedSurface does this by keeping
// only sessions whose Metadata carries its commandem_run_id marker). Unlike
// the event-family endpoints (SendEvents/ListEvents/StreamSession), this one
// carries no ?beta=true query parameter: every documented example omits it
// here, matching the section 5.1 correction note that only the event
// endpoints carry it.
//
// Known limitation, not exercised by this package's tests: this method
// follows next_page to exhaustion like ListEvents/ListAgentVersions do, so
// in an organization with many non-Commandem sessions a poll could paginate
// through all of them every call. Bounding that (a max-pages cap, or a
// narrower AgentID-scoped call per registered agent) is left for whoever
// wires this into a production poll loop; it does not affect correctness.
func (c *Client) ListSessions(ctx context.Context, opts ListSessionsOptions) ([]Session, error) {
	q := url.Values{}
	if opts.AgentID != "" {
		q.Set("agent_id", opts.AgentID)
	}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	path := "/v1/sessions"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var all []Session
	for {
		var page listSessionsResponse
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.NextPage == nil || *page.NextPage == "" {
			break
		}
		q.Set("page", *page.NextPage)
		path = "/v1/sessions?" + q.Encode()
	}
	return all, nil
}

// GetSession sends GET /v1/sessions/{id}.
func (c *Client) GetSession(ctx context.Context, id string) (*Session, error) {
	if id == "" {
		return nil, errors.New("managedagents: session id is required")
	}
	var s Session
	if err := c.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id), nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// UpdateSessionBudget sends POST /v1/sessions/{id} with a budget change.
// Pass a non-nil budget to replace the cap (must be strictly greater than
// consumed list cost, API-enforced) or nil to remove the budget entirely.
// Removal is one-way (session-operations.md "Updating the session budget":
// "you can't re-add a removed budget or add one to a session created
// without it"); this method does not re-enforce commandem's
// ErrBudgetRequired floor on removal; that floor is a creation-time policy
// (M3's caller is expected to never call this with nil for an unattended
// run; that guardrail lives above this transport layer, out of M1's scope).
func (c *Client) UpdateSessionBudget(ctx context.Context, id string, budget *Budget) (*Session, error) {
	if id == "" {
		return nil, errors.New("managedagents: session id is required")
	}
	body := map[string]any{"budget": budget}
	var s Session
	if err := c.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id), body, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ArchiveSession sends POST /v1/sessions/{id}/archive.
func (c *Client) ArchiveSession(ctx context.Context, id string) (*Session, error) {
	if id == "" {
		return nil, errors.New("managedagents: session id is required")
	}
	var s Session
	if err := c.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/archive", nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// DeleteSession sends DELETE /v1/sessions/{id}. Deletion permanently
// removes the session's record, events, and sandbox (session-operations.md
// "Deleting a session").
func (c *Client) DeleteSession(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("managedagents: session id is required")
	}
	return c.do(ctx, http.MethodDelete, "/v1/sessions/"+url.PathEscape(id), nil, nil)
}

// Interrupt sends a user.interrupt event, stopping the agent mid-execution
// (events-and-streaming.md "Interrupt the agent"; reference.md: it "ends no
// workflow run"). This is the mechanism M3's `kill --run anthropic:<id>`
// uses before archiving (design section 5.2 "Approve and kill").
func (c *Client) Interrupt(ctx context.Context, sessionID string) error {
	return c.SendEvents(ctx, sessionID, []map[string]any{{"type": "user.interrupt"}})
}
