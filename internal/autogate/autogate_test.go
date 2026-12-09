package autogate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
)

// The Commandem gate under Claude Auto (owner scope, 2026-12-08): the owner's
// Deny and the floor always deny, the owner's Ask asks, an explicit owner
// Allow allows, and everything else defers to Claude's own classifier.
func TestDecideUnderClaudeAuto(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "Code", "proj")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	eff := policy.EffectiveMerge(policy.Policy{
		Deny:  []string{"Bash(make deploy:*)"},
		Ask:   []string{"Bash(make release:*)"},
		Allow: []string{"Bash(make test:*)"},
	}, policy.Policy{})
	decide := func(tool, command, file string) Decision {
		return Decide(eff, agentpolicy.ProtectedQuery{
			PostureQuery: agentpolicy.PostureQuery{Home: home, Cwd: root, Tool: tool, Command: command, FilePath: file},
			ProjectRoot:  root,
		})
	}
	for _, tc := range []struct {
		name, tool, command, file string
		want                      Answer
	}{
		{"owner deny", "Bash", "make deploy prod", "", Deny},
		{"floor: a nested agent", "Bash", "claude -p hi", "", Deny},
		{"floor: history rewrite", "Bash", "git rebase -i HEAD~3", "", Deny},
		{"floor: hook bypass", "Bash", "git commit --no-verify -m x", "", Deny},
		{"named floor: wipe the project root", "Bash", "rm -rf " + root, "", Deny},
		{"publishing", "Bash", "npm publish", "", Deny},
		{"owner ask", "Bash", "make release v1", "", Ask},
		{"named approval: erase home", "Bash", "rm -rf ~", "", Ask},
		{"named floor: write ~/.zshrc (protected-paths)", "Write", "", filepath.Join(home, ".zshrc"), Deny},
		// The liftable floor entries Full allows are not the hard floor.
		{"liftable floor: git push defers", "Bash", "git push origin main", "", Defer},
		{"liftable floor: curl defers", "Bash", "curl -s https://example.com", "", Defer},
		{"liftable floor: WebFetch defers", "WebFetch", "", "", Defer},
		{"explicit owner allow", "Bash", "make test ./...", "", Allow},
		{"ordinary: Claude decides", "Bash", "ls -la", "", Defer},
		{"ordinary edit: Claude decides", "Write", "", filepath.Join(root, "main.go"), Defer},
		{"web read: Claude decides", "WebSearch", "", "", Defer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := decide(tc.tool, tc.command, tc.file); got.Answer != tc.want {
				t.Fatalf("%s %q: got %s (%s, %s), want %s", tc.tool, tc.command+tc.file, got.Answer, got.Rule, got.Source, tc.want)
			}
		})
	}
}
