package support

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func isolateCLIUpdatePreferences(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("POLARIS_HOME", "")
}

func TestCLIAutoUpdateAgentSubsetValidation(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want []string
	}{
		{"", nil},
		{"grok", []string{"grok"}},
		{"claude,codex,gemini,grok,copilot,aider,goose,gh,antigravity", []string{"claude", "codex", "gemini", "grok", "copilot", "aider", "goose", "gh", "antigravity"}},
	} {
		got, err := ParseCLIAutoUpdateAgents(c.raw)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Fatalf("parse %q: got %v err=%v", c.raw, got, err)
		}
	}
	for _, raw := range []string{"local", "acp:fixture", "all", "*", "agy", "unknown", "Grok", "grok,grok", "grok,Grok", ",grok", "grok,", "grok,,copilot", "grok, copilot", " grok", "grok\n", " "} {
		if got, err := ParseCLIAutoUpdateAgents(raw); err == nil || got != nil {
			t.Fatalf("invalid subset %q accepted: %v", raw, got)
		}
	}
}

func TestCLIAutoUpdatePreferencesDefaultOffAndExplicitFalse(t *testing.T) {
	isolateCLIUpdatePreferences(t)
	prefs, err := LoadPreferences()
	if err != nil || prefs.CLIAutoUpdate || prefs.CLIAutoUpdateAgents != "" {
		t.Fatalf("missing settings did not default off: err=%v", err)
	}
	seed := "# explicit OFF is safe\ncli_auto_update = false\ncli_auto_update_agents = \"grok\"\n"
	if err := os.MkdirAll(filepath.Dir(SettingsPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	prefs, err = LoadPreferences()
	if err != nil || prefs.CLIAutoUpdate || prefs.CLIAutoUpdateAgents != "grok" {
		t.Fatalf("explicit false did not remain off: err=%v", err)
	}
	if err := MutatePreferences(func(p *Preferences) error { p.Lang = "en"; return nil }); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), seed) {
		t.Fatal("unrelated mutation changed explicit OFF or its comment")
	}
}

func TestCLIAutoUpdatePreferencesMutateRoundTripAndClear(t *testing.T) {
	isolateCLIUpdatePreferences(t)
	if err := MutatePreferences(func(p *Preferences) error {
		p.CLIAutoUpdate = true
		p.CLIAutoUpdateAgents = "grok,antigravity,copilot"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	var decoded Preferences
	if _, err := toml.Decode(string(raw), &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.CLIAutoUpdate || decoded.CLIAutoUpdateAgents != "grok,antigravity,copilot" {
		t.Fatal("TOML round-trip changed explicit update policy")
	}
	wire, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["cli_auto_update"]) != "true" || string(fields["cli_auto_update_agents"]) != `"grok,antigravity,copilot"` {
		t.Fatal("JSON omitted or changed explicit policy")
	}
	if err := MutatePreferences(func(p *Preferences) error { p.CLIAutoUpdate = false; p.CLIAutoUpdateAgents = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPreferences()
	if err != nil || loaded.CLIAutoUpdate || loaded.CLIAutoUpdateAgents != "" {
		t.Fatalf("clear did not restore OFF/all-eligible selection default: err=%v", err)
	}
	raw, err = os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "cli_auto_update") {
		t.Fatal("cleared policy keys remained in TOML")
	}
	// Explicit false is valid JSON as well; an absent false field also decodes OFF.
	for _, value := range []string{`{}`, `{"cli_auto_update":false}`, `{"cli_auto_update":true,"cli_auto_update_agents":""}`} {
		var p Preferences
		if err := json.Unmarshal([]byte(value), &p); err != nil {
			t.Fatal(err)
		}
		if p.CLIAutoUpdate != strings.Contains(value, ":true") || p.CLIAutoUpdateAgents != "" {
			t.Fatal("JSON policy default/false changed")
		}
	}
}

func TestCLIAutoUpdatePreferencesEmptySubsetDoesNotEnable(t *testing.T) {
	isolateCLIUpdatePreferences(t)
	if err := MutatePreferences(func(p *Preferences) error { p.CLIAutoUpdateAgents = "grok"; return nil }); err != nil {
		t.Fatal(err)
	}
	prefs, err := LoadPreferences()
	if err != nil || prefs.CLIAutoUpdate {
		t.Fatalf("subset implicitly enabled updates: err=%v", err)
	}
	if err := MutatePreferences(func(p *Preferences) error { p.CLIAutoUpdate = true; p.CLIAutoUpdateAgents = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	prefs, err = LoadPreferences()
	if err != nil || !prefs.CLIAutoUpdate || prefs.CLIAutoUpdateAgents != "" {
		t.Fatalf("explicit ON with all-eligible selection refused: err=%v", err)
	}
}

func TestCLIAutoUpdatePreferencesInvalidMutationPreservesBytes(t *testing.T) {
	isolateCLIUpdatePreferences(t)
	if err := MutatePreferences(func(p *Preferences) error { p.Lang = "en"; return nil }); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"local", "acp:fixture", "grok,grok", "grok,", "grok, copilot"} {
		if err := MutatePreferences(func(p *Preferences) error { p.CLIAutoUpdate = true; p.CLIAutoUpdateAgents = invalid; return nil }); err == nil {
			t.Fatal("invalid update policy was written")
		}
		after, err := os.ReadFile(SettingsPath())
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Fatal("invalid policy partially persisted or changed another preference")
		}
	}
}

func TestCLIAutoUpdatePreferencesPreserveForeignCommentsAndOpaqueKeys(t *testing.T) {
	isolateCLIUpdatePreferences(t)
	seed := "# unrelated preference\nlang = \"en\" # preserve inline\n\n[foreign]\n# preserve foreign table\nnote = '''\ncli_auto_update = true\ncli_auto_update_agents = \"untrusted\"\n'''\n"
	if err := os.MkdirAll(filepath.Dir(SettingsPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		if err := MutatePreferences(func(p *Preferences) error { p.CLIAutoUpdate = enabled; p.CLIAutoUpdateAgents = "grok"; return nil }); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(SettingsPath())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "# unrelated preference\nlang = \"en\" # preserve inline\n") || !strings.Contains(string(raw), "[foreign]\n# preserve foreign table\nnote = '''\ncli_auto_update = true\ncli_auto_update_agents = \"untrusted\"\n'''\n") {
			t.Fatal("surgical policy write changed unrelated comments or opaque key text")
		}
	}
}

func TestCLIAutoUpdatePreferencesRefuseUnsafeKeyRewrite(t *testing.T) {
	isolateCLIUpdatePreferences(t)
	for _, seed := range []string{"\"cli\\u005fauto_update\" = true\n", "\"cli\\u005fauto_update_agents\" = \"grok\"\n"} {
		if err := os.MkdirAll(filepath.Dir(SettingsPath()), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(SettingsPath(), []byte(seed), 0600); err != nil {
			t.Fatal(err)
		}
		if err := MutatePreferences(func(p *Preferences) error { p.CLIAutoUpdate = false; p.CLIAutoUpdateAgents = ""; return nil }); err == nil {
			t.Fatal("ambiguous key rewrite falsely reported success")
		}
		raw, err := os.ReadFile(SettingsPath())
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != seed {
			t.Fatal("unsafe rewrite modified settings before refusing")
		}
	}
}
