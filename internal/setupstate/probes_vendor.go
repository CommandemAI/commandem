package setupstate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// maxVendorHTTPBody bounds a single HTTP probe response this file will read
// into memory, mirroring probes_infra.go's maxProbeOutput for exec probes.
const maxVendorHTTPBody = 32 << 10

// readBoundedBody reads at most limit+1 bytes so an oversized body is
// detected rather than silently truncated into something that parses.
func readBoundedBody(r io.Reader, limit int64) ([]byte, bool) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, true
	}
	if int64(len(data)) > limit {
		return data[:limit], true
	}
	return data, false
}

// vendorHTTPClient returns the given client or a default one that never
// follows a redirect -- a credential-bearing request must not be replayed
// against a redirect target outside the caller's control. Mirrors
// internal/provider's request() CheckRedirect policy.
func vendorHTTPClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// classifyVendorHTTPError turns a transport-level error into one of the
// three non-response outcomes, parent cancellation outranking the probe's
// own deadline exactly like the exec-based runners in this package.
func classifyVendorHTTPError(parent context.Context, ctx context.Context, cancelled, timeout, failed string) string {
	if parent.Err() != nil {
		return cancelled
	}
	if ctx.Err() != nil {
		return timeout
	}
	return failed
}

// ---- Wrangler (Cloudflare) ----

// WranglerStatusEvidence is content-free in-memory evidence, not a persisted
// schema. It never carries the account email, account id or token
// permissions `wrangler whoami --json` also returns.
type WranglerStatusEvidence struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

func wranglerUnknown(reason string) WranglerStatusEvidence {
	return WranglerStatusEvidence{State: "unknown", Reason: reason}
}

// ParseWranglerWhoami accepts only the documented `wrangler whoami --json`
// shape. Verified 2026-10-21 against the installed wrangler 4.122.0 CLI: a
// real signed-in `wrangler whoami --json` run printed
// {"loggedIn":true,"authType":...,"email":...,"accounts":[...],
// "tokenPermissions":[...]} on stdout with exit 0. The signed-out shape is
// not captured from a real run (logging this installation out was out of
// scope), so it is read from wrangler's own bundled source instead:
// wrangler-dist/cli.js's src/user/whoami.ts throws
// createFatalError({loggedIn:false}, true, ...) when --json is set and no
// user is found, which src/cli.ts's handle-errors path turns into
// `logger.log(e.message)` (a JsonFriendlyFatalError's message IS the
// JSON.stringify'd payload) -- i.e. logger2.json's own `console.log`, so the
// printed text is plain `{"loggedIn":false}` on stdout. `wrangler whoami
// --help` documents the matching exit-code contract directly: "Return user
// information as JSON. Exits with a non-zero status if not authenticated."
// So unlike gh (whose JSON path always exits 0), a nonzero wrangler exit can
// itself be part of a valid, parseable outcome; WranglerProbeRunner reads
// this parser's result before it judges the exit code.
func ParseWranglerWhoami(data []byte) WranglerStatusEvidence {
	invalid := wranglerUnknown("wrangler_status_invalid")
	if len(data) > maxProbeOutput || !utf8.Valid(data) {
		return invalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return invalid
	}
	var loggedIn *bool
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return invalid
		}
		key, ok := token.(string)
		if !ok {
			return invalid
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return invalid
		}
		if !strings.EqualFold(key, "loggedIn") {
			// authType/email/accounts/tokenPermissions, and any future
			// field, are read (to stay a valid decode) but never kept --
			// this probe reports signed-in/out only, never an identity.
			continue
		}
		if loggedIn != nil {
			return invalid
		}
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			return invalid
		}
		var v bool
		if json.Unmarshal(raw, &v) != nil {
			return invalid
		}
		loggedIn = &v
	}
	if last, err := d.Token(); err != nil || last != json.Delim('}') {
		return invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid
	}
	if loggedIn == nil {
		return invalid
	}
	if *loggedIn {
		return WranglerStatusEvidence{State: "ok", Reason: "wrangler_whoami_logged_in"}
	}
	return WranglerStatusEvidence{State: "needs_attention", Reason: "wrangler_whoami_logged_out"}
}

// WranglerProbeRunner has no implicit PATH lookup or inherited environment,
// matching GHProbeRunner/AWSProbeRunner in probes_infra.go/probes_aws.go.
// Callers must supply both; there is no collector wired to this yet.
type WranglerProbeRunner struct {
	Binary  string
	Env     []string
	Timeout time.Duration
}

func (r WranglerProbeRunner) Probe(parent context.Context) WranglerStatusEvidence {
	if parent.Err() != nil {
		return wranglerUnknown("wrangler_probe_cancelled")
	}
	if !filepath.IsAbs(r.Binary) || r.Env == nil {
		return wranglerUnknown("wrangler_probe_unavailable")
	}
	deadline := r.Timeout
	if deadline <= 0 || deadline > DefaultProbeTimeout {
		deadline = DefaultProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	command := exec.CommandContext(ctx, r.Binary, "whoami", "--json")
	command.Env = r.Env
	var output boundedProbeOutput
	command.Stdout = &output
	command.Stderr = io.Discard
	command.WaitDelay = 100 * time.Millisecond
	err := command.Run()
	if ctx.Err() != nil {
		if parent.Err() != nil {
			return wranglerUnknown("wrangler_probe_cancelled")
		}
		return wranglerUnknown("wrangler_probe_timeout")
	}
	// See probes_infra.go's matching comment: ErrWaitDelay only ever fires
	// after a successful exit, so under load it is a scheduling delay
	// signaling "done", never a real wrangler failure.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if output.overflow {
		return wranglerUnknown("wrangler_status_invalid")
	}
	result := ParseWranglerWhoami(output.data)
	if result.Reason == "wrangler_status_invalid" && err != nil {
		// No parseable body AND a real process failure (crash, bad flags,
		// an unreachable Cloudflare API): a genuine probe failure, distinct
		// from the documented "exits nonzero but still prints {"loggedIn":
		// false}" signed-out contract above, which never reaches this line
		// because its Reason is "wrangler_whoami_logged_out", not
		// "wrangler_status_invalid".
		return wranglerUnknown("wrangler_probe_failed")
	}
	return result
}

// ---- Notion ----

// NotionStatusEvidence is content-free in-memory evidence. It never carries
// the Notion token, workspace name, or any field from the users/me body
// beyond the bare "is this a well-formed user object" check.
type NotionStatusEvidence struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

func notionUnknown(reason string) NotionStatusEvidence {
	return NotionStatusEvidence{State: "unknown", Reason: reason}
}

const notionAPIVersion = "2022-06-28"

// isNotionUserObject admits only a well-formed `GET /v1/users/me` success
// body: a JSON object whose "object" field is the literal string "user"
// (the shape Notion's API documents for this endpoint). A 200 status code
// alone is never readiness evidence by itself, matching this package's gh
// parser's "exit success alone is never readiness evidence" discipline.
func isNotionUserObject(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return false
	}
	sawUser := false
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return false
		}
		key, ok := token.(string)
		if !ok {
			return false
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil {
			return false
		}
		if key == "object" {
			var v string
			if json.Unmarshal(raw, &v) != nil || v != "user" {
				return false
			}
			sawUser = true
		}
	}
	if last, err := d.Token(); err != nil || last != json.Delim('}') {
		return false
	}
	if _, err := d.Token(); err != io.EOF {
		return false
	}
	return sawUser
}

// NotionProbeRunner calls GET {BaseURL}/users/me. The token is sent only in
// the Authorization header of that one request; it is never logged, never
// echoed into NotionStatusEvidence, and this runner performs no other
// request. BaseURL defaults to the real Notion API and is overridable so
// tests can point it at an httptest.Server; Token being empty is the
// "not yet configured" case and this Probe refuses to run at all rather
// than send an empty bearer credential.
type NotionProbeRunner struct {
	BaseURL string
	Token   string
	Timeout time.Duration
	Client  *http.Client
}

func (r NotionProbeRunner) Probe(parent context.Context) NotionStatusEvidence {
	if strings.TrimSpace(r.Token) == "" {
		return NotionStatusEvidence{State: "not_configured", Reason: "notion_token_not_configured"}
	}
	base := r.BaseURL
	if base == "" {
		base = "https://api.notion.com/v1"
	}
	deadline := r.Timeout
	if deadline <= 0 || deadline > DefaultProbeTimeout {
		deadline = DefaultProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/users/me", nil)
	if err != nil {
		return notionUnknown("notion_probe_failed")
	}
	req.Header.Set("Authorization", "Bearer "+r.Token)
	req.Header.Set("Notion-Version", notionAPIVersion)
	req.Header.Set("Accept", "application/json")
	resp, err := vendorHTTPClient(r.Client).Do(req)
	if err != nil {
		return notionUnknown(classifyVendorHTTPError(parent, ctx, "notion_probe_cancelled", "notion_probe_timeout", "notion_probe_failed"))
	}
	defer resp.Body.Close()
	body, overflow := readBoundedBody(resp.Body, maxVendorHTTPBody)
	switch resp.StatusCode {
	case http.StatusOK:
		if overflow || !utf8.Valid(body) || !isNotionUserObject(body) {
			return notionUnknown("notion_response_invalid")
		}
		return NotionStatusEvidence{State: "ok", Reason: "notion_users_me_ok"}
	case http.StatusUnauthorized, http.StatusForbidden:
		return NotionStatusEvidence{State: "needs_attention", Reason: "notion_unauthorized"}
	default:
		return notionUnknown("notion_unexpected_status")
	}
}

// ---- Linear ----

// LinearStatusEvidence is content-free in-memory evidence. It never carries
// the Linear API key or any field of the `viewer` response beyond the bare
// presence of a nonempty id.
type LinearStatusEvidence struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

func linearUnknown(reason string) LinearStatusEvidence {
	return LinearStatusEvidence{State: "unknown", Reason: reason}
}

const linearViewerQuery = `{"query":"{ viewer { id } }"}`

// linearViewerIDPresent admits only a GraphQL response with a nonempty
// data.viewer.id and no populated "errors" array -- a 200 status code alone
// is never readiness evidence, matching the other probes in this file.
func linearViewerIDPresent(data []byte) bool {
	var r struct {
		Data *struct {
			Viewer *struct {
				ID string `json:"id"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(data, &r) != nil {
		return false
	}
	if len(r.Errors) > 0 {
		return false
	}
	return r.Data != nil && r.Data.Viewer != nil && strings.TrimSpace(r.Data.Viewer.ID) != ""
}

// LinearProbeRunner POSTs one fixed, read-only GraphQL query (`{ viewer {
// id } }`) to BaseURL. The API key is sent only in the Authorization header
// of that one request (Linear's own documented convention: the bare key,
// no "Bearer " prefix), never logged or echoed into LinearStatusEvidence.
// BaseURL defaults to the real Linear API and is overridable so tests can
// point it at an httptest.Server; APIKey being empty is the "not yet
// configured" case and this Probe refuses to run at all.
type LinearProbeRunner struct {
	BaseURL string
	APIKey  string
	Timeout time.Duration
	Client  *http.Client
}

func (r LinearProbeRunner) Probe(parent context.Context) LinearStatusEvidence {
	if strings.TrimSpace(r.APIKey) == "" {
		return LinearStatusEvidence{State: "not_configured", Reason: "linear_api_key_not_configured"}
	}
	base := r.BaseURL
	if base == "" {
		base = "https://api.linear.app/graphql"
	}
	deadline := r.Timeout
	if deadline <= 0 || deadline > DefaultProbeTimeout {
		deadline = DefaultProbeTimeout
	}
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base, strings.NewReader(linearViewerQuery))
	if err != nil {
		return linearUnknown("linear_probe_failed")
	}
	req.Header.Set("Authorization", r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := vendorHTTPClient(r.Client).Do(req)
	if err != nil {
		return linearUnknown(classifyVendorHTTPError(parent, ctx, "linear_probe_cancelled", "linear_probe_timeout", "linear_probe_failed"))
	}
	defer resp.Body.Close()
	body, overflow := readBoundedBody(resp.Body, maxVendorHTTPBody)
	switch resp.StatusCode {
	case http.StatusOK:
		if overflow || !utf8.Valid(body) || !linearViewerIDPresent(body) {
			return linearUnknown("linear_response_invalid")
		}
		return LinearStatusEvidence{State: "ok", Reason: "linear_viewer_ok"}
	case http.StatusUnauthorized, http.StatusForbidden:
		return LinearStatusEvidence{State: "needs_attention", Reason: "linear_unauthorized"}
	default:
		return linearUnknown("linear_unexpected_status")
	}
}
