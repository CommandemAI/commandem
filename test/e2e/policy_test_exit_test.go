package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPolicyTestVerdictExitStatus(t *testing.T) {
	c := newPolicySourceCLI(t)
	if out, diagnostic, code := policySourceRun(c, "policy", "add", "ask", "fixture-review"); code != 0 {
		t.Fatalf("install ASK fixture: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}

	for _, verdict := range []struct {
		name, command string
		exit          int
	}{
		{name: "deny", command: "ssh fixture-host", exit: 1},
		{name: "allow", command: "printf harmless"},
		{name: "ask", command: "fixture-review argument"},
	} {
		t.Run(verdict.name, func(t *testing.T) {
			for _, format := range []string{"text", "json"} {
				t.Run(format, func(t *testing.T) {
					args := []string{"policy", "test", verdict.command}
					if format == "json" {
						args = append(args, "--json")
					}
					out, diagnostic, code := policySourceRun(c, args...)
					if code != verdict.exit || diagnostic != "" {
						t.Errorf("exit=%d stderr=%q, want exit=%d and empty stderr", code, diagnostic, verdict.exit)
					}
					if format == "text" {
						if !strings.HasPrefix(out, strings.ToUpper(verdict.name)+" ") {
							t.Errorf("unexpected verdict text: %q", out)
						}
						return
					}
					var payload struct {
						Verdict string `json:"verdict"`
					}
					if err := json.Unmarshal([]byte(out), &payload); err != nil || payload.Verdict != verdict.name {
						t.Errorf("unexpected verdict JSON: %q (%v)", out, err)
					}
				})
			}
		})
	}
}
