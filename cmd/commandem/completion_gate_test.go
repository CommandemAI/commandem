package main

import (
	"reflect"
	"testing"
)

func TestComposeCompletionGatesPreservesOrderAndStopsAtFailure(t *testing.T) {
	var calls []string
	gate := func(name string, passed bool) func() completionGateResult {
		return func() completionGateResult {
			calls = append(calls, name)
			return completionGateResult{Passed: passed, Evidence: name + " evidence", Feedback: name + " feedback"}
		}
	}
	result := composeCompletionGates(gate("shell", true), gate("browser", false), gate("late", true))
	if result.Passed || result.Feedback != "browser feedback" || result.Evidence != "shell evidence\n\nbrowser evidence" {
		t.Fatalf("composed result = %+v", result)
	}
	if !reflect.DeepEqual(calls, []string{"shell", "browser"}) {
		t.Fatalf("gate order = %v", calls)
	}
}

func TestComposeCompletionGatesReturnsAllPassingEvidence(t *testing.T) {
	result := composeCompletionGates(
		func() completionGateResult { return completionGateResult{Passed: true, Evidence: "shell"} },
		func() completionGateResult { return completionGateResult{Passed: true, Evidence: "browser"} },
	)
	if !result.Passed || result.Evidence != "shell\n\nbrowser" || result.Feedback != result.Evidence {
		t.Fatalf("composed result = %+v", result)
	}
}
