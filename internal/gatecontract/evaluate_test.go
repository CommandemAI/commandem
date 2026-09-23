package gatecontract

import (
	"context"
	"testing"
	"time"
)

func TestEvaluateProducesClaimResultAndVacuousState(t *testing.T) {
	exit := 0
	c := GateContract{ID: "g", Revision: "sha256:r", Aggregation: AggregateAll, Limitations: []string{"does not prove UI"}, Claims: []CompletionClaim{{ID: "c", Statement: "tests pass", Checks: []GateCheck{{ID: "test", Kind: CheckCommand, Expected: CheckExpectation{ExitCode: &exit}}}}}}
	runner := func(context.Context, string, GateCheck, string, string) CommandExecution {
		return CommandExecution{ExitCode: 0, Duration: time.Millisecond}
	}
	got := Evaluate(context.Background(), c, t.TempDir(), "run", false, runner)
	if got.Status != ResultVacuous || len(got.Claims) != 1 || got.Claims[0].Status != ResultPassed {
		t.Fatalf("result = %#v", got)
	}
	got = Evaluate(context.Background(), c, t.TempDir(), "run", true, runner)
	if got.Status != ResultPassed {
		t.Fatalf("changed result = %s", got.Status)
	}
}
