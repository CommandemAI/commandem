package agentaccount

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	if _, err := ProviderFor("antigravity"); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("Antigravity must fail closed without a documented profile root: %v", err)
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
