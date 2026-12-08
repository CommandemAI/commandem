package agentaccount

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	privacydata "github.com/CommandemAI/commandem/internal/privacy"
)

func TestCustomACPAccountHomeFromProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("FIXTURE_ACP_HOME", filepath.Join(root, "ambient"))
	config := `[[agents]]
name = "fixture"
command = "fixture"
sandbox = "none"
account_home_env = "FIXTURE_ACP_HOME"

[[agents]]
name = "no-account"
command = "fixture"
sandbox = "none"
`
	if err := os.WriteFile(filepath.Join(root, "acp_agents.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if Supports("acp:no-account") {
		t.Fatal("a profile without a home declaration must not advertise accounts")
	}
	p, err := Add("acp:fixture", "work")
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := List("acp:fixture")
	if err != nil || len(accounts) != 2 || accounts[0].Home != os.Getenv("FIXTURE_ACP_HOME") || accounts[1].Home != p.Home {
		t.Fatalf("wrong ACP account roots: %+v, %v", accounts, err)
	}
	env, err := ApplyEnv([]string{"FIXTURE_ACP_HOME=ambient"}, "acp:fixture", p.RuntimeHome("acp:fixture"))
	if err != nil || len(env) != 1 || env[0] != "FIXTURE_ACP_HOME="+p.Home {
		t.Fatalf("named account home was not bound: %v, %v", env, err)
	}
}

func TestProfilesAreProviderScopedAndEnvironmentIsolated(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("CODEX_HOME", filepath.Join(root, "inherited-codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "inherited-claude"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "inherited-gemini"))
	for _, agent := range []string{"codex", "claude", "gemini"} {
		p, err := Add(agent, "work")
		if err != nil {
			t.Fatalf("Add(%s): %v", agent, err)
		}
		if !p.Managed || !filepath.IsAbs(p.Home) {
			t.Fatalf("bad %s profile: %+v", agent, p)
		}
		resolved, err := Resolve(agent, "WORK")
		if err != nil || resolved.Home != p.Home {
			t.Fatalf("Resolve(%s): %+v %v", agent, resolved, err)
		}
		env, err := ApplyEnv([]string{"PATH=/bin", "CODEX_HOME=old", "CLAUDE_CONFIG_DIR=old", "GEMINI_CLI_HOME=old"}, agent, p.Home)
		if err != nil {
			t.Fatal(err)
		}
		provider, _ := ProviderFor(agent)
		found := false
		for _, value := range env {
			if value == provider.Environment+"="+p.Home {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s root missing from %v", agent, env)
		}
	}
	// Antigravity is now a named-profile provider (HOME replacement); an
	// unknown agent still fails closed.
	if p, err := ProviderFor("antigravity"); err != nil || p.Environment != "HOME" {
		t.Fatalf("Antigravity must resolve to a HOME-replacement provider: %+v %v", p, err)
	}
	if _, err := ProviderFor("no-such-agent"); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("unknown agent must fail closed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "codex-accounts", "work", "config.toml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "agent-accounts", "gemini", "work", ".gemini")); err != nil {
		t.Fatal(err)
	}
}

func TestRemovePreservesProfileDirectory(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	p, err := Add("claude", "personal")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(p.Home, "credential-owned-by-vendor")
	if err := os.WriteFile(marker, []byte("opaque"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Remove("claude", "personal"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("credential directory was removed: %v", err)
	}
}

func TestRuntimeHomeLeavesNativeDefaultEnvironmentUnset(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	defaultProfile, err := Resolve("claude", DefaultName)
	if err != nil {
		t.Fatal(err)
	}
	if got := defaultProfile.RuntimeHome("claude"); got != "" {
		t.Fatalf("default runtime home = %q, want inherited environment", got)
	}

	named, err := Add("claude", "second")
	if err != nil {
		t.Fatal(err)
	}
	if got := named.RuntimeHome("claude"); got != named.Home {
		t.Fatalf("named runtime home = %q, want %q", got, named.Home)
	}
}

func TestRuntimeHomePreservesExplicitDefaultOverride(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "claude-root")
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	profile, err := Resolve("claude", DefaultName)
	if err != nil {
		t.Fatal(err)
	}
	if got := profile.RuntimeHome("claude"); got != root {
		t.Fatalf("runtime home = %q, want explicit inherited root %q", got, root)
	}
}

func TestStorageProfilesIgnoreSelectedRuntimeHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("CODEX_HOME", "")
	named, err := Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", named.Home)

	profiles, err := StorageProfiles("codex")
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 2 {
		t.Fatalf("StorageProfiles = %+v, want default and work", profiles)
	}
	if profiles[0].Name != DefaultName || profiles[0].Home != filepath.Join(root, ".codex") {
		t.Fatalf("physical default = %+v, want %s", profiles[0], filepath.Join(root, ".codex"))
	}
	if profiles[1].Name != "work" || profiles[1].Home != named.Home {
		t.Fatalf("named profile = %+v, want work at %s", profiles[1], named.Home)
	}
}

func TestProfileDataUseBindingAndExpiry(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	if _, err := Add("codex", "work"); err != nil {
		t.Fatal(err)
	}
	updated, err := SetDataUse("codex", "work", "consumer", "no_training", 30*24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	posture := EffectiveDataUse("codex", updated, now.Add(time.Hour))
	if posture.Status != privacydata.StatusAttestedNoTraining || posture.Reason != "current_account_attestation" {
		t.Fatalf("current posture = %#v, want attested_no_training", posture)
	}
	if posture.AttestedAt == "" || posture.ValidUntil == "" {
		t.Fatalf("attestation evidence missing from posture: %#v", posture)
	}

	resolved, err := Resolve("codex", "work")
	if err != nil || resolved.DataUse.ProductFamily != "consumer" {
		t.Fatalf("persisted profile = %#v, %v", resolved, err)
	}
	expired := EffectiveDataUse("codex", resolved, now.Add(31*24*time.Hour))
	if expired.Status != privacydata.StatusUnknown || expired.Reason != "account_attestation_expired" {
		t.Fatalf("expired posture = %#v, want fail-closed unknown", expired)
	}
}

func TestDefaultProfileDataUseAndProviderBaselines(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	updated, err := SetDataUse("gemini", DefaultName, "paid_api", "unknown", 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := EffectiveDataUse("gemini", updated, now); got.Status != privacydata.StatusVerifiedNoTraining {
		t.Fatalf("paid Gemini posture = %#v, want verified provider fact", got)
	}
	resolved, err := Resolve("gemini", DefaultName)
	if err != nil || resolved.DataUse.ProductFamily != "paid_api" {
		t.Fatalf("persisted default = %#v, %v", resolved, err)
	}

	if _, err := SetDataUse("gemini", DefaultName, "unpaid_api", "no_training", 30*24*time.Hour, now); err == nil || !strings.Contains(err.Error(), "cannot override") {
		t.Fatalf("unpaid override error = %v, want provider-policy refusal", err)
	}
}

func TestExistingProfileDefaultsToUnknownWithoutRegistryRewrite(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	profile, err := Add("claude", "legacy")
	if err != nil {
		t.Fatal(err)
	}
	posture := EffectiveDataUse("claude", profile, now)
	if posture.Status != privacydata.StatusUnknown || posture.Reason != "account_attestation_missing" {
		t.Fatalf("legacy posture = %#v, want unknown missing attestation", posture)
	}
}
