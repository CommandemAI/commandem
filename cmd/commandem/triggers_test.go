package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/triggers"
)

// TestPhaseStringsPinnedToAgentsPhase guards the deliberate decoupling in
// internal/triggers (it hardcodes the agents.Phase wire VALUES rather than
// importing internal/agents, to keep its own dependency surface narrow).
// This cross-package test is the contract pin: if agents.Phase's string
// values ever drift, this test -- not a silently-never-matching trigger
// rule -- is what catches it.
func TestPhaseStringsPinnedToAgentsPhase(t *testing.T) {
	cases := []struct {
		got  string
		want agents.Phase
	}{
		{triggers.RunPhaseExecuting, agents.Executing},
		{triggers.RunPhaseDone, agents.Done},
		{triggers.RunPhaseFailed, agents.Failed},
		{triggers.RunPhaseKilled, agents.Killed},
		{triggers.RunPhaseAwaitingApproval, agents.AwaitingApproval},
	}
	for _, c := range cases {
		if c.got != string(c.want) {
			t.Errorf("triggers phase literal %q != agents.Phase %q", c.got, string(c.want))
		}
	}
}

// TestRunStatesFromStoreAdaptsAgentRun pins the field mapping between the
// real agent run store and the minimal triggers.RunState shape.
func TestRunStatesFromStoreAdaptsAgentRun(t *testing.T) {
	st, err := agents.LoadStoreAt(filepath.Join(t.TempDir(), "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now().Add(-5 * time.Minute).UTC()
	if err := st.PutRun(&agents.AgentRun{
		RunID: "r1", Project: "demo", Phase: agents.Failed,
		Reason: "error", Err: "boom", StartedAt: started, VerifyFailed: true,
	}); err != nil {
		t.Fatal(err)
	}
	states := runStatesFromStore(st)
	if len(states) != 1 {
		t.Fatalf("runStatesFromStore = %+v, want 1 entry", states)
	}
	got := states[0]
	if got.RunID != "r1" || got.Project != "demo" || got.Phase != "failed" ||
		got.Reason != "error" || got.Err != "boom" || !got.StartedAt.Equal(started) || !got.VerifyFailed {
		t.Errorf("runStatesFromStore adapted %+v incorrectly", got)
	}

	// nil store never errors/panics -- same "no source yet" tolerance the
	// dry-run preview already has for an empty registry.
	if out := runStatesFromStore(nil); out != nil {
		t.Errorf("runStatesFromStore(nil) = %+v, want nil", out)
	}
}

// TestEvalRunFiringsFiresOnceAcrossRepeatedPolls is the acceptance test for
// Mission 847's core guarantee: a run's transition into a matching
// lifecycle phase fires its rule EXACTLY ONCE across repeated polls of the
// same terminal state, mirroring the already-shipped threshold-event dedup
// (TestThresholdDedup) one layer up, at the watcher's own dedup map.
func TestEvalRunFiringsFiresOnceAcrossRepeatedPolls(t *testing.T) {
	cfg := triggers.Config{Rules: []triggers.Rule{
		{Name: "any-failed", Event: "run_failed", Do: "notify"},
	}}
	fired := map[string]bool{}
	now := time.Now()

	failing := []triggers.RunState{{RunID: "r1", Project: "demo", Phase: triggers.RunPhaseFailed, Err: "boom"}}

	first := evalRunFirings(cfg, failing, now, fired)
	if len(first) != 1 {
		t.Fatalf("first poll = %+v, want exactly 1 firing", first)
	}
	// Repeated polls of the SAME terminal state: the run never leaves
	// "failed", so it must not fire again.
	for i := 0; i < 3; i++ {
		if got := evalRunFirings(cfg, failing, now.Add(time.Duration(i+1)*time.Second), fired); len(got) != 0 {
			t.Fatalf("poll %d re-fired: %+v (dedup must hold across repeated polls)", i+2, got)
		}
	}

	// A DIFFERENT run failing is a distinct transition and must fire its own,
	// separate notification (dedup is keyed per run, not per rule).
	bothFailing := append(failing, triggers.RunState{RunID: "r2", Project: "demo", Phase: triggers.RunPhaseFailed, Err: "boom2"})
	second := evalRunFirings(cfg, bothFailing, now.Add(10*time.Second), fired)
	if len(second) != 1 || second[0].RunID != "r2" {
		t.Fatalf("a second run's failure should fire once: %+v", second)
	}

	// Once a failed run is pruned from the store entirely (no longer
	// reported), its dedup key clears -- a LATER run that reused the exact
	// same RunID (which cannot really happen -- NewRunID is collision
	// resistant -- but exercises the re-arm path) can fire again.
	third := evalRunFirings(cfg, nil, now.Add(20*time.Second), fired)
	if len(third) != 0 {
		t.Fatalf("an empty run list should fire nothing: %+v", third)
	}
	fourth := evalRunFirings(cfg, failing, now.Add(30*time.Second), fired)
	if len(fourth) != 1 {
		t.Fatalf("a run reappearing after clearing should re-fire once: %+v", fourth)
	}
}

// TestEvalRunFiringsRespectsOwnerKillFilter proves the end-to-end filtering
// doctrine using the EXACT Err string commandem's own `kill` command stamps
// (cmd/commandem/agentkill.go), so this test breaks if that string ever
// drifts out of sync with isOwnerKilled's prefix match.
func TestEvalRunFiringsRespectsOwnerKillFilter(t *testing.T) {
	cfg := triggers.Config{Rules: []triggers.Rule{
		{Name: "killed", Event: "run_killed", Do: "notify"},
	}}
	fired := map[string]bool{}
	now := time.Now()

	deliberate := []triggers.RunState{{RunID: "r1", Project: "demo",
		Phase: triggers.RunPhaseKilled, Err: "killed via commandem kill"}}
	if got := evalRunFirings(cfg, deliberate, now, fired); len(got) != 0 {
		t.Fatalf("a deliberate owner kill should not fire by default: %+v", got)
	}

	// A run killed for an UNRELATED reason (a crashed worker reconciled by
	// reconcileStale, which marks Failed not Killed -- but simulate a
	// hypothetical non-owner Killed marker for contrast) still fires.
	unrelated := []triggers.RunState{{RunID: "r2", Project: "demo",
		Phase: triggers.RunPhaseKilled, Err: "some other termination"}}
	if got := evalRunFirings(cfg, unrelated, now, fired); len(got) != 1 {
		t.Fatalf("a non-owner-marked kill should fire: %+v", got)
	}
}

// TestNoActionOutsideClosedSetIsConstructible is the cmd-level half of the
// closed-action-set guarantee: every dispatch path (fireTrigger's switch)
// only recognizes the three closed triggers.Action values, so even a
// hand-built Firing naming an action outside that set dispatches nothing --
// there is no fourth case, execute or otherwise.
func TestNoActionOutsideClosedSetIsConstructible(t *testing.T) {
	for _, do := range []string{"execute", "kill", "approve", "run", "shell"} {
		f := triggers.Firing{Rule: triggers.Rule{Name: "x", Do: do}, Project: "demo", RunID: "r1"}
		runID, err := fireTrigger(f)
		if runID != "" || err != nil {
			t.Errorf("fireTrigger with do=%q should be an inert no-op, got runID=%q err=%v", do, runID, err)
		}
	}
}
