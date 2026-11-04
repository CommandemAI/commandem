package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stripCap rewrites agents.json the way a process built before max_budget_usd
// existed does: the run is read into a struct without the field and saved.
func stripCap(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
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
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Reproduced 2026-11-04 with an old build's chat write: the cap vanished from a
// queued run, so it would have run under the $5 backstop instead of its $1 cap.
func TestRunCapSurvivesAnOlderProcessRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	if err := s.PutRun(&AgentRun{RunID: "r1", Project: "P", Phase: Queued, MaxBudgetUSD: 1, SpentUSD: 0.25}); err != nil {
		t.Fatal(err)
	}
	stripCap(t, path)
	raw, _ := os.ReadFile(path)
	if json.Valid(raw) && containsKey(raw, "max_budget_usd") {
		t.Fatal("fixture did not strip the cap")
	}
	for _, load := range []func() (*Store, error){
		func() (*Store, error) { return LoadStoreAt(path) },
		func() (*Store, error) { return loadStoreAt(path, false) },
	} {
		s2, err := load()
		if err != nil {
			t.Fatal(err)
		}
		if r := s2.GetRun("r1"); r == nil || r.MaxBudgetUSD != 1 || r.SpentUSD != 0.25 {
			t.Fatalf("cap not restored on load: %+v", r)
		}
	}
	// A write after the strip (mutate reloads under the lock) re-persists it.
	s3, _ := LoadStoreAt(path)
	stripCap(t, path)
	if err := s3.PutRun(&AgentRun{RunID: "r2", Project: "P", Phase: Queued}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if !containsKey(raw, "max_budget_usd") {
		t.Fatal("cap not written back after a strip-then-write")
	}
	if r := s3.GetRun("r1"); r == nil || r.MaxBudgetUSD != 1 {
		t.Fatalf("in-memory cap lost: %+v", r)
	}
}

func containsKey(raw []byte, key string) bool {
	return len(raw) > 0 && json.Valid(raw) && strings.Contains(string(raw), `"`+key+`"`)
}

// An unreadable sidecar must be visible so execution can refuse instead of
// falling back to the backstop for a run that may have had a cap.
func TestUnreadableRunCapsAreReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	_ = s.PutRun(&AgentRun{RunID: "r1", Project: "P", Phase: Queued, MaxBudgetUSD: 1})
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), runCapsFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if s2.CapsError() == nil {
		t.Fatal("corrupt run caps file was not reported")
	}
}

// A cap that cannot be recorded must not be accepted as an uncapped run.
func TestCapThatCannotBeRecordedFailsTheWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")
	s, _ := LoadStoreAt(path)
	if err := os.Mkdir(filepath.Join(dir, runCapsFile), 0o700); err != nil { // a directory where the file must go
		t.Fatal(err)
	}
	if err := s.PutRun(&AgentRun{RunID: "r1", Project: "P", Phase: Queued, MaxBudgetUSD: 1}); err == nil {
		t.Fatal("PutRun accepted a capped run whose cap could not be recorded")
	}
}
