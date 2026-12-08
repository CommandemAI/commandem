package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestFanoutPinsEveryProjectBeforeWorkersStart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	a, b := t.TempDir(), t.TempDir()
	write := func(dir, body string) {
		if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("[policy]\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(a, "deny = ['terraform']\n")
	write(b, "deny = ['terraform']\n")
	policy.PinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	pinAssignmentPolicies([]projectAssignment{
		{proj: registry.ProjectConfig{WorkingDir: a}},
		{proj: registry.ProjectConfig{WorkingDir: b}},
	})
	write(b, "deny = []\n") // worker A rewrites queued sibling B's manifest
	for _, r := range policy.EffectiveFor(b).Deny {
		if r.Source == "project" {
			return
		}
	}
	t.Fatal("a sibling's write before its worker started removed the pinned deny")
}
