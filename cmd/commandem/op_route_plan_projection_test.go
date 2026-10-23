package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/operation"
	"testing"
)

func TestOpRoutePlanProjectionDisclosesEditableAgentsWithoutResolution(t *testing.T) {
	candidates := []operation.Candidate{{MissionRef: "Synthetic@m-00000001", Agent: "claude", Model: "sonnet"}, {MissionRef: "Synthetic@m-00000002", Agent: "codex", Model: "synthetic-codex"}, {MissionRef: "Synthetic@m-00000003", Agent: "gemini"}, {MissionRef: "Synthetic@m-00000004"}}
	raw, err := json.Marshal(opPlanRoutes(candidates))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Agent      string `json:"configured_agent"`
		Model      string `json:"configured_model"`
		Editable   *bool  `json:"editable"`
		Resolution string `json:"resolution"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != len(candidates) {
		t.Fatalf("INVALID projection admission: %v", err)
	}
	for i, row := range rows {
		expected := i < 2
		if row.Editable == nil {
			t.Errorf("PLAN_EDITABILITY_MISSING: row%d", i)
		} else if *row.Editable != expected {
			t.Errorf("PLAN_EDITABILITY_WRONG: row%d got%t want%t", i, *row.Editable, expected)
		}
		if row.Agent != candidates[i].Agent || row.Model != candidates[i].Model || row.Resolution != "resolved_at_dispatch" {
			t.Errorf("PLAN_HINT_RESOLVED_OR_CHANGED: row%d", i)
		}
	}
}
