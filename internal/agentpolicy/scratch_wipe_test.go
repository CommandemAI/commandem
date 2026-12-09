package agentpolicy

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Captured owner-visible false cards (policy_audit.jsonl, 2026-12-08/09): a
// lane writing and deleting its own scratch under Claude's /tmp/claude-501.
func TestAgentScratchIsNotWipeOrCriticalRm(t *testing.T) {
	for _, tc := range []struct{ name, cmd string }{
		{"heredoc into scratch", "set -e; D=/tmp/claude-501/reword; mkdir -p $D\ncat > $D/69d00768 <<'EOF'\ntest(extensions): verify\n\nTrigger: rm -rf the world\nEOF\n"},
		{"rm scratch script", "rm -f /tmp/claude-501/gw_run.sh"},
		{"rm scratch script plain", "rm /tmp/claude-501/reword/69d00768"},
		{"rm -rf scratch dir", "rm -rf /tmp/claude-501/reword"},
		{"rm via TMPDIR var", "D=/tmp/claude-501/reword; rm -rf $D"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, h := range ClassifyProtected(fxQuery("Bash", tc.cmd, "")) {
				if h.Entry == policy.EntryApprovalWipe || h.Entry == policy.EntryCriticalRm {
					t.Fatalf("scratch command raised %s (%s)", h.Entry, h.Why)
				}
			}
		})
	}
}
