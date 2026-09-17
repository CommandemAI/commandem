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
	if !strings.Contains(out, "running Claude autopilot") {
		t.Fatalf("a2a help omits the currently eligible recipient:\n%s", out)
	}
	if !strings.Contains(out, "Other providers remain closed") {
		t.Fatalf("a2a help omits the pending vendor-battery gate:\n%s", out)
	}
}
