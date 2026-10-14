package managedagents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// Agent is a Managed Agents agent resource, as returned by create/get/
// update. Fields not needed by this package's own acceptance tests (the
// full tool/skill/mcp_server/multiagent shapes) are kept as json.RawMessage
// rather than fully modeled here: compiling commandem's own agentdef into
// those request shapes is internal/agentdef/compile's job (unit A3), and
// mapping a session's agent snapshot is ManagedSurface's (unit M2). This
// package only needs to round-trip them and read id/version/name/model.
type Agent struct {
	ID          string            `json:"id"`
	Type        string            `json:"type"`
	Name        string            `json:"name"`
	Model       ModelConfig       `json:"model"`
	System      *string           `json:"system,omitempty"`
	Description *string           `json:"description,omitempty"`
	Tools       []json.RawMessage `json:"tools,omitempty"`
	Skills      []json.RawMessage `json:"skills,omitempty"`
	MCPServers  []json.RawMessage `json:"mcp_servers,omitempty"`
	Multiagent  json.RawMessage   `json:"multiagent,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	Version     int               `json:"version"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
	ArchivedAt  *time.Time        `json:"archived_at,omitempty"`
}

// ModelConfig is the object form of an agent's "model" field. Model also
// accepts a bare model-id string on the wire (agent-setup.md: "Accepts a
// model ID string or an object"); CreateAgentParams.Model and
// UpdateAgentParams's "model" field both accept either form (a string or a
// ModelConfig) since this package marshals whatever was supplied verbatim.
type ModelConfig struct {
	ID           string `json:"id"`
	Effort       any    `json:"effort,omitempty"` // a level string ("low".."max") or {"type": "..."}
	Speed        string `json:"speed,omitempty"`
	InferenceGeo string `json:"inference_geo,omitempty"`
}

// CreateAgentParams is the request body for CreateAgent. Name and Model are
// required by the API (agent-setup.md); everything else is optional and
// omitted from the request when zero/nil, matching the API's
// omit-means-unset semantics for create (there is no update-style
// null-to-clear subtlety on create, since there is nothing stored yet to
// clear).
type CreateAgentParams struct {
	Name        string
	Model       any // model ID string, or ModelConfig
	System      string
	Description string
	Tools       []any
	Skills      []any
	MCPServers  []any
	Multiagent  any
	Metadata    map[string]string
}

// CreateAgent sends POST /v1/agents. The response echoes the stored config
// with id, type, version (starting at 1) and the created_at/updated_at
// timestamps filled in (agent-setup.md "Create an agent").
func (c *Client) CreateAgent(ctx context.Context, p CreateAgentParams) (*Agent, error) {
	if p.Name == "" {
		return nil, errors.New("managedagents: agent name is required")
	}
	if p.Model == nil {
		return nil, errors.New("managedagents: agent model is required")
	}
	body := map[string]any{
		"name":  p.Name,
		"model": p.Model,
	}
	if p.System != "" {
		body["system"] = p.System
	}
	if p.Description != "" {
		body["description"] = p.Description
	}
	if len(p.Tools) > 0 {
		body["tools"] = p.Tools
	}
	if len(p.Skills) > 0 {
		body["skills"] = p.Skills
	}
	if len(p.MCPServers) > 0 {
		body["mcp_servers"] = p.MCPServers
	}
	if p.Multiagent != nil {
		body["multiagent"] = p.Multiagent
	}
	if len(p.Metadata) > 0 {
		body["metadata"] = p.Metadata
	}
	var a Agent
	if err := c.do(ctx, http.MethodPost, "/v1/agents", body, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// GetAgent sends GET /v1/agents/{id}.
func (c *Client) GetAgent(ctx context.Context, id string) (*Agent, error) {
	if id == "" {
		return nil, errors.New("managedagents: agent id is required")
	}
	var a Agent
	if err := c.do(ctx, http.MethodGet, "/v1/agents/"+url.PathEscape(id), nil, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// UpdateAgentParams is the request body for UpdateAgent.
//
// Version is optimistic-concurrency per agent-setup.md "Update semantics":
// supplying it means the update only applies if the agent's stored version
// still matches, and a mismatch returns a 409 (surfaced here as
// *ConflictError, not a bare status code, per the M1 acceptance test).
// Omitting it (nil) applies the update unconditionally -- last write wins,
// no error to either caller -- which fits a declarative apply loop that
// owns the agent, not an interactive caller that just read a version.
//
// Fields carries every field to change, keyed by the API's own field names
// ("name", "model", "system", "description", "tools", "mcp_servers",
// "skills", "multiagent", "metadata"). A field absent from Fields is left
// untouched server-side (omitted fields are preserved); a field present
// with an explicit nil value clears it where the API allows clearing
// (system, description, tools, mcp_servers, skills, multiagent -- never
// model or name, which the API refuses to clear). This map shape, rather
// than named optional struct fields, is deliberate: Go's typed zero value
// can't distinguish "omit this field" from "clear it to null", and the
// update semantics need exactly that distinction field by field.
type UpdateAgentParams struct {
	Version *int
	Fields  map[string]any
}

// UpdateAgent sends POST /v1/agents/{id}. A 409 (stale Version) comes back
// as *ConflictError with Resource "agent" and ID set, so callers can
// errors.As it rather than compare status codes.
func (c *Client) UpdateAgent(ctx context.Context, id string, p UpdateAgentParams) (*Agent, error) {
	if id == "" {
		return nil, errors.New("managedagents: agent id is required")
	}
	body := map[string]any{}
	for k, v := range p.Fields {
		body[k] = v
	}
	if p.Version != nil {
		if *p.Version < 1 {
			return nil, errors.New("managedagents: version must be at least 1 when supplied")
		}
		body["version"] = *p.Version
	}
	var a Agent
	err := c.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(id), body, &a)
	if err != nil {
		var ce *ConflictError
		if errors.As(err, &ce) {
			ce.Resource = "agent"
			ce.ID = id
		}
		return nil, err
	}
	return &a, nil
}

// ArchiveAgent sends POST /v1/agents/{id}/archive. Archiving is permanent
// (there is no agent delete, only archive -- agent-setup.md "Agent
// lifecycle"): the agent becomes read-only, new sessions can't reference
// it, and existing sessions keep running.
func (c *Client) ArchiveAgent(ctx context.Context, id string) (*Agent, error) {
	if id == "" {
		return nil, errors.New("managedagents: agent id is required")
	}
	var a Agent
	if err := c.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(id)+"/archive", nil, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// AgentVersion is one entry of an agent's version history
// (GET /v1/agents/{id}/versions).
type AgentVersion struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type listAgentVersionsResponse struct {
	Data     []AgentVersion `json:"data"`
	NextPage *string        `json:"next_page"`
}

// ListAgentVersions returns an agent's full version history, oldest-page
// first, auto-following next_page (the cursor convention documented in
// "Listing sessions"; the versions list endpoint follows the same shared
// pagination contract per agent-setup.md's "List versions").
func (c *Client) ListAgentVersions(ctx context.Context, id string) ([]AgentVersion, error) {
	if id == "" {
		return nil, errors.New("managedagents: agent id is required")
	}
	var all []AgentVersion
	path := "/v1/agents/" + url.PathEscape(id) + "/versions"
	for {
		var page listAgentVersionsResponse
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.NextPage == nil || *page.NextPage == "" {
			break
		}
		path = "/v1/agents/" + url.PathEscape(id) + "/versions?page=" + url.QueryEscape(*page.NextPage)
	}
	return all, nil
}
