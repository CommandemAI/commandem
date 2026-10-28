package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// This is the actual main-entry contract, not another handler/table test.
// The same private legacy preferences must remain unmigrated for the passive
// preset route and then migrate under the ordinary prefs command. Corrupt ACP
// profiles prove a static declaration does not depend on the saved registry.
func TestACPPresetsRealBinaryStartupIsolation(t *testing.T) {
	c := newCLI(t)
	support := filepath.Join(c.home, "support")
	if err := os.MkdirAll(support, 0o700); err != nil {
		t.Fatal("fixture: cannot create private support root")
	}
	legacyPath := filepath.Join(support, "preferences.json")
	registryPath := filepath.Join(support, "acp_agents.toml")
	settingsPath := filepath.Join(support, "settings.toml")
	const legacy = `{"default_mode":"plan"}`
	const corruptRegistry = "not valid toml {{{"
	if err := os.WriteFile(legacyPath, []byte(legacy), 0o600); err != nil {
		t.Fatal("fixture: cannot seed synthetic legacy preferences")
	}
	if err := os.WriteFile(registryPath, []byte(corruptRegistry), 0o600); err != nil {
		t.Fatal("fixture: cannot seed synthetic corrupt ACP registry")
	}
	env := []string{"COMMANDEM_HOME=" + support, "POLARIS_HOME=", "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
	requireUnmigrated := func() {
		t.Helper()
		if _, err := os.Stat(settingsPath); !os.IsNotExist(err) {
			t.Fatal("ACP_PRESETS_STARTUP_MIGRATED: metadata/refusal reached ordinary preference migration")
		}
		if raw, err := os.ReadFile(legacyPath); err != nil || string(raw) != legacy {
			t.Fatal("ACP_PRESETS_CHANGED_LEGACY_PREFERENCES")
		}
		if raw, err := os.ReadFile(registryPath); err != nil || string(raw) != corruptRegistry {
			t.Fatal("ACP_PRESETS_CHANGED_CORRUPT_PROFILE_REGISTRY")
		}
	}

	out, diagnostics, code := c.runEnv(env, "acp", "ls", "--presets", "--json")
	if code != 0 || diagnostics != "" {
		t.Fatalf("ACP_PRESETS_BINARY_METADATA_REQUIRED: exit=%d diagnostic_bytes=%d", code, len(diagnostics))
	}
	var metadata struct {
		SchemaVersion int `json:"schema_version"`
		Presets       []struct {
			ID string `json:"id"`
		} `json:"presets"`
	}
	if err := json.Unmarshal([]byte(out), &metadata); err != nil || metadata.SchemaVersion != 1 || len(metadata.Presets) != 3 {
		t.Fatal("ACP_PRESETS_BINARY_VERSIONED_DECLARATIONS_REQUIRED")
	}
	want := map[string]bool{"cursor": false, "copilot": false, "opencode": false}
	for _, row := range metadata.Presets {
		seen, known := want[row.ID]
		if !known || seen {
			t.Fatal("ACP_PRESETS_BINARY_DECLARATION_IDENTITIES_CHANGED")
		}
		want[row.ID] = true
	}
	requireUnmigrated()

	// A selected but invalid metadata request must refuse before startup too.
	// It must not turn an admission error into partial/diagnostic JSON stdout.
	out, diagnostics, code = c.runEnv(env, "acp", "ls", "--presets=false", "--json")
	if code == 0 || out != "" || diagnostics == "" {
		t.Fatalf("ACP_PRESETS_BINARY_REFUSAL_DIRTY: exit=%d stdout_bytes=%d diagnostic_bytes=%d", code, len(out), len(diagnostics))
	}
	requireUnmigrated()

	// Healthy opposite: this exact seed is valid and ordinary main-entry startup
	// really does migrate it. The passive check cannot pass on a broken fixture
	// where migration is unavailable to every command.
	out, diagnostics, code = c.runEnv(env, "prefs", "--json")
	var ordinary struct {
		Path     string `json:"path"`
		Settings struct {
			DefaultMode string `json:"default_mode"`
		} `json:"settings"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &ordinary) != nil ||
		ordinary.Path != settingsPath || ordinary.Settings.DefaultMode != "plan" {
		t.Fatalf("ACP_PRESETS_BINARY_MIGRATION_OPPOSITE_INVALID: exit=%d diagnostic_bytes=%d", code, len(diagnostics))
	}
	if raw, err := os.ReadFile(settingsPath); err != nil || len(raw) == 0 {
		t.Fatal("ACP_PRESETS_BINARY_MIGRATION_OPPOSITE_DID_NOT_WRITE_SETTINGS")
	}
	if raw, err := os.ReadFile(registryPath); err != nil || string(raw) != corruptRegistry {
		t.Fatal("ordinary prefs control unexpectedly changed unrelated ACP registry")
	}
}
