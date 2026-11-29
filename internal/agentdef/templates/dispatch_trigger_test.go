package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Commander persona (shown to the owner as Admiral) must carry the
// standing dispatch trigger and the pre-dispatch check, in both its sources:
// the shipped template and the repo's own .claude/agents/commander.md.
var dispatchTriggerWant = []string{
	"## Dispatch trigger",
	"2 or more file-disjoint tasks",
	"without asking",
	"commandem slot status",
	"commandem usage --fleet --json",
	"commandem workbench ls",
	"commandem squadron ls",
}

func TestCommanderTemplateHasDispatchTrigger(t *testing.T) {
	b, err := FS.ReadFile("commander.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range dispatchTriggerWant {
		if !strings.Contains(string(b), w) {
			t.Errorf("commander.toml missing %q", w)
		}
	}
}

func TestCommanderAgentFileHasDispatchTrigger(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".claude", "agents", "commander.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range dispatchTriggerWant {
		if !strings.Contains(string(b), w) {
			t.Errorf(".claude/agents/commander.md missing %q", w)
		}
	}
}
