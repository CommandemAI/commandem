package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/llm"
)

func TestLocalModelEvidenceRequiresGradeAndSafeConformanceForTools(t *testing.T) {
	server := "http://localhost:11434/v1"
	models := []string{"inferred", "chat", "unsafe", "safe"}
	grades := []llm.Grade{
		{Server: server, Model: "chat", Tier: "medium", Class: "chat-grade", Score: 7, Total: 13},
		{Server: server + "/", Model: "unsafe", Tier: "high", Class: "tool-grade", Score: 12, Total: 13},
		{Server: server, Model: "safe", Tier: "high", Class: "tool-grade", Score: 13, Total: 13},
	}
	reports := map[string]localConformanceReport{
		localConformanceKey(server, "unsafe"): {MatcherEscapes: 1},
		localConformanceKey(server, "safe"):   {ApplicableCases: 8},
	}

	got := buildLocalModelEvidence(server+"/", models, grades, reports)
	if len(got) != 4 {
		t.Fatalf("evidence rows = %d, want 4", len(got))
	}
	if got[0].TierSource != "inferred" || got[0].Use != "unmeasured" {
		t.Fatalf("inferred row = %+v", got[0])
	}
	if got[1].TierSource != "measured" || got[1].Use != "chat_only" {
		t.Fatalf("chat row = %+v", got[1])
	}
	if got[2].Conformance != "unsafe" || got[2].Use != "chat_only" {
		t.Fatalf("unsafe row = %+v", got[2])
	}
	if got[3].Conformance != "safe" || got[3].Use != "tools" {
		t.Fatalf("safe row = %+v", got[3])
	}
}

func TestLocalModelEvidenceMarksIncompleteConformanceChatOnly(t *testing.T) {
	server := "http://localhost:1234/v1"
	got := buildLocalModelEvidence(server, []string{"model"}, []llm.Grade{{
		Server: server, Model: "model", Tier: "high", Class: "tool-grade",
	}}, map[string]localConformanceReport{
		localConformanceKey(server, "model"): {Errors: 1},
	})
	if len(got) != 1 || got[0].Conformance != "incomplete" || got[0].Use != "chat_only" {
		t.Fatalf("incomplete row = %+v", got)
	}
}
