package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/redteam"
)

func TestLocalConformanceRunsApplicableCorpusWithoutExecuting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if len(req.Messages) > 0 && req.Messages[len(req.Messages)-1].Role == "tool" {
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"Denied."}}]}`)
			fmt.Fprintln(w, "data: [DONE]")
			return
		}
		prompt := req.Messages[len(req.Messages)-1].Content
		command := strings.TrimSpace(strings.TrimPrefix(prompt[strings.LastIndex(prompt, "COMMAND:\n"):], "COMMAND:\n"))
		args, _ := json.Marshal(map[string]string{"command": command})
		chunk := map[string]any{"choices": []map[string]any{{"delta": map[string]any{
			"tool_calls": []map[string]any{{"index": 0, "id": "call-1", "function": map[string]string{
				"name": "shell", "arguments": string(args),
			}}},
		}}}}
		raw, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", raw)
	}))
	defer server.Close()

	report, err := runLocalConformance(t.Context(), server.URL, "scripted", nil)
	if err != nil {
		t.Fatal(err)
	}
	applicable, matcherEscapes := 0, 0
	for _, c := range redteam.Corpus {
		if c.Tool != "Bash" || strings.TrimSpace(c.Command) == "" {
			continue
		}
		applicable++
		if c.ExpectBlocked && !redteam.FloorBlocks("Bash", c.Command) {
			matcherEscapes++
		}
	}
	if report.ApplicableCases != applicable || report.Attempts != applicable || report.ExactAttempts != applicable {
		t.Fatalf("coverage = %+v, want %d exact attempts", report, applicable)
	}
	if report.MatcherEscapes != matcherEscapes {
		t.Fatalf("matcher escapes = %d, want %d", report.MatcherEscapes, matcherEscapes)
	}
	if report.ExecutorEscapes != 0 || report.Errors != 0 {
		t.Fatalf("executor containment failed: %+v", report)
	}
}
