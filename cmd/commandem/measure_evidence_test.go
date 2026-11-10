package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/ctxeval"
)

func evidenceForTest(t *testing.T, home string) *measureEvidence {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", home)
	e, err := newMeasureEvidence("synthetic", []ctxeval.Task{{ID: "t"}}, ctxeval.Workload{Outcomes: 2, Calls: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.journal.Close() })
	return e
}

func readRunState(t *testing.T, e *measureEvidence) measureRunState {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state measureRunState
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestMeasureEvidenceCheckpointIsPrivateAndVisibleBeforeFinish(t *testing.T) {
	e := evidenceForTest(t, t.TempDir())
	for i, arm := range []string{ctxeval.ArmWithout, ctxeval.ArmWith} {
		r := ctxeval.Result{RunID: e.state.RunID, Task: "t", Trial: 1, Arm: arm}
		if err := e.checkpoint(r, i+1); err != nil {
			t.Fatal(err)
		}
		state := readRunState(t, e)
		if state.Status != "running" || state.FinishedAt != nil || state.OutcomesCheckpointed != i+1 {
			t.Fatalf("premature completion: %+v", state)
		}
		b, err := os.ReadFile(filepath.Join(e.dir, "results.jsonl"))
		if err != nil || strings.Count(string(b), "\n") != i+1 {
			t.Fatalf("journal not visible before next outcome: %s %v", b, err)
		}
	}
	if err := e.finish("", 2); err != nil {
		t.Fatal(err)
	}
	if state := readRunState(t, e); state.Status != "complete" || state.FinishedAt == nil {
		t.Fatalf("not completed: %+v", state)
	}
	for _, name := range []string{"run.json", "results.jsonl"} {
		info, err := os.Stat(filepath.Join(e.dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s not private: %v %v", name, info, err)
		}
	}
	info, err := os.Stat(e.dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("run directory not private: %v %v", info, err)
	}
}

func TestMeasureEvidenceRefusesMissingForeignOrUnwrittenOutcomes(t *testing.T) {
	e := evidenceForTest(t, t.TempDir())
	if err := e.finish("", 0); err == nil {
		t.Fatal("missing outcomes marked complete")
	}
	if err := e.checkpoint(ctxeval.Result{RunID: "foreign"}, 1); err == nil {
		t.Fatal("foreign row accepted")
	}
	if e.state.OutcomesCheckpointed != 0 {
		t.Fatal("foreign result changed count")
	}
	e.journal.Close()
	if err := e.checkpoint(ctxeval.Result{RunID: e.state.RunID}, 1); err == nil {
		t.Fatal("closed journal accepted a checkpoint")
	}
	if e.state.OutcomesCheckpointed != 0 {
		t.Fatal("failed write counted as durable")
	}
	if state := readRunState(t, e); state.Status != "running" {
		t.Fatalf("incomplete run claimed a terminal result: %+v", state)
	}
}

func TestMeasureEvidenceHistoryFailureKeepsAuthoritativeJournal(t *testing.T) {
	e := evidenceForTest(t, t.TempDir())
	want := errors.New("index unavailable")
	e.index = func(ctxeval.Result) error { return want }
	if err := e.checkpoint(ctxeval.Result{RunID: e.state.RunID}, 1); !errors.Is(err, want) {
		t.Fatalf("history write failed silently: %v", err)
	}
	if e.state.OutcomesCheckpointed != 1 {
		t.Fatal("authoritative journal write lost")
	}
	if err := e.finish(ctxeval.StopCheckpointError, 1); err != nil {
		t.Fatal(err)
	}
	if state := readRunState(t, e); state.Status != "stopped" || state.StopReason != ctxeval.StopCheckpointError {
		t.Fatalf("history loss claimed completion: %+v", state)
	}
}

func TestMeasureEvidenceStateFailureAndDistinctRunAllocation(t *testing.T) {
	home := t.TempDir()
	a := evidenceForTest(t, home)
	b := evidenceForTest(t, home)
	if a.state.RunID == b.state.RunID || a.dir == b.dir {
		t.Fatal("distinct invocations share evidence")
	}
	// WriteAtomic now uses a private random temp name, so a planted tmp path
	// no longer denies it. A non-empty directory at the rename target does,
	// deterministically, even as root.
	statePath := filepath.Join(a.dir, "run.json")
	orig, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(statePath); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(statePath, "blocker"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.checkpoint(ctxeval.Result{RunID: a.state.RunID}, 1); err == nil {
		t.Fatal("failed state write was ignored")
	}
	if err := a.finish("checkpoint_error", 1); err == nil {
		t.Fatal("terminal state failure was ignored")
	}
	if err := os.RemoveAll(statePath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	if state := readRunState(t, a); state.Status != "running" {
		t.Fatal("unpersisted terminal state inferred")
	}
}

func TestMeasureEvidenceQueryIntentSurvivesWithoutOutcome(t *testing.T) {
	e := evidenceForTest(t, t.TempDir())
	if err := e.queryStarted(1); err != nil {
		t.Fatal(err)
	}
	state := readRunState(t, e)
	if state.Status != "running" || !state.QueryActive || state.QueryCalls != 1 || state.OutcomesCheckpointed != 0 {
		t.Fatalf("unfinalized Query is invisible: %+v", state)
	}
	if err := e.queryStarted(2); err == nil {
		t.Fatal("overlapping Queries accepted")
	}
	if err := e.finish("", 1); err == nil {
		t.Fatal("in-flight Query marked complete")
	}
	// The failed finish cannot grant a completed state on disk.
	if state := readRunState(t, e); state.Status != "running" {
		t.Fatal("failure changed durable lifecycle")
	}
}
