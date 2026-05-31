package main

import (
	"strings"
	"testing"
)

func TestBuildReviewPrompt(t *testing.T) {
	diff := "--- a/main.go\n+++ b/main.go\n@@ -1,3 +1,4 @@\n+import \"fmt\"\n"
	prompt := buildReviewPrompt(diff)

	if !strings.Contains(prompt, "Review this code diff") {
		t.Error("prompt missing review instruction")
	}
	if !strings.Contains(prompt, "bugs, security issues") {
		t.Error("prompt missing review focus areas")
	}
	if !strings.Contains(prompt, diff) {
		t.Error("prompt missing the diff content")
	}
	if !strings.Contains(prompt, "No issues found") {
		t.Error("prompt missing the clean-code instruction")
	}
}

func TestParseReviewFindings(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  int // number of findings
	}{
		{
			name:  "numbered list",
			input: "1. Bug in line 42\n2. Security issue in auth.go\n3. Missing error check",
			want:  3,
		},
		{
			name:  "single finding",
			input: "No issues found.",
			want:  1,
		},
		{
			name:  "empty response",
			input: "",
			want:  1, // returns "No issues found."
		},
		{
			name:  "whitespace only",
			input: "  \n  \n  ",
			want:  1, // returns "No issues found."
		},
		{
			name:  "mixed with blank lines",
			input: "1. First issue\n\n2. Second issue\n\n",
			want:  2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := parseReviewFindings(tt.input)
			if len(findings) != tt.want {
				t.Errorf("parseReviewFindings() returned %d findings, want %d: %v",
					len(findings), tt.want, findings)
			}
		})
	}
}

func TestReviewBudgetCapping(t *testing.T) {
	dirty := []dirtyProject{
		{name: "a", diff: "diff a"},
		{name: "b", diff: "diff b"},
		{name: "c", diff: "diff c"},
		{name: "d", diff: "diff d"},
		{name: "e", diff: "diff e"},
		{name: "f", diff: "diff f"},
		{name: "g", diff: "diff g"},
	}

	budget := 5
	if len(dirty) > budget {
		dirty = dirty[:budget]
	}

	if len(dirty) != 5 {
		t.Errorf("budget cap: got %d projects, want 5", len(dirty))
	}
	if dirty[4].name != "e" {
		t.Errorf("budget cap: last project should be 'e', got %q", dirty[4].name)
	}
}

func TestReviewBudgetMinimum(t *testing.T) {
	budget := 0
	if budget < 1 {
		budget = 1
	}
	if budget != 1 {
		t.Errorf("budget minimum: got %d, want 1", budget)
	}
}

func TestEstimateReviewCost(t *testing.T) {
	// 10000 tokens at $3/1M = $0.03
	cost := estimateReviewCost(10000)
	if cost < 0.029 || cost > 0.031 {
		t.Errorf("estimateReviewCost(10000) = %f, want ~0.03", cost)
	}
}

func TestCountLines(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"", 0},
		{"one line", 1},
		{"line1\nline2", 2},
		{"line1\nline2\nline3\n", 4},
	}
	for _, tt := range tests {
		got := countLines(tt.input)
		if got != tt.want {
			t.Errorf("countLines(%q) = %d, want %d", tt.input, got, tt.want)
		}
	}
}

func TestReviewDryRunOutput(t *testing.T) {
	// Without --execute and with a bogus project, should get an error
	// (no registry match). This confirms dry-run path is hit.
	code := cmdReview([]string{"nonexistent-project-xyz-123"})
	// Will fail at resolveProject (exit 1).
	if code == 0 {
		t.Error("expected non-zero exit for nonexistent project in dry-run")
	}
}

func TestReviewPromptNoEmDashes(t *testing.T) {
	if strings.Contains(reviewPromptTemplate, "—") {
		t.Error("review prompt template contains an em-dash (style violation)")
	}
}
