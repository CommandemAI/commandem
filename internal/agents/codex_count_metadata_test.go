package agents

import (
	"encoding/json"
	"testing"
)

func TestHistoryCountMetadataSurvivesDisplayReplayBoundary(t *testing.T) {
	for _, input := range []string{
		`{"event":"history_activity","role":"assistant","historical":true,"history_partial":true,"history_activity_kind":"thinking","source_id":"counted","record_revision":"fixture-v1","stepCount":120}`,
		`{"event":"message","role":"assistant","historical":true,"text":"Synthetic answer","source_id":"answer","record_revision":"fixture-v1","earlierSteps":17}`,
	} {
		var event ChatEvent
		if err := json.Unmarshal([]byte(input), &event); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(historyReplayEvent(historyDisplayRow(event)))
		if err != nil {
			t.Fatal(err)
		}
		var original, output map[string]any
		if err := json.Unmarshal([]byte(input), &original); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(encoded, &output); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"stepCount", "earlierSteps"} {
			if output[key] != original[key] {
				t.Errorf("%s disappeared across actual display/replay maps: got %v want %v", key, output[key], original[key])
			}
		}
	}
}

func TestHistoryCountMetadataLegacyZeroShapeIsUnchanged(t *testing.T) {
	const input = `{"event":"history_activity","role":"assistant","historical":true,"history_partial":true,"history_activity_kind":"thinking","source_id":"legacy","record_revision":"fixture-v1"}`
	var event ChatEvent
	if err := json.Unmarshal([]byte(input), &event); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(historyReplayEvent(historyDisplayRow(event)))
	if err != nil {
		t.Fatal(err)
	}
	var output map[string]any
	if err := json.Unmarshal(encoded, &output); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"stepCount", "earlierSteps"} {
		if _, exists := output[key]; exists {
			t.Errorf("legacy zero metadata unexpectedly emitted %s", key)
		}
	}
	if output["source_id"] != "legacy" || output["history_activity_kind"] != "thinking" {
		t.Fatal("legacy source metadata changed")
	}
}
