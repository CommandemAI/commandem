package gatecontract

import (
	"context"
	"testing"
)

func TestAuditEvaluateHonorsDeclaredTestState(t *testing.T) {
	for _, state := range []TestState{TestPassed, TestFailed} {
		for _, code := range []int{0, 1, 7} {
			t.Run(string(state)+string(rune('0'+code)), func(t *testing.T) {
				c := hardeningContract(t)
				c.ProtectedInputs = nil
				c.Claims = c.Claims[:1]
				check := c.Claims[0].Checks[0]
				check.Kind = CheckTest
				check.Expected = CheckExpectation{TestState: state}
				c.Claims[0].Checks = []GateCheck{check}
				c.Aggregation = AggregateAll
				runner := func(context.Context, string, GateCheck, string, string) CommandExecution {
					return CommandExecution{ExitCode: code}
				}
				result := Evaluate(context.Background(), c, t.TempDir(), "fixture", true, runner)
				want := ResultRejected
				if (state == TestPassed && code == 0) || (state == TestFailed && code != 0) {
					want = ResultPassed
				}
				if result.Status != want {
					t.Fatalf("test_state=%s exit=%d: got %s want %s", state, code, result.Status, want)
				}
			})
		}
	}
}
