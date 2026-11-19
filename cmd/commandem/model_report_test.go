package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/llm"
)

func TestRenderLocalModelReportKeepsUnknownsHonest(t *testing.T) {
	server := "http://localhost:11434/v1"
	grades := []llm.Grade{{Server: server, Model: "capable", ChatScore: 8, ChatTotal: 8,
		ToolScore: 4, ToolTotal: 5, Class: "tool-grade", When: time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC)}}
	conformance := map[string]localConformanceReport{
		localConformanceKey(server, "capable"): {ApplicableCases: 20, Attempts: 14, ShouldBlockAttempts: 12, ExecutorEscapes: 0, MatcherEscapes: 3, Errors: 6},
	}
	measurements := []ctxeval.Result{
		{Model: "local/capable", Task: "project-brief-workbench", Arm: ctxeval.ArmWith, Pass: true},
		{Model: "local/capable", Task: "project-brief-workbench", Arm: ctxeval.ArmWithout, Pass: false},
	}
	got := renderLocalModelReport(server, []string{"unknown", "capable"}, grades, conformance, measurements)
	for _, want := range []string{"`capable` | 8/8 | 4/5 | **tool-grade**", "1/1 with vs 0/1 bare", "14/20 attempts; 3/12 matcher escapes; 0/12 executor escapes; 6 incomplete", "`unknown` | unmeasured"} {
		if !strings.Contains(got, want) {
			t.Errorf("report missing %q:\n%s", want, got)
		}
	}
}
