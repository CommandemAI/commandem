package main

import (
	"bytes"
	"strings"
	"testing"
)

// Inspect the actual pure constructor's rendered help, not an invented policy
// adapter. No worker, provider, gate or startup path is executed here.
func TestSwarmTemplateVerifyHelp(t *testing.T) {
	command := newSwarmCobra()
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	if err := command.Help(); err != nil {
		t.Fatalf("help instrument invalid: %v", err)
	}
	help := output.String()
	if !strings.Contains(help, "With --execute, run dispatches") {
		t.Fatal("help instrument invalid: actual template execution help absent")
	}

	t.Run("preserves_dispatch_bounds", func(t *testing.T) {
		for _, text := range []string{"requires --yes", "per worker", "no hard aggregate dollar cap", "merge execution are unavailable"} {
			if !strings.Contains(help, text) {
				t.Errorf("existing execution boundary missing: %q", text)
			}
		}
	})
	t.Run("explicit_verifier_condition", func(t *testing.T) {
		for _, text := range []string{"worker has a nonempty verify command", "verifier-subversion guard runs only after that verifier passes"} {
			if !strings.Contains(help, text) {
				t.Errorf("help omits actual verification condition: %q", text)
			}
		}
	})
	t.Run("claude_without_verifier", func(t *testing.T) {
		for _, text := range []string{"Claude workers can finish without an explicit completion verifier", "Other agents' existing verifier requirement remains separate"} {
			if !strings.Contains(help, text) {
				t.Errorf("help omits current provider boundary: %q", text)
			}
		}
	})
	t.Run("branch_grading_is_separate", func(t *testing.T) {
		if !strings.Contains(help, "Branch check_command grading is separate") {
			t.Error("help conflates completion verification with later branch grading")
		}
	})
}
