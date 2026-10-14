// Package managedagents is a stdlib-only HTTP client for Anthropic's Claude
// Managed Agents API (platform.claude.com/docs/en/managed-agents), the
// execution surface design-agent-builder.md section 5 folds into
// commandem's fleet via internal/execsurface. Per the project's no-SDK
// doctrine (CLAUDE.md Dependencies), this package shells no provider SDK: it
// is net/http + encoding/json only.
//
// Every shape here was verified against platform.claude.com on 2026-10-13
// (the "accessed 2026-10-13" date in design-agent-builder.md section 5.1);
// see that section for the URLs and for corrections this package made to the
// design doc's first draft (most notably: session creation also requires an
// environment_id the draft never named, the session budget is a nested
// {type, max_list_cost: {amount, currency}} object rather than a flat cents
// integer, and the event stream has no documented Last-Event-ID resume --
// reconnecting is "open a new stream, separately list history, dedupe by
// event id", which is what Deduper + FollowSession implement).
//
// Scope note: this package is the M1 unit only (design-agent-builder.md
// section 8, Phase 4). It owns the transport, the agent/session/event
// shapes needed to drive it, and the conflict/budget/credential guardrails
// called out in that unit's acceptance tests. Mapping sessions onto
// commandem's agents.AgentRun phases (ManagedSurface) is M2; the
// fleet/enqueue/kill verb wiring is M3. Both are out of scope here.
package managedagents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
)

const (
	// DefaultBaseURL is Anthropic's production API host. Every Managed
	// Agents path in this package is rooted here unless a Client
	// overrides BaseURL (tests point it at an httptest server).
	DefaultBaseURL = "https://api.anthropic.com"

	// apiVersion is the anthropic-version header value every request in
	// this package sends, pinned to the version documented for Managed
	// Agents on 2026-10-13.
	apiVersion = "2023-06-01"

	// betaHeader is the anthropic-beta header value that unlocks Managed
	// Agents. Both this and apiVersion are sent on every request this
	// package makes, including the SSE stream -- the M1 acceptance
	// requirement "the beta header and version are sent" holds for the
	// whole client, not only the JSON endpoints.
	betaHeader = "managed-agents-2026-04-01"

	// maxResponseBytes bounds a single non-streaming response body this
	// package will read into memory, mirroring internal/provider's
	// request() cap. Managed Agents resource bodies (an agent, a
	// session, one page of events) are small; this is a safety bound,
	// not an expected size.
	maxResponseBytes = 8 << 20
)

// CredentialSource resolves the Managed Agents API key at request time. It
// is injected into Client rather than held as a plain string so the key is
// never carried in Client's own fields across its lifetime, only fetched
// fresh for each call -- matching internal/provider's "secrets resolve only
// at request time" contract. A CredentialSource's Resolve must never log or
// wrap the key into an error.
type CredentialSource interface {
	Resolve(ctx context.Context) (string, error)
}

// envCredentialNamePattern matches internal/provider's envName convention
// exactly (CLAUDE.md "API provider registry": credential_ref is "an
// environment variable name or keychain:item").
var envCredentialNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// EnvCredential resolves an API key from the named environment variable at
// request time. It is the bare (non-"keychain:"-prefixed) half of the
// provider registry's credential_ref convention.
type EnvCredential string

// Resolve implements CredentialSource.
func (e EnvCredential) Resolve(ctx context.Context) (string, error) {
	name := string(e)
	if !envCredentialNamePattern.MatchString(name) {
		return "", errors.New("managedagents: invalid environment credential reference")
	}
	v := os.Getenv(name)
	if v == "" {
		return "", errors.New("managedagents: credential environment variable is unset or empty")
	}
	return v, nil
}

// KeychainCredential resolves an API key from a named Keychain item via an
// injected reader, matching the provider registry's "keychain:<item>"
// credential_ref form. The reader is injected (rather than this package
// shelling `security` or linking CGO itself) so managedagents stays
// platform-neutral; callers on macOS can pass internal/provider's Keychain
// reader, and tests pass a fake with no real Keychain access.
type KeychainCredential struct {
	Item string
	Read func(item string) (string, error)
}

// Resolve implements CredentialSource.
func (k KeychainCredential) Resolve(ctx context.Context) (string, error) {
	item := strings.TrimSpace(k.Item)
	if item == "" || strings.ContainsAny(item, "\r\n") {
		return "", errors.New("managedagents: invalid Keychain credential reference")
	}
	if k.Read == nil {
		return "", errors.New("managedagents: Keychain credential requested but no reader is configured")
	}
	v, err := k.Read(item)
	if err != nil {
		// The reader's own error may name the item; it must never carry
		// the secret value, which this function never saw a reason to
		// include in the first place.
		return "", fmt.Errorf("managedagents: resolve Keychain credential: %w", err)
	}
	if v == "" {
		return "", errors.New("managedagents: Keychain credential is empty")
	}
	return v, nil
}

// ParseCredentialRef turns a provider-registry-style credential_ref string
// (CLAUDE.md "API provider registry": a bare environment variable name, or
// "keychain:<item>") into a CredentialSource, resolved lazily at request
// time. keychainReader may be nil when the caller never expects a
// "keychain:" ref; a "keychain:" ref then fails fast at Resolve time with a
// clear error instead of the zero value silently never producing a key.
func ParseCredentialRef(ref string, keychainReader func(item string) (string, error)) (CredentialSource, error) {
	if strings.HasPrefix(ref, "keychain:") {
		item := strings.TrimSpace(strings.TrimPrefix(ref, "keychain:"))
		if item == "" {
			return nil, errors.New("managedagents: empty keychain credential reference")
		}
		return KeychainCredential{Item: item, Read: keychainReader}, nil
	}
	if !envCredentialNamePattern.MatchString(ref) {
		return nil, errors.New("managedagents: credential_ref must be an environment variable name or keychain:item")
	}
	return EnvCredential(ref), nil
}

// Client is a stdlib HTTP client for the Managed Agents API. The zero value
// is not ready to use; construct with NewClient.
type Client struct {
	// BaseURL roots every request. Defaults to DefaultBaseURL; tests
	// point it at an httptest.Server.
	BaseURL string

	// Credential resolves the x-api-key value at request time.
	Credential CredentialSource

	// HTTPClient performs the actual round trip. Deliberately has no
	// default Timeout: the SSE event stream (events.go) can legitimately
	// stay open for the life of a long session, so a fixed Client-wide
	// timeout would sever it. Callers that want a deadline on a
	// non-streaming call should pass a context with one; NewClient's
	// default has no timeout of its own for exactly this reason.
	HTTPClient *http.Client
}

// NewClient builds a Client against DefaultBaseURL using cred to resolve
// the API key at request time.
func NewClient(cred CredentialSource) *Client {
	return &Client{BaseURL: DefaultBaseURL, Credential: cred, HTTPClient: &http.Client{}}
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return DefaultBaseURL
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// newRequest builds a request against path (which must start with "/"),
// setting the three headers every Managed Agents call needs: x-api-key
// (resolved fresh from Credential), anthropic-version, and anthropic-beta.
// It never logs or returns the resolved key; a Credential.Resolve failure
// is wrapped with context that names no secret.
func (c *Client) newRequest(ctx context.Context, method, path string, body []byte) (*http.Request, error) {
	if c.Credential == nil {
		return nil, errors.New("managedagents: no Credential configured")
	}
	key, err := c.Credential.Resolve(ctx)
	if err != nil {
		return nil, fmt.Errorf("managedagents: resolve credential: %w", err)
	}
	if key == "" {
		return nil, errors.New("managedagents: resolved credential is empty")
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL()+path, reader)
	if err != nil {
		return nil, errors.New("managedagents: cannot construct request")
	}
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", apiVersion)
	req.Header.Set("anthropic-beta", betaHeader)
	if body != nil {
		req.Header.Set("content-type", "application/json")
	}
	return req, nil
}

// do performs a non-streaming JSON request/response round trip: marshal
// body (if any), send with the standard headers, decode a 409 into
// *ConflictError, any other >=300 into *APIError, else decode the response
// into out (which may be nil to discard the body).
func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var raw []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("managedagents: encode request body: %w", err)
		}
		raw = b
	}
	req, err := c.newRequest(ctx, method, path, raw)
	if err != nil {
		return err
	}
	req.Header.Set("accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("managedagents: request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("managedagents: read response: %w", err)
	}
	if len(respBody) > maxResponseBytes {
		return fmt.Errorf("managedagents: response exceeds %d bytes", maxResponseBytes)
	}
	if resp.StatusCode == http.StatusConflict {
		return &ConflictError{Status: resp.StatusCode, apiMessage: apiErrorMessage(respBody, req.Header.Get("x-api-key"))}
	}
	if resp.StatusCode >= 300 {
		return &APIError{StatusCode: resp.StatusCode, Message: apiErrorMessage(respBody, req.Header.Get("x-api-key"))}
	}
	if out == nil || len(respBody) == 0 {
		return nil
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("managedagents: decode response: %w", err)
	}
	return nil
}

// APIError is returned for any non-2xx, non-409 response. Message is taken
// from the API's own {"error":{"message":...}} envelope when present, else
// a short prefix of the raw body; neither ever carries the request's
// credential, which this type never sees.
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("managedagents: HTTP %d: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("managedagents: HTTP %d", e.StatusCode)
}

// ConflictError is returned for a 409 response: an optimistic-concurrency
// version mismatch on an agent update (section 5.1: "a 409 on a stale
// version surfaces as a typed conflict error"). Resource and ID are filled
// in by the calling method (e.g. UpdateAgent) once it knows what it was
// updating; callers should use errors.As(err, &ce) rather than a status-code
// comparison so a future non-agent conflict source stays typed the same way.
type ConflictError struct {
	Resource   string // e.g. "agent"
	ID         string
	Status     int
	apiMessage string
}

func (e *ConflictError) Error() string {
	resource := e.Resource
	if resource == "" {
		resource = "resource"
	}
	id := e.ID
	if id == "" {
		id = "<unknown>"
	}
	msg := fmt.Sprintf("managedagents: %s %q: version conflict (HTTP %d); re-read and retry", resource, id, e.Status)
	if e.apiMessage != "" {
		msg += ": " + e.apiMessage
	}
	return msg
}

// apiErrorMessage best-effort extracts Anthropic's standard error envelope
// ({"type":"error","error":{"type":"...","message":"..."}}); falling back to
// a bounded raw-body excerpt when the body doesn't match it. Resolved
// per-request credentials are removed before excerpts are truncated.
func apiErrorMessage(body []byte, credentials ...string) string {
	redact := func(message string) string {
		for _, credential := range credentials {
			if credential != "" {
				message = strings.ReplaceAll(message, credential, "[redacted]")
			}
		}
		return message
	}
	var env struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err == nil && env.Error.Message != "" {
		if env.Error.Type != "" {
			return redact(env.Error.Type + ": " + env.Error.Message)
		}
		return redact(env.Error.Message)
	}
	s := redact(strings.TrimSpace(string(body)))
	const maxLen = 500
	if len(s) > maxLen {
		s = s[:maxLen] + "..."
	}
	return s
}
