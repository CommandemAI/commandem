package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
)

// These are synthetic saved records, not a live-provider canary. The Gemini
// shape follows ChatRecordingService's thoughts/toolCalls saved fields.
func TestWebSavedActivityGeminiAndLocal(t *testing.T) {
	for _, provider := range []string{"gemini", "local"} {
		t.Run(provider, func(t *testing.T) {
			home, repo := t.TempDir(), t.TempDir()
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
			t.Setenv("GEMINI_CLI_HOME", home)
			t.Setenv("COMMANDEM_REGISTRY_URL", "")
			t.Setenv("POLARIS_REGISTRY_URL", "")
			if _, err := registry.Register(registry.ProjectConfig{Name: "saved-activity", WorkingDir: repo}); err != nil {
				t.Fatal(err)
			}
			if provider == "gemini" {
				dir := filepath.Join(home, ".gemini", "tmp", "owned", "chats")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(dir), ".project_root"), []byte(repo), 0o600); err != nil {
					t.Fatal(err)
				}
				data := `{"sessionId":"saved","messages":[{"id":"u","type":"user","content":"Synthetic prompt"},{"id":"a","type":"gemini","content":"Synthetic answer","thoughts":[{"subject":"Plan","description":"Synthetic reasoning"}],"toolCalls":[{"id":"call-1","name":"read_file","args":{"path":"fixture"},"result":[{"functionResponse":{"id":"call-1","name":"read_file","response":{"output":"Synthetic output"}}}]}]}]}`
				if err := os.WriteFile(filepath.Join(dir, "session-saved.json"), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				for _, row := range [][2]string{{"user", "Synthetic prompt"}, {"thinking", "Synthetic reasoning"}, {"assistant", "Synthetic answer"}} {
					if err := localchat.Append(repo, "saved", row[0], row[1]); err != nil {
						t.Fatal(err)
					}
				}
			}
			s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
			response := webReq(t, s, http.MethodGet, "/api/session?project=saved-activity&id=saved&provider="+provider, "test-web-token", "")
			if response.Code != http.StatusOK {
				t.Fatalf("HTTP status=%d", response.Code)
			}
			var body webSessionMessagesResponse
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Messages) != 2 || body.Messages[1].Role != "assistant" || body.Messages[1].Text != "Synthetic answer" {
				t.Fatalf("visible messages changed: %#v", body.Messages)
			}
			details := body.Messages[1].Details
			want := 1
			if provider == "gemini" {
				want = 2
			}
			if len(details) != want || details[0].Kind != "thinking" || details[0].Text == "" {
				t.Fatalf("saved reasoning lost: %#v", details)
			}
			if provider == "gemini" && (details[1].Kind != "tool" || details[1].CorrelationID != "call-1" || details[1].Output != "Synthetic output") {
				t.Fatalf("saved tool/output lost: %#v", details)
			}
			missing := webReq(t, s, http.MethodGet, "/api/session?project=saved-activity&id=missing&provider="+provider, "test-web-token", "")
			if missing.Code != http.StatusNotFound {
				t.Fatalf("missing session status=%d", missing.Code)
			}
		})
	}
}

func TestWebLocalSavedActivityWhitespaceChunksPreserveExactReasoning(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_REGISTRY_URL", "")
	t.Setenv("POLARIS_REGISTRY_URL", "")
	if _, err := registry.Register(registry.ProjectConfig{Name: "local-whitespace", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{"one", " ", "two"} {
			raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"reasoning": chunk}}}})
			fmt.Fprintf(w, "data: %s\n\n", raw)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Synthetic answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	var id string
	if err := localchat.RunTurnEvents(t.Context(), localchat.TurnOpts{WorkingDir: repo, Prompt: "Synthetic prompt", Model: "synthetic", BaseURL: server.URL, SystemPrompt: "Synthetic system"}, func(event localchat.Event) {
		if event.Event == "session" {
			id = event.Session
		}
	}); err != nil {
		t.Fatal(err)
	}
	if requests != 1 || id == "" {
		t.Fatal("INSTRUMENT_INVALID: actual synthetic stream not delivered")
	}
	history, err := localchat.ReadHistory(repo, id)
	if err != nil || len(history.Messages) != 3 || history.Messages[1].Role != "thinking" || history.Messages[1].Text != "one two" {
		t.Fatalf("INSTRUMENT_INVALID: saved legacy thought path differs: %v", err)
	}
	details := history.Messages[2].Details
	if len(details) != 1 {
		t.Fatalf("INSTRUMENT_INVALID: saved reasoning details count=%d", len(details))
	}
	t.Logf("LOCAL_ACTIVITY_SPACE legacy_exact=%t detail_exact=%t", history.Messages[1].Text == "one two", details[0].Text == "one two")
	if details[0].Text != "one two" {
		t.Errorf("LOCAL_REASONING_WHITESPACE_LOST: saved detail=%q want exact one two", details[0].Text)
	}
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	response := webReq(t, s, http.MethodGet, "/api/session?project=local-whitespace&id="+id+"&provider=local", "test-web-token", "")
	var body webSessionMessagesResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil || len(body.Messages) != 2 || len(body.Messages[1].Details) != 1 {
		t.Fatal("INSTRUMENT_INVALID: actual saved REST route unavailable")
	}
	if body.Messages[1].Details[0].Text != "one two" {
		t.Errorf("LOCAL_REASONING_WHITESPACE_LOST: actual REST detail=%q", body.Messages[1].Details[0].Text)
	}
}

func TestWebLocalSavedActivitySerializedBudgetRemainsReadable(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_REGISTRY_URL", "")
	t.Setenv("POLARIS_REGISTRY_URL", "")
	if _, err := registry.Register(registry.ProjectConfig{Name: "local-byte-budget", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("\u2028", 8000)
	// A nonempty sentinel preserves the actual long result through the
	// engine's intentional all-whitespace -> no-output normalization.
	toolOutput := "x" + strings.Repeat("\u2028", 7999)
	requests, toolCalls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "text/event-stream")
		if requests <= 3 {
			for i := range 15 {
				callNumber := (requests-1)*15 + i
				// Each valid argument contains actual U+2028; JSON's escaped
				// storage form is longer than its display-rune count.
				arguments := `{"value":"` + large + `"}`
				call := map[string]any{"index": i, "id": fmt.Sprintf("call-%02d", callNumber), "function": map[string]string{"name": "read_file", "arguments": arguments}}
				raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{call}}}}})
				fmt.Fprintf(w, "data: %s\n\n", raw)
			}
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Synthetic answer\"}}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	var id string
	err := localchat.RunTurnEvents(t.Context(), localchat.TurnOpts{WorkingDir: repo, Prompt: "Synthetic prompt", Model: "synthetic", BaseURL: server.URL, SystemPrompt: "Synthetic system", HandleTool: func(context.Context, localchat.ToolCall) localchat.ToolResult {
		toolCalls++
		return localchat.ToolResult{Text: toolOutput}
	}}, func(event localchat.Event) {
		if event.Event == "session" {
			id = event.Session
		}
	})
	if err != nil || requests != 4 || toolCalls != 45 || id == "" {
		t.Fatalf("INSTRUMENT_INVALID: actual loop delivered requests=%d calls=%d err=%v", requests, toolCalls, err)
	}
	resolved, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "support", "localchat", strings.ReplaceAll(resolved, "/", "-"), id+".jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: successful turn did not publish owned record")
	}
	maxLine := 0
	for _, line := range strings.Split(string(raw), "\n") {
		maxLine = max(maxLine, len(line))
	}
	if maxLine+1 > 4*1024*1024 {
		t.Error("LOCAL_ACTIVITY_PUBLISHED_UNREADABLE: serialized row plus newline exceeds unchanged cap")
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	var published localchat.Msg
	if json.Unmarshal([]byte(lines[len(lines)-1]), &published) != nil || len(published.Details) == 0 || published.Details[len(published.Details)-1].Output != toolOutput {
		t.Fatal("INSTRUMENT_INVALID: actual newest persisted output differs from nonempty treatment")
	}
	history, readErr := localchat.ReadHistory(repo, id)
	listed, listErr := localchat.ListSessionInfo(repo)
	t.Logf("LOCAL_ACTIVITY_BYTES calls=%d max_line_bytes=%d scanner_cap=%d read_ok=%t listed=%d list_ok=%t", toolCalls, maxLine, 4*1024*1024, readErr == nil, len(listed), listErr == nil)
	if readErr != nil {
		t.Errorf("LOCAL_ACTIVITY_PUBLISHED_UNREADABLE: actual ReadHistory failed: %v", readErr)
	}
	if listErr != nil || len(listed) != 1 {
		t.Errorf("LOCAL_ACTIVITY_PUBLISHED_UNREADABLE: saved session list count=%d err=%v", len(listed), listErr)
	}
	if readErr == nil && (len(history.Messages) != 2 || history.Messages[1].Text != "Synthetic answer") {
		t.Error("LOCAL_ACTIVITY_SAVED_ANSWER_LOST")
	}
	if readErr == nil && len(history.Messages) == 2 {
		message := history.Messages[1]
		if message.EarlierSteps+len(message.Details) != 45 || (message.EarlierSteps > 0 && !history.Truncated) {
			t.Error("LOCAL_ACTIVITY_BYTE_OMISSIONS_NOT_DISCLOSED")
		}
	}
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	response := webReq(t, s, http.MethodGet, "/api/session?project=local-byte-budget&id="+id+"&provider=local", "test-web-token", "")
	if response.Code != http.StatusOK {
		t.Errorf("LOCAL_ACTIVITY_PUBLISHED_UNREADABLE: actual REST status=%d", response.Code)
	} else {
		var body webSessionMessagesResponse
		if json.Unmarshal(response.Body.Bytes(), &body) != nil || len(body.Messages) != 2 {
			t.Fatal("INSTRUMENT_INVALID: actual REST body")
		}
		message := body.Messages[1]
		lastID, lastOutputBytes := "", 0
		if len(message.Details) > 0 {
			last := message.Details[len(message.Details)-1]
			lastID, lastOutputBytes = last.CorrelationID, len(last.Output)
		}
		t.Logf("LOCAL_ACTIVITY_HTTP_WITNESS details=%d earlier=%d truncated=%t last_id=%s last_output_bytes=%d expected_output_bytes=%d", len(message.Details), message.EarlierSteps, body.Truncated, lastID, lastOutputBytes, len(toolOutput))
		if len(message.Details) != 32 || message.EarlierSteps != 13 || !body.Truncated || message.Details[31].CorrelationID != "call-44" || message.Details[31].Output != toolOutput {
			t.Error("LOCAL_ACTIVITY_HTTP_BYTE_OMISSIONS_OR_NEWEST_OUTPUT_LOST")
		}
	}
}

func TestWebLocalSavedWhitespaceOnlyDoesNotInventReasoning(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\n", `{"choices":[{"delta":{"reasoning":" "}}]}`)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Synthetic answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	var id string
	var observedReasoning []string
	repo := t.TempDir()
	err := localchat.RunTurnEvents(t.Context(), localchat.TurnOpts{WorkingDir: repo, Prompt: "Synthetic prompt", Model: "synthetic", BaseURL: server.URL, SystemPrompt: "Synthetic system"}, func(event localchat.Event) {
		if event.Event == "session" {
			id = event.Session
		}
		if event.Event == "thinking" {
			observedReasoning = append(observedReasoning, event.Text)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(observedReasoning) != 1 || observedReasoning[0] != " " {
		t.Fatal("INSTRUMENT_INVALID: whitespace stream event was not delivered")
	}
	history, err := localchat.ReadHistory(repo, id)
	if err != nil || len(history.Messages) != 2 || len(history.Messages[1].Details) != 0 || history.Messages[1].EarlierSteps != 0 {
		t.Fatal("whitespace-only stream invented a reasoning record or counter")
	}
}

func TestWebSavedActivityCountersNewestTailAndOmissions(t *testing.T) {
	for _, provider := range []string{"gemini", "local"} {
		t.Run(provider, func(t *testing.T) {
			home, repo := t.TempDir(), t.TempDir()
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
			t.Setenv("GEMINI_CLI_HOME", home)
			t.Setenv("COMMANDEM_REGISTRY_URL", "")
			t.Setenv("POLARIS_REGISTRY_URL", "")
			if _, err := registry.Register(registry.ProjectConfig{Name: "saved-window", WorkingDir: repo}); err != nil {
				t.Fatal(err)
			}
			var calls, thoughts, details []map[string]any
			for range 120 {
				thoughts = append(thoughts, map[string]any{"subject": "", "description": ""})
				details = append(details, map[string]any{"kind": "thinking", "text": ""})
			}
			for i := range 130 {
				id := fmt.Sprintf("call-%03d", i)
				calls = append(calls, map[string]any{"id": id, "name": "synthetic_tool", "args": map[string]string{"value": id}, "result": []any{map[string]any{"functionResponse": map[string]any{"id": id, "name": "synthetic_tool", "response": map[string]string{"output": "output-" + id}}}}})
				details = append(details, map[string]any{"kind": "tool", "correlationID": id, "title": "synthetic_tool", "text": id, "output": "output-" + id})
			}
			if provider == "gemini" {
				dir := filepath.Join(home, ".gemini", "tmp", "owned", "chats")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(dir), ".project_root"), []byte(repo), 0o600); err != nil {
					t.Fatal(err)
				}
				raw, err := json.Marshal(map[string]any{"sessionId": "window", "messages": []any{map[string]any{"id": "u", "type": "user", "content": "Synthetic prompt"}, map[string]any{"id": "a", "type": "gemini", "content": "Synthetic answer", "thoughts": thoughts, "toolCalls": calls}}})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "session-window.json"), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				// Old local rows have no recoverable tools. This synthetic new
				// optional-details row exercises the actual saved JSON reader.
				if err := localchat.Append(repo, "window", "user", "Synthetic prompt"); err != nil {
					t.Fatal(err)
				}
				rows, err := localchat.ListSessionInfo(repo)
				if err != nil || len(rows) != 1 {
					t.Fatal("owned local session unavailable")
				}
				raw, err := json.Marshal(map[string]any{"role": "assistant", "text": "Synthetic answer", "details": details})
				if err != nil {
					t.Fatal(err)
				}
				f, err := os.OpenFile(rows[0].Path, os.O_APPEND|os.O_WRONLY, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				_, writeErr := f.Write(append(raw, '\n'))
				closeErr := f.Close()
				if writeErr != nil || closeErr != nil {
					t.Fatal("synthetic local row write failed")
				}
			}
			snapshot, err := webSnapshotFor(provider, repo, "window")
			if err != nil || len(snapshot.Messages) != 2 {
				t.Fatalf("snapshot: %#v %v", snapshot, err)
			}
			message := snapshot.Messages[1]
			if !snapshot.Truncated || message.EarlierSteps != 10 || len(message.Details) != 121 || message.Details[0].StepCount != 120 {
				t.Fatalf("reader120/counter shape changed: %#v", message)
			}
			s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
			response := webReq(t, s, http.MethodGet, "/api/session?project=saved-window&id=window&provider="+provider, "test-web-token", "")
			var body webSessionMessagesResponse
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil || len(body.Messages) != 2 {
				t.Fatal("actual REST treatment unavailable")
			}
			message = body.Messages[1]
			if !body.Truncated || len(message.Details) != 32 || message.EarlierSteps != 99 || message.Details[0].StepCount != 120 || message.Details[1].CorrelationID != "call-099" || message.Details[31].CorrelationID != "call-129" || message.Details[31].Output != "output-call-129" {
				t.Fatalf("HTTP32 omitted logical steps or newest output wrong: %#v", message)
			}
		})
	}
}
