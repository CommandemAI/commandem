package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/operation"
	"testing"
)

func TestOpRoutePlanProjectionDisclosesEditableAgentsWithoutResolution(t *testing.T) {
	candidates := []operation.Candidate{{MissionRef: "Synthetic@m-00000001", Agent: "claude", Model: "sonnet"}, {MissionRef: "Synthetic@m-00000002", Agent: "codex", Model: "synthetic-codex"}, {MissionRef: "Synthetic@m-00000003", Agent: "gemini"}, {MissionRef: "Synthetic@m-00000004", Theater: "web-presence"}}
	raw, err := json.Marshal(opPlanRoutes(candidates))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Agent      string `json:"configured_agent"`
		Model      string `json:"configured_model"`
		Editable   *bool  `json:"editable"`
		Resolution string `json:"resolution"`
		Theater    string `json:"theater"`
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
		// Theater (synergy #5) is a plain passthrough of Candidate.Theater,
		// never resolved here -- row0-2 declared none, row3 declared
		// "web-presence".
		if row.Theater != candidates[i].Theater {
			t.Errorf("PLAN_THEATER_PASSTHROUGH_WRONG: row%d got%q want%q", i, row.Theater, candidates[i].Theater)
		}
	}
}
