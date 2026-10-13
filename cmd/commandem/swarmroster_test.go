package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func TestSwarmLaunchNextPullsAddedPendingWorker(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	l, err := beginSwarm(&swarmSpec{origin: swarm.OriginConduct, goal: "g"}, []swarm.Worker{{Project: "a", Task: "original"}}, swarm.Caps{}, "default gate")
	if err != nil {
		t.Fatal(err)
	}
	var added swarm.Worker
	if err := l.st.Update(l.id, func(s *swarm.Swarm) error {
		var err error
		added, err = s.AddWorker(swarm.Worker{Project: "b", Task: "added"}, "owner", time.Now())
		if err != nil {
			return err
		}
		removed, err := s.AddWorker(swarm.Worker{Project: "c", Task: "removed"}, "owner", time.Now())
		if err != nil {
			return err
		}
		return s.RemoveWorker(removed.ID, "owner", time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	dispatched := map[string]bool{}
	next := func() (swarm.Worker, bool) { return l.nextPending(func(id string) bool { return dispatched[id] }) }
	w, ok := next()
	if !ok || w.ID != added.ID || w.Task != "added" || w.Verify != "default gate" {
		t.Fatalf("next = %+v, %v", w, ok)
	}
	dispatched[w.ID] = true
	if w, ok := next(); ok {
		t.Fatalf("duplicate/removed/original yielded: %+v", w)
	}
	index := l.addAssignment(w.ID) - 1
	if index != 1 || l.workerFor(index) != added.ID || l.workerFor(0) != "w1" {
		t.Fatal("added assignment did not preserve roster identity")
	}
	l.launched(index, "added-run")
	l.finished(index, orchestrate.SubResult{RunID: "added-run", Reason: "verified"}, "done", time.Now())
	record, err := l.st.Load(l.id)
	if err != nil {
		t.Fatal(err)
	}
	if got := record.Worker(added.ID); got.RunID != "added-run" || got.Outcome == nil || got.Outcome.Reason != "verified" {
		t.Fatalf("added worker outcome = %+v", got)
	}
	if err := l.st.Update(l.id, func(s *swarm.Swarm) error {
		_, err := s.AddWorker(swarm.Worker{Project: "d", Task: "own gate", Verify: "worker gate"}, "owner", time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got, ok := next(); !ok || got.Verify != "worker gate" {
		t.Fatalf("worker verify lost: %+v, %v", got, ok)
	}
	if err := l.st.Update(l.id, func(s *swarm.Swarm) error { s.RequestStop("owner", time.Now()); return nil }); err != nil {
		t.Fatal(err)
	}
	delete(dispatched, added.ID)
	if w, ok := next(); ok {
		t.Fatalf("yielded after stop: %+v", w)
	}
}

// TestSwarmLaunchFinishedRecordsPreRunFailure: a worker the launcher TRIED
// but that failed before any run existed (an added worker whose project no
// longer resolves, a refused run-store write) must read as a failed worker.
// Left pending, the swarm derives "abandoned" once the launcher exits, which
// tells the owner the work never started when it actually failed.
func TestSwarmLaunchFinishedRecordsPreRunFailure(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	l, err := beginSwarm(&swarmSpec{origin: swarm.OriginConduct, goal: "g"}, []swarm.Worker{{Project: "gone", Task: "t"}}, swarm.Caps{}, "")
	if err != nil {
		t.Fatal(err)
	}
	l.finished(0, orchestrate.SubResult{Reason: "error", Err: `added worker project "gone" no longer resolves in the registry`}, "failed", time.Now())
	s, err := l.st.Load(l.id)
	if err != nil {
		t.Fatal(err)
	}
	w := s.Worker(l.workerFor(0))
	if w.State != swarm.WorkerLaunched || w.Outcome == nil || w.Outcome.Phase != "failed" || w.Outcome.Err == "" {
		t.Fatalf("pre-run failure not recorded: %+v outcome=%+v", w, w.Outcome)
	}
	st := swarm.Derive(s, nil, false)
	if st != swarm.StatusFinished || swarm.ComputeVerdict(s, st, nil) != swarm.VerdictFail {
		t.Fatalf("status=%s verdict=%s, want finished/fail", st, swarm.ComputeVerdict(s, st, nil))
	}
	// A worker skipped by a stop is NOT a failure: it stays pending.
	l2, err := beginSwarm(&swarmSpec{origin: swarm.OriginConduct, goal: "g"}, []swarm.Worker{{Project: "p", Task: "t"}}, swarm.Caps{}, "")
	if err != nil {
		t.Fatal(err)
	}
	l2.finished(0, orchestrate.SubResult{Reason: "stopped", Err: "swarm stop requested or worker removed before launch"}, "failed", time.Now())
	s2, _ := l2.st.Load(l2.id)
	if got := s2.Worker(l2.workerFor(0)); got.State != swarm.WorkerPending {
		t.Fatalf("stopped-before-launch worker = %s, want pending", got.State)
	}
}
