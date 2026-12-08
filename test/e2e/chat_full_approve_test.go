package e2e

import (
	"strings"
	"testing"
)

// Release blocker 6: Codex and Antigravity in Full autonomy must not start
// unless the owner is attached with --approve, and never inside an unattended
// agent run or a plugin.
func TestChatFullAutonomyRequiresApprove(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("full-gate")
	const refusal = "Full autonomy requires --approve"
	for _, agent := range []string{"codex", "antigravity"} {
		full := []string{"chat", "full-gate", "--agent", agent, "--mode", "bypassPermissions", "--autonomy", "full", "--no-seed"}
		t.Run(agent+"/no-approve", func(t *testing.T) {
			stdout, stderr, code := c.run(full...)
			if code == 0 || stdout != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, refusal) {
				t.Fatalf("want refusal; code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
		for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
			t.Run(agent+"/"+marker, func(t *testing.T) {
				stdout, stderr, code := c.runEnv([]string{marker + "=1"}, append(full, "--approve")...)
				if code == 0 || stdout != "" || !strings.HasPrefix(stderr, "commandem: ") ||
					(marker == "COMMANDEM_AGENT_RUN" && !strings.Contains(stderr, "unattended")) {
					t.Fatalf("want outright refusal; code=%d stdout=%q stderr=%q", code, stdout, stderr)
				}
			})
		}
		t.Run(agent+"/approve-control", func(t *testing.T) {
			_, stderr, _ := c.run(append(full, "--approve")...)
			if strings.Contains(stderr, refusal) || strings.Contains(stderr, "unattended") {
				t.Fatalf("--approve must pass the gate; stderr=%q", stderr)
			}
		})
	}
}
