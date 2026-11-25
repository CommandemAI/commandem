// Package termshare holds the shared contract for smart terminals: the wire
// vocabulary (asserted against contract/vocab.json) and the content-free
// access log. Every read of a terminal's text by an agent leaves a receipt
// here; the receipt never contains the text.
package termshare

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Wire vocabulary. contract/vocab.json is the source of truth.
var (
	Origins           = []string{"owner", "agent"}
	IntegrationStates = []string{"active", "missing", "unsupported_shell", "disabled"}
	MarkKinds         = []string{"A", "B", "C", "D"}
	RequestKinds      = []string{"run", "type"}
	RequestOutcomes   = []string{"pending", "allowed", "denied", "expired", "refused", "failed"}
	CheckActions      = []string{"run", "paste", "blocked"}
	AccessKinds       = []string{AccessList, AccessRead, AccessBlocks, AccessRunRequest, AccessTypeRequest}
	AccessResults     = []string{ResultServed, ResultRefused}
	AllowReasons      = []string{"owner_click", "full_mode_auto"}
	// CheckReasons are every reason string `terminal check` may return: the
	// refusal reasons plus the explanatory codes that are not refusals.
	CheckReasons   = append(append([]string(nil), RefusalReasons...), "policy_ask", "source_repo", "prompt_unknown", "already_decided", "not_simple")
	RefusalReasons = []string{"not_shared", "plan_mode", "unattended", "plugin", "policy_deny",
		"restricted_project", "multiline", "control_chars", "too_long", "rate_limited", "expired",
		"tab_gone", "not_at_prompt", "sandboxed"}
)

const (
	AccessList        = "list"
	AccessRead        = "read"
	AccessBlocks      = "blocks"
	AccessRunRequest  = "run_request"
	AccessTypeRequest = "type_request"

	ResultServed  = "served"
	ResultRefused = "refused"

	// AccessCap is the most receipt lines kept.
	AccessCap = 5000
	// SchemaVersion of terminal-access.jsonl rows and request files.
	SchemaVersion = 1
)

// Requester identifies who asked. Verified is true only when the requesting
// chat proxy matched a live chat_processes.json row for the same project.
type Requester struct {
	Agent    string `json:"agent"`
	Lane     string `json:"lane"`
	Via      string `json:"via"` // "cli" or "mcp"
	Verified bool   `json:"verified"`
}

// Access is one receipt row. It has no field that can hold terminal text.
type Access struct {
	SchemaVersion int       `json:"schema_version"`
	At            string    `json:"at"`
	Kind          string    `json:"kind"`
	Project       string    `json:"project"`
	Tab           string    `json:"tab"`
	TabOrigin     string    `json:"tab_origin"`
	Requester     Requester `json:"requester"`
	Result        string    `json:"result"`
	Reason        string    `json:"reason"`
	// Unattended is true when the request came from an unattended agent run
	// (COMMANDEM_AGENT_RUN set). Additive field.
	Unattended bool   `json:"unattended"`
	Lines      int    `json:"lines"`
	Bytes      int    `json:"bytes"`
	Redactions int    `json:"redactions"`
	SHA256     string `json:"sha256"`
}

// RequestOutcome is the app-written outcome file for a staged request
// (contract/terminal-request-outcome-golden.json).
type RequestOutcome struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	Outcome       string `json:"outcome"`
	Tab           string `json:"tab,omitempty"`
	DecidedAt     string `json:"decided_at"`
	Source        string `json:"source"`
	Reason        string `json:"reason,omitempty"`
}

// AccessPath is terminal-access.jsonl under the support directory.
func AccessPath() string { return support.Path("terminal-access.jsonl") }

// NewAccess builds a receipt for text that was (or would be) returned. Only
// the size, line count and SHA-256 of text are kept; the text is dropped.
func NewAccess(kind, project, tab, tabOrigin, text string) Access {
	a := Access{
		SchemaVersion: SchemaVersion,
		At:            time.Now().UTC().Format(time.RFC3339),
		Kind:          kind,
		Project:       project,
		Tab:           tab,
		TabOrigin:     tabOrigin,
	}
	if text != "" {
		sum := sha256.Sum256([]byte(text))
		a.SHA256 = hex.EncodeToString(sum[:])
		a.Bytes = len(text)
		a.Lines = strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
	}
	return a
}

func in(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// AppendAccess writes one receipt (0600, capped at AccessCap lines). Kind,
// result, reason, origin and via must come from the vocabulary, so a caller
// cannot smuggle free text into the log through those fields.
func AppendAccess(a Access) error {
	if !in(AccessKinds, a.Kind) {
		return fmt.Errorf("terminal access: unknown kind %q", a.Kind)
	}
	if !in(AccessResults, a.Result) {
		return fmt.Errorf("terminal access: unknown result %q", a.Result)
	}
	if a.Reason != "" && !in(RefusalReasons, a.Reason) && !in(AllowReasons, a.Reason) {
		return fmt.Errorf("terminal access: reason %q is not in the vocabulary", a.Reason)
	}
	if a.TabOrigin != "" && !in(Origins, a.TabOrigin) {
		return fmt.Errorf("terminal access: unknown tab origin %q", a.TabOrigin)
	}
	if a.Requester.Via != "" && a.Requester.Via != "cli" && a.Requester.Via != "mcp" {
		return fmt.Errorf("terminal access: unknown channel %q", a.Requester.Via)
	}
	if a.SchemaVersion == 0 {
		a.SchemaVersion = SchemaVersion
	}
	if a.At == "" {
		a.At = time.Now().UTC().Format(time.RFC3339)
	}
	path := AccessPath()
	if path == "" {
		return errors.New("terminal access: no support directory")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	line, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(path, line, 0o600, AccessCap)
}
