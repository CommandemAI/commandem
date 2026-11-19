package main

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	// Default (owner decision 2026-11-13): personal data is logged, not
	// refused, for unattended text too. The rows still show it was seen.
	rows, passed, err := measurePrivacyRows(tasks, t.TempDir())
	if err != nil || !passed || len(rows) != 6 {
		t.Fatalf("preview: rows=%v passed=%t err=%v", rows, passed, err)
	}
	for _, i := range []int{2, 3, 5} {
		if rows[i].Decision != privacy.DecisionAllow || rows[i].FindingCounts["personal_data"] == 0 || !strings.Contains(rows[i].Rule, "logged") {
			t.Fatalf("row %d must be a logged finding: %+v", i, rows[i])
		}
	}
	if rows[0].Decision != privacy.DecisionAllow || len(rows[0].FindingCounts) != 0 {
		t.Fatalf("clean first row: %+v", rows[0])
	}
	// With the opt-in stricter rule for non-owner text the same rows refuse.
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_HOME"), "settings.toml"), []byte("privacy_other_messages = \"ask\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	strict, strictPassed, err := measurePrivacyRows(tasks, t.TempDir())
	if err != nil || strictPassed || strict[0].Decision != privacy.DecisionAllow || strict[3].Decision != privacy.DecisionRequireAck ||
		strict[2].Decision != privacy.DecisionRequireAck || strict[5].Decision != privacy.DecisionRequireAck {
		t.Fatalf("context/continuation coverage missing under ask: %v passed=%t err=%v", strict, strictPassed, err)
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
