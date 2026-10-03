package ctxeval

import (
	"errors"
	"testing"
)

func checkpointTask() Task {
	return Task{ID: "t", Kind: KindDirective, Artifact: "A", Prompt: "prompt", Check: func(string) bool { return false }}
}

func TestRunWithOptionsCheckpointsBeforeNextArmAndDoesNotStopOnBehavioralFail(t *testing.T) {
	calls, saved := 0, 0
	q := func(string, int) (string, error) {
		if calls != saved {
			t.Fatal("next query began before its preceding outcome was checkpointed")
		}
		calls++
		return "reply", nil
	}
	results, err := RunWithOptions(q, []Task{checkpointTask()}, 2, "model", 800, RunOptions{
		RunID: "run-1", FailFast: true,
		OnResult: func(r Result) error {
			if r.RunID != "run-1" || r.DefinitionDigest == "" {
				t.Fatalf("missing provenance: %+v", r)
			}
			saved++
			return nil
		},
	})
	if err != nil || calls != 4 || saved != 4 || len(results) != 4 {
		t.Fatalf("counts=%d/%d/%d, %v", calls, saved, len(results), err)
	}
}

func TestRunWithOptionsStopsAfterDurablyRecordingProviderError(t *testing.T) {
	wantErr := errors.New("provider unavailable")
	calls, saved := 0, 0
	results, err := RunWithOptions(func(string, int) (string, error) {
		calls++
		return "", wantErr
	}, []Task{checkpointTask()}, 5, "model", 800, RunOptions{
		RunID: "run-1", FailFast: true,
		OnResult: func(r Result) error {
			if r.Err == "" || r.Pass {
				t.Fatalf("provider error masquerades as a result: %+v", r)
			}
			saved++
			return nil
		},
	})
	var stopped *StopError
	if !errors.As(err, &stopped) || !errors.Is(err, wantErr) || stopped.Reason != StopProviderError || calls != 1 || saved != 1 || len(results) != 1 {
		t.Fatalf("provider error did not stop after checkpoint: results=%+v error=%v calls=%d saved=%d", results, err, calls, saved)
	}
}

func TestRunWithOptionsStopsOnCheckpointFailure(t *testing.T) {
	wantErr := errors.New("disk full")
	calls := 0
	results, err := RunWithOptions(func(string, int) (string, error) { calls++; return "reply", nil },
		[]Task{checkpointTask()}, 5, "model", 800, RunOptions{
			RunID: "run-1", FailFast: true, OnResult: func(Result) error { return wantErr },
		})
	var stopped *StopError
	if !errors.As(err, &stopped) || !errors.Is(err, wantErr) || stopped.Reason != StopCheckpointError || calls != 1 || len(results) != 1 {
		t.Fatalf("continued after losing evidence: calls=%d results=%+v error=%v", calls, results, err)
	}
}

func TestPairUpScopesRunModelBatteryAndTaskDefinition(t *testing.T) {
	base := Result{RunID: "run-1", Model: "model", Battery: "v1", DefinitionDigest: "definition", Task: "t", Artifact: "A", Trial: 1}
	row := func(run, arm string, pass bool) Result { r := base; r.RunID, r.Arm, r.Pass = run, arm, pass; return r }
	rows := []Result{row("run-1", ArmWithout, true), row("run-1", ArmWith, false), row("run-2", ArmWithout, false), row("run-2", ArmWith, true)}
	if got := PairUp(rows)["A"]; got.Pairs != 2 || got.WithOnly != 1 || got.WithoutOnly != 1 {
		t.Fatalf("lost distinct attempts: %+v", got)
	}
	if got := PairUp([]Result{row("run-1", ArmWithout, true), row("run-2", ArmWith, true)})["A"]; got.Pairs != 0 {
		t.Fatalf("manufactured a cross-run pair: %+v", got)
	}
	for _, change := range []func(*Result){
		func(r *Result) { r.Model = "other" }, func(r *Result) { r.Battery = "v2" },
		func(r *Result) { r.DefinitionDigest = "different" }, func(r *Result) { r.Arm = "unknown" },
	} {
		a, b := row("run-1", ArmWithout, true), row("run-1", ArmWith, true)
		change(&b)
		if got := PairUp([]Result{a, b})["A"]; got.Pairs != 0 {
			t.Fatalf("incompatible provenance paired: %+v", got)
		}
	}
	duplicate := append(rows[:2:2], rows[0])
	if got := PairUp(duplicate)["A"]; got.Pairs != 0 || got.Ambiguous != 1 {
		t.Fatalf("duplicate modern arm not disclosed: %+v", got)
	}
}
