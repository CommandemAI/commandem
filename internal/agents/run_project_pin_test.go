package agents

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Mission m-9f0d252a gap (a): a run's start pins its project [policy] for
// every in-process reader, so a write between run start and the first
// EffectiveFor read cannot delete a deny rule.
func TestRunStartPinsProjectBeforeFirstRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	dir := t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("[policy]\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("deny = ['terraform']\n")
	policy.PinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	_ = WithRunSessionPolicy(context.Background(), dir)
	write("deny = []\n") // the agent edits its manifest before any EffectiveFor read
	for _, r := range policy.EffectiveFor(dir).Deny {
		if r.Entry == "Bash(terraform:*)" || r.Entry == "terraform" {
			return
		}
	}
	t.Fatalf("a write after run start removed the pinned project deny: %v", policy.EffectiveFor(dir).Deny)
}
