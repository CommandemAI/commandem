package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Reviewer probe (a): a corrupt run_caps.json plus an UNRELATED PutRun must
// leave CapsError set on the same store and on a fresh load, must not touch
// the sidecar's bytes, and a run whose cap was stripped reads 0 only together
// with the error (the error, not the number, is what execution consults).
func TestProbeCorruptSidecarThenUnrelatedPutRunKeepsTheGuard(t *testing.T) {
	dir, path, _ := capFixture(t)
	sidecar := filepath.Join(dir, runCapsFile)
	corrupt := `{"schema_version":1,"ever_capped":true,"caps":{"r1":`
	if err := os.WriteFile(sidecar, []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	stripCap(t, path)
	s, _ := LoadStoreAt(path)
	if s.CapsError() == nil {
		t.Fatal("corrupt sidecar not reported on load")
	}
	if r := s.GetRun("r1"); r == nil || r.MaxBudgetUSD != 0 {
		t.Fatalf("probe setup: stripped run should read 0 without a restore, got %+v", r)
	}
	for i, id := range []string{"u1", "u2", "u3"} {
		if err := s.PutRun(&AgentRun{RunID: id, Project: "Other", Phase: Queued}); err != nil {
			t.Fatalf("unrelated write %d refused (kill must keep working): %v", i, err)
		}
		if s.CapsError() == nil {
			t.Fatalf("CapsError cleared by unrelated write %d on the same store", i)
		}
	}
	if b, _ := os.ReadFile(sidecar); string(b) != corrupt {
		t.Fatalf("sidecar was rewritten or renamed: %q", b)
	}
	if _, err := os.Stat(sidecar + ".corrupt"); err == nil {
		t.Fatal("sidecar was quarantined; the error would not be durable")
	}
	fresh, _ := LoadStoreAt(path)
	if fresh.CapsError() == nil {
		t.Fatal("fresh load after the writes reads the caps as healthy")
	}
}

// Reviewer probe (b): a v9 sidecar is refused and left byte-identical through
// every kind of write, including a terminal-phase update (a kill).
func TestProbeFutureSidecarIsRefusedAndByteIdentical(t *testing.T) {
	dir, path, _ := capFixture(t)
	sidecar := filepath.Join(dir, runCapsFile)
	future := "{\"schema_version\":9,\"ever_capped\":true,\"caps\":{\"r1\":{\"max_budget_usd\":1,\"future\":[1,2]}},\"extra\":\"x\"}\n"
	if err := os.WriteFile(sidecar, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := LoadStoreAt(path)
	if err := s.CapsError(); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("v9 sidecar not refused as newer: %v", err)
	}
	if err := s.PutRun(&AgentRun{RunID: "u1", Project: "Other", Phase: Queued}); err != nil {
		t.Fatal(err)
	}
	killed := s.GetRun("r1")
	killed.Phase = Killed
	if err := s.PutRun(killed); err != nil {
		t.Fatalf("a kill must still be recorded: %v", err)
	}
	if b, _ := os.ReadFile(sidecar); string(b) != future {
		t.Fatalf("v9 sidecar changed:\n%s", b)
	}
	if again, _ := LoadStoreAt(path); again.CapsError() == nil {
		t.Fatal("v9 sidecar accepted on a later load")
	}
}
