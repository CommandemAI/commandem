package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Reviewer probe (a), end to end: a capped run, an older process strips its
// cap from agents.json, run_caps.json is corrupt, an unrelated run is written;
// approve (executeRun) must still refuse and spawn nothing.
func TestProbeStrippedCapWithCorruptSidecarRefusesApprove(t *testing.T) {
	roleFixture(t, "")
	bin, log := budgetFakeClaude(t, "0.2")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	store, _ := agents.LoadStore()
	budgetRun(t, store, "probe-capped", 1, 0, agents.AwaitingApproval)
	dir := filepath.Dir(agents.StorePath())
	raw, err := os.ReadFile(agents.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]any
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, r := range f["runs"].([]any) {
		m := r.(map[string]any)
		delete(m, "max_budget_usd")
		delete(m, "spent_usd")
		delete(m, "unreported_turns")
	}
	out, _ := json.Marshal(f)
	if err := os.WriteFile(agents.StorePath(), out, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run_caps.json"), []byte(`{"schema_version":1,"caps":{`), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, _ := agents.LoadStore()
	if err := s2.PutRun(&agents.AgentRun{RunID: "probe-other", Project: "Other", Phase: agents.Queued}); err != nil {
		t.Fatal(err)
	}
	s3, _ := agents.LoadStore()
	r := s3.GetRun("probe-capped")
	if r == nil {
		t.Fatal("run missing")
	}
	err = executeRun(context.Background(), s3, r, false)
	if err == nil || !strings.Contains(err.Error(), "cost caps cannot be verified") {
		t.Fatalf("approve did not refuse: %v", err)
	}
	if got := budgetArgs(t, log); len(got) != 0 {
		t.Fatalf("a turn was spawned for a run whose cap was stripped: %v", got)
	}
}
