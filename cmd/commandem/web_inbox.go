package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// handleInbox projects the canonical CLI/MCP review queue to paired clients.
// gatherInbox owns ranking, redaction, and source joins; the web surface does
// not maintain a second interpretation of what needs review.
func (s *webServer) handleInbox(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	items := gatherInbox(ctx, time.Now().Add(-48*time.Hour), "", false)
	writeJSON(w, map[string]any{
		"items":   items,
		"total":   len(items),
		"by_kind": inboxByKind(items),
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
