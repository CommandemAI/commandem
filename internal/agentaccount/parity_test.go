package agentaccount

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func parityDefaultHome(t *testing.T) string {
	home := filepath.Join(t.TempDir(), "default")
	write(t, filepath.Join(home, "settings.json"))
	write(t, filepath.Join(home, "agents", "a.md"))
	for _, id := range []string{"-p1", "-p2", "-p3"} {
		write(t, filepath.Join(home, "projects", id, "memory", "m.md"))
	}
	write(t, filepath.Join(home, "projects", "-nomem", "s.jsonl")) // not a memory
	return home
}

func TestCompareClaudeHomesFlagsMissingSettingsAgentsAndMemory(t *testing.T) {
	def := parityDefaultHome(t)
	acct := filepath.Join(t.TempDir(), "acct")
	write(t, filepath.Join(acct, "projects", "-p1", "memory", "m.md"))
	gap := CompareClaudeHomes(def, acct)
	if !reflect.DeepEqual(gap.Missing, []string{"settings.json", "agents/"}) || gap.MemoryMissing != 2 || gap.MemoryTotal != 3 || gap.Empty() {
		t.Fatalf("gap = %+v", gap)
	}
}

func TestCompareClaudeHomesMatchingHomeIsEmpty(t *testing.T) {
	def := parityDefaultHome(t)
	acct := filepath.Join(t.TempDir(), "acct")
	write(t, filepath.Join(acct, "settings.json"))
	write(t, filepath.Join(acct, "agents", "a.md"))
	for _, id := range []string{"-p1", "-p2", "-p3"} {
		write(t, filepath.Join(acct, "projects", id, "memory", "m.md"))
	}
	if gap := CompareClaudeHomes(def, acct); !gap.Empty() {
		t.Fatalf("matching home must be empty: %+v", gap)
	}
}

func TestClaudeParityReadsOnlyFixtureHomes(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if got, err := ClaudeParity(); err != nil || got != nil || NamedClaudeAccounts() != 0 {
		t.Fatalf("no named accounts: %v %v", got, err)
	}
	write(t, filepath.Join(root, ".claude", "settings.json"))
	p, err := Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := ClaudeParity()
	if err != nil || len(gaps) != 1 || gaps[0].Account != "work" || gaps[0].Home != p.Home ||
		!reflect.DeepEqual(gaps[0].Missing, []string{"settings.json"}) {
		t.Fatalf("gaps = %+v err=%v", gaps, err)
	}
}
