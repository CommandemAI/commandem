package agentpolicy

import "testing"

// nestedAgentBinaries are every agent CLI Commandem knows (native providers
// plus the ACP presets and BYO-model agents). A nested one launders the floor:
// it inherits none of the spawning run's deny list, and flags such as
// --dangerously-skip-permissions run a ruled command (gate-review-4 F2a).
var nestedAgentBinaries = []string{
	"claude", "codex", "gemini", "agy", "grok", "goose", "opencode",
	"cursor-agent", "copilot", "aider",
}

func TestEveryAgentBinaryIsHardFloorAndDenied(t *testing.T) {
	deny := map[string]bool{}
	for _, e := range RiskyToolDenylist {
		deny[e] = true
	}
	for _, b := range nestedAgentBinaries {
		entry := "Bash(" + b + ":*)"
		if !deny[entry] {
			t.Errorf("%s missing from RiskyToolDenylist", entry)
		}
		if !ProtectedFloor[entry] {
			t.Errorf("%s missing from ProtectedFloor", entry)
		}
	}
}
