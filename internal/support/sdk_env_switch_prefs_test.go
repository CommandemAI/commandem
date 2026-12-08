package support

import (
	"os"
	"testing"
)

// The three registry switches were env-only and so lost on app relaunch. A
// saved setting must reach the environment when the env var is unset, and an
// explicit env var must still win for one run.
func TestSavedRegistrySwitchesSeedEnvWhenUnset(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	cases := []struct{ env, val string }{
		{"COMMANDEM_RECIPE_REGISTRY", "https://registry.example.test"},
		{"COMMANDEM_MCP_REGISTRY_URL", "https://mcp.example.test"},
		{"COMMANDEM_GITHUB_CLIENT_ID", "Iv1.abc123"},
	}
	for _, c := range cases {
		t.Setenv(c.env, "")
		os.Unsetenv(c.env)
	}
	p := Preferences{RecipeRegistry: cases[0].val, MCPRegistryURL: cases[1].val, GitHubClientID: cases[2].val}
	if err := SavePreferences(p); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := LoadPreferences()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got.ApplyEnv()
	for _, c := range cases {
		if v := os.Getenv(c.env); v != c.val {
			t.Errorf("%s = %q after ApplyEnv with the saved setting; want %q", c.env, v, c.val)
		}
		os.Unsetenv(c.env)
	}
	// Env wins for one run.
	t.Setenv("COMMANDEM_RECIPE_REGISTRY", "https://override.example.test")
	got.ApplyEnv()
	if v := os.Getenv("COMMANDEM_RECIPE_REGISTRY"); v != "https://override.example.test" {
		t.Errorf("explicit env was overridden by the saved setting: %q", v)
	}
}

func TestRegistrySwitchValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	for _, bad := range []string{"not a url", "ftp://x.test", "https://user:pw@x.test", "https://", "https://x.test?value=fixture", "https://x.test/#fixture"} {
		if err := SavePreferences(Preferences{RecipeRegistry: bad}); err == nil {
			t.Errorf("recipe_registry %q accepted", bad)
		}
	}
}
