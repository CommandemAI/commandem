package agents

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/provider"
)

func TestAPIProviderAgentUsesStdinAndNeverSynthesizesSession(t *testing.T) {
	t.Setenv("COMMANDEM_SELF_BIN", "/usr/local/bin/commandem")
	a := newAPIProviderAgent("team")
	cmd := a.Command(context.Background(), "/work", "fake-resume", "private prompt", "m", "bypassPermissions", "")
	joined := strings.Join(cmd.Args, " ")
	if strings.Contains(joined, "private prompt") || strings.Contains(joined, "fake-resume") {
		t.Fatalf("prompt/session leaked to argv: %q", joined)
	}
	if !strings.Contains(joined, "provider-turn --profile team --model m") {
		t.Fatalf("argv = %q", joined)
	}
	b, err := io.ReadAll(cmd.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	var req apiProviderTurnRequest
	if json.Unmarshal(b, &req) != nil || req.Prompt != "private prompt" || len(req.Messages) != 0 {
		t.Fatalf("request = %+v", req)
	}
	if _, sid := a.MapEvent([]byte(`{"event":"message","role":"assistant","text":"answer"}`), time.Now()); sid != "" {
		t.Fatalf("synthetic session = %q", sid)
	}
	if _, sid := a.MapEvent([]byte(`{"event":"result"}`), time.Now()); sid != "" {
		t.Fatalf("synthetic result session = %q", sid)
	}

	next := a.Command(context.Background(), "/work", "", "follow up", "default", "default", "")
	b, _ = io.ReadAll(next.Stdin)
	if json.Unmarshal(b, &req) != nil || len(req.Messages) != 2 || req.Messages[0].Content != "private prompt" || req.Messages[1].Content != "answer" {
		t.Fatalf("history = %+v", req.Messages)
	}
	if _, ok := LookupTurnAgent("api:team"); !ok {
		t.Fatal("named API profile did not route")
	}
}

func TestAPIProviderToolLoopUsesSharedApprovalBoundary(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// Approval evidence is intentionally queued off the provider's hot path.
	// Drain it before testing removes COMMANDEM_HOME; otherwise the background
	// writer can recreate a file while TempDir is deleting the directory.
	t.Cleanup(interactionevents.FlushApprovalJournal)
	t.Setenv("PROFILE_TOOL_KEY", "profile-tool-secret")
	root := t.TempDir()
	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-tool-secret" {
			t.Errorf("profile credential missing")
		}
		requests++
		w.Header().Set("Content-Type", "text/event-stream")
		if requests == 1 {
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"edit-1\",\"function\":{\"name\":\"edit_file\",\"arguments\":\"{\\\"path\\\":\\\"note.txt\\\",\\\"old_text\\\":\\\"before\\\",\\\"new_text\\\":\\\"after\\\"}\"}}]}}]}\n\ndata: [DONE]\n\n"))
			return
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"edit complete\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	if err := provider.Save(provider.Profile{Name: "team", Family: "openai-compatible", BaseURL: srv.URL,
		CredentialRef: "PROFILE_TOOL_KEY", DefaultModel: "fixture", Capabilities: provider.Capabilities{Streaming: true, Tools: true}}); err != nil {
		t.Fatal(err)
	}
	decisions := make(chan decisionLine, 1)
	opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true,
		approvalConversation: "api-profile-conversation", approvalDecisions: decisions}
	if !APIProviderToolEnabled("api:team", opts) || APIProviderToolEnabled("api:team", ChatOpts{WorkingDir: root, Mode: "plan", InteractiveApproval: true}) {
		t.Fatal("API profile tool capability gate is wrong")
	}
	a := newAPIProviderAgent("team")
	var events []ChatEvent
	_, err := runAPIProviderToolTurn(t.Context(), a, opts, "edit the note", func(event ChatEvent) {
		events = append(events, event)
		if event.Event == "confirm" {
			decisions <- decisionLine{ConfirmID: event.ConfirmID, Decision: "allow"}
		}
	})
	if err != nil {
		t.Fatalf("tool turn: %v events=%+v", err, events)
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "after\n" {
		t.Fatalf("approved edit = %q, %v", content, err)
	}
	var confirm, resolved, toolResult, message bool
	for _, event := range events {
		confirm = confirm || event.Event == "confirm"
		resolved = resolved || event.Event == "confirm_resolved"
		toolResult = toolResult || (event.Event == "tool_result" && !event.ToolError)
		message = message || (event.Event == "message" && event.Text == "edit complete")
		if event.Session != "" {
			t.Fatalf("API tool loop synthesized session: %+v", event)
		}
	}
	if !confirm || !resolved || !toolResult || !message || requests != 2 {
		t.Fatalf("approval/tool lifecycle incomplete: %+v requests=%d", events, requests)
	}
	history := a.historySnapshot()
	if len(history) != 2 || history[0].Content != "edit the note" || history[1].Content != "edit complete" {
		t.Fatalf("tool turn history = %+v", history)
	}
}

func TestNativeAPIProviderToolLoopsUseSharedApprovalBoundary(t *testing.T) {
	for _, tc := range []struct {
		family      string
		firstStream string
		finalStream string
		resultWire  string
	}{
		{
			family: "anthropic",
			firstStream: `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"edit-1","name":"edit_file","input":{}}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"note.txt\",\"old_text\":\"before\",\"new_text\":\"after\"}"}}

data: {"type":"message_stop"}

`,
			finalStream: `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"anthropic edit complete"}}

data: {"type":"message_stop"}

`,
			resultWire: "tool_result",
		},
		{
			family:      "gemini",
			firstStream: "data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"id\":\"edit-1\",\"name\":\"edit_file\",\"args\":{\"path\":\"note.txt\",\"old_text\":\"before\",\"new_text\":\"after\"}},\"thoughtSignature\":\"opaque-signature\"}]}}]}\n\n",
			finalStream: "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"gemini edit complete\"}]}}]}\n\n",
			resultWire:  "functionResponse",
		},
	} {
		t.Run(tc.family, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Cleanup(interactionevents.FlushApprovalJournal)
			root := t.TempDir()
			path := filepath.Join(root, "note.txt")
			if err := os.WriteFile(path, []byte("before\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			requests := 0
			var secondBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				body, _ := io.ReadAll(r.Body)
				if requests == 2 {
					secondBody = string(body)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if requests == 1 {
					_, _ = w.Write([]byte(tc.firstStream))
				} else {
					_, _ = w.Write([]byte(tc.finalStream))
				}
			}))
			defer srv.Close()
			profileName := "native-" + tc.family
			if err := provider.Save(provider.Profile{Name: profileName, Family: tc.family, BaseURL: srv.URL,
				DefaultModel: "fixture", Capabilities: provider.Capabilities{Streaming: true, Tools: true}}); err != nil {
				t.Fatal(err)
			}
			decisions := make(chan decisionLine, 1)
			opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true,
				approvalConversation: "native-profile-conversation", approvalDecisions: decisions}
			if !APIProviderToolEnabled("api:"+profileName, opts) {
				t.Fatal("native API profile tools were not enabled")
			}
			a := newAPIProviderAgent(profileName)
			var events []ChatEvent
			_, err := runAPIProviderToolTurn(t.Context(), a, opts, "edit the note", func(event ChatEvent) {
				events = append(events, event)
				if event.Event == "confirm" {
					decisions <- decisionLine{ConfirmID: event.ConfirmID, Decision: "allow"}
				}
			})
			if err != nil {
				t.Fatalf("native tool turn: %v events=%+v", err, events)
			}
			content, readErr := os.ReadFile(path)
			if readErr != nil || string(content) != "after\n" {
				t.Fatalf("approved native edit = %q, %v", content, readErr)
			}
			if requests != 2 || !strings.Contains(secondBody, tc.resultWire) || !strings.Contains(secondBody, "Edited ") {
				t.Fatalf("native result round trip missing: requests=%d body=%s", requests, secondBody)
			}
			if tc.family == "gemini" && !strings.Contains(secondBody, "opaque-signature") {
				t.Fatalf("Gemini thought signature was not replayed: %s", secondBody)
			}
			var confirm, resolved, toolResult, message bool
			for _, event := range events {
				confirm = confirm || event.Event == "confirm"
				resolved = resolved || event.Event == "confirm_resolved"
				toolResult = toolResult || (event.Event == "tool_result" && !event.ToolError)
				message = message || (event.Event == "message" && strings.Contains(event.Text, "edit complete"))
			}
			if !confirm || !resolved || !toolResult || !message {
				t.Fatalf("native approval lifecycle incomplete: %+v", events)
			}
		})
	}
}

func TestAPIProviderAgentDoesNotRetainFailedTurn(t *testing.T) {
	a := newAPIProviderAgent("team")
	_ = a.Command(context.Background(), t.TempDir(), "", "failed", "", "", "")
	_, _ = a.MapEvent([]byte(`{"event":"error","message":"nope"}`), time.Now())
	next := a.Command(context.Background(), t.TempDir(), "", "next", "", "", "")
	b, _ := io.ReadAll(next.Stdin)
	var req apiProviderTurnRequest
	_ = json.Unmarshal(b, &req)
	if len(req.Messages) != 0 {
		t.Fatalf("failed turn retained: %+v", req.Messages)
	}
}

func TestAPIProviderChatNeverClaimsResume(t *testing.T) {
	a := newAPIProviderAgent("team")
	var out strings.Builder
	if err := ChatViaAgent(context.Background(), a, ChatOpts{
		Project: "fixture", WorkingDir: t.TempDir(), ResumeID: "stale-session",
	}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "stale-session") {
		t.Fatalf("API chat claimed a resume: %s", out.String())
	}
	if !strings.Contains(out.String(), "context only while this pane is open") {
		t.Fatalf("pane-local notice missing: %s", out.String())
	}
}
