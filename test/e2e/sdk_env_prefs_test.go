//go:build darwin || linux

package e2e

import (
	"strings"
	"testing"
)

func TestSDKRegistryPrefsPersistAndRejectAgentWrites(t *testing.T) {
	c := newCLI(t)
	for _, tc := range []struct{ key, value string }{
		{"recipe_registry", "https://registry.example.test"},
		{"mcp_registry_url", "https://mcp.example.test"},
		{"github_client_id", "sdk-fixture-client"},
		{"roadmap_store", "/tmp/commandem-store-fixture"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			if _, errs, code := c.run("prefs", tc.key, tc.value); code != 0 {
				t.Fatalf("set: exit %d: %s", code, errs)
			}
			for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1", "COMMANDEM_CHAT_ADDRESS=lane-x", "COMMANDEM_CHAT_ROLE=worker"} {
				if _, errs, code := c.runEnv([]string{marker}, "prefs", tc.key, "https://changed.example.test"); code == 0 || !strings.Contains(errs, "refused") {
					t.Fatalf("restricted write: exit %d: %s", code, errs)
				}
			}
			out, errs, code := c.run("prefs", tc.key)
			if code != 0 || !strings.Contains(out, tc.value) {
				t.Fatalf("read after restart: exit %d: %q %q", code, out, errs)
			}
		})
	}
}

func TestSDKPluginFailureLimitPersistsAndEnvOverrides(t *testing.T) {
	c := newCLI(t)
	if _, errs, code := c.run("prefs", "plugin_max_failures", "2"); code != 0 {
		t.Fatalf("save plugin limit: exit %d: %s", code, errs)
	}
	if _, errs, code := c.runEnv([]string{"COMMANDEM_PLUGIN=1"}, "prefs", "plugin_max_failures", "5"); code == 0 || !strings.Contains(errs, "refused") {
		t.Fatalf("plugin changed the saved limit: exit %d: %s", code, errs)
	}
	dropPlugin(t, c, "limitprobe", "exit 7\n")
	if _, _, code := c.run("limitprobe"); code != 7 {
		t.Fatalf("first failed invocation exited %d", code)
	}
	if _, _, code := c.runEnv([]string{"COMMANDEM_PLUGIN_MAX_FAILURES=3"}, "limitprobe"); code != 7 {
		t.Fatalf("overridden invocation exited %d", code)
	}
	if out, _, _ := c.run("plugins", "ls", "--json"); strings.Contains(out, `"disabled"`) {
		t.Fatalf("environment override did not keep the plugin enabled: %s", out)
	}
	if _, _, code := c.run("limitprobe"); code != 7 {
		t.Fatalf("saved-limit invocation exited %d", code)
	}
	if out, _, _ := c.run("plugins", "ls", "--json"); !strings.Contains(out, "3 consecutive failures") {
		t.Fatalf("saved limit did not apply after the override: %s", out)
	}
}
