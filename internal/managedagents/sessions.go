package managedagents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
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
	ID            string            `json:"id"`
	Status        string            `json:"status"`
	StopReason    *StopReason       `json:"stop_reason,omitempty"`
	Agent         json.RawMessage   `json:"agent,omitempty"`
	EnvironmentID string            `json:"environment_id,omitempty"`
	Budget        *Budget           `json:"budget,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	CreatedAt     time.Time         `json:"created_at,omitempty"`
	UpdatedAt     time.Time         `json:"updated_at,omitempty"`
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
