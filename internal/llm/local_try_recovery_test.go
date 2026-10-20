package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTryModelResponseAdmission(t *testing.T) {
	base := `{"choices":[{"message":{"content":"ok"}}],"padding":"`
	suffix := `"}`
	exact := base + strings.Repeat("x", maxModelsBytes-len(base)-len(suffix)) + suffix
	cases := []struct {
		name, body string
		status     int
		pass       bool
	}{
		{"healthy", `{"choices":[{"message":{"content":"<think>private</think>ok"}}],"usage":{"completion_tokens":2}}`, 200, true},
		{"exact-limit", exact, 200, true},
		{"over-limit", exact + " ", 200, false},
		{"malformed", `{`, 200, false},
		{"no-choices", `{"choices":[]}`, 200, false},
		{"rejected", `synthetic-response-canary`, 503, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" {
					t.Error("wrong request route")
				}
				var req struct {
					Model     string `json:"model"`
					MaxTokens int    `json:"max_tokens"`
					Messages  []struct {
						Role    string `json:"role"`
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
				}
				if req.Model != "fixture:7b" || req.MaxTokens != 512 || len(req.Messages) != 1 || req.Messages[0].Content != "synthetic prompt" {
					t.Errorf("wrong request %+v", req)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			result, err := TryModel(context.Background(), server.URL+"/v1", "fixture:7b", "synthetic prompt")
			if (err == nil) != tc.pass {
				t.Fatalf("pass=%v error=%v", tc.pass, err)
			}
			if calls.Load() != 1 {
				t.Fatalf("requests=%d", calls.Load())
			}
			if tc.pass && (result.Reply != "ok" || result.LatencySecs <= 0 || result.Model != "fixture:7b") {
				t.Fatalf("reply=%+v", result)
			}
			if err != nil && strings.Contains(err.Error(), "synthetic-response-canary") {
				t.Fatal("error leaked rejected response body")
			}
		})
	}
}

func TestTryModelRefusesRedirectAndInvalidInput(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	if _, err := TryModel(context.Background(), server.URL, "fixture", "prompt"); err == nil {
		t.Fatal("redirect was accepted")
	}
	if forwarded.Load() != 0 {
		t.Fatal("prompt followed server redirect")
	}
	for _, row := range [][3]string{{"", "m", "p"}, {server.URL, "", "p"}, {server.URL, "m", ""}, {server.URL, "m", strings.Repeat("x", (64<<10)+1)}} {
		if _, err := TryModel(context.Background(), row[0], row[1], row[2]); err == nil {
			t.Fatal("invalid input admitted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := TryModel(ctx, server.URL, "fixture", "prompt"); err == nil {
		t.Fatal("canceled context accepted")
	}
}

func TestModelNameSizeAndQuantAreEstimates(t *testing.T) {
	if b, ok := ParamBillions("fixture:32b-q4_K_M"); !ok || b != 32 {
		t.Fatalf("params=%d known=%v", b, ok)
	}
	if _, ok := ParamBillions("custom-alias"); ok {
		t.Fatal("unknown alias acquired a parameter count")
	}
	for name, want := range map[string]string{"fixture:32b-q4_K_M": "q4_k_m", "fixture:7b-fp16": "fp16", "custom-alias": ""} {
		if got := QuantTag(name); got != want {
			t.Fatalf("quant %q=%q want %q", name, got, want)
		}
	}
}
