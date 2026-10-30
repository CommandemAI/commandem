package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/support"
)

func privateCLIPreferenceFixture(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
}

func requireCLIPreferenceCommand(t *testing.T, args ...string) string {
	t.Helper()
	code, output := execVerb(t, append([]string{"prefs"}, args...)...)
	if code != 0 {
		t.Fatalf("private prefs command failed: code=%d output=%s", code, output)
	}
	return output
}

func readCLIPreferenceFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(support.SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCLIPrefsCanonicalRoundTripAndClear(t *testing.T) {
	privateCLIPreferenceFixture(t)
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, "cli_auto_update")); got != "false" {
		t.Fatalf("missing preference not default OFF: %q", got)
	}
	requireCLIPreferenceCommand(t, "--set", "cli_auto_update_agents", "codex,grok")
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, "cli_auto_update")); got != "false" {
		t.Fatal("target selection silently enabled updates")
	}
	requireCLIPreferenceCommand(t, "--set", "cli_auto_update", "true")
	for key, expected := range map[string]string{"cli_auto_update": "true", "cli_auto_update_agents": "codex,grok"} {
		if got := strings.TrimSpace(requireCLIPreferenceCommand(t, key)); got != expected {
			t.Fatalf("canonical %s getter=%q want=%q", key, got, expected)
		}
	}
	var fields map[string]any
	if err := toml.Unmarshal(readCLIPreferenceFixture(t), &fields); err != nil {
		t.Fatal(err)
	}
	if fields["cli_auto_update"] != true || fields["cli_auto_update_agents"] != "codex,grok" {
		t.Fatal("CLI did not persist typed canonical keys")
	}
	requireCLIPreferenceCommand(t, "cli_auto_update", "--clear")
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, "cli_auto_update")); got != "false" {
		t.Fatalf("clear did not restore default OFF: %q", got)
	}
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, "cli_auto_update_agents")); got != "codex,grok" {
		t.Fatal("clearing switch changed independent target selection")
	}
	requireCLIPreferenceCommand(t, "cli_auto_update_agents", "--clear")
	loaded, err := support.LoadPreferences()
	if err != nil || loaded.CLIAutoUpdate || loaded.CLIAutoUpdateAgents != "" {
		t.Fatalf("canonical clear did not restore OFF/default selection: %v", err)
	}
	fields = nil
	if err := toml.Unmarshal(readCLIPreferenceFixture(t), &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["cli_auto_update"]; exists {
		t.Fatal("cleared switch remained explicitly persisted")
	}
	if _, exists := fields["cli_auto_update_agents"]; exists {
		t.Fatal("cleared target selection remained explicitly persisted")
	}
}

func TestCLIPrefsInvalidValuesPreserveSettings(t *testing.T) {
	privateCLIPreferenceFixture(t)
	requireCLIPreferenceCommand(t, "cli_auto_update_agents", "codex,grok")
	requireCLIPreferenceCommand(t, "cli_auto_update", "true")
	before := readCLIPreferenceFixture(t)
	for _, invalid := range []struct{ key, value string }{
		{"cli_auto_update_agents", "codex,codex"},
		{"cli_auto_update_agents", "codex,"},
		{"cli_auto_update_agents", "codex, grok"},
		{"cli_auto_update_agents", "Codex"},
		{"cli_auto_update_agents", "local"},
		{"cli_auto_update_agents", "acp:fixture"},
		{"cli_auto_update", "TRUE"},
		{"cli_auto_update", "1"},
	} {
		if code, _ := execVerb(t, "prefs", "--set", invalid.key, invalid.value); code == 0 {
			t.Errorf("invalid preference accepted: %s=%q", invalid.key, invalid.value)
		}
		if !bytes.Equal(before, readCLIPreferenceFixture(t)) {
			t.Fatalf("invalid %s changed saved settings", invalid.key)
		}
	}
}

// Unlike the helper above, explainExecute reaches execute's real startup
// self/plugin gates. All state is private; no CLI health/update verb is used.
func TestCLIPrefsArmingRefusedForUnattendedAndPlugin(t *testing.T) {
	for _, caller := range []string{"unattended", "plugin"} {
		for _, key := range []string{"cli_auto_update", "cli_auto_update_agents"} {
			t.Run(caller+"/"+key, func(t *testing.T) {
				privateCLIPreferenceFixture(t)
				requireCLIPreferenceCommand(t, "cli_auto_update", "false")
				requireCLIPreferenceCommand(t, "cli_auto_update_agents", "codex")
				before := readCLIPreferenceFixture(t)
				value := "true"
				if key == "cli_auto_update_agents" {
					value = "codex,grok"
				}
				args := []string{"prefs", "--set", key, value}
				if caller == "unattended" {
					t.Setenv("COMMANDEM_AGENT_RUN", "1")
					if refused, code := agentSelfGate(args); !refused || code != 1 {
						t.Error("UNATTENDED_PREF_ARMING_GATE_MISSING")
					}
				} else {
					t.Setenv("COMMANDEM_PLUGIN", "1")
					if refused, code := pluginFleetGate(args); !refused || code != 1 {
						t.Error("PLUGIN_PREF_ARMING_GATE_MISSING")
					}
				}
				if code, _ := explainExecute(t, args...); code != 1 {
					t.Errorf("AUTOMATIC_CALLER_PREF_ARMING_REACHED_HANDLER: code=%d", code)
				}
				if !bytes.Equal(before, readCLIPreferenceFixture(t)) {
					t.Error("AUTOMATIC_CALLER_PREF_ARMING_CHANGED_SETTINGS")
				}
			})
		}
	}
}
