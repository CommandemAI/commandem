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

// A v1 agents.json (schema_version 1, no run_id) must load cleanly
// as v2: RunID defaults to "", the legacy phase round-trips, and a
// subsequent save stamps the new fields without corrupting the file.
func TestStoreSchemaV1BackCompat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	v1 := `{"schema_version":1,"agents":{"Old":{"project":"Old",` +
		`"task":"t","plan":"p","phase":"planned","created_at":` +
		`"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("v1 load: %v", err)
	}
	old := s.Get("Old")
	if old == nil || old.Phase != Planned || old.RunID != "" {
		t.Fatalf("v1 entry mismatch: %+v", old)
	}
	// New runtime fields persist on re-save.
	old.RunID = "run-123"
	old.Phase = AwaitingApproval
	if err := s.Set(old); err != nil {
		t.Fatalf("Set: %v", err)
	}
	reloaded, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got := reloaded.Get("Old")
	if got.RunID != "run-123" || got.Phase != AwaitingApproval {
		t.Errorf("v2 fields not persisted: %+v", got)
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

// Per-project single-flight: the SAME working dir is refused while
// live; DIFFERENT projects run concurrently (the multi-project fix).
func TestPerProjectLock(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "")             // no global cap
	t.Setenv("POLARIS_MAX_AGENTS_PER_PROJECT", "") // default: 1
	lp := filepath.Join(t.TempDir(), "agents.lock")

	rel, err := AcquireAt(lp, "/work/projA", "ProjA", "chat")
	if err != nil {
		t.Fatalf("first acquire should succeed: %v", err)
	}

	// Same working dir while live -> busy, naming THAT project.
	_, errSame := AcquireAt(lp, "/work/projA", "ProjA", "ask")
	var busy *ErrBusy
	if !errors.As(errSame, &busy) {
		t.Fatalf("same-project acquire should be *ErrBusy, got %v", errSame)
	}
	if busy.Project != "ProjA" || busy.Global {
		t.Errorf("ErrBusy = %+v, want project ProjA, non-global", busy)
	}

	// A DIFFERENT project must NOT be blocked (the reported bug).
	relB, errB := AcquireAt(lp, "/work/projB", "ProjB", "chat")
	if errB != nil {
		t.Fatalf("different project must run concurrently, got %v", errB)
	}
	relC, errC := AcquireAt(lp, "/work/projC", "ProjC", "chat")
	if errC != nil {
		t.Fatalf("third distinct project must also run, got %v", errC)
	}

	rel()
	rel() // idempotent — must not panic
	// projA freed -> same dir acquires again.
	relA2, errA2 := AcquireAt(lp, "/work/projA", "ProjA", "chat")
	if errA2 != nil {
		t.Fatalf("acquire after release should succeed: %v", errA2)
	}
	relA2()
	relB()
	relC()
}

func TestAcquireReclaimsStaleLock(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "agents.lock")
	// A lock held by a definitely-dead pid for the same key must be
	// reclaimed, not block forever.
	stale := `{"holders":[{"pid":999999999,"key":"/work/p","project":"Ghost","task":"chat","started_at":"2026-01-01T00:00:00Z"}]}`
	if err := os.WriteFile(lp, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := AcquireAt(lp, "/work/p", "Live", "chat")
	if err != nil {
		t.Fatalf("stale lock must be reclaimed, got %v", err)
	}
	rel()
}

func TestGlobalCapEnv(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "")
	if _, has := globalCap(); has {
		t.Error("unset POLARIS_MAX_AGENTS must mean no global cap")
	}
	t.Setenv("POLARIS_MAX_AGENTS", "3")
	if n, has := globalCap(); !has || n != 3 {
		t.Errorf("globalCap = (%d,%v), want (3,true)", n, has)
	}
	// 0 / negative / garbage -> no cap (the per-project guard, not a
	// global floor, is the un-disable-able correctness invariant).
	for _, bad := range []string{"0", "-2", "abc"} {
		t.Setenv("POLARIS_MAX_AGENTS", bad)
		if _, has := globalCap(); has {
			t.Errorf("POLARIS_MAX_AGENTS=%q must yield no cap", bad)
		}
	}
}

// With an explicit global cap, total concurrent runs across DISTINCT
// projects are bounded; the refusal is flagged Global.
func TestGlobalCapBoundsDistinctProjects(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "2")
	t.Setenv("POLARIS_MAX_AGENTS_PER_PROJECT", "") // default 1, distinct keys
	lp := filepath.Join(t.TempDir(), "agents.lock")

	r1, e1 := AcquireAt(lp, "/w/a", "A", "chat")
	if e1 != nil {
		t.Fatalf("slot 1 free: %v", e1)
	}
	r2, e2 := AcquireAt(lp, "/w/b", "B", "chat")
	if e2 != nil {
		t.Fatalf("slot 2 free (cap 2): %v", e2)
	}
	_, e3 := AcquireAt(lp, "/w/c", "C", "chat")
	var busy *ErrBusy
	if !errors.As(e3, &busy) || !busy.Global || busy.Limit != 2 {
		t.Fatalf("third distinct project at cap 2 must be Global ErrBusy, got %v", e3)
	}
	r1()
	r3, e4 := AcquireAt(lp, "/w/c", "C", "chat")
	if e4 != nil {
		t.Fatalf("after releasing a slot, acquire should succeed: %v", e4)
	}
	r2()
	r3()
}

// A project that deliberately fans out concurrent workers raises the
// per-project cap; 0 = unlimited within a project.
func TestPerProjectCapOverride(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "")
	lp := filepath.Join(t.TempDir(), "agents.lock")
	const dir = "/w/fanout"

	t.Setenv("POLARIS_MAX_AGENTS_PER_PROJECT", "3")
	var rels []func()
	for i := 0; i < 3; i++ {
		r, e := AcquireAt(lp, dir, "Fan", "worker")
		if e != nil {
			t.Fatalf("worker %d under cap 3 should run: %v", i+1, e)
		}
		rels = append(rels, r)
	}
	if _, e := AcquireAt(lp, dir, "Fan", "worker"); e == nil {
		t.Fatal("4th worker must be refused at per-project cap 3")
	}
	for _, r := range rels {
		r()
	}

	// 0 -> unlimited within the project.
	t.Setenv("POLARIS_MAX_AGENTS_PER_PROJECT", "0")
	for i := 0; i < 6; i++ {
		r, e := AcquireAt(lp, dir, "Fan", "worker")
		if e != nil {
			t.Fatalf("unlimited per-project: worker %d refused: %v", i+1, e)
		}
		defer r()
	}
}
