package interactionevents

import "testing"

func TestSuggestionEligibilityJoinsOnlyExactUnambiguousGeneratedPath(t *testing.T) {
	start := Event{ID: "request", ImpressionID: "request", Family: "suggestion", Stage: "eligible", SuggestionKind: "smart_reply", GenerationPath: "unknown", Provider: "claude", Model: "sonnet", ProjectID: "fixture"}
	generated := start
	generated.Stage, generated.GenerationPath, generated.CandidateCount = "generated", "deterministic", 1
	for _, tc := range []struct {
		name     string
		extra    []Event
		resolved bool
	}{
		{"exact", []Event{generated}, true},
		{"incomplete", nil, false},
		{"foreign-model", func() []Event { e := generated; e.Model = "other"; return []Event{e} }(), false},
		{"contradictory-paths", func() []Event { e := generated; e.GenerationPath = "generated_model"; return []Event{generated, e} }(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := append([]Event{start}, tc.extra...)
			got := buildSuggestionMetrics(events)
			if got.EligibleRequests != 1 {
				t.Fatalf("denominator duplicated: %+v", got)
			}
			path := "unknown"
			if tc.resolved {
				path = "deterministic"
			}
			found := false
			for _, group := range got.Groups {
				if group.GenerationPath == path && group.EligibleRequests == 1 {
					found = true
				}
			}
			if !found {
				t.Fatalf("eligibility not preserved in %s: %+v", path, got.Groups)
			}
			if events[0].GenerationPath != "unknown" {
				t.Fatal("source event was rewritten")
			}
		})
	}
}
