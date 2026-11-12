package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Inspect the existing command before execution: the missing selector baseline
// must never fall through to clis' live health/canary workflow.
func TestClisCatalogDeclarationSelector(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"clis"})
	if err != nil || cmd.Flags().Lookup("catalog") == nil {
		t.Fatal("catalog declaration selector missing")
	}
	var out, diagnostics bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	root.SetArgs([]string{"clis", "--catalog", "--json"})
	if err := root.Execute(); err != nil || diagnostics.Len() != 0 {
		t.Fatal("catalog declaration did not reach passive dispatch", err)
	}
	var wire struct {
		SchemaVersion int `json:"schema_version"`
		Catalog       []struct {
			ID     string `json:"id"`
			Models struct {
				DiscoverCmd []string `json:"discover_cmd"`
			} `json:"models"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(out.Bytes(), &wire); err != nil || wire.SchemaVersion != 1 || len(wire.Catalog) == 0 {
		t.Fatal("catalog declaration envelope missing", err)
	}
	for _, agent := range wire.Catalog {
		if agent.ID == "antigravity" {
			if !reflect.DeepEqual(agent.Models.DiscoverCmd, []string{"model", "--agent", "antigravity", "--json"}) {
				t.Fatal("Antigravity discovery declaration changed")
			}
			return
		}
	}
	t.Fatal("Antigravity declaration missing")
}

func TestClisCatalogRequested(t *testing.T) {
	for _, test := range []struct {
		args []string
		want bool
	}{
		{[]string{"clis", "--catalog", "--json"}, true},
		{[]string{"--catalog", "clis", "--json"}, true},
		{[]string{"clis", "--catalog=false"}, true},
		{[]string{"--catalog"}, true},
		{[]string{"clis", "--json"}, false},
		{[]string{"status", "--catalog"}, false},
		{[]string{"clis", "--", "--catalog"}, false},
		{[]string{"clis", "--catalog-extra"}, false},
		{[]string{"clis", "--interval", "--catalog"}, false},
		{[]string{"clis", "--inspect-capabilities", "--catalog"}, false},
		{[]string{"clis", "--capability-request", "--catalog"}, false},
	} {
		if got := clisCatalogRequested(test.args); got != test.want {
			t.Errorf("%v: got %v", test.args, got)
		}
	}
}

func TestClisCatalogExecuteBypassesStartup(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "")
	t.Setenv("POLARIS_NO_DOTENV", "")
	t.Setenv("COMMANDEM_LANG", "en")
	t.Chdir(home)
	const canary = "COMMANDEM_CATALOG_STARTUP_CANARY"
	t.Setenv(canary, "")
	if err := os.Unsetenv(canary); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, ".env"), []byte(canary+"=synthetic-loaded\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "preferences.json"), []byte(`{"default_mode":"acceptEdits"}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, _ := explainExecute(t, "clis", "--catalog", "--json")
	if code != 0 {
		t.Fatal("catalog execute failed", code)
	}
	if _, loaded := os.LookupEnv(canary); loaded {
		t.Fatal("catalog loaded dotenv")
	}
	if _, err := os.Stat(filepath.Join(state, "settings.toml")); !os.IsNotExist(err) {
		t.Fatal("catalog migrated preferences")
	}
	// Healthy opposite proves the fixture can detect the startup being bypassed.
	code, _ = explainExecute(t, "prefs", "--json")
	if code != 0 || os.Getenv(canary) != "synthetic-loaded" {
		t.Fatal("ordinary startup control did not load synthetic dotenv")
	}
	if _, err := os.Stat(filepath.Join(state, "settings.toml")); err != nil {
		t.Fatal("ordinary startup control did not migrate preferences", err)
	}
}

// The catalog exposes the additive display fields the pickers render:
// "Gemini CLI" as the agent label and a non-empty summary for every agent,
// with routing ids untouched.
func TestClisCatalogCarriesLabelAndSummary(t *testing.T) {
	root := newRootCmd()
	var out, diagnostics bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&diagnostics)
	root.SetArgs([]string{"clis", "--catalog", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Catalog []struct {
			ID      string `json:"id"`
			Label   string `json:"label"`
			Summary string `json:"summary"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(out.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, agent := range wire.Catalog {
		if agent.Summary == "" {
			t.Errorf("%s: empty summary", agent.ID)
		}
		labels[agent.ID] = agent.Label
	}
	if labels["gemini"] != "Gemini CLI" || labels["antigravity"] != "Antigravity" {
		t.Fatalf("labels = %v", labels)
	}
}
