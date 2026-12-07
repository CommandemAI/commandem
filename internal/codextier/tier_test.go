package codextier

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
}

func TestUnsetAccountAddsNoServiceTier(t *testing.T) {
	isolate(t)
	if args := ExecArgs("work"); args != nil {
		t.Fatalf("unset args: %v", args)
	}
	if _, ok := Get("work"); ok {
		t.Fatal("unset account reported a tier")
	}
	args := ApplyExecArgs([]string{"exec", "--", "prompt"}, "work")
	if strings.Join(args, " ") != "exec -- prompt" {
		t.Fatalf("args changed: %v", args)
	}
	if got := MergeConfig(map[string]any{"web_search": "disabled"}, "work"); len(got) != 1 || got["web_search"] != "disabled" || got["service_tier"] != nil {
		t.Fatalf("config changed: %v", got)
	}
}

func TestPriorityOverrideIsPerAccount(t *testing.T) {
	isolate(t)
	if err := Set("work", TierPriority); err != nil {
		t.Fatal(err)
	}
	got := ApplyExecArgs([]string{"exec", "--json", "--", "prompt"}, "work")
	if strings.Join(got, " ") != `exec --json -c service_tier="priority" -- prompt` {
		t.Fatalf("priority args: %v", got)
	}
	if other := ExecArgs("default"); other != nil {
		t.Fatalf("another account inherited the override: %v", other)
	}
	cfg := MergeConfig(map[string]any{"features": map[string]any{"shell_tool": false}}, "work")
	if cfg["service_tier"] != "priority" {
		t.Fatalf("thread config: %v", cfg)
	}
	if _, ok := cfg["features"].(map[string]any); !ok {
		t.Fatalf("existing config dropped: %v", cfg)
	}
}

func TestExplicitDefaultOverridesVendorPriority(t *testing.T) {
	isolate(t)
	if err := Set("", TierDefault); err != nil {
		t.Fatal(err)
	}
	if tier, ok := Get("default"); !ok || tier != TierDefault {
		t.Fatalf("empty account name: %q %v", tier, ok)
	}
	got := ExecArgs("default")
	if len(got) != 2 || got[0] != "-c" || got[1] != `service_tier="default"` {
		t.Fatalf("default override: %v", got)
	}
}

func TestRejectedTierDoesNotWrite(t *testing.T) {
	isolate(t)
	if err := Set("work", TierPriority); err != nil {
		t.Fatal(err)
	}
	if err := Set("work", "flex"); err != ErrTier {
		t.Fatalf("flex: %v", err)
	}
	if err := Set("work", "priority "); err != ErrTier {
		t.Fatalf("padded: %v", err)
	}
	if tier, ok := Get("work"); !ok || tier != TierPriority {
		t.Fatalf("rejected write changed the stored tier: %q %v", tier, ok)
	}
	if err := Set("../work", TierPriority); err != ErrAccount {
		t.Fatalf("path account: %v", err)
	}
}

func TestNewerSchemaIsNotRewritten(t *testing.T) {
	isolate(t)
	p := filepath.Join(os.Getenv("COMMANDEM_SUPPORT_DIR"), fileName)
	raw := []byte("{\"schema_version\":2,\"tiers\":{\"work\":\"priority\"}}\n")
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Get("work"); ok {
		t.Fatal("a newer file was treated as an override")
	}
	if err := Set("work", TierDefault); err != ErrNewerSchema {
		t.Fatalf("set on newer file: %v", err)
	}
	left, err := os.ReadFile(p)
	if err != nil || string(left) != string(raw) {
		t.Fatalf("newer file changed: %q %v", left, err)
	}
}

func TestCorruptFileIsQuarantinedAndReadAsUnset(t *testing.T) {
	isolate(t)
	p := filepath.Join(os.Getenv("COMMANDEM_SUPPORT_DIR"), fileName)
	if err := os.WriteFile(p, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if args := ExecArgs("work"); args != nil {
		t.Fatalf("corrupt file produced args: %v", args)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("corrupt file was left in place")
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatal("corrupt file was not quarantined")
	}
	if err := Set("work", TierPriority); err != nil {
		t.Fatal(err)
	}
	var f file
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(b, &f) != nil || f.SchemaVersion != schemaVersion || f.Tiers["work"] != TierPriority {
		t.Fatalf("rewritten file: %s", b)
	}
}

func TestGlobalPrefAppliesWhenAccountHasNoOverride(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := os.WriteFile(support.SettingsPath(), []byte("codex_service_tier = \"priority\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tier, ok := Get("work"); !ok || tier != TierPriority {
		t.Fatalf("pref not applied: %q %v", tier, ok)
	}
	if err := Set("work", TierDefault); err != nil {
		t.Fatal(err)
	}
	if tier, _ := Get("work"); tier != TierDefault {
		t.Fatalf("per-account override must beat the pref, got %q", tier)
	}
	if tier, _ := Get("other"); tier != TierPriority {
		t.Fatalf("other account must inherit the pref, got %q", tier)
	}
}

func TestClearRemovesOnlyThatAccountOverride(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, a := range []string{"work", "home"} {
		if err := Set(a, TierPriority); err != nil {
			t.Fatal(err)
		}
	}
	if err := Clear("work"); err != nil {
		t.Fatal(err)
	}
	if _, ok := Get("work"); ok {
		t.Fatal("cleared account still has a tier")
	}
	if tier, _ := Get("home"); tier != TierPriority {
		t.Fatalf("clear touched another account: %q", tier)
	}
	if err := Clear("never-set"); err != nil {
		t.Fatalf("clearing an unset account must be a no-op: %v", err)
	}
}
