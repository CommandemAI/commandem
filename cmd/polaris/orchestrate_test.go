package main

import "testing"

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
