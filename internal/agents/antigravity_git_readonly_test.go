package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A git call with -C <repo root> must not be a protected control just
// because the root is an ancestor of the hook config.
func TestAntigravityGitProtectedControlClassification(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".agents"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".agents", "hooks.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(root, ".agents", "hooks.json")
	cases := []struct {
		cmd       string
		protected bool
	}{
		{"git -C " + root + " show --stat abc", false},
		{"git -C " + root + " log -1", false},
		{"git -C " + root + " diff", false},
		{"git -C " + root + " status", false},
		{"git -C " + root + " rev-parse HEAD", false},
		{"git -C " + root + " show x > " + hooks, true},
		{"git -C " + root + " diff --output=" + hooks, true},
		{"git -C " + root + " commit -m x", false},
		{"git -C " + root + " clean -fdx", true},
		{"git -C " + root + " clean -fdxe README.md", true},
		{"git -C " + root + " clean -fdxeexample .agents/hooks.json README.md", true},
		{"git -C " + root + " clean -fdx -- README.md", false},
		{"git -c core.hooksPath=x commit", true},
		{"git -c core.hookspath=x commit", true},
		{"git --git-dir .git commit", true},
		{"git --work-tree=. commit", true},
		{"git -C " + root + " restore README.md", false},
		{"git -C " + root + " -C .agents restore hooks.json", true},
		{"git -C " + root + " checkout other-branch", true},
		{"git -C " + root + " apply patch.diff", true},
		{"git -C " + root + " commit -m x > " + hooks, true},
		{"git -C " + root + " checkout -- .agents/hooks.json", true},
		{"git -C " + root + " reset --hard", true},
		{"git -C " + root + " restore .agents/hooks.json", true},
	}
	for _, c := range cases {
		input, _ := json.Marshal(map[string]any{"command": c.cmd})
		p := hookPayload{ToolName: "Bash", ToolInput: input}
		shell := antigravityAnalyzeShellDepth(c.cmd, 0, false)
		if got := antigravityProtectedControlCall(root, p, shell); got != c.protected {
			t.Errorf("%q: protected=%v, want %v", c.cmd, got, c.protected)
		}
	}
}
