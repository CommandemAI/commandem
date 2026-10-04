package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAutoContinueGUIIdentitySurvivesTheGoInspector(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := autoContinueOutcomesPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	// Same native ID, different provider/Profile namespace. Missing identity
	// in legacy rows stays missing instead of being inferred as the current one.
	rows := `{"ts":"fixture","source":"gui","outcome_id":"continuation-1","project":"fixture","session_id":"same-native-id","agent":"codex","account":"secondary","next_turn":{"tool_uses":2}}
{"ts":"legacy","source":"gui","project":"fixture","session_id":"same-native-id"}
`
	if err := os.WriteFile(path, []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readAutoContinueOutcomes(0)
	if len(got) != 2 || got[0].OutcomeID != "continuation-1" || got[0].Agent != "codex" || got[0].Account != "secondary" || got[0].NextTurn.ToolUses != 2 {
		t.Fatalf("lost GUI attribution: %+v", got)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var inspected []map[string]any
	if err := json.Unmarshal(b, &inspected); err != nil {
		t.Fatal(err)
	}
	if inspected[0]["outcome_id"] != "continuation-1" || inspected[0]["account"] != "secondary" {
		t.Fatalf("JSON inspection dropped identity: %s", b)
	}
	if _, exists := inspected[1]["outcome_id"]; exists {
		t.Fatalf("legacy identity invented: %s", b)
	}
}
