package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// This is an in-process regression for helper selection under an authorized
// run pin. It makes no claim that a disconnected hook subprocess inherits
// the project policy bytes. The CLI ownerless fixtures cover fail-closed
// behavior when no in-process snapshot is available.
func TestOwnerlessPolicyReaderKeepsTrustedProjectDeny(t *testing.T) {
	state, root := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_AGENT_RUN", "")

	manifest := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(manifest, []byte("[policy]\ndeny = ['git status']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy.PinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	policy.PinProject(root)

	// The test harness edits an isolated manifest. Nothing executes the
	// operation supplied to the policy decision functions.
	if err := os.WriteFile(manifest, []byte("[policy]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const command = "git status"
	decision, reason := ownerlessClaudeDecision("Bash", command, "default", root, root)
	if decision != "deny" || !strings.Contains(reason, "Explicit project/global deny rule") {
		t.Fatalf("decision = %q, reason = %q; want explicit pinned policy deny", decision, reason)
	}
}
