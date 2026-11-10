package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudeModelAliasTargetsJSON(t *testing.T) {
	for _, tc := range []struct {
		name, models, targets, id, label, gateway string
	}{
		{"explicit-overflow-target", `[{"id":"old","name":"Old","short_name":"Fable","section":"main"},{"id":"exact","name":"Exact","short_name":"Fable","section":"overflow"}]`, `{"fable":{"default":"exact"}}`, "exact", "Exact", ""},
		{"legacy-main-precedence", `[{"id":"old","name":"Old","short_name":"Fable","section":"overflow"},{"id":"current","name":"Current","short_name":"Fable","section":"main"}]`, `{}`, "current", "Current", ""},
		{"overflow-only-not-guessed", `[{"id":"old","name":"Old","short_name":"Fable","section":"overflow"}]`, `{}`, "", "", ""},
		{"unlisted-explicit-id", `[{"id":"row","name":"Row","short_name":"Fable","section":"main"}]`, `{"fable":{"default":"unlisted"}}`, "unlisted", "", ""},
		{"provider-override-not-default", `[{"id":"direct","name":"Direct","short_name":"Fable","section":"main"},{"id":"gateway","name":"Gateway","short_name":"Fable","section":"overflow"}]`, `{"fable":{"default":"direct","per_provider":{"gateway":"gateway"}}}`, "direct", "Direct", "gateway"},
		{"exact-id-name-main-precedence", `[{"id":"same","name":"Retired label","short_name":"Fable","section":"overflow"},{"id":"same","name":"Current label","short_name":"Fable","section":"main"}]`, `{"fable":{"default":"same"}}`, "same", "Current label", ""},
		{"provider-only-no-default", `[{"id":"row","name":"Row","short_name":"Fable","section":"main"}]`, `{"fable":{"per_provider":{"gateway":"gateway"}}}`, "", "", "gateway"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			config := filepath.Join(home, "claude")
			dir := filepath.Join(config, "cache", "model-catalog")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for key, value := range map[string]string{"HOME": home, "CLAUDE_CONFIG_DIR": config, "COMMANDEM_HOME": filepath.Join(home, "state"), "COMMANDEM_SUPPORT_DIR": filepath.Join(home, "state"), "COMMANDEM_NO_DOTENV": "1"} {
				t.Setenv(key, value)
			}
			body := `{"fetchedAt":1,"catalog":{"surface":"cc","config":{"models":` + tc.models + `,"provider_alias_targets":` + tc.targets + `}}}`
			if err := os.WriteFile(filepath.Join(dir, "fixture-cc.json"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			code, output := execVerb(t, "model", "--agent", "claude", "--json")
			var got struct {
				Agent        string            `json:"agent"`
				Catalog      []json.RawMessage `json:"catalog"`
				AliasTargets map[string]struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"alias_targets"`
				ProviderTargets map[string]struct {
					Default     string            `json:"default"`
					PerProvider map[string]string `json:"per_provider"`
				} `json:"provider_alias_targets"`
			}
			if code != 0 || json.Unmarshal([]byte(output), &got) != nil || got.Agent != "claude" || len(got.Catalog) == 0 {
				t.Fatalf("INSTRUMENT_INVALID: synthetic cache not delivered: code=%d output=%s", code, output)
			}
			entry, present := got.AliasTargets["fable"]
			if present != (tc.id != "") || entry.ID != tc.id || entry.Name != tc.label {
				t.Errorf("CLAUDE_ALIAS_TARGET_WRONG: got=%+v present=%v want id=%q name=%q", entry, present, tc.id, tc.label)
			}
			if tc.gateway != "" && got.ProviderTargets["fable"].PerProvider["gateway"] != tc.gateway {
				t.Error("CLAUDE_PROVIDER_OVERRIDE_LOST")
			}
		})
	}
}
