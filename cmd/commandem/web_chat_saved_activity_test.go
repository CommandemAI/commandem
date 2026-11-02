package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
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
