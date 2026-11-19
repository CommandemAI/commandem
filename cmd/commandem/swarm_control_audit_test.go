package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// TestSwarmBudgetEventsAreTimestamped: every other control stamps At; a
// caps_changed event with a zero time sorts first and prints as year 1.
func TestSwarmBudgetEventsAreTimestamped(t *testing.T) {
	s := swarmControlFixture(t)
	swarmControlRun(t, 0, "budget", s.ID, "--max-budget-usd", "3")
	for _, e := range swarmControlRecord(t, s.ID).Events {
		if e.Kind == swarm.EventCapsChanged && e.At.IsZero() {
			t.Fatalf("caps_changed event has no timestamp: %+v", e)
		}
	}
}

// TestSwarmBudgetFromNoCapIsALower: a budget of 0 means no cap, so setting
// one restricts spend. It must not prompt, and must not claim a raise.
func TestSwarmBudgetFromNoCapIsALower(t *testing.T) {
	s := swarmControlFixture(t)
	if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error { s.Caps.MaxBudgetUSD = 0; return nil }); err != nil {
		t.Fatal(err)
	}
	// Non-interactive stdin and no --yes: a raise would be refused (exit 1).
	swarmControlRun(t, 0, "budget", s.ID, "--worker", "w1", "--max-budget-usd", "2")
	if o, ok, _ := agents.ReadCapsOverride("control-r1"); !ok || o.MaxBudgetUSD != 2 {
		t.Fatalf("override = %+v %v", o, ok)
	}
}

// TestSwarmLaunchAppliesPendingCapsChange: `swarm budget` without --worker
// updates the swarm caps "for pending workers", but the launcher hands each
// worker the launch-time caps. A worker launched after the change must get
// the new caps (via a per-run override the Caps hook applies from turn 1).
func TestSwarmLaunchAppliesPendingCapsChange(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	l, err := beginSwarm(&swarmSpec{origin: swarm.OriginConduct, goal: "g"},
		[]swarm.Worker{{Project: "a", Task: "t1"}, {Project: "b", Task: "t2"}},
		swarm.Caps{MaxTurns: 10, MaxBudgetUSD: 5, Fanout: 1}, "")
	if err != nil {
		t.Fatal(err)
	}
	l.launched(0, "run-before")
	if _, ok, _ := agents.ReadCapsOverride("run-before"); ok {
		t.Fatal("unchanged caps must not write an override")
	}
	if err := l.st.Update(l.id, func(s *swarm.Swarm) error {
		s.Caps.MaxBudgetUSD, s.Caps.MaxTurns = 8, 20
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	l.launched(1, "run-after")
	o, ok, err := agents.ReadCapsOverride("run-after")
	if err != nil || !ok || o.MaxBudgetUSD != 8 || o.MaxTurns != 20 {
		t.Fatalf("pending caps change not applied at launch: %+v %v %v", o, ok, err)
	}
	_ = time.Now
}

// TestSwarmBudgetRefusesRaiseAboveAuthorizedCaps: a worker never runs past
// the caps it was launched with (autopilot pins them in memory, because the
// override file is agent-writable), so the verb refuses such a raise with
// the reason instead of writing an override the worker would clamp.
func TestSwarmBudgetRefusesRaiseAboveAuthorizedCaps(t *testing.T) {
	s := swarmControlFixture(t)
	out := swarmControlRun(t, 1, "budget", s.ID, "--worker", "w1", "--max-budget-usd", "9", "--yes")
	if !strings.Contains(out, "authorized") {
		t.Fatalf("refusal does not name the authorized caps: %q", out)
	}
	if _, ok, _ := agents.ReadCapsOverride("control-r1"); ok {
		t.Fatal("an above-ceiling raise wrote an override")
	}
	swarmControlRun(t, 1, "budget", s.ID, "--max-turns", "21", "--yes")
	// Within the ceiling (a restore) is allowed.
	swarmControlRun(t, 0, "budget", s.ID, "--worker", "w1", "--max-budget-usd", "8", "--yes")
}
