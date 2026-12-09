package agents

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Codex Full must decide built-in protected hits the way Claude Full does
// (66a4569ae, owner rule 2026-12-09): outside Ask mode a Disclose hit runs
// with a disclosure instead of a card; a non-Disclose hit (~/.ssh, posture
// files such as Commandem's policy.toml, going public) still stops, for commands and file edits alike; an
// owner ask rule still stops. Before this, the Codex gate consulted only the
// legacy prefix floor and never the named classifier (parity gap 8: Codex
// Full auto-allowed overwriting ~/.ssh/authorized_keys).
func TestCodexFullBuiltinParityWithClaude(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	supportDir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)
	t.Setenv("COMMANDEM_HOME", supportDir)
	policyFile := filepath.Join(supportDir, "policy.toml")
	if err := os.WriteFile(policyFile, []byte("ask = [\"make release\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	other := filepath.Join(home, "Code", "OtherProject-codex-parity-fixture")
	sshKeys := filepath.Join(home, ".ssh", "authorized_keys")
	opts := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: work}
	eff := policy.EffectiveFor(work)
	cases := []struct {
		name, tool, cmd string
		paths           []string
		allow           bool
	}{
		{"overwrite in other own project", "Bash", "printf x > " + filepath.Join(other, "x"), nil, true},
		{"remove folder in other own project", "Bash", "rm -rf " + filepath.Join(other, "build"), nil, true},
		{"remove scratch in own workspace", "Bash", "rm -rf " + filepath.Join(work, "scratch"), nil, true},
		{"overwrite ssh keys", "Bash", "printf x > " + sshKeys, nil, false},
		{"edit ssh keys", "Edit", "", []string{sshKeys}, false},
		{"edit Commandem's own policy file", "Edit", "", []string{policyFile}, false},
		{"edit a source file", "Edit", "", []string{"main.go"}, true},
		{"publish a package", "Bash", "npm publish", nil, false},
		{"owner ask rule", "Bash", "make release target", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var actions []policy.GrantAction
			if c.cmd != "" {
				actions, _ = policy.GrantCommand(work, work, c.cmd)
			} else {
				actions, _ = policy.GrantFiles(work, c.paths)
			}
			got := codexGuardedAllowsWithPolicy(eff, opts, c.tool, c.cmd, actions, false, c.paths...)
			if got != c.allow {
				t.Errorf("Codex Full %s %q %v: allow=%v, Claude Full parity wants %v", c.tool, c.cmd, c.paths, got, c.allow)
			}
		})
	}
	// A Disclose hit that runs must be reported for the notice.
	cmd := "printf x > " + filepath.Join(other, "x")
	if hits := codexBuiltinDisclosed(eff, opts, "Bash", cmd, nil); len(hits) == 0 {
		t.Errorf("a built-in Disclose hit (%q) ran with nothing to disclose", cmd)
	}
	guarded := opts
	guarded.Autonomy = AutonomyGuarded
	if hits := codexBuiltinDisclosed(eff, guarded, "Bash", cmd, nil); len(hits) != 0 {
		t.Errorf("non-Full disclosure leaked: %v", hits)
	}
}
