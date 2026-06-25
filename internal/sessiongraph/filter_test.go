package sessiongraph

import "testing"

func TestIsProbe(t *testing.T) {
	probes := []string{
		"reply PONG", "reply with exactly OK", "reply PONG only",
		"In one short sentence, what model are you", "what model are you?",
		"hi", "ping", "quota", "credits", "usage-credits", "OK",
	}
	for _, p := range probes {
		if !IsProbe(p) {
			t.Errorf("IsProbe(%q) = false, want true", p)
		}
	}
	real := []string{
		"Comprehensive code review of the polaris codebase",
		"fix the retry race in the agent lock",
		"Add a polaris.toml manifest and register the project",
		"Plan a one-line change: add a code comment to main.go",
		"", // empty is not a probe
	}
	for _, r := range real {
		if IsProbe(r) {
			t.Errorf("IsProbe(%q) = true, want false (real work)", r)
		}
	}
}
