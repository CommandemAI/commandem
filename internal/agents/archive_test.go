package agents

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/runreview"
)

// TestCapTerminalRunsArchivesDroppedRuns pins the no-information-loss
// guarantee: when capTerminalRunsLocked drops the oldest terminal runs
// beyond maxTerminalRuns, each dropped run must be readable afterward from
// RecentArchivedRuns -- NOT merely deleted. Before archive.go existed, the
// cap simply called delete(s.runs, r.RunID) with nothing written anywhere
// else for a run whose terminal transition never went through
// agents.AppendReceipt (every `commandem kill`, see agentkill.go -- it
// writes Phase=Killed via PutRun directly, no receipt).
func TestCapTerminalRunsArchivesDroppedRuns(t *testing.T) {
	// This control measures retention of acknowledged terminal history;
	// the pending-failure opposite lives in TestRunFailureGroupLiveAndArchiveRetentionUseAcknowledgmentInterface.
	memory := &runreview.Memory{}
	restore := runreview.UseBackend(memory)
	defer restore()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-time.Duration(maxTerminalRuns+40) * time.Minute)

	over := 20
	for i := 0; i < maxTerminalRuns+over; i++ {
		memory.Record(fmt.Sprintf("killed-%d", i), runreview.Acknowledgment{Kind: "seen", Actor: "owner", At: time.Now()})
		if err := s.PutRun(&AgentRun{
			RunID: fmt.Sprintf("killed-%d", i), Project: "p", Phase: Killed,
			// Mirrors agentkill.go exactly: no receipt was ever written for
			// this run. Err is the exact string `commandem kill` stamps.
			Err:        "killed via commandem kill",
			EnqueuedAt: base, EndedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}

	// The oldest `over` runs should have been dropped from the live store...
	re := mustReload(t, path)
	for i := 0; i < over; i++ {
		if re.GetRun(fmt.Sprintf("killed-%d", i)) != nil {
			t.Errorf("killed-%d should have been capped out of the live store", i)
		}
	}

	// ...but must NOT have vanished: each must be recoverable from the
	// archive, with its Err and RunID intact (the exact fields that would
	// otherwise be lost since no receipt was ever written for a kill).
	archived, err := RecentArchivedRuns(0)
	if err != nil {
		t.Fatalf("RecentArchivedRuns: %v", err)
	}
	if len(archived) != over {
		t.Fatalf("archived runs = %d, want %d", len(archived), over)
	}
	recent, err := RecentArchivedRuns(2)
	if err != nil || len(recent) != 2 || recent[0].RunID != archived[over-2].RunID || recent[1].RunID != archived[over-1].RunID {
		t.Fatalf("recent archived runs: %v, %v", recent, err)
	}
	byID := map[string]*AgentRun{}
	for _, r := range archived {
		byID[r.RunID] = r
	}
	for i := 0; i < over; i++ {
		id := fmt.Sprintf("killed-%d", i)
		a := byID[id]
		if a == nil {
			t.Errorf("%s missing from archive -- information lost", id)
			continue
		}
		if a.Err != "killed via commandem kill" {
			t.Errorf("%s archived Err = %q, want the original kill message", id, a.Err)
		}
		if a.Phase != Killed {
			t.Errorf("%s archived Phase = %q, want killed", id, a.Phase)
		}
	}
}

// TestPruneTerminalRunsArchivesDroppedRuns covers the OTHER deletion path:
// a manual `queue --prune` (PruneTerminalRuns) must archive exactly like
// the automatic cap does.
func TestPruneTerminalRunsArchivesDroppedRuns(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := s.PutRun(&AgentRun{RunID: "live", Project: "p", Phase: Executing, EnqueuedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRun(&AgentRun{RunID: "done-1", Project: "p", Phase: Done, EnqueuedAt: now, EndedAt: now, Task: "ship it"}); err != nil {
		t.Fatal(err)
	}

	n, err := s.PruneTerminalRuns()
	if err != nil || n != 1 {
		t.Fatalf("PruneTerminalRuns: n=%d err=%v, want 1,nil", n, err)
	}

	archived, err := RecentArchivedRuns(0)
	if err != nil {
		t.Fatalf("RecentArchivedRuns: %v", err)
	}
	if len(archived) != 1 || archived[0].RunID != "done-1" || archived[0].Task != "ship it" {
		t.Fatalf("archive after prune = %+v, want exactly done-1 with Task=ship it", archived)
	}
}

// TestLargeAgentsStoreStaysBoundedAndArchived is the "large synthetic
// store" scale check: a store well past realistic field size (the
// observed real-world agents.json held 227 runs / 1.37 MB) must still end
// up capped to maxTerminalRuns live entries, while every dropped run is
// fully recoverable from the archive -- proving the live-store-small
// contract and the no-loss contract hold together at scale, not just for
// a handful of synthetic rows.
func TestLargeAgentsStoreStaysBoundedAndArchived(t *testing.T) {
	// This control measures retention of acknowledged terminal history;
	// the pending-failure opposite lives in TestRunFailureGroupLiveAndArchiveRetentionUseAcknowledgmentInterface.
	memory := &runreview.Memory{}
	restore := runreview.UseBackend(memory)
	defer restore()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-2000 * time.Minute)

	const total = 1000 // well beyond the real-world 227-run report
	for i := 0; i < total; i++ {
		memory.Record(fmt.Sprintf("r-%d", i), runreview.Acknowledgment{Kind: "seen", Actor: "owner", At: time.Now()})
		phase := Done
		errMsg := ""
		if i%3 == 0 {
			phase = Killed
			errMsg = "killed via commandem kill"
		} else if i%7 == 0 {
			phase = Failed
			errMsg = "boom"
		}
		if err := s.PutRun(&AgentRun{
			RunID: fmt.Sprintf("r-%d", i), Project: "p", Phase: phase, Err: errMsg,
			EnqueuedAt: base, EndedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}

	re := mustReload(t, path)
	live := re.ListRuns()
	if len(live) != maxTerminalRuns {
		t.Fatalf("live store holds %d runs, want exactly %d (the cap)", len(live), maxTerminalRuns)
	}

	archived, err := RecentArchivedRuns(0)
	if err != nil {
		t.Fatalf("RecentArchivedRuns: %v", err)
	}
	wantArchived := total - maxTerminalRuns
	if len(archived) != wantArchived {
		t.Fatalf("archived runs = %d, want %d", len(archived), wantArchived)
	}

	// Spot-check: the very oldest run (r-0, a killed run with no receipt
	// path) must be fully recoverable, not merely counted.
	var found *AgentRun
	for _, r := range archived {
		if r.RunID == "r-0" {
			found = r
			break
		}
	}
	if found == nil {
		t.Fatal("r-0 (the oldest dropped run) missing from archive")
	}
	if found.Phase != Killed || found.Err != "killed via commandem kill" {
		t.Errorf("r-0 archived as %+v, want Phase=killed Err=%q", found, "killed via commandem kill")
	}
}
