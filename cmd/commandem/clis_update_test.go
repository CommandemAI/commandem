package main

import (
	"reflect"
	"testing"
)

// The resolved-path rules, pinned against the layouts seen on the owner's
// machine (2026-09-25) plus the claude native installer.
func TestDetectCLIInstall(t *testing.T) {
	has := func(want string) func(string) bool { return func(f string) bool { return f == want } }
	none := func(string) bool { return false }
	cases := []struct {
		name, bin, resolved string
		exists              func(string) bool
		method              string
		cmd                 []string
	}{
		{"npm scoped, owning npm found", "codex",
			"/opt/homebrew/lib/node_modules/@openai/codex/bin/codex.js",
			has("/opt/homebrew/bin/npm"), "npm",
			[]string{"/opt/homebrew/bin/npm", "install", "-g", "@openai/codex@latest"}},
		{"npm claude-code via homebrew node", "claude",
			"/opt/homebrew/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe",
			has("/opt/homebrew/bin/npm"), "npm",
			[]string{"/opt/homebrew/bin/npm", "install", "-g", "@anthropic-ai/claude-code@latest"}},
		{"npm unscoped, fall back to PATH npm", "tool",
			"/usr/local/lib/node_modules/tool/cli.js", none, "npm",
			[]string{"npm", "install", "-g", "tool@latest"}},
		{"homebrew formula", "gh",
			"/opt/homebrew/Cellar/gh/2.85.0/bin/gh", none, "brew",
			[]string{"brew", "upgrade", "gh"}},
		{"claude native installer", "claude",
			"/Users/x/.local/share/claude/versions/2.1.281", none, "native",
			[]string{"/Users/x/.local/share/claude/versions/2.1.281", "update"}},
		{"unknown layout", "gemini", "/Users/x/bin/gemini", none, "unknown", nil},
		{"native path only counts for claude", "codex",
			"/Users/x/.local/share/claude/versions/1", none, "unknown", nil},
	}
	for _, c := range cases {
		got := detectCLIInstall(c.bin, c.resolved, c.exists)
		if got.Method != c.method || !reflect.DeepEqual(got.Command, c.cmd) {
			t.Errorf("%s: got %s %v, want %s %v", c.name, got.Method, got.Command, c.method, c.cmd)
		}
		if got.Path != c.resolved {
			t.Errorf("%s: Path = %q, want the resolved path", c.name, got.Path)
		}
	}
}

// Installing software from inside an unattended agent run is refused, like
// the other self-escalating verbs; a plain health check stays allowed.
func TestCLIsUpdateRefusedInUnattendedRun(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if refused, _ := agentSelfGate([]string{"clis", "--update"}); !refused {
		t.Fatal("clis --update must be refused inside an unattended run")
	}
	if refused, _ := agentSelfGate([]string{"clis", "--json"}); refused {
		t.Fatal("a read-only clis checkup must stay allowed")
	}
}
