package managedagents

// Scheduled Deployments (design-agent-builder.md section 5.2's D5 addendum,
// task t-cfd386c6, owner-decided 2026-10-15): a Deployment is a configured
// Agent instance Anthropic fires on a recurring cron schedule, autonomously
// -- each firing creates an ordinary Session. Every shape here was verified
// against platform.claude.com/docs/en/managed-agents/scheduled-deployments
// and the generated API reference pages (create/list/retrieve) on
// 2026-10-21, the same day this unit was built; re-verify on a documented
// change, per this package's own doc comment about the M1 client's shapes.
//
// IMPORTANT, API-CAPABILITY GAP (read before touching the guardrails below):
// the real Deployments API has NO DELETE endpoint and NO native "daily" or
// "aggregate" budget concept.
//
//   - Deployments support exactly: POST create, GET list, GET retrieve, POST
//     update, POST pause, POST unpause, POST archive (terminal, no
//     unarchive), POST run (manual trigger). There is no DELETE
//     /v1/deployments/{id} -- the same "no delete, only archive" shape
//     Agents and Session Threads already have (agents.go's ArchiveAgent doc
//     comment). ArchiveDeployment is therefore what this package's own
//     "delete" verb (`commandem deployment rm`, cmd/commandem/deployment.go)
//     calls, disclosed to the operator as an irreversible archive rather
//     than a silently-invented delete.
//   - A Deployment's own `budget` field is a PER-RUN cap only: "The
//     deployment copies the cap onto each session it starts... the budget
//     bounds every run separately rather than acting as a cumulative
//     ceiling across runs" (scheduled-deployments.md "Set a budget on each
//     run"). There is no API-side daily/aggregate cap at all.
//
// D5's decided guardrail text requires BOTH a per-run AND a daily cap,
// refusing to create or change a schedule if either is missing. The
// per-run half maps directly onto the real `budget` field (enforced
// client-side here exactly like CreateSession's ErrBudgetRequired). The
// daily half has NO API counterpart to lean on, so this package does not
// pretend otherwise: it tracks a commandem-chosen daily cap in the
// deployment's own `metadata` (MetadataDailyBudgetCentsKey, round-tripped
// through every GET/LIST since metadata is echoed back by the API), and
// deploymentguard.go computes real spend against it by summing the
// list_cost of every session a deployment's own `deployment_run` records
// point at. That enforcement is NECESSARILY REACTIVE -- a poll-driven pause,
// not a preventive, atomic, server-side ceiling -- the same honestly-
// disclosed limitation already recorded for per-session budgets
// (t-32a36c94: "Managed Agents budget enforcement is reactive... not
// preventive"). See deploymentguard.go's package-level doc comment for the
// full mechanism and its stated limits.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/CommandemAI/commandem/internal/wiretime"
)

// MetadataDailyBudgetCentsKey is the deployment metadata key commandem uses
// to track the owner-set DAILY spend cap (see the package doc comment: the
// real API has no such field of its own). Exported so deploymentguard.go's
// enforcement helpers, and any future caller, read the same literal this
// package writes -- the project's "wire vocabulary has one source of truth"
// doctrine applied to a commandem-invented, not Anthropic-documented, key.
const MetadataDailyBudgetCentsKey = "commandem_daily_budget_cents"

// ErrDeploymentBudgetRequired is returned by CreateDeployment/
// UpdateDeployment when the PER-RUN budget cap (the real API's own
// optional `budget` field) is missing, or an update would remove it.
// Unlike the raw API -- which allows an uncapped deployment outright -- this
// is COMMANDEM POLICY: a schedule left running on Anthropic's own clock,
// unattended, must never be allowed to spend without a ceiling (D5;
// CLAUDE.md "guardrails before autonomy"). Enforced CLIENT-SIDE: no HTTP
// request is made at all when this error is returned.
var ErrDeploymentBudgetRequired = errors.New("managedagents: a deployment per-run budget cap is required by commandem policy (D5 guardrails) -- the Anthropic API itself allows an uncapped deployment, commandem refuses to create or leave one")

// ErrDeploymentDailyBudgetRequired is returned by CreateDeployment/
// UpdateDeployment when the DAILY budget cap is missing, or an update
// would remove it. This has NO counterpart in the real API at all (see the
// package doc comment); it exists purely because D5 requires BOTH caps
// before commandem will create or change a schedule.
var ErrDeploymentDailyBudgetRequired = errors.New("managedagents: a deployment daily budget cap is required by commandem policy (D5 guardrails) -- the Anthropic API has no daily/aggregate cap of its own, so commandem tracks and enforces one itself; see deploymentguard.go")

// Schedule is a deployment's recurring cron schedule, as returned on the
// resource (scheduled-deployments.md; the computed `last_run_at` /
// `upcoming_runs_at` fields only ever appear on a response, never a
// request -- ScheduleParams is the request-side counterpart).
type Schedule struct {
	Type           string      `json:"type"` // always "cron" today
	Expression     string      `json:"expression"`
	Timezone       string      `json:"timezone"`
	LastRunAt      *time.Time  `json:"last_run_at,omitempty"`
	UpcomingRunsAt []time.Time `json:"upcoming_runs_at,omitempty"`
}

// ScheduleParams is the request-side cron schedule a caller supplies to
// CreateDeployment/UpdateDeployment. Both fields are required together when
// a schedule is set at all (a nil Schedule on create leaves the deployment
// manual-run-only, per the raw API's own optionality -- commandem's CLI
// layer is expected to always set one, since "Managed Deployments (hosted
// cron)" is the whole point of D5, but this transport stays faithful to
// what the API itself allows).
type ScheduleParams struct {
	Expression string
	Timezone   string
}

// DeploymentAgentRef is the resolved agent reference a Deployment response
// carries (scheduled-deployments.md's example: `{"type":"agent","id":...,
// "version":...}`) -- always a concrete, pinned version, unlike the request
// side's looser Agent `any` (a bare id string or an object).
type DeploymentAgentRef struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// DeploymentPausedReasonError is the nested error object a `type: "error"`
// PausedReason carries, naming which failed run auto-paused the deployment
// (api/beta/deployments/create's Returns schema enumerates many variants --
// environment_archived_error, agent_archived_error, vault_not_found_error,
// and others; this package keeps Type a plain string rather than an
// exhaustive enum, per the project's tolerant-decode contract-resilience
// doctrine: an unrecognized or newly-added variant still round-trips
// instead of failing to decode).
type DeploymentPausedReasonError struct {
	Type string `json:"type"`
}

// DeploymentPausedReason explains why a paused deployment is paused:
// (owner request) (the owner, or commandem on its behalf, called Pause) or
// "error" (a scheduled fire's own failed run auto-paused it). Non-nil
// exactly when Deployment.Status is "paused".
type DeploymentPausedReason struct {
	Type  string                       `json:"type"`
	Error *DeploymentPausedReasonError `json:"error,omitempty"`
}

// Deployment is a Managed Agents scheduled-deployment resource.
// Resources (file/github_repository/memory_store mounts) are deliberately
// left as a raw pass-through -- commandem's D5 unit needs no typed access
// to them, matching this package's existing precedent of leaving
// unneeded nested shapes as json.RawMessage/map[string]any rather than
// modeling the whole Managed Agents resource surface (Agent.Tools/Skills/
// MCPServers do the same).
type Deployment struct {
	Type          string                  `json:"type"` // "deployment"
	ID            string                  `json:"id"`
	Name          string                  `json:"name"`
	Description   *string                 `json:"description,omitempty"`
	Agent         DeploymentAgentRef      `json:"agent"`
	EnvironmentID string                  `json:"environment_id"`
	InitialEvents []map[string]any        `json:"initial_events,omitempty"`
	Metadata      map[string]string       `json:"metadata,omitempty"`
	PausedReason  *DeploymentPausedReason `json:"paused_reason,omitempty"`
	Resources     []map[string]any        `json:"resources,omitempty"`
	Schedule      *Schedule               `json:"schedule,omitempty"`
	Status        string                  `json:"status"` // "active" | "paused" (archived deployments still report "active"; check ArchivedAt)
	VaultIDs      []string                `json:"vault_ids,omitempty"`
	Budget        *Budget                 `json:"budget,omitempty"`
	ArchivedAt    *time.Time              `json:"archived_at,omitempty"`
	CreatedAt     time.Time               `json:"created_at,omitempty"`
	UpdatedAt     time.Time               `json:"updated_at,omitempty"`
}

// MarshalJSON omits CreatedAt/UpdatedAt when zero, matching
// Session.MarshalJSON's reasoning (a plain time.Time's own `,omitempty`
// struct tag never fires for the zero value; wiretime.Ptr is the shared
// idiom for overriding it -- see that package's doc comment).
func (d Deployment) MarshalJSON() ([]byte, error) {
	type wire Deployment
	return json.Marshal(struct {
		wire
		CreatedAt *time.Time `json:"created_at,omitempty"`
		UpdatedAt *time.Time `json:"updated_at,omitempty"`
	}{
		wire:      wire(d),
		CreatedAt: wiretime.Ptr(d.CreatedAt),
		UpdatedAt: wiretime.Ptr(d.UpdatedAt),
	})
}

// IsArchived reports whether the deployment has been archived (terminal;
// Status alone cannot tell you this -- "archived deployments also report
// `active`", per the API reference's own Status doc comment).
func (d Deployment) IsArchived() bool { return d.ArchivedAt != nil }

// IsPaused reports whether scheduled triggers are currently suppressed.
func (d Deployment) IsPaused() bool { return d.Status == DeploymentStatusPaused }

// Deployment status values (api/beta/deployments/list's Returns schema).
const (
	DeploymentStatusActive = "active"
	DeploymentStatusPaused = "paused"
)

// CreateDeploymentParams is the request body for CreateDeployment.
type CreateDeploymentParams struct {
	// Name is required (1-256 chars per the API; this package only checks
	// non-empty, leaving length validation to the API itself).
	Name string

	// Agent selects the agent to deploy: a bare agent-id string, or
	// {type:"agent", id, version} for a pinned version -- the same shapes
	// CreateSessionParams.Agent accepts.
	Agent any

	// EnvironmentID is required (the container configuration sessions run
	// in).
	EnvironmentID string

	// InitialEvents seeds each fired session (at least one user.message or
	// user.define_outcome; max 50), exactly like CreateSessionParams.
	InitialEvents []map[string]any

	// Schedule is the recurring cron trigger. Required by COMMANDEM POLICY
	// (not the raw API, which allows a nil schedule for a manual-only
	// deployment) -- D5's whole subject is "Managed Deployments (hosted
	// cron)", so this package's CreateDeployment refuses a nil Schedule
	// the same way it refuses a nil Budget. A caller that genuinely wants
	// a manual-only deployment should use the raw API directly; this is
	// not that surface.
	Schedule *ScheduleParams

	// Budget is the PER-RUN cap, required by commandem policy (D5); see
	// ErrDeploymentBudgetRequired.
	Budget *Budget

	// DailyBudgetCents is the DAILY cap, required by commandem policy
	// (D5); see ErrDeploymentDailyBudgetRequired. Stored into Metadata
	// under MetadataDailyBudgetCentsKey so it round-trips through every
	// subsequent GET/LIST.
	DailyBudgetCents int64

	Description string
	Metadata    map[string]string
	VaultIDs    []string
	Resources   []map[string]any
}

// CreateDeployment sends POST /v1/deployments. It refuses (client-side, no
// request sent) when either budget cap is missing, when Schedule is nil,
// or when InitialEvents is empty -- see each field's doc comment above.
func (c *Client) CreateDeployment(ctx context.Context, p CreateDeploymentParams) (*Deployment, error) {
	if p.Budget == nil {
		return nil, ErrDeploymentBudgetRequired
	}
	if p.DailyBudgetCents <= 0 {
		return nil, ErrDeploymentDailyBudgetRequired
	}
	if p.Schedule == nil {
		return nil, errors.New("managedagents: a deployment schedule (cron expression + timezone) is required by commandem policy (D5 is specifically about hosted cron)")
	}
	if p.Schedule.Expression == "" || p.Schedule.Timezone == "" {
		return nil, errors.New("managedagents: deployment schedule requires both expression and timezone")
	}
	if p.Name == "" {
		return nil, errors.New("managedagents: deployment name is required")
	}
	if p.Agent == nil {
		return nil, errors.New("managedagents: deployment agent is required")
	}
	if p.EnvironmentID == "" {
		return nil, errors.New("managedagents: deployment environment_id is required")
	}
	if len(p.InitialEvents) == 0 {
		return nil, errors.New("managedagents: deployment initial_events requires at least one user.message or user.define_outcome event")
	}
	metadata := map[string]string{}
	for k, v := range p.Metadata {
		metadata[k] = v
	}
	metadata[MetadataDailyBudgetCentsKey] = strconv.FormatInt(p.DailyBudgetCents, 10)
	body := map[string]any{
		"name":           p.Name,
		"agent":          p.Agent,
		"environment_id": p.EnvironmentID,
		"initial_events": p.InitialEvents,
		"budget":         p.Budget,
		"metadata":       metadata,
		"schedule": map[string]any{
			"type":       "cron",
			"expression": p.Schedule.Expression,
			"timezone":   p.Schedule.Timezone,
		},
	}
	if p.Description != "" {
		body["description"] = p.Description
	}
	if len(p.VaultIDs) > 0 {
		body["vault_ids"] = p.VaultIDs
	}
	if len(p.Resources) > 0 {
		body["resources"] = p.Resources
	}
	var d Deployment
	if err := c.do(ctx, http.MethodPost, "/v1/deployments", body, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// ListDeploymentsOptions filters ListDeployments (api/beta/deployments/list
// query parameters).
type ListDeploymentsOptions struct {
	AgentID         string
	Status          string // "active" | "paused"; empty = both. Mutually exclusive with IncludeArchived per the API's own doc ("the two cannot be combined").
	IncludeArchived bool
	CreatedAtGTE    *time.Time
	CreatedAtLTE    *time.Time
	Limit           int
}

type listDeploymentsResponse struct {
	Data     []Deployment `json:"data"`
	NextPage *string      `json:"next_page"`
}

// ListDeployments returns GET /v1/deployments, auto-following next_page.
func (c *Client) ListDeployments(ctx context.Context, opts ListDeploymentsOptions) ([]Deployment, error) {
	q := url.Values{}
	if opts.AgentID != "" {
		q.Set("agent_id", opts.AgentID)
	}
	if opts.Status != "" {
		q.Set("status", opts.Status)
	}
	if opts.IncludeArchived {
		q.Set("include_archived", "true")
	}
	if opts.CreatedAtGTE != nil {
		q.Set("created_at[gte]", opts.CreatedAtGTE.UTC().Format(time.RFC3339))
	}
	if opts.CreatedAtLTE != nil {
		q.Set("created_at[lte]", opts.CreatedAtLTE.UTC().Format(time.RFC3339))
	}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	path := "/v1/deployments"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var all []Deployment
	for {
		var page listDeploymentsResponse
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.NextPage == nil || *page.NextPage == "" {
			break
		}
		q.Set("page", *page.NextPage)
		path = "/v1/deployments?" + q.Encode()
	}
	return all, nil
}

// GetDeployment sends GET /v1/deployments/{id}.
func (c *Client) GetDeployment(ctx context.Context, id string) (*Deployment, error) {
	if id == "" {
		return nil, errors.New("managedagents: deployment id is required")
	}
	var d Deployment
	if err := c.do(ctx, http.MethodGet, "/v1/deployments/"+url.PathEscape(id), nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// UpdateDeploymentParams is the request body for UpdateDeployment. A nil
// field is OMITTED from the request (left unchanged server-side, matching
// the Agent-update convention this family of endpoints already documents);
// there is deliberately no way to express "clear the budget" or "clear the
// daily cap" through this type -- D5 requires both caps always present, so
// this package exposes no sentinel for removing either (a caller who truly
// wants an uncapped deployment must use the raw request shape directly,
// outside this guarded path).
type UpdateDeploymentParams struct {
	Name             *string
	Description      *string
	Schedule         *ScheduleParams
	BudgetCents      *int64 // the PER-RUN cap, in whole cents; must be > 0 when provided
	DailyBudgetCents *int64 // the DAILY cap, in whole cents; must be > 0 when provided
	// ExtraMetadata is merged over the deployment's EXISTING metadata
	// (fetched fresh via GetDeployment first -- see UpdateDeployment's doc
	// comment for why) whenever any of BudgetCents/DailyBudgetCents/
	// ExtraMetadata is set. A nil map with both budget fields nil sends no
	// metadata change at all.
	ExtraMetadata map[string]string
}

// UpdateDeployment sends POST /v1/deployments/{id}. Refuses (client-side)
// an explicit attempt to zero/clear either budget cap -- see
// UpdateDeploymentParams' doc comment.
//
// METADATA MERGE, DISCLOSED RATHER THAN GUESSED: the API reference does not
// document whether a submitted `metadata` object MERGES with or REPLACES a
// deployment's existing metadata on update (unlike `budget`, which the
// scheduled-deployments guide spells out explicitly: "budget: null on
// update clears it"). Rather than guess, this method -- whenever it needs
// to touch metadata at all -- first GETs the deployment fresh, merges the
// requested change into the FULL existing metadata map, and sends that
// complete map back. This is correct under either semantics (a merge is a
// no-op on the unom changed keys; a replace loses nothing because every key
// was already included), at the cost of one extra GET per metadata-
// touching update.
func (c *Client) UpdateDeployment(ctx context.Context, id string, p UpdateDeploymentParams) (*Deployment, error) {
	if id == "" {
		return nil, errors.New("managedagents: deployment id is required")
	}
	if p.BudgetCents != nil && *p.BudgetCents <= 0 {
		return nil, ErrDeploymentBudgetRequired
	}
	if p.DailyBudgetCents != nil && *p.DailyBudgetCents <= 0 {
		return nil, ErrDeploymentDailyBudgetRequired
	}
	body := map[string]any{}
	if p.Name != nil {
		body["name"] = *p.Name
	}
	if p.Description != nil {
		body["description"] = *p.Description
	}
	if p.Schedule != nil {
		if p.Schedule.Expression == "" || p.Schedule.Timezone == "" {
			return nil, errors.New("managedagents: deployment schedule requires both expression and timezone")
		}
		body["schedule"] = map[string]any{
			"type":       "cron",
			"expression": p.Schedule.Expression,
			"timezone":   p.Schedule.Timezone,
		}
	}
	if p.BudgetCents != nil {
		budget := NewUSDBudget(*p.BudgetCents)
		body["budget"] = budget
	}
	touchesMetadata := p.DailyBudgetCents != nil || len(p.ExtraMetadata) > 0
	if touchesMetadata {
		current, err := c.GetDeployment(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("managedagents: read current metadata before update: %w", err)
		}
		merged := map[string]string{}
		for k, v := range current.Metadata {
			merged[k] = v
		}
		for k, v := range p.ExtraMetadata {
			merged[k] = v
		}
		if p.DailyBudgetCents != nil {
			merged[MetadataDailyBudgetCentsKey] = strconv.FormatInt(*p.DailyBudgetCents, 10)
		}
		body["metadata"] = merged
	}
	var d Deployment
	if err := c.do(ctx, http.MethodPost, "/v1/deployments/"+url.PathEscape(id), body, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// PauseDeployment sends POST /v1/deployments/{id}/pause. Suppresses
// scheduled triggers going forward; a session already running continues,
// and manual runs (RunDeployment) still work while paused. Sets
// paused_reason to {"type":"manual"}.
func (c *Client) PauseDeployment(ctx context.Context, id string) (*Deployment, error) {
	if id == "" {
		return nil, errors.New("managedagents: deployment id is required")
	}
	var d Deployment
	if err := c.do(ctx, http.MethodPost, "/v1/deployments/"+url.PathEscape(id)+"/pause", nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// UnpauseDeployment sends POST /v1/deployments/{id}/unpause. Resumes from
// the next scheduled occurrence; missed triggers are never backfilled.
//
// CALLER DISCIPLINE, NOT ENFORCED HERE: D5's "a daily-cap trip pauses the
// schedule until the owner explicitly resumes it" guardrail depends on
// NOTHING in commandem ever calling this method automatically.
// deploymentguard.go's EnforceDailyCap never calls it (by construction --
// read that function's doc comment); this transport method itself has no
// way to distinguish a manual pause from a cap-trip pause (the raw API
// doesn't either -- see DeploymentPausedReason), so the guardrail's "stays
// paused" half is a property of WHO CALLS THIS METHOD (only an
// explicit, owner-typed `commandem deployment resume`), not of this
// method's own logic.
func (c *Client) UnpauseDeployment(ctx context.Context, id string) (*Deployment, error) {
	if id == "" {
		return nil, errors.New("managedagents: deployment id is required")
	}
	var d Deployment
	if err := c.do(ctx, http.MethodPost, "/v1/deployments/"+url.PathEscape(id)+"/unpause", nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// ArchiveDeployment sends POST /v1/deployments/{id}/archive. TERMINAL: the
// schedule stops permanently and the deployment can no longer be modified
// or unarchived. There is no DeleteDeployment -- the raw API has no DELETE
// endpoint for this resource at all (see the package doc comment); this is
// the method `commandem deployment rm` calls, and it is disclosed to the
// operator there as an irreversible archive, never as an undo-able delete.
func (c *Client) ArchiveDeployment(ctx context.Context, id string) (*Deployment, error) {
	if id == "" {
		return nil, errors.New("managedagents: deployment id is required")
	}
	var d Deployment
	if err := c.do(ctx, http.MethodPost, "/v1/deployments/"+url.PathEscape(id)+"/archive", nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// DeploymentRunTrigger is what fired a deployment run: a schedule or an
// explicit manual call (RunDeployment).
type DeploymentRunTrigger struct {
	Type        string     `json:"type"` // "schedule" | "manual"
	ScheduledAt *time.Time `json:"scheduled_at,omitempty"`
}

// DeploymentRunError explains why a deployment run never produced a
// session (scheduled-deployments.md "Failure behavior": environment_
// archived_error, agent_archived_error, vault_not_found_error,
// session_rate_limited_error, service_unavailable, and others -- kept as a
// plain string for the same tolerant-decode reason as
// DeploymentPausedReasonError).
type DeploymentRunError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// DeploymentRun is one firing attempt of a deployment -- successful or
// not (scheduled-deployments.md "Deployment runs").
type DeploymentRun struct {
	Type           string               `json:"type"` // "deployment_run"
	ID             string               `json:"id"`
	DeploymentID   string               `json:"deployment_id"`
	TriggerContext DeploymentRunTrigger `json:"trigger_context"`
	SessionID      string               `json:"session_id,omitempty"`
	Error          *DeploymentRunError  `json:"error,omitempty"`
	Agent          DeploymentAgentRef   `json:"agent,omitempty"`
	CreatedAt      time.Time            `json:"created_at,omitempty"`
}

// RunDeployment sends POST /v1/deployments/{id}/run -- a MANUAL firing,
// bypassing the schedule entirely (works even while the deployment is
// paused). Returns the deployment_run record this call created, which
// carries the session_id on success.
func (c *Client) RunDeployment(ctx context.Context, id string) (*DeploymentRun, error) {
	if id == "" {
		return nil, errors.New("managedagents: deployment id is required")
	}
	var r DeploymentRun
	if err := c.do(ctx, http.MethodPost, "/v1/deployments/"+url.PathEscape(id)+"/run", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ListDeploymentRunsOptions filters ListDeploymentRuns.
type ListDeploymentRunsOptions struct {
	// DeploymentID is required by the API (every documented example scopes
	// by it; there is no org-wide deployment_runs listing analogous to
	// ListSessions' org-wide default).
	DeploymentID string
	HasError     *bool
	Limit        int
}

type listDeploymentRunsResponse struct {
	Data     []DeploymentRun `json:"data"`
	NextPage *string         `json:"next_page"`
}

// ListDeploymentRuns sends GET /v1/deployment_runs?deployment_id=...,
// auto-following next_page. This is the AUTHORITATIVE way to discover
// which sessions a given deployment has fired (a fired session's own
// metadata carries nothing commandem stamped on it -- Anthropic creates it
// autonomously, commandem never calls CreateSession for it -- so the
// deployment_run record's session_id field is the only link; see
// deploymentguard.go's DailySpentCents, which reads exactly this).
func (c *Client) ListDeploymentRuns(ctx context.Context, opts ListDeploymentRunsOptions) ([]DeploymentRun, error) {
	if opts.DeploymentID == "" {
		return nil, errors.New("managedagents: deployment_id is required to list deployment runs")
	}
	q := url.Values{}
	q.Set("deployment_id", opts.DeploymentID)
	if opts.HasError != nil {
		q.Set("has_error", strconv.FormatBool(*opts.HasError))
	}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	path := "/v1/deployment_runs?" + q.Encode()
	var all []DeploymentRun
	for {
		var page listDeploymentRunsResponse
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.NextPage == nil || *page.NextPage == "" {
			break
		}
		q.Set("page", *page.NextPage)
		path = "/v1/deployment_runs?" + q.Encode()
	}
	return all, nil
}

// GetDeploymentRun sends GET /v1/deployment_runs/{id}.
func (c *Client) GetDeploymentRun(ctx context.Context, id string) (*DeploymentRun, error) {
	if id == "" {
		return nil, errors.New("managedagents: deployment_run id is required")
	}
	var r DeploymentRun
	if err := c.do(ctx, http.MethodGet, "/v1/deployment_runs/"+url.PathEscape(id), nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
