package e2e

import (
	"strings"
	"testing"
)

// The auto-compaction thresholds are owner settings: defaults apply when
// unset, an edit is shown back, and an agent run or plugin cannot change them.
func TestPrefsCompactThresholds(t *testing.T) {
	c := newCLI(t)
	for key, def := range map[string]string{
		"compact_boundary_tokens": "250000", "compact_ceiling_tokens": "400000", "compact_idle_minutes": "10",
	} {
		out, stderr, code := c.run("prefs", key)
		if code != 0 || !strings.Contains(out, def) {
			t.Fatalf("%s default: exit=%d out=%q err=%q (want %s)", key, code, out, stderr, def)
		}
	}
	if _, stderr, code := c.run("prefs", "compact_boundary_tokens", "300000"); code != 0 {
		t.Fatalf("set: %d %s", code, stderr)
	}
	if out, _, code := c.run("prefs", "compact_boundary_tokens"); code != 0 || !strings.Contains(out, "300000") {
		t.Fatalf("edited value not shown: %q", out)
	}
	if _, stderr, code := c.run("prefs", "compact_ceiling_tokens", "5"); code == 0 || !strings.Contains(stderr, "invalid value") {
		t.Fatalf("a too-small ceiling must be refused: %d %q", code, stderr)
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		_, stderr, code := c.runEnv([]string{env}, "prefs", "compact_boundary_tokens", "100000")
		if code == 0 || !strings.Contains(stderr, "refused inside an unattended agent run") {
			t.Fatalf("%s must be refused: %d %q", env, code, stderr)
		}
	}
	if out, _, _ := c.run("prefs", "compact_boundary_tokens"); !strings.Contains(out, "300000") {
		t.Fatalf("a refused write must not change the value: %q", out)
	}
	if _, _, code := c.run("prefs", "--clear", "compact_boundary_tokens"); code != 0 {
		t.Fatalf("clear failed")
	}
	if out, _, _ := c.run("prefs", "compact_boundary_tokens"); !strings.Contains(out, "250000") {
		t.Fatalf("clear must restore the default: %q", out)
	}
}
