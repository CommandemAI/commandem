package agents

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewRunIDUniqueSortable(t *testing.T) {
	a, b := NewRunID(), NewRunID()
	if a == b {
		t.Fatalf("ids collided: %q", a)
	}
	if !strings.Contains(a, "-") {
		t.Errorf("id %q not in <unix>-<hex> form", a)
	}
}

func TestRunsRoundTripAndQuery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	r1 := &AgentRun{RunID: NewRunID(), Project: "A", Task: "t1",
		Mode: "plan", Phase: Queued, Unattended: true,
		EnqueuedAt: time.Now().UTC()}
	r2 := &AgentRun{RunID: NewRunID(), Project: "B", Task: "t2",
		Phase: AwaitingApproval, EnqueuedAt: time.Now().UTC()}
	for _, r := range []*AgentRun{r1, r2} {
		if err := s.PutRun(r); err != nil {
			t.Fatalf("PutRun: %v", err)
		}
	}

	// Reload: runs persist alongside State in the same file.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(s2.ListRuns()) != 2 {
		t.Fatalf("want 2 runs, got %d", len(s2.ListRuns()))
	}
	got := s2.GetRun(r1.RunID)
	if got == nil || got.Project != "A" || got.Phase != Queued ||
		!got.Unattended || got.Mode != "plan" {
		t.Errorf("r1 round-trip mismatch: %+v", got)
	}
	if q := s2.RunsByPhase(Queued); len(q) != 1 || q[0].RunID != r1.RunID {
		t.Errorf("RunsByPhase(queued) = %+v", q)
	}
	if a := s2.RunsByPhase(AwaitingApproval); len(a) != 1 || a[0].Project != "B" {
		t.Errorf("RunsByPhase(awaiting) = %+v", a)
	}

	// Upsert by RunID: phase transition replaces, doesn't duplicate.
	got.Phase = Planning
	if err := s2.PutRun(got); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if len(s2.ListRuns()) != 2 {
		t.Errorf("upsert must not add a row: %d", len(s2.ListRuns()))
	}
	if s3, _ := LoadStoreAt(path); s3.GetRun(r1.RunID).Phase != Planning {
		t.Error("upsert phase not persisted")
	}
}

// Runs and the legacy per-project State coexist in one file without
// clobbering each other.
func TestRunsCoexistWithState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, _ := LoadStoreAt(path)
	if err := s.Set(&State{Project: "P", Task: "legacy",
		Phase: Planned, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRun(&AgentRun{RunID: "r-1", Project: "P", Task: "new",
		Phase: Queued, EnqueuedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	re, _ := LoadStoreAt(path)
	if re.Get("P") == nil || re.Get("P").Phase != Planned {
		t.Error("State clobbered by PutRun")
	}
	if re.GetRun("r-1") == nil {
		t.Error("Run lost after a State save")
	}
}
