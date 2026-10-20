package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStalledOutcomesPreservesGUIAttributionAndDoesNotRewriteLegacyRows(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	support := t.TempDir()
	path := filepath.Join(support, "autocontinue_outcomes.jsonl")
	before := []byte(`{"ts":"fixture","source":"gui","outcome_id":"continuation-1","project":"fixture","session_id":"same-native-id","agent":"codex","account":"secondary","decision":"continue","next_turn":{"tool_uses":2}}
{"ts":"legacy","source":"gui","project":"fixture","session_id":"same-native-id"}
`)
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	out, diag, code := c.runEnv([]string{"COMMANDEM_HOME=" + support}, "stalled", "--outcomes", "--json")
	if code != 0 || diag != "" {
		t.Fatalf("outcomes inspector exit=%d stderr=%q stdout=%q", code, diag, out)
	}
	var envelope struct {
		Count    int              `json:"count"`
		Outcomes []map[string]any `json:"outcomes"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Count != 2 || len(envelope.Outcomes) != 2 {
		t.Fatalf("unexpected outcome envelope: %+v", envelope)
	}
	row := envelope.Outcomes[0]
	if row["outcome_id"] != "continuation-1" || row["agent"] != "codex" || row["account"] != "secondary" {
		t.Fatalf("GUI attribution lost: %+v", row)
	}
	for _, key := range []string{"outcome_id", "agent", "account"} {
		if _, exists := envelope.Outcomes[1][key]; exists {
			t.Errorf("inspector invented legacy %s", key)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("inspection mutated source evidence: %v", err)
	}
}
