package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
)

// handleInbox projects the canonical CLI/MCP review queue to paired clients.
// gatherInbox owns ranking, redaction, and source joins; the web surface does
// not maintain a second interpretation of what needs review.
//
// The response is contract.InboxResponse (internal/contract), the canonical
// Go type contract/schema/inbox.v1.json is generated from -- see
// docs/design-api-contract.md. Previously this built the same three keys as
// an anonymous map[string]any; the named type produces byte-identical JSON
// (same field names, same order is not JSON-significant) and gives the
// payload a schema to drift-test against.
func (s *webServer) handleInbox(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	items, failures := gatherInboxStatus(ctx, time.Now().Add(-48*time.Hour), "", false)
	if items == nil {
		// Found by TestRealHandlerOutputValidatesAgainstContractSchema
		// (docs/design-api-contract.md Deliverable 2): a zero-item inbox
		// returned this field as JSON `null` (a nil Go slice), which
		// fails the generated schema's `"items":{"type":"array"}` and
		// would crash a Swift client decoding into a non-optional
		// `[InboxItem]`. mcpToolInbox (cmd/commandem/mcp.go) already
		// guards this exact case ("[] not null"); matching that
		// established convention here rather than inventing a new one.
		items = []contract.InboxItem{}
	}
	complete := len(failures) == 0
	writeJSON(w, contract.InboxResponse{
		Items:        items,
		Total:        len(items),
		ByKind:       inboxByKind(items),
		Complete:     &complete,
		SourceHealth: inboxSourceHealth(failures),
	})
}

type webInboxDecision struct {
	Kind     string `json:"kind"`
	Ref      string `json:"ref"`
	Decision string `json:"decision"`
}

// webInboxDecisionArgv deliberately supports plans only. Tool approvals keep
// their nonce-protected socket delivery; reviews and finished runs stay
// read-only. Exact argv construction (never a shell) prevents a paired bearer
// token from becoming a general remote execution surface.
func webInboxDecisionArgv(d webInboxDecision) ([]string, string) {
	if d.Kind != "plan" {
		return nil, "only plan items support inbox decisions"
	}
	if !webRunIDRe.MatchString(d.Ref) {
		return nil, "invalid run id"
	}
	switch d.Decision {
	case "approve":
		return []string{"approve", "--run", d.Ref}, ""
	case "deny":
		return []string{"kill", "--run", d.Ref}, ""
	default:
		return nil, "plan decision must be approve or deny"
	}
}

func (s *webServer) handleInboxDecision(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		webJSON(w, http.StatusForbidden,
			webDispatchResponse{Error: "plan decisions are disabled; start `commandem web` with --allow-dispatch to enable them"})
		return
	}
	var d webInboxDecision
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&d); err != nil {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: "invalid JSON"})
		return
	}
	argv, errMsg := webInboxDecisionArgv(d)
	if errMsg != "" {
		webJSON(w, http.StatusBadRequest, webDispatchResponse{Error: errMsg})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.cfg.BinPath, argv...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		webJSON(w, http.StatusConflict, webDispatchResponse{Error: message})
		return
	}
	webJSON(w, http.StatusOK, webDispatchResponse{OK: true})
}
