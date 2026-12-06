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

// A leading `cd <literal> &&` is judged exactly as the rest alone (owner
// decision 2026-12-06), so those rows carry the standalone verdict; the
// working directory reaches the protected-control check instead. Shapes with
// a second && stay unclassifiable.
func TestAntigravityDirectoryPrefixShellClassification(t *testing.T) {
	root := t.TempDir()
	for _, tt := range []struct {
		command   string
		uncertain bool
		protected bool
	}{
		{"cd " + root + " && git log", false, false},
		{"cd " + root + " && grep xyz README.md", false, false},
		{"cd " + root + " && ls", false, false},
		{"cd " + root + " && HOME=x git log", false, false},
		{"cd " + root + " && rm -rf Y", false, false},
		{"HOME=x git -c core.hooksPath=y commit", false, true},
		{"cd " + root + " && ls > output", false, false},
		{"cd " + root + " && git log --output=output", false, false},
		{"cd " + root + " && cd - && ls", true, false},
		{"cd " + root + " && cd sub && git restore .agents", true, true},
		{"cd " + root + " && PATH=x ls", false, false},
		{"cd " + root + " && GIT_CONFIG_COUNT=1 git log", false, false},
		{"cd " + root + " && sudo ls", false, false},
		{"cd " + root + " && git log --ext-diff", false, false},
	} {
		input, _ := json.Marshal(map[string]any{"command": tt.command})
		shell := antigravityAnalyzeShellDepth(tt.command, 0, true)
		protected := antigravityProtectedControlCall(root, hookPayload{ToolName: "Bash", ToolInput: input}, shell)
		if shell.Uncertain != tt.uncertain || protected != tt.protected {
			t.Errorf("%q: uncertain=%t protected=%t, want uncertain=%t protected=%t", tt.command, shell.Uncertain, protected, tt.uncertain, tt.protected)
		}
	}
}
