package main

import (
	"strings"
	"testing"
)

// Generalizing autopilot's adapter must not silently generalize a security
// release gate. The help is part of that contract until vendor batteries pass.
func TestA2AHelpPreservesPerProviderReleaseGate(t *testing.T) {
	code, out := execVerb(t, "a2a", "--help")
	if code != 0 {
		t.Fatalf("a2a --help exit = %d\n%s", code, out)
	}
	if !strings.Contains(out, "Claude, or Codex gpt-6-sol at low effort") {
		t.Fatalf("a2a help omits the measured eligible routes:\n%s", out)
	}
	if !strings.Contains(out, "Codex model/effort routes and providers remain closed") {
		t.Fatalf("a2a help omits the pending vendor-battery gate:\n%s", out)
	}
}
