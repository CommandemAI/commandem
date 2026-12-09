package e2e

import (
	"strings"
	"testing"
)

// A chat lane (the app exports COMMANDEM_CHAT_AGENT to the agent's shell) must
// not change the auto-compaction thresholds, and the compact keys never go
// through the per-project privacy writer.
func TestPrefsCompactRefusedFromAChatLane(t *testing.T) {
	c := newCLI(t)
	if _, stderr, code := c.run("add", c.gitRepo("lane-proj")); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	for _, env := range []string{"COMMANDEM_CHAT_AGENT=claude", "COMMANDEM_CHAT_ADDRESS=claude@11111111-1111-4111-8111-111111111111"} {
		for _, args := range [][]string{
			{"prefs", "compact_ceiling_tokens", "5000000"},
			{"prefs", "--clear", "compact_boundary_tokens"},
		} {
			_, stderr, code := c.runEnv([]string{env}, args...)
			if code == 0 || !strings.Contains(stderr, "refused") {
				t.Fatalf("%s %v must be refused: exit=%d %q", env, args, code, stderr)
			}
		}
	}
	if out, _, _ := c.run("prefs", "compact_ceiling_tokens"); !strings.Contains(out, "800000") {
		t.Fatalf("a refused write must leave the default: %q", out)
	}
	// Not a per-project privacy key.
	_, stderr, code := c.run("prefs", "compact_boundary_tokens", "label", "lane-proj")
	if code == 0 {
		t.Fatalf("a compact key must not take a project value: %q", stderr)
	}
	if out, _, _ := c.run("prefs", "privacy_owner_messages", "lane-proj"); strings.Contains(out, "label") && strings.Contains(out, "explicit") {
		t.Fatalf("the project's privacy rule must not have been written: %q", out)
	}
}
