package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestStreamAnthropicProfileProtocol(t *testing.T) {
	t.Setenv("ANTHROPIC_PROFILE_KEY", "anthropic-fixture-secret")
	var request struct {
		Model     string        `json:"model"`
		System    string        `json:"system"`
		Messages  []ChatMessage `json:"messages"`
		MaxTokens int           `json:"max_tokens"`
		Stream    bool          `json:"stream"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("X-API-Key") != "anthropic-fixture-secret" ||
			r.Header.Get("Anthropic-Version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
			t.Errorf("Anthropic identity mismatch: %s headers=%v", r.URL.Path, r.Header)
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":11}}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"check \"}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello anthropic\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":3}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "anthropic", Family: "anthropic", BaseURL: srv.URL + "/v1",
		CredentialRef: "ANTHROPIC_PROFILE_KEY", DefaultModel: "claude-fixture"}
	messages := []ChatMessage{{Role: "system", Content: "guide"}, {Role: "user", Content: "prior"}, {Role: "assistant", Content: "answer"}}
	var deltas []StreamDelta
	result, err := StreamChat(context.Background(), p, "", messages, func(delta StreamDelta) { deltas = append(deltas, delta) })
	if err != nil {
		t.Fatal(err)
	}
	if request.Model != "claude-fixture" || request.System != "guide" || request.MaxTokens != 4096 || !request.Stream ||
		!reflect.DeepEqual(request.Messages, messages[1:]) {
		t.Fatalf("Anthropic request = %+v", request)
	}
	if result.Text != "hello anthropic" || result.Thinking != "check" || result.PromptTokens != 11 || result.OutputTokens != 3 || !result.UsageReported || len(deltas) != 2 {
		t.Fatalf("Anthropic result = %+v deltas=%+v", result, deltas)
	}
}

func TestStreamGeminiProfileProtocol(t *testing.T) {
	t.Setenv("GEMINI_PROFILE_KEY", "gemini-fixture-secret")
	var request struct {
		SystemInstruction geminiContent   `json:"systemInstruction"`
		Contents          []geminiContent `json:"contents"`
		GenerationConfig  map[string]int  `json:"generationConfig"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-fixture:streamGenerateContent" || r.URL.Query().Get("alt") != "sse" ||
			r.Header.Get("X-Goog-API-Key") != "gemini-fixture-secret" || r.Header.Get("Authorization") != "" {
			t.Errorf("Gemini identity mismatch: %s?%s headers=%v", r.URL.Path, r.URL.RawQuery, r.Header)
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"consider \",\"thought\":true}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hello gemini\"}]}}],\"usageMetadata\":{\"promptTokenCount\":9,\"candidatesTokenCount\":2}}\n\n"))
	}))
	defer srv.Close()
	p := Profile{Name: "gemini", Family: "gemini", BaseURL: srv.URL + "/v1beta",
		CredentialRef: "GEMINI_PROFILE_KEY", DefaultModel: "models/gemini-fixture"}
	messages := []ChatMessage{{Role: "system", Content: "guide"}, {Role: "user", Content: "prior"}, {Role: "assistant", Content: "answer"}}
	var deltas []StreamDelta
	result, err := StreamChat(context.Background(), p, "", messages, func(delta StreamDelta) { deltas = append(deltas, delta) })
	if err != nil {
		t.Fatal(err)
	}
	if len(request.SystemInstruction.Parts) != 1 || request.SystemInstruction.Parts[0].Text != "guide" ||
		len(request.Contents) != 2 || request.Contents[1].Role != "model" || request.GenerationConfig["maxOutputTokens"] != 4096 {
		t.Fatalf("Gemini request = %+v", request)
	}
	if result.Text != "hello gemini" || result.Thinking != "consider" || result.PromptTokens != 9 || result.OutputTokens != 2 || !result.UsageReported || len(deltas) != 2 {
		t.Fatalf("Gemini result = %+v deltas=%+v", result, deltas)
	}
}

func TestProtocolProfilesRedactErrorsAndRefuseToolCalls(t *testing.T) {
	for _, tc := range []struct {
		name, family, body, streamError string
	}{
		{"anthropic", "anthropic", "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"content_block\":{\"type\":\"tool_use\"}}\n\n",
			"data: {\"type\":\"error\",\"error\":{\"message\":\"protocol-fixture-secret\"}}\n\n"},
		{"gemini", "gemini", "data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":\"shell\"}}]}}]}\n\n",
			"data: {\"error\":{\"message\":\"protocol-fixture-secret\"}}\n\n"},
	} {
		t.Run(tc.name+" tool", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.body)) }))
			defer srv.Close()
			p := Profile{Name: tc.name, Family: tc.family, BaseURL: srv.URL, DefaultModel: "fixture"}
			_, err := StreamChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, nil)
			if err == nil || !strings.Contains(err.Error(), "shared permissions") {
				t.Fatalf("tool error = %v", err)
			}
		})
		t.Run(tc.name+" stream error redaction", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.streamError)) }))
			defer srv.Close()
			p := Profile{Name: tc.name, Family: tc.family, BaseURL: srv.URL, DefaultModel: "fixture"}
			_, err := StreamChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, nil)
			if err == nil || !strings.Contains(err.Error(), "reported an error") || strings.Contains(err.Error(), "protocol-fixture-secret") {
				t.Fatalf("unsafe stream error = %v", err)
			}
		})
		t.Run(tc.name+" error redaction", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte("gateway echoed protocol-fixture-secret"))
			}))
			defer srv.Close()
			p := Profile{Name: tc.name, Family: tc.family, BaseURL: srv.URL, DefaultModel: "fixture"}
			_, err := StreamChat(context.Background(), p, "", []ChatMessage{{Role: "user", Content: "hi"}}, nil)
			if err == nil || !strings.Contains(err.Error(), "HTTP 401") || strings.Contains(err.Error(), "protocol-fixture-secret") {
				t.Fatalf("unsafe HTTP error = %v", err)
			}
		})
	}
}

func TestDiscoverProtocolProfileModels(t *testing.T) {
	for _, tc := range []struct {
		family, response string
		want             []string
	}{
		{"anthropic", `{"data":[{"id":"claude-z"},{"id":"claude-a"}]}`, []string{"claude-a", "claude-z"}},
		{"gemini", `{"models":[{"name":"models/gemini-z"},{"name":"models/gemini-a"}]}`, []string{"gemini-a", "gemini-z"}},
	} {
		t.Run(tc.family, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/models" {
					t.Errorf("model path = %q", r.URL.Path)
				}
				_, _ = w.Write([]byte(tc.response))
			}))
			defer srv.Close()
			got, err := Discover(Profile{Name: tc.family, Family: tc.family, BaseURL: srv.URL + "/v1"})
			if err != nil || !reflect.DeepEqual(got.Models, tc.want) || got.DefaultModel != tc.want[0] {
				t.Fatalf("Discover = %+v, %v", got, err)
			}
		})
	}
}

func TestProtocolProfileConnectionProbeUsesNativeTransport(t *testing.T) {
	for _, tc := range []struct {
		family, path, response string
	}{
		{"anthropic", "/v1/messages", "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"OK\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
		{"gemini", "/v1/models/fixture:streamGenerateContent", "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"OK\"}]}}]}\n\n"},
	} {
		t.Run(tc.family, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Errorf("probe path = %q", r.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if tc.family == "anthropic" {
					if body["max_tokens"] != float64(2) {
						t.Errorf("Anthropic max_tokens = %v", body["max_tokens"])
					}
				} else {
					config, _ := body["generationConfig"].(map[string]any)
					if config["maxOutputTokens"] != float64(2) {
						t.Errorf("Gemini maxOutputTokens = %v", config["maxOutputTokens"])
					}
				}
				_, _ = w.Write([]byte(tc.response))
			}))
			defer srv.Close()
			result := Test(Profile{Name: tc.family, Family: tc.family, BaseURL: srv.URL + "/v1", DefaultModel: "fixture"})
			if !result.OK || result.Error != "" {
				t.Fatalf("probe = %+v", result)
			}
		})
	}
}
