package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildBriefMePrompt(t *testing.T) {
	bctx := &briefMeContext{
		AttentionProjects: []briefMeProject{
			{Name: "foo", Bucket: "attention", Action: "investigate failing checks"},
		},
		ActiveProjects: []briefMeProject{
			{Name: "bar", Bucket: "active", Action: ""},
		},
		PendingReviews: 2,
		GeneratedAt:    "2026-05-30T10:00:00Z",
	}

	prompt := buildBriefMePrompt(bctx)

	// Should contain the system prompt.
	if !strings.Contains(prompt, "developer productivity assistant") {
		t.Error("prompt missing system instruction")
	}
	// Should contain the context as JSON.
	if !strings.Contains(prompt, "foo") {
		t.Error("prompt missing project name")
	}
	if !strings.Contains(prompt, "pending_reviews") {
		t.Error("prompt missing pending reviews field")
	}
	// Should be valid: the JSON portion should parse.
	idx := strings.Index(prompt, "Context:\n")
	if idx < 0 {
		t.Fatal("prompt missing Context: header")
	}
	jsonPart := prompt[idx+len("Context:\n"):]
	var parsed briefMeContext
	if err := json.Unmarshal([]byte(jsonPart), &parsed); err != nil {
		t.Fatalf("context JSON portion does not parse: %v", err)
	}
	if parsed.PendingReviews != 2 {
		t.Errorf("got pending_reviews=%d, want 2", parsed.PendingReviews)
	}
}

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"", 0},
		{"a", 1},
		{"abcd", 1},
		{"abcde", 2},
		{"abcdefgh", 2},
		{strings.Repeat("x", 100), 25},
	}
	for _, tt := range tests {
		got := estimateTokens(tt.input)
		if got != tt.want {
			t.Errorf("estimateTokens(%d chars) = %d, want %d",
				len(tt.input), got, tt.want)
		}
	}
}

func TestEstimateBriefMeCost(t *testing.T) {
	// 1000 tokens at $3/1M = $0.003
	cost := estimateBriefMeCost(1000)
	if cost < 0.002 || cost > 0.004 {
		t.Errorf("estimateBriefMeCost(1000) = %f, want ~0.003", cost)
	}
}

func TestBriefMeContextMarshal(t *testing.T) {
	bctx := &briefMeContext{
		AttentionProjects: []briefMeProject{
			{Name: "proj-a", Bucket: "attention", Action: "review"},
		},
		PendingReviews: 0,
		GeneratedAt:    "2026-05-30T08:00:00Z",
	}
	data, err := json.Marshal(bctx)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), "proj-a") {
		t.Error("marshalled JSON missing project name")
	}
}
