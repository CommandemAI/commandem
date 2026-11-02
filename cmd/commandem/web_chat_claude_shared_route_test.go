package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// This is an already-fine route control. It uses Claude's saved record shape
// and the shared client corpus without changing either production behavior.
func TestWebClaudeSharedActivitySavedRoute(t *testing.T) {
	var corpus struct {
		Cases []struct {
			ID       string `json:"id"`
			Messages []struct {
				Text    string `json:"text"`
				Details []struct {
					ID, Kind, Title, Text, Output string
				} `json:"details"`
			} `json:"messages"`
		} `json:"cases"`
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "contract", "fixtures", "transcript_presentation", "v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"real_http_17_detail_kind_sequence", "real_http_29_detail_kind_sequence"} {
		t.Run(id, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
			t.Setenv("COMMANDEM_REGISTRY_URL", "")
			t.Setenv("POLARIS_REGISTRY_URL", "")
			repo := filepath.Join(home, "project")
			if err := os.MkdirAll(repo, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := registry.Register(registry.ProjectConfig{Name: "claude-shared-route", WorkingDir: repo}); err != nil {
				t.Fatal(err)
			}
			index := -1
			for i, scenario := range corpus.Cases {
				if scenario.ID == id {
					index = i
					break
				}
			}
			if index < 0 || len(corpus.Cases[index].Messages) != 1 {
				t.Fatal("shared scenario missing or has changed message boundaries")
			}
			message := corpus.Cases[index].Messages[0]
			lines := []string{claudeLine("user", "Synthetic request"), claudeLine("assistant", "Synthetic narration")}
			appendRecord := func(role string, content any) {
				record, err := json.Marshal(map[string]any{"type": role, "message": map[string]any{"role": role, "content": content}})
				if err != nil {
					t.Fatal(err)
				}
				lines = append(lines, string(record))
			}
			for _, detail := range message.Details {
				switch detail.Kind {
				case "thinking":
					if strings.TrimSpace(detail.Text) == "" {
						t.Fatal("this readable Claude route control must not invent empty-source semantics")
					}
					appendRecord("assistant", []any{map[string]any{"type": "thinking", "thinking": detail.Text}})
				case "tool":
					appendRecord("assistant", []any{map[string]any{"type": "tool_use", "id": detail.ID, "name": "SyntheticTool", "input": map[string]string{"fixture": detail.ID}}})
					appendRecord("user", []any{map[string]any{"type": "tool_result", "tool_use_id": detail.ID, "content": detail.Output}})
				default:
					t.Fatalf("unsupported shared detail kind %q", detail.Kind)
				}
			}
			lines = append(lines, claudeLine("assistant", message.Text))
			writeClaudeSessionFixtureLines(t, filepath.Join(home, "claude"), repo, "shared-activity", lines)
			s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
			request := func(session string) webSessionMessagesResponse {
				w := webReq(t, s, http.MethodGet, "/api/session?project=claude-shared-route&provider=claude&id="+session, "test-web-token", "")
				if w.Code != http.StatusOK {
					t.Fatalf("route status=%d", w.Code)
				}
				var body webSessionMessagesResponse
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if body.Provider != "claude" || body.ID != session {
					t.Fatal("the requested provider/session did not reach the handler")
				}
				return body
			}
			body := request("shared-activity")
			if len(body.Messages) != 2 || body.Messages[0].Role != "user" || body.Messages[1].Role != "assistant" {
				t.Fatal("activity-only tool result records introduced extra message boundaries")
			}
			assistant := body.Messages[1]
			if assistant.Text != "Synthetic narration\n"+message.Text || len(assistant.Details) != len(message.Details) {
				t.Fatal("visible narration, answer or activity count changed")
			}
			for i, expected := range message.Details {
				actual := assistant.Details[i]
				if actual.Kind != expected.Kind {
					t.Fatalf("activity order changed at %d", i)
				}
				if expected.Kind == "thinking" && actual.Text != expected.Text {
					t.Fatalf("readable reasoning changed at %d", i)
				}
				if expected.Kind == "tool" && (actual.CorrelationID != expected.ID || actual.Output != expected.Output) {
					t.Fatalf("exact tool/output identity changed at %d", i)
				}
			}
			// A genuine user turn must still split assistants: grouping cannot
			// achieve its result by merging every message globally.
			boundary := append(slices.Clone(lines), claudeLine("user", "Synthetic second request"), claudeLine("assistant", "Synthetic second answer"))
			writeClaudeSessionFixtureLines(t, filepath.Join(home, "claude"), repo, "shared-boundary", boundary)
			if got := request("shared-boundary"); len(got.Messages) != 4 || got.Messages[2].Role != "user" || got.Messages[3].Text != "Synthetic second answer" {
				t.Fatal("real user-turn boundary was not preserved")
			}
			missing := webReq(t, s, http.MethodGet, "/api/session?project=claude-shared-route&provider=claude&id=not-the-session", "test-web-token", "")
			if missing.Code != http.StatusNotFound {
				t.Fatalf("missing session status=%d", missing.Code)
			}
		})
	}
}
