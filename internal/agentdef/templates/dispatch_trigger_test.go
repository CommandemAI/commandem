package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Commander persona (shown to the owner as Admiral) must carry the
// standing dispatch trigger and the pre-dispatch check, in both its sources:
// the shipped template and the repo's own .claude/agents/admiral.md.
var dispatchTriggerWant = []string{
	"## Dispatch trigger",
	"2 or more file-disjoint tasks",
	"without asking",
	"commandem slot status",
	"commandem usage --fleet --json",
	"commandem workbench ls",
	"commandem squadron ls",
}

// The Admiral persona also keeps its own context small (owner instruction 2026-12-03).
var admiralInlineWant = []string{
	"## Keep your own context small",
	"quick checks and decisions INLINE",
	"diagnosis, research, audits and multi-file reading to sub-agents or to the coordinator",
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

func TestAdmiralAgentFileHasDispatchTrigger(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", ".claude", "agents", "admiral.md"))
	if os.IsNotExist(err) {
		t.Skip("the repo's own .claude/agents files are withheld from the public export")
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range dispatchTriggerWant {
		if !strings.Contains(string(b), w) {
			t.Errorf(".claude/agents/admiral.md missing %q", w)
		}
	}
}
