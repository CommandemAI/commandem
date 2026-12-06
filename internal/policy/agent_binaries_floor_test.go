package policy

import "testing"

func TestEveryAgentBinaryIsInBothFloors(t *testing.T) {
	in := func(list []string, e string) bool {
		for _, x := range list {
			if x == e {
				return true
			}
		}
		return false
	}
	for _, b := range []string{"claude", "codex", "gemini", "agy", "grok", "goose", "opencode", "cursor-agent", "copilot", "aider"} {
		e := "Bash(" + b + ":*)"
		if !in(DefaultFloor(), e) {
			t.Errorf("%s missing from DefaultFloor", e)
		}
		if !in(ProtectedFloor(), e) {
			t.Errorf("%s missing from ProtectedFloor", e)
		}
	}
}
