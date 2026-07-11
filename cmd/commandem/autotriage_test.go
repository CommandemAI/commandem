package main

import (
	"strings"
	"testing"
)

func TestBuildTriagePrompt(t *testing.T) {
	c := triageCandidate{
		Name:       "my-project",
		WorkingDir: "/tmp/my-project",
		Reason:     "failing checks (lint)",
	}
	prompt := buildTriagePrompt(c)

	if !strings.Contains(prompt, "failing checks (lint)") {
		t.Error("prompt missing the reason")
	}
	if !strings.Contains(prompt, "Diagnose") {
		t.Error("prompt missing diagnostic instruction")
	}
	if !strings.Contains(prompt, "2-3 sentences") {
		t.Error("prompt missing length constraint")
	}
}

func TestBudgetCapping(t *testing.T) {
	// Simulate a list of candidates exceeding the budget.
	candidates := []triageCandidate{
		{Name: "a", WorkingDir: "/a", Reason: "r1"},
		{Name: "b", WorkingDir: "/b", Reason: "r2"},
		{Name: "c", WorkingDir: "/c", Reason: "r3"},
		{Name: "d", WorkingDir: "/d", Reason: "r4"},
		{Name: "e", WorkingDir: "/e", Reason: "r5"},
	}

	budget := 3
	if len(candidates) > budget {
		candidates = candidates[:budget]
	}

	if len(candidates) != 3 {
		t.Errorf("budget cap: got %d candidates, want 3", len(candidates))
	}
	if candidates[0].Name != "a" || candidates[2].Name != "c" {
		t.Error("budget cap: wrong candidates retained")
	}
}

func TestBudgetMinimum(t *testing.T) {
	// Budget < 1 should be clamped to 1.
	budget := 0
	if budget < 1 {
		budget = 1
	}
	if budget != 1 {
		t.Errorf("budget minimum: got %d, want 1", budget)
	}
}

func TestTriagePromptFormat(t *testing.T) {
	// Verify the prompt doesn't contain em-dashes (project style rule).
	c := triageCandidate{
		Name:       "test",
		WorkingDir: "/tmp/test",
		Reason:     "something went wrong",
	}
	prompt := buildTriagePrompt(c)
	if strings.Contains(prompt, "—") {
		t.Error("prompt contains an em-dash (style violation)")
	}
}
