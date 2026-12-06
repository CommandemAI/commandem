package agents

import (
	"strings"
	"testing"
)

// The launch banner must name the gate that is actually live for the spawn.
func TestClaudeSandboxDisclosureGateMatchesTheSpawn(t *testing.T) {
	live := claudeSandboxDisclosure("default", []string{"/w"}, true)
	if live.ApprovalGate != "Commandem PreToolUse" || !strings.Contains(live.Notice(), "Commandem PreToolUse") {
		t.Fatalf("live gate not disclosed: %s", live.Notice())
	}
	// A spawn that fell back to the static wall has no gate to claim.
	static := claudeSandboxDisclosure("default", []string{"/w"}, false)
	if strings.Contains(static.Notice(), "PreToolUse") || !strings.Contains(static.Notice(), `approval gate "NONE"`) {
		t.Fatalf("static-wall spawn claims a gate: %s", static.Notice())
	}
}
