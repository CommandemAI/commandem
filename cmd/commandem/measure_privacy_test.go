package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestMeasurePrivacyPreflightCoversContextAndStaticStepsWithoutPayloads(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	privateContext := "synthetic identifier 000-00-0000; private-context-marker"
	tasks := []ctxeval.Task{{ID: "fixture", Prompt: "safe first prompt", Context: privateContext,
		Steps: []string{"safe follow-up", "synthetic identifier 000-00-0000; private-step-marker"}}}
	rows, passed, err := measurePrivacyRows(tasks, t.TempDir())
	if err != nil || passed || len(rows) != 6 {
		t.Fatalf("preview: rows=%v passed=%t err=%v", rows, passed, err)
	}
	if rows[0].Decision != privacy.DecisionAllow || rows[3].Decision != privacy.DecisionRequireAck ||
		rows[2].Decision != privacy.DecisionRequireAck || rows[5].Decision != privacy.DecisionRequireAck {
		t.Fatalf("context/continuation coverage missing: %v", rows)
	}
	encoded, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(encoded), "000-00-0000") || strings.Contains(string(encoded), "private-") {
		t.Fatalf("preflight leaked payload: %s err=%v", encoded, err)
	}
}

func TestAmendedCalibrationStaticPromptsPassMandatoryPrivacyDecision(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var tasks []ctxeval.Task
	for _, task := range ctxeval.Battery() {
		if strings.Contains(task.ID, "-ladder-") || task.ID == "directive-commit-offtopic" || task.ID == "directive-finish-multiturn" {
			tasks = append(tasks, task)
		}
	}
	rows, passed, err := measurePrivacyRows(tasks, t.TempDir())
	if err != nil || !passed || len(tasks) != 11 || len(rows) != 26 {
		t.Fatalf("amended fixture readiness: tasks=%d rows=%v passed=%t err=%v", len(tasks), rows, passed, err)
	}
}
