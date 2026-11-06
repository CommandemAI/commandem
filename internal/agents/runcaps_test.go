package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var capT0 = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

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

func hasKey(path, key string) bool {
	raw, _ := os.ReadFile(path)
	return strings.Contains(string(raw), `"`+key+`"`)
}

func cappedRun(id string, cap float64) *AgentRun {
	return &AgentRun{RunID: id, Project: "P", Phase: Queued, MaxBudgetUSD: cap, EnqueuedAt: capT0}
}

func capFixture(t *testing.T) (string, string, *Store) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")
	s, _ := LoadStoreAt(path)
	if err := s.PutRun(cappedRun("r1", 1)); err != nil {
		t.Fatal(err)
	}
	return dir, path, s
}

// Reproduced 2026-11-04 with an old build's chat write: the cap vanished from a
// queued run, so it would have run under the $5 backstop instead of its $1 cap.
func TestRunCapSurvivesAnOlderProcessRewrite(t *testing.T) {
	_, path, s := capFixture(t)
	r := cappedRun("r1", 1)
	r.SpentUSD = 0.25
	_ = s.PutRun(r)
	stripCap(t, path)
	if hasKey(path, "max_budget_usd") {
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
	s3, _ := LoadStoreAt(path)
	stripCap(t, path)
	if err := s3.PutRun(&AgentRun{RunID: "r2", Project: "P", Phase: Queued}); err != nil {
		t.Fatal(err)
	}
	if !hasKey(path, "max_budget_usd") {
		t.Fatal("cap not written back after a strip-then-write")
	}
}

// Review 1: a corrupt sidecar used to be quarantined, then rebuilt by the next
// write, after which a stripped cap was permanently gone and the error cleared.
func TestCorruptCapsStayCorruptAcrossWrites(t *testing.T) {
	dir, path, _ := capFixture(t)
	sidecar := filepath.Join(dir, runCapsFile)
	if err := os.WriteFile(sidecar, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	stripCap(t, path)
	s2, _ := LoadStoreAt(path)
	if s2.CapsError() == nil {
		t.Fatal("corrupt sidecar not reported")
	}
	if err := s2.PutRun(&AgentRun{RunID: "other", Project: "Q", Phase: Queued}); err != nil { // unrelated write (kill must keep working)
		t.Fatalf("unrelated write refused: %v", err)
	}
	if b, _ := os.ReadFile(sidecar); string(b) != "{not json" {
		t.Fatalf("sidecar was rewritten or renamed: %q", b)
	}
	s3, _ := LoadStoreAt(path)
	if s3.CapsError() == nil {
		t.Fatal("error cleared after an unrelated write: execution would fail open")
	}
}

// Review 2: a newer sidecar must never be rewritten (data loss on downgrade).
func TestNewerCapsSchemaIsRefusedAndKept(t *testing.T) {
	dir, path, s := capFixture(t)
	sidecar := filepath.Join(dir, runCapsFile)
	future := `{"schema_version":9,"ever_capped":true,"caps":{},"new_field":1}`
	if err := os.WriteFile(sidecar, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, _ := LoadStoreAt(path)
	if s2.CapsError() == nil {
		t.Fatal("newer schema not refused")
	}
	if err := s2.PutRun(&AgentRun{RunID: "o", Project: "Q", Phase: Queued}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(sidecar); string(b) != future {
		t.Fatalf("newer sidecar rewritten: %s", b)
	}
	_ = s
}

// Review 3: a deleted sidecar is an error while a run still carries a cap; the
// limit (no capped run left) is documented, not detectable.
func TestDeletedCapsIsDetectedWhileACappedRunWaits(t *testing.T) {
	dir, path, _ := capFixture(t)
	if err := os.Remove(filepath.Join(dir, runCapsFile)); err != nil {
		t.Fatal(err)
	}
	s2, _ := LoadStoreAt(path)
	if s2.CapsError() == nil {
		t.Fatal("deleted sidecar with a capped queued run not detected")
	}
	// Only finished capped runs: nothing can still execute, so no error.
	f := cappedRun("done1", 1)
	f.Phase = Done
	dir2 := t.TempDir()
	p2 := filepath.Join(dir2, "agents.json")
	s3, _ := LoadStoreAt(p2)
	_ = s3.PutRun(f)
	_ = os.Remove(filepath.Join(dir2, runCapsFile))
	if s4, _ := LoadStoreAt(p2); s4.CapsError() != nil {
		t.Fatalf("history-only capped run made a missing sidecar an error: %v", s4.CapsError())
	}
}

// Review 4: an entry for a different record never caps it, and spend only grows
// whichever side holds the larger number.
func TestCapEntriesMatchTheirRunAndSpendIsMonotonic(t *testing.T) {
	dir, path, s := capFixture(t)
	r := cappedRun("r1", 1)
	r.SpentUSD = 0.6
	_ = s.PutRun(r)
	// A later write with LOWER spend must not lower the sidecar's number.
	r2 := cappedRun("r1", 1)
	r2.SpentUSD = 0.4
	_ = s.PutRun(r2)
	var d runCapsDoc
	raw, _ := os.ReadFile(filepath.Join(dir, runCapsFile))
	_ = json.Unmarshal(raw, &d)
	if d.Caps["r1"] == nil || d.Caps["r1"].SpentUSD != 0.6 {
		t.Fatalf("sidecar spend went down: %+v", d.Caps["r1"])
	}
	// A different record that reuses the id (different project/enqueue time).
	stripCap(t, path)
	f, _ := os.ReadFile(path)
	var m map[string]any
	_ = json.Unmarshal(f, &m)
	m["runs"].([]any)[0].(map[string]any)["project"] = "Other"
	out, _ := json.Marshal(m)
	_ = os.WriteFile(path, out, 0o600)
	s3, _ := LoadStoreAt(path)
	if r := s3.GetRun("r1"); r == nil || r.MaxBudgetUSD != 0 {
		t.Fatalf("stale entry capped a different record: %+v", r)
	}
}

func TestUnreadableRunCapsAreReported(t *testing.T) {
	dir, path, _ := capFixture(t)
	_ = os.WriteFile(filepath.Join(dir, runCapsFile), []byte("{not json"), 0o600)
	if s2, _ := LoadStoreAt(path); s2.CapsError() == nil {
		t.Fatal("corrupt run caps file was not reported")
	}
}

// A cap that cannot be recorded must not be accepted as an uncapped run.
func TestCapThatCannotBeRecordedFailsTheWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")
	s, _ := LoadStoreAt(path)
	if err := os.Mkdir(filepath.Join(dir, runCapsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := s.PutRun(cappedRun("r1", 1)); err == nil {
		t.Fatal("PutRun accepted a capped run whose cap could not be recorded")
	}
}

// Only an explicit repair clears the error, and it names runs left uncapped.
func TestRepairRunCapsClearsTheErrorAndNamesUncappedRuns(t *testing.T) {
	dir, path, _ := capFixture(t)
	_ = os.WriteFile(filepath.Join(dir, runCapsFile), []byte("{not json"), 0o600)
	stripCap(t, path)
	s2, _ := LoadStoreAt(path)
	if s2.CapsError() == nil {
		t.Fatal("setup: expected an error")
	}
	un, err := s2.RepairRunCaps()
	if err != nil {
		t.Fatal(err)
	}
	if len(un) != 1 || un[0] != "r1" {
		t.Fatalf("uncapped = %v, want [r1]", un)
	}
	if s3, _ := LoadStoreAt(path); s3.CapsError() != nil {
		t.Fatalf("still erroring after repair: %v", s3.CapsError())
	}
}

func TestClaimsRefuseCapsThatBecameUnreadableAfterLoad(t *testing.T) {
	for _, kind := range []string{"approve", "queued"} {
		t.Run(kind, func(t *testing.T) {
			dir, path, store := capFixture(t)
			run := store.GetRun("r1")
			if kind == "approve" {
				run.Phase = AwaitingApproval
				if err := store.PutRun(run); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if store.CapsError() != nil {
				t.Fatal(store.CapsError())
			}
			if err := os.WriteFile(filepath.Join(dir, runCapsFile), []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
			if kind == "approve" {
				_, err = store.ClaimForApproval("r1", 123, "owned")
			} else {
				_, err = store.ClaimQueuedBatch(1, 123, "owned")
			}
			if err == nil || !strings.Contains(err.Error(), "caps") {
				t.Errorf("unknown caps still claimable: %v", err)
			}
			after, _ := os.ReadFile(path)
			if string(after) != string(before) {
				t.Error("failed cap verification changed queue")
			}
		})
	}
}

func TestRepairHealthyCapsRestoresStrippedFieldsWithoutQuarantine(t *testing.T) {
	dir, path, store := capFixture(t)
	run := store.GetRun("r1")
	run.SpentUSD = .25
	run.UnreportedTurns = 1
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	stripCap(t, path)
	before, err := os.ReadFile(filepath.Join(dir, runCapsFile))
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, runCapsFile+".corrupt")
	if err := os.WriteFile(backup, []byte("prior recovery evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.GetRun("r1").MaxBudgetUSD != 1 {
		t.Fatal("healthy sidecar did not restore fixture")
	}
	uncapped, err := loaded.RepairRunCaps()
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, runCapsFile))
	prior, _ := os.ReadFile(backup)
	fresh, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	got := fresh.GetRun("r1")
	if len(uncapped) != 0 || got.MaxBudgetUSD != 1 || got.SpentUSD != .25 || got.UnreportedTurns != 1 {
		t.Errorf("healthy repair discarded independent guards: uncapped=%v run=%+v", uncapped, got)
	}
	if string(after) != string(before) {
		t.Errorf("healthy sidecar changed: before=%s after=%s", before, after)
	}
	if string(prior) != "prior recovery evidence" {
		t.Errorf("healthy repair overwrote previous recovery evidence: %s", prior)
	}
}
