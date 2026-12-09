package e2e

import (
	"encoding/json"
	"testing"
)

// Built-in heuristic hits (a folder under ~/Code outside the workspace) card
// only in Ask mode, so `policy test --mode` must show ask there and allow in
// an auto mode, and refuse an unknown mode.
func TestPolicyTestModeBuiltinHeuristics(t *testing.T) {
	c := newPolicySourceCLI(t)
	policySourceProject(t, c, "modeproj")
	const command = "rm -rf ~/Code/some-other-project"
	verdict := func(args ...string) (string, int, string) {
		out, diagnostic, code := policySourceRun(c, append([]string{"policy", "test", command, "modeproj", "--json"}, args...)...)
		var v struct {
			Verdict   string `json:"verdict"`
			Mode      string `json:"mode"`
			Disclosed []struct {
				Entry string `json:"entry"`
			} `json:"disclosed"`
		}
		if code == 0 {
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Fatalf("%v out=%q", err, out)
			}
			if v.Verdict == "allow" && len(v.Disclosed) == 0 {
				t.Errorf("allow in mode %v lacks the disclosed built-in hit: %q", args, out)
			}
		}
		return v.Verdict, code, diagnostic
	}
	if v, _, _ := verdict(); v != "ask" {
		t.Errorf("default mode verdict = %q, want ask", v)
	}
	if v, _, _ := verdict("--mode", "ask"); v != "ask" {
		t.Errorf("--mode ask verdict = %q, want ask", v)
	}
	for _, m := range []string{"auto", "acceptEdits", "bypassPermissions"} {
		if v, _, d := verdict("--mode", m); v != "allow" {
			t.Errorf("--mode %s verdict = %q, want allow (stderr %q)", m, v, d)
		}
	}
	if _, code, d := verdict("--mode", "nonsense"); code == 0 || d == "" {
		t.Errorf("unknown mode: exit=%d stderr=%q, want a refusal", code, d)
	}
}
