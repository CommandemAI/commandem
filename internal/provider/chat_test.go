package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamChatCarriesIdentityHistoryAndUsage(t *testing.T) {
	t.Setenv("PROFILE_CHAT_KEY", "fixture-secret")
	var got struct {
		Model    string        `json:"model"`
		Messages []ChatMessage `json:"messages"`
		Stream   bool          `json:"stream"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-secret" || r.Header.Get("X-Project") != "demo" {
			t.Errorf("request identity mismatch: path=%q auth=%q header=%q", r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("X-Project"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"check \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"world\"}}],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":2}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "team", Family: "openai-compatible", BaseURL: srv.URL + "/v1", CredentialRef: "PROFILE_CHAT_KEY", DefaultModel: "default-model", Headers: map[string]string{"X-Project": "demo"}}
	msgs := []ChatMessage{{Role: "system", Content: "guide"}, {Role: "user", Content: "prior"}, {Role: "assistant", Content: "answer"}, {Role: "user", Content: "now"}}
	var deltas []StreamDelta
	result, err := StreamChat(context.Background(), p, "chosen-model", msgs, func(d StreamDelta) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "chosen-model" || !got.Stream || len(got.Messages) != len(msgs) {
		t.Fatalf("request = %+v", got)
	}
	if result.Text != "hello world" || result.Thinking != "check" || result.PromptTokens != 7 || result.OutputTokens != 2 || !result.UsageReported {
		t.Fatalf("result = %+v", result)
	}
	if len(deltas) != 3 {
		t.Fatalf("deltas = %+v", deltas)
	}
}

func TestStreamChatRedactsBodiesAndRefusesTools(t *testing.T) {
	t.Setenv("PROFILE_CHAT_KEY", "do-not-leak")
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"http", "gateway echoed do-not-leak", http.StatusUnauthorized, "HTTP 401"},
		{"tool", "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"id\":\"x\"}]}}]}\n\ndata: [DONE]\n\n", http.StatusOK, "shared permissions"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			p := Profile{Name: "team", Family: "openai-compatible", BaseURL: srv.URL, CredentialRef: "PROFILE_CHAT_KEY", DefaultModel: "m"}
			_, err := StreamChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "do-not-leak") {
				t.Fatalf("secret leaked: %v", err)
			}
		})
	}
}
