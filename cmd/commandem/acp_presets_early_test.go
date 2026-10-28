package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestACPPresetExecuteBypassesStartup(t *testing.T) {
	home := t.TempDir()
	state := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "")
	t.Setenv("POLARIS_NO_DOTENV", "")
	t.Setenv("COMMANDEM_LANG", "en")
	t.Chdir(home)
	const canary = "COMMANDEM_ACP_PRESET_STARTUP_CANARY"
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
	code, _ := explainExecute(t, "acp", "ls", "--presets", "--json")
	if _, loaded := os.LookupEnv(canary); loaded {
		t.Fatal("ACP_PRESET_STARTUP_LOADED: passive listing reached ordinary dotenv startup")
	}
	if code != 0 {
		t.Fatal("ACP_PRESET_CATALOG_REQUIRED: passive execute failed", code)
	}
	if _, err := os.Stat(filepath.Join(state, "settings.toml")); !os.IsNotExist(err) {
		t.Fatal("ACP_PRESET_STARTUP_MIGRATED: passive listing migrated preferences")
	}
	code, _ = explainExecute(t, "prefs", "--json")
	if code != 0 || os.Getenv(canary) != "synthetic-loaded" {
		t.Fatal("ordinary startup control did not load synthetic dotenv")
	}
	if _, err := os.Stat(filepath.Join(state, "settings.toml")); err != nil {
		t.Fatal("ordinary startup control did not migrate preferences", err)
	}
}

func TestACPPresetSelectorOwnsOnlyActualFlags(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"acp"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.InitDefaultHelpFlag()
	for _, tc := range []struct {
		args     []string
		selected bool
	}{
		{[]string{"acp", "ls", "--presets", "--json"}, true},
		{[]string{"--presets", "acp", "ls", "--json"}, true},
		{[]string{"acp", "ls", "--presets=false"}, true},
		{[]string{"acp", "ls", "--presets=invalid"}, true},
		{[]string{"acp", "ls", "--presets", "--unknown"}, true},
		{[]string{"acp", "add", "owned", "--arg", "--presets"}, false},
		{[]string{"acp", "add", "owned", "--arg=--presets"}, false},
		{[]string{"acp", "add", "owned", "--label", "--presets"}, false},
		{[]string{"acp", "ls", "--", "--presets"}, false},
		{[]string{"status", "--presets"}, false},
	} {
		verb, count := acpPresetsSelectorTokens(tc.args, cmd.Flags())
		if got := verb == "acp" && count > 0; got != tc.selected {
			t.Errorf("args=%v selected=%v", tc.args, got)
		}
	}
}
