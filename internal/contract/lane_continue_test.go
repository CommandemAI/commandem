package contract

import (
	"encoding/json"
	"os"
	"testing"
)

func TestLaneContinueLineMatchesVocabulary(t *testing.T) {
	data, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var vocabulary struct {
		Line string `json:"lane_continue_line"`
	}
	if err := json.Unmarshal(data, &vocabulary); err != nil {
		t.Fatal(err)
	}
	if vocabulary.Line == "" || vocabulary.Line != LaneContinueLine {
		t.Fatalf("lane_continue_line = %q, want %q", vocabulary.Line, LaneContinueLine)
	}
}
