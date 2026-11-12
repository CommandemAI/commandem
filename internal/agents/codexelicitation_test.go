package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The app-server is this test binary. No model, network or owner state is used.
func TestCodexMCPElicitationFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_MCP_ELICITATION_FIXTURE") != "1" {
		return
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	paused := 0
	kind := os.Getenv("COMMANDEM_MCP_CASE")
	var received json.RawMessage
	var mixedResponses []json.RawMessage
	send := func(v any) {
		if err := enc.Encode(v); err != nil {
			os.Exit(2)
		}
	}
	complete := func() {
		if len(received) == 0 || paused != 0 {
			return
		}
		send(map[string]any{"method": "item/completed", "params": map[string]any{
			"threadId": "owned-thread", "turnId": "turn", "item": map[string]any{
				"type": "agentMessage", "id": "answer", "text": "fixture-response:" + string(received),
			},
		}})
		send(map[string]any{"method": "turn/completed", "params": map[string]any{
			"threadId": "owned-thread", "turn": map[string]string{"id": "turn", "status": "completed"},
		}})
		received = nil
	}
	for {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Params json.RawMessage `json:"params"`
			Error  json.RawMessage `json:"error"`
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		response := func(v any) { send(map[string]any{"id": m.ID, "result": v}) }
		switch m.Method {
		case "initialize":
			response(map[string]string{"userAgent": "owned-elicitation-fixture"})
		case "initialized":
		case "thread/start", "thread/resume":
			response(map[string]any{"thread": map[string]string{"id": "owned-thread"}})
		case "turn/start":
			response(map[string]any{"turn": map[string]string{"id": "turn"}})
			// Optional turnId and absent itemId are deliberate protocol witnesses.
			params := map[string]any{
				"threadId": "owned-thread", "serverName": "fixture-server", "mode": "form",
				"message": "Share the selected synthetic report?",
				"requestedSchema": map[string]any{"type": "object", "properties": map[string]any{
					"approved": map[string]any{"type": "boolean", "title": "Approve this request"},
					"detail":   map[string]any{"type": "string", "enum": []string{"summary", "full"}},
				}, "required": []string{"approved", "detail"}},
			}
			switch kind {
			case "foreign":
				params["threadId"] = "foreign-thread"
			case "wrong-turn":
				params["turnId"] = "wrong-turn"
			case "unsupported":
				params["requestedSchema"] = map[string]any{"type": "object", "properties": map[string]any{"nested": map[string]any{"type": "object"}}}
			case "verification":
				params = map[string]any{"threadId": "owned-thread", "serverName": "fixture-server", "mode": "openai/userVerification", "title": "Verify this synthetic device", "description": "A proof is required.", "challenge": "synthetic-challenge-not-a-proof"}
			case "url":
				params = map[string]any{"threadId": "owned-thread", "serverName": "fixture-server", "mode": "url", "message": "Continue the synthetic URL flow?", "url": "https://example.invalid/approval", "elicitationId": "url-1"}
			}
			if kind == "batch" {
				for i := 0; i < 17; i++ {
					send(map[string]any{"id": fmt.Sprintf("mcp-%d", 17+i), "method": "mcpServer/elicitation/request", "params": params})
				}
				continue
			}
			if kind == "malformed" {
				params["requestedSchema"] = "not a schema"
				delete(params, "serverName")
			}
			send(map[string]any{"id": "mcp-17", "method": "mcpServer/elicitation/request", "params": params})
		case "thread/increment_elicitation":
			paused++
			response(map[string]any{"count": paused, "paused": true})
			if kind == "mixed" && paused == 1 && len(mixedResponses) == 0 {
				send(map[string]any{"id": "command-1", "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": "owned-thread", "turnId": "turn", "itemId": "command-item", "command": "echo owned", "cwd": "/tmp"}})
			}
			if kind == "resolved" {
				send(map[string]any{"method": "serverRequest/resolved", "params": map[string]any{"threadId": "owned-thread", "requestId": "mcp-17"}})
				received = json.RawMessage(`{"provider_resolved":true}`)
			}
			if strings.HasPrefix(kind, "duplicate-") {
				method := "mcpServer/elicitation/request"
				params := map[string]any{"threadId": "foreign-thread"}
				if kind == "duplicate-command" {
					method = "item/commandExecution/requestApproval"
				}
				if kind == "duplicate-unknown" {
					method = "unknown/request"
				}
				send(map[string]any{"id": "mcp-17", "method": method, "params": params})
			}
		case "thread/decrement_elicitation":
			if paused == 0 {
				os.Exit(3)
			}
			paused--
			response(map[string]any{"count": paused, "paused": paused > 0})
			complete()
		case "":
			if kind == "batch" {
				continue
			}
			if string(m.ID) != `"mcp-17"` && !(kind == "mixed" && string(m.ID) == `"command-1"`) {
				os.Exit(4)
			}
			if len(m.Error) > 0 && string(m.Error) != "null" {
				received = append(json.RawMessage(nil), m.Error...)
			} else {
				received = append(json.RawMessage(nil), m.Result...)
			}
			if kind == "mixed" {
				mixedResponses = append(mixedResponses, append(json.RawMessage(nil), received...))
				if len(mixedResponses) < 2 {
					received = nil
					continue
				}
				received, _ = json.Marshal(map[string]any{"responses": mixedResponses})
			}
			complete()
		default:
			os.Exit(5)
		}
	}
}

func codexMCPElicitationFixture(t *testing.T) {
	t.Helper()
	codexApprovalFixture(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(t.TempDir(), "codex")
	body := "#!/bin/sh\nCOMMANDEM_MCP_ELICITATION_FIXTURE=1 exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexMCPElicitationFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
}

func runMCPElicitationControl(t *testing.T, choice string, fullAuto bool) {
	t.Helper()
	codexMCPElicitationFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalDecisions: decisions}
	if fullAuto {
		opts.Mode, opts.Autonomy = "bypassPermissions", AutonomyFull
	}
	confirms, resolved := 0, 0
	var response map[string]json.RawMessage
	_, err := runCodexApprovalTurn(ctx, opts, "owned-thread", "fixture", func(e ChatEvent) {
		switch e.Event {
		case "confirm":
			confirms++
			raw, _ := json.Marshal(e)
			var card map[string]json.RawMessage
			_ = json.Unmarshal(raw, &card)
			if len(card["elicitation"]) == 0 || e.Tool == "Bash" || e.Pattern != "" {
				t.Error("MCP prompt must be typed, distinct from Bash and have no standing command pattern")
			}
			content := "null"
			if choice == "allow" {
				content = `{"approved":true,"detail":"summary"}`
			}
			// Parsing the actual stdin shape keeps this regression compilable on
			// the untreated adapter: unknown fields are lost there, not invented.
			var d decisionLine
			line := fmt.Sprintf(`{"confirm_id":%q,"decision":%q,"elicitation_content":%s}`, e.ConfirmID, choice, content)
			if err := json.Unmarshal([]byte(line), &d); err != nil {
				t.Error(err)
			}
			decisions <- d
		case "confirm_resolved":
			resolved++
		case "message":
			if strings.HasPrefix(e.Text, "fixture-response:") {
				if err := json.Unmarshal([]byte(strings.TrimPrefix(e.Text, "fixture-response:")), &response); err != nil {
					t.Error(err)
				}
			}
		}
	})
	if err != nil {
		t.Fatalf("owned transport did not complete: %v", err)
	}
	if confirms != 1 || resolved != 1 {
		t.Errorf("MCP request must reach and retire exactly one user card: confirms=%d resolved=%d", confirms, resolved)
	}
	want := map[string]string{"allow": "accept", "deny": "decline", "cancel": "cancel"}[choice]
	var action string
	_ = json.Unmarshal(response["action"], &action)
	if action != want {
		t.Errorf("MCP action/content response missing: got=%s want_action=%s", response, want)
	}
	if choice == "allow" && action == "accept" {
		var content struct {
			Approved bool   `json:"approved"`
			Detail   string `json:"detail"`
		}
		if json.Unmarshal(response["content"], &content) != nil || !content.Approved || content.Detail != "summary" {
			t.Error("accepted response lost the user's schema-bound form content")
		}
	} else if action == want && string(response["content"]) != "null" {
		t.Error("decline/cancel must return null content")
	}
}

func TestCodexMCPElicitationUserDecisions(t *testing.T) {
	for _, choice := range []string{"allow", "deny", "cancel"} {
		t.Run(choice, func(t *testing.T) { runMCPElicitationControl(t, choice, false) })
	}
}

func TestCodexMCPElicitationFullAutonomyStillRequestsInput(t *testing.T) {
	runMCPElicitationControl(t, "deny", true)
}

func TestCodexMCPElicitationHealthyCommandStillWorks(t *testing.T) {
	codexApprovalFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	confirms, answer := 0, ""
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, approvalDecisions: decisions}, "owned-thread", "deny", func(e ChatEvent) {
		if e.Event == "confirm" {
			confirms++
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny"}
		}
		if e.Event == "message" {
			answer = e.Text
		}
	})
	if err != nil || confirms != 1 || answer != "decision=decline" {
		t.Fatalf("healthy ordinary command failed: confirms=%d answer=%q err=%v", confirms, answer, err)
	}
}
