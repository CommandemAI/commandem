package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cacheFixture(t *testing.T) (root, manifest string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	UnpinGlobal()
	t.Cleanup(UnpinGlobal)
	cacheMemo.Range(func(k, _ any) bool { cacheMemo.Delete(k); return true })
	noteGate.Lock()
	noteGate.last = nil
	noteGate.Unlock()
	root = t.TempDir()
	return root, filepath.Join(root, "commandem.toml")
}

const goodManifest = "name = \"fixture\"\n[policy]\ndeny = [\"make deploy\"]\nask = [\"make release\"]\n"
const conflictedManifest = "name = \"fixture\"\n[policy]\ndeny = [\"make deploy\"]\n<<<<<<< HEAD\n[[mission]]\nid = \"m-1\"\n=======\n[[mission]]\nid = \"m-2\"\n>>>>>>> feature\n"

func TestLastKnownGoodPolicyEnforcedWhenManifestBreaks(t *testing.T) {
	root, manifest := cacheFixture(t)
	if err := os.WriteFile(manifest, []byte(goodManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, _ := EffectiveFor(root).Test("make deploy"); v != "deny" {
		t.Fatalf("good policy: make deploy = %q", v)
	}
	if err := os.WriteFile(manifest, []byte(conflictedManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	eff := EffectiveFor(root)
	if err := eff.ReadError(); err != nil {
		t.Fatalf("cached policy should keep the project running, got refusal: %v", err)
	}
	if v, _ := eff.Test("make deploy"); v != "deny" {
		t.Errorf("cached deny rule not enforced: %q", v)
	}
	if v, _ := eff.Test("make release"); v != "ask" {
		t.Errorf("cached ask rule not enforced: %q", v)
	}
	if v, _ := eff.Test("printf harmless"); v != "allow" {
		t.Errorf("ordinary action refused under fallback: %q", v)
	}
	if v, _ := eff.Test("ssh host"); v != "deny" {
		t.Errorf("shipped floor lost under fallback: %q", v)
	}
	if len(eff.Fallbacks) != 1 || !strings.Contains(eff.Fallbacks[0], "git conflict markers from a merge at lines") {
		t.Errorf("fallback is not visible or does not name the cause: %v", eff.Fallbacks)
	}
	if !strings.Contains(strings.Join(eff.DisclosureLines(), "\n"), "last-known-good") {
		t.Error("fallback missing from run-start disclosure")
	}
	if _, ok := ProjectFallback(root); !ok {
		t.Error("ProjectFallback does not report the fallback (health would stay green)")
	}
	fi, err := os.Stat(cacheFile(manifest))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("cache mode = %v err=%v, want 0600", fi, err)
	}
}

func TestNoCacheKeepsTheRefusalAndNamesTheCause(t *testing.T) {
	root, manifest := cacheFixture(t)
	if err := os.WriteFile(manifest, []byte(conflictedManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	err := EffectiveFor(root).ReadError()
	if err == nil || !strings.Contains(err.Error(), "policy unavailable") {
		t.Fatalf("no cache must keep the refusal: %v", err)
	}
	for _, want := range []string{"git conflict markers from a merge at lines 4-10", "git merge --abort", "roadmap repair"} {
		if want == "git merge --abort" {
			continue // only offered when a merge is in progress
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal lacks %q: %v", want, err)
		}
	}
	if v, _ := EffectiveFor(root).Test("printf harmless"); v == "allow" {
		t.Error("unavailable policy must not allow")
	}
}

func TestTamperedCacheIsIgnored(t *testing.T) {
	root, manifest := cacheFixture(t)
	if err := os.WriteFile(manifest, []byte(goodManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	EffectiveFor(root)
	if err := os.Chmod(cacheFile(manifest), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(conflictedManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if EffectiveFor(root).ReadError() == nil {
		t.Fatal("a group/world-writable cache must not be trusted")
	}
}

func TestMergeInProgressIsNamedInRefusal(t *testing.T) {
	root, manifest := cacheFixture(t)
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "MERGE_HEAD"), []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(conflictedManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EffectiveFor(root).ReadError(); err == nil || !strings.Contains(err.Error(), "git merge --abort") {
		t.Fatalf("refusal should offer merge --abort: %v", err)
	}
}
