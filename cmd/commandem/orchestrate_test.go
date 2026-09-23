package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/orchestrate"
)

// The cross-project validation guardrails fail fast (before any registry/agent
// I/O), so they're unit-testable directly.
func TestOrchestrateAcrossValidation(t *testing.T) {
	// A selector without a goal is a usage error.
	if code := orchestrateAcross(orchestrateAcrossOpts{all: true}); code != 2 {
		t.Errorf("selector without --goal: exit %d, want 2", code)
	}
	// A goal without any selector is a usage error.
	if code := orchestrateAcross(orchestrateAcrossOpts{goal: "do a thing"}); code != 2 {
		t.Errorf("--goal without selector: exit %d, want 2", code)
	}
}

// TestFleetRunRecords proves the queue-visibility contract of the shared
// cross-project dispatch core against the REAL agents store semantics:
// the record is durable (on disk, phase executing) BEFORE any worker runs,
// success lands done, error lands failed, and a `commandem kill --run` Killed
// verdict is never overwritten by the worker's late write (ErrTerminalRun
// swallowed as the documented benign race).
func TestFleetRunRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	st, err := agents.LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	opts := acrossRunOpts{kind: "conduct", model: "m", effort: "high"}

	// Created BEFORE worker start: registering commits an Executing record
	// to DISK (a fresh store handle sees it) with the tailored task, the
	// kind tag, and the reconciler-required pid/proc stamps.
	rec, err := registerFleetRun(st, "alpha", "tighten error handling in alpha", opts)
	if err != nil {
		t.Fatalf("registerFleetRun: %v", err)
	}
	fresh, _ := agents.LoadStoreAt(path)
	got := fresh.GetRun(rec.RunID)
	if got == nil {
		t.Fatal("run record not durable on disk before worker start")
	}
	if got.Phase != agents.Executing || got.Project != "alpha" ||
		got.Task != "tighten error handling in alpha" || got.Kind != "conduct" ||
		got.Mode != "bypassPermissions" || !got.Unattended {
		t.Errorf("registered record = %+v", got)
	}
	if got.PID != os.Getpid() || got.ProcStarted == "" || got.StartedAt.IsZero() {
		t.Errorf("record missing crash-reconciler stamps: pid=%d proc=%q", got.PID, got.ProcStarted)
	}
	// Not halted while executing; the per-run kill poll is quiet.
	if runHaltedAt(path, rec.RunID) {
		t.Error("runHaltedAt true for an executing run")
	}

	// Success -> done.
	finishFleetRun(st, rec, orchestrate.SubResult{Reason: "sentinel"})
	fresh, _ = agents.LoadStoreAt(path)
	if got = fresh.GetRun(rec.RunID); got.Phase != agents.Done || got.Err != "" || got.EndedAt.IsZero() {
		t.Errorf("after success: %+v", got)
	}

	// Error -> failed, carrying the error.
	rec2, _ := registerFleetRun(st, "beta", "do b", opts)
	finishFleetRun(st, rec2, orchestrate.SubResult{Reason: "error", Err: "boom"})
	fresh, _ = agents.LoadStoreAt(path)
	if got = fresh.GetRun(rec2.RunID); got.Phase != agents.Failed || got.Err != "boom" {
		t.Errorf("after error: %+v", got)
	}

	// Kill race: another process (fresh store handle, the kill path) marks
	// the run Killed mid-flight; the worker's late Done write must LOSE.
	rec3, _ := registerFleetRun(st, "gamma", "do c", opts)
	killer, _ := agents.LoadStoreAt(path)
	k := killer.GetRun(rec3.RunID)
	k.Phase = agents.Killed
	k.Err = "killed via commandem kill"
	if err := killer.PutRun(k); err != nil {
		t.Fatalf("kill write: %v", err)
	}
	if !runHaltedAt(path, rec3.RunID) {
		t.Error("runHaltedAt false after kill --run marked the run Killed")
	}
	finishFleetRun(st, rec3, orchestrate.SubResult{Reason: "sentinel"}) // late worker write
	fresh, _ = agents.LoadStoreAt(path)
	if got = fresh.GetRun(rec3.RunID); got.Phase != agents.Killed {
		t.Errorf("killed run overwritten: phase %q, want killed", got.Phase)
	}

	// An interrupted run ("stopped" without a kill verdict) lands failed.
	rec4, _ := registerFleetRun(st, "delta", "do d", opts)
	finishFleetRun(st, rec4, orchestrate.SubResult{Reason: "stopped"})
	fresh, _ = agents.LoadStoreAt(path)
	if got = fresh.GetRun(rec4.RunID); got.Phase != agents.Failed || got.Err == "" {
		t.Errorf("after stopped: %+v", got)
	}

	// A pinned queue action returns quota-stopped work to the durable queue
	// without leaving stale worker process stamps behind.
	rec5, _ := registerFleetRun(st, "epsilon", "retry after quota", opts)
	rec5.LimitAction = "queue"
	finishFleetRun(st, rec5, orchestrate.SubResult{Reason: "quota_exhausted", Err: "resets later"})
	fresh, _ = agents.LoadStoreAt(path)
	if got = fresh.GetRun(rec5.RunID); got.Phase != agents.Queued || got.PID != 0 || got.ProcStarted != "" || !got.StartedAt.IsZero() {
		t.Errorf("after quota queue: %+v", got)
	}

	// Nil store / nil record are no-ops (degraded-visibility path).
	if r, err := registerFleetRun(nil, "x", "y", opts); r != nil || err != nil {
		t.Errorf("nil store register = (%v, %v)", r, err)
	}
	finishFleetRun(nil, nil, orchestrate.SubResult{}) // must not panic
	finishFleetRun(st, nil, orchestrate.SubResult{})
}

// TestKillShouldSignal pins the per-run kill semantics for fleet workers:
// every fleet run carries the SHARED parent pid, so a TARGETED kill must not
// SIGTERM it (that would take down every sibling); the untargeted emergency
// brake signals everything.
func TestKillShouldSignal(t *testing.T) {
	fleet := &agents.AgentRun{PID: 123, Kind: "conduct"}
	orch := &agents.AgentRun{PID: 123, Kind: "orchestrate"}
	runner := &agents.AgentRun{PID: 456, Kind: ""}
	nopid := &agents.AgentRun{PID: 0, Kind: "conduct"}

	if killShouldSignal(fleet, true) || killShouldSignal(orch, true) {
		t.Error("targeted kill of a fleet worker must NOT signal the shared parent pid")
	}
	if !killShouldSignal(fleet, false) || !killShouldSignal(orch, false) {
		t.Error("the untargeted emergency brake must still signal the fleet parent")
	}
	if !killShouldSignal(runner, true) {
		t.Error("a targeted kill of a non-fleet run (own worker pid) must signal")
	}
	if killShouldSignal(nopid, false) {
		t.Error("no recorded pid, nothing to signal")
	}
}
