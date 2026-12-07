package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/codextier"
)

func isolateTierVerb(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
}

// A priority-tier account spawns codex with service_tier="priority"; another
// account and a cleared one add nothing.
func TestAccountTierSetsPerAccountOverrideThatReachesTheLaunchArgs(t *testing.T) {
	isolateTierVerb(t)
	if code, out := execVerb(t, "account", "--agent", "codex", "tier", "work", "--tier", "priority"); code != 0 {
		t.Fatalf("set: code=%d out=%s", code, out)
	}
	got := codextier.ApplyExecArgs([]string{"exec", "--", "p"}, "work")
	if strings.Join(got, " ") != `exec -c service_tier="priority" -- p` {
		t.Fatalf("work launch args: %v", got)
	}
	if other := codextier.ExecArgs("home"); other != nil {
		t.Fatalf("default-tier account got args: %v", other)
	}
	code, out := execVerb(t, "account", "--agent", "codex", "tier", "work")
	if code != 0 || !strings.Contains(out, "priority") {
		t.Fatalf("show: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "account", "--agent", "codex", "tier", "work", "--tier", "clear"); code != 0 {
		t.Fatalf("clear: code=%d out=%s", code, out)
	}
	if args := codextier.ExecArgs("work"); args != nil {
		t.Fatalf("cleared account still passes %v", args)
	}
}

func TestAccountTierRefusals(t *testing.T) {
	isolateTierVerb(t)
	if code, _ := execVerb(t, "account", "--agent", "codex", "tier", "work", "--tier", "turbo"); code != 2 {
		t.Fatalf("bad tier code=%d", code)
	}
	if code, _ := execVerb(t, "account", "--agent", "claude", "tier", "work", "--tier", "priority"); code != 2 {
		t.Fatalf("non-codex code=%d", code)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, _ := execVerb(t, "account", "--agent", "codex", "tier", "work", "--tier", "priority"); code == 0 {
		t.Fatal("an unattended run changed spend")
	}
	if args := codextier.ExecArgs("work"); args != nil {
		t.Fatalf("refused call still wrote %v", args)
	}
}
