package agents

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidModes(t *testing.T) {
	for _, m := range []string{"plan", "acceptEdits", "dontAsk", "bypassPermissions", "default"} {
		if !ValidModes[m] {
			t.Errorf("%q should be a valid mode", m)
		}
	}
	for _, m := range []string{"", "yolo", "auto", "write"} {
		if ValidModes[m] {
			t.Errorf("%q should NOT be a valid mode", m)
		}
	}
}

func TestStoreRoundTripAndPhases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")

	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (missing file): %v", err)
	}
	if s.Get("Nope") != nil {
		t.Error("expected nil for unknown project")
	}

	st := &State{
		Project:   "Demo",
		Task:      "add a usage section to the README",
		Plan:      "1. read README\n2. append section",
		Phase:     Planned,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.Set(st); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if st.UpdatedAt.IsZero() {
		t.Error("Set should stamp UpdatedAt")
	}

	// Reload from disk: confirms atomic save + parse-back.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (reload): %v", err)
	}
	got := s2.Get("Demo")
	if got == nil {
		t.Fatal("Demo missing after reload")
	}
	if got.Phase != Planned || got.Task != st.Task || got.Plan != st.Plan {
		t.Errorf("round-trip mismatch: %+v", got)
	}

	// Phase transition planned -> executed persists.
	got.Phase = Executed
	if err := s2.Set(got); err != nil {
		t.Fatalf("Set (transition): %v", err)
	}
	s3, _ := LoadStoreAt(path)
	if s3.Get("Demo").Phase != Executed {
		t.Errorf("phase transition not persisted: %v", s3.Get("Demo").Phase)
	}
}

func TestStoreConcurrentSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			_ = s.Set(&State{Project: "P", Task: "t", Phase: Planned, CreatedAt: time.Now()})
			done <- struct{}{}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	if reloaded, err := LoadStoreAt(path); err != nil || reloaded.Get("P") == nil {
		t.Fatalf("store corrupted after concurrent saves: err=%v", err)
	}
}

func TestClaudeArgs(t *testing.T) {
	args := claudeArgs("fix the failing test", "bypassPermissions", "", "")

	// Prompt must be the final positional arg.
	if args[len(args)-1] != "fix the failing test" {
		t.Errorf("task should be last arg, got %q", args[len(args)-1])
	}

	for i, a := range args {
		if a == "--permission-mode" && (i+1 >= len(args) || args[i+1] != "bypassPermissions") {
			t.Error("--permission-mode not followed by the mode")
		}
		if a == "--max-budget-usd" && (i+1 >= len(args) || args[i+1] != MaxBudgetUSD) {
			t.Error("--max-budget-usd not followed by the cap")
		}
	}

	// The risky-op denylist must always be present, even in the most
	// permissive mode — this is the safety floor.
	var dis string
	for i, a := range args {
		if a == "--disallowedTools" && i+1 < len(args) {
			dis = args[i+1]
		}
	}
	if dis == "" {
		t.Fatal("--disallowedTools missing — agents would be unguarded")
	}
	for _, must := range []string{"Bash(git push:*)", "Bash(git reset:*)", "Bash(git filter-repo:*)"} {
		if !strings.Contains(dis, must) {
			t.Errorf("denylist missing %q (got %q)", must, dis)
		}
	}

	// --model: threaded for a real selection, absent for ""/"default",
	// and the prompt stays the final positional either way.
	m := claudeArgs("do it", "plan", "opus", "")
	if m[len(m)-1] != "do it" {
		t.Errorf("task must remain last with --model, got %q", m[len(m)-1])
	}
	var modelVal string
	for i, a := range m {
		if a == "--model" && i+1 < len(m) {
			modelVal = m[i+1]
		}
	}
	if modelVal != "opus" {
		t.Errorf("--model not threaded, got %q", modelVal)
	}
	for _, none := range []string{"", "default"} {
		a := claudeArgs("t", "plan", none, "")
		for _, x := range a {
			if x == "--model" {
				t.Errorf("--model must be absent for %q", none)
			}
		}
	}

	// --effort: threaded for low|medium|high, absent otherwise.
	e := claudeArgs("do it", "plan", "", "high")
	if e[len(e)-1] != "do it" {
		t.Errorf("task must remain last with --effort, got %q", e[len(e)-1])
	}
	var effVal string
	for i, a := range e {
		if a == "--effort" && i+1 < len(e) {
			effVal = e[i+1]
		}
	}
	if effVal != "high" {
		t.Errorf("--effort not threaded, got %q", effVal)
	}
	for _, none := range []string{"", "default", "bogus"} {
		for _, x := range claudeArgs("t", "plan", "", none) {
			if x == "--effort" {
				t.Errorf("--effort must be absent for %q", none)
			}
		}
	}
}

func TestAcquireLock(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "agents.lock")

	rel, err := AcquireAt(lp, "ProjA", "task one")
	if err != nil {
		t.Fatalf("first acquire should succeed: %v", err)
	}

	// Second acquire while held by THIS (alive) process -> busy.
	_, err2 := AcquireAt(lp, "ProjB", "task two")
	var busy *ErrBusy
	if !errors.As(err2, &busy) {
		t.Fatalf("second acquire should be *ErrBusy, got %v", err2)
	}
	if busy.Project != "ProjA" {
		t.Errorf("ErrBusy.Project = %q, want ProjA", busy.Project)
	}

	// Release, then re-acquire succeeds.
	rel()
	rel() // idempotent — must not panic
	rel2, err3 := AcquireAt(lp, "ProjC", "task three")
	if err3 != nil {
		t.Fatalf("acquire after release should succeed: %v", err3)
	}
	rel2()
}

func TestAcquireReclaimsStaleLock(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "agents.lock")
	// Hand-write a lock owned by a definitely-dead pid.
	stale := `{"pid":999999999,"project":"Ghost","task":"x","started_at":"2026-01-01T00:00:00Z"}`
	if err := os.WriteFile(lp, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := AcquireAt(lp, "Live", "real task")
	if err != nil {
		t.Fatalf("stale lock must be reclaimed, got %v", err)
	}
	rel()
}

func TestMaxConcurrentEnv(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "")
	if MaxConcurrent() != 1 {
		t.Errorf("default MaxConcurrent = %d, want 1", MaxConcurrent())
	}
	t.Setenv("POLARIS_MAX_AGENTS", "3")
	if MaxConcurrent() != 3 {
		t.Errorf("MaxConcurrent = %d, want 3", MaxConcurrent())
	}
	// 0 / negative / garbage must floor to 1 — the guard can't be
	// accidentally disabled.
	for _, bad := range []string{"0", "-2", "abc"} {
		t.Setenv("POLARIS_MAX_AGENTS", bad)
		if MaxConcurrent() != 1 {
			t.Errorf("POLARIS_MAX_AGENTS=%q -> %d, want floor 1", bad, MaxConcurrent())
		}
	}
}

func TestAcquireRespectsNSlots(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "2")
	lp := filepath.Join(t.TempDir(), "agents.lock")

	r1, e1 := AcquireAt(lp, "A", "t1")
	if e1 != nil {
		t.Fatalf("slot 1 should be free: %v", e1)
	}
	r2, e2 := AcquireAt(lp, "B", "t2")
	if e2 != nil {
		t.Fatalf("slot 2 should be free (cap 2): %v", e2)
	}
	// Third must be refused — both slots held by this live process.
	if _, e3 := AcquireAt(lp, "C", "t3"); e3 == nil {
		t.Fatal("third acquire should be ErrBusy at cap 2")
	}
	// Free one slot, a new acquire fits again.
	r1()
	r3, e4 := AcquireAt(lp, "C", "t3")
	if e4 != nil {
		t.Fatalf("after releasing a slot, acquire should succeed: %v", e4)
	}
	r2()
	r3()
}
