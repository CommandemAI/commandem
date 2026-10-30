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
		{"npm owning prefix missing, refuse", "tool",
			"/usr/local/lib/node_modules/tool/cli.js", none, "unknown", nil},
		{"homebrew formula", "gh",
			"/opt/homebrew/Cellar/gh/2.85.0/bin/gh", has("/opt/homebrew/bin/brew"), "brew",
			[]string{"/opt/homebrew/bin/brew", "upgrade", "gh"}},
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

func TestDetectCLIInstallHomebrewOwningManager(t *testing.T) {
	for _, layout := range []struct {
		name, resolved string
		command        []string
	}{
		{"formula", "/private/fixture-brew/Cellar/gh/2.0.0/bin/gh", []string{"/private/fixture-brew/bin/brew", "upgrade", "gh"}},
		{"cask", "/private/fixture-brew/Caskroom/codex/1.0.0/codex", []string{"/private/fixture-brew/bin/brew", "upgrade", "--cask", "codex"}},
	} {
		for _, manager := range []string{"owning", "missing", "other-prefix"} {
			t.Run(layout.name+"/"+manager, func(t *testing.T) {
				var requested []string
				got := detectCLIInstall("codex", layout.resolved, func(path string) bool {
					requested = append(requested, path)
					switch manager {
					case "owning":
						return path == "/private/fixture-brew/bin/brew"
					case "other-prefix":
						return path == "/private/foreign-brew/bin/brew"
					default:
						return false
					}
				})
				if manager == "owning" {
					if got.Method != "brew" || !reflect.DeepEqual(got.Command, layout.command) {
						t.Errorf("OWNING_BREW_NOT_SELECTED: method=%s command=%v", got.Method, got.Command)
					}
				} else if got.Method != "unknown" || len(got.Command) != 0 {
					t.Errorf("MISSING_OWNING_BREW_NOT_REFUSED: method=%s command=%v", got.Method, got.Command)
				}
				if !reflect.DeepEqual(requested, []string{"/private/fixture-brew/bin/brew"}) {
					t.Errorf("OWNING_MANAGER_NOT_CHECKED_EXACTLY: %v", requested)
				}
			})
		}
	}
}
