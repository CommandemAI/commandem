package policy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditUnattendedRepoCannotLiftEgressOrGlobalAsk(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	os.MkdirAll(filepath.Dir(GlobalPath()), 0700)
	if err := os.WriteFile(GlobalPath(), []byte("ask = [\"git commit\"]\nunsafe_allow = [\"gh\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "commandem.toml"), []byte("[policy]\nunsafe_allow = [\"git push\", \"gh\", \"WebFetch\"]\nallow = [\"git commit\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	PinGlobal()
	defer UnpinGlobal()
	eff := EffectiveFor(work)
	if !denies(eff, "Bash(git push:*)") || !denies(eff, "WebFetch") {
		t.Error("repository lifted unattended egress floor")
	}
	if denies(eff, "Bash(gh:*)") {
		t.Error("global owner lift was removed")
	}
	found := false
	for _, r := range eff.Ask {
		if r.Entry == "Bash(git commit:*)" {
			found = true
		}
	}
	if !found {
		t.Error("repository canceled global owner ask")
	}
	if len(eff.RefusedLifts) == 0 {
		t.Error("refused repo lift was silent")
	}
}
func TestAuditPinnedRewriteCannotLiftEgress(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	os.MkdirAll(filepath.Dir(GlobalPath()), 0700)
	PinGlobal()
	defer UnpinGlobal()
	if err := os.WriteFile(GlobalPath(), []byte("unsafe_allow = [\"git push\", \"WebFetch\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	eff := EffectiveFor(t.TempDir())
	if !denies(eff, "Bash(git push:*)") || !denies(eff, "WebFetch") || len(eff.RefusedLifts) != 2 {
		t.Fatalf("mid-run egress lift accepted or silent: %+v", eff)
	}
}
