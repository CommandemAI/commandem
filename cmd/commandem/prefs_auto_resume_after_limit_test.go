package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestAutoResumeAfterLimitCobraFalseTrueAndClear(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("POLARIS_HOME", "")
	if code, out := execVerb(t, "prefs", "auto_resume_after_limit"); code != 0 || out != "true\n" {
		t.Fatalf("missing preference must resolve on: exit=%d output=%q", code, out)
	}
	for _, value := range []string{"false", "true", "false"} {
		if code, out := execVerb(t, "prefs", "auto_resume_after_limit", value); code != 0 {
			t.Fatalf("set refused: exit=%d output=%q", code, out)
		}
		if code, out := execVerb(t, "prefs", "auto_resume_after_limit"); code != 0 || out != value+"\n" {
			t.Fatalf("get erased explicit value: exit=%d output=%q", code, out)
		}
		code, out := execVerb(t, "prefs", "--json")
		var wire struct {
			Settings map[string]json.RawMessage `json:"settings"`
		}
		if err := json.Unmarshal([]byte(out), &wire); code != 0 || err != nil {
			t.Fatalf("JSON failed: exit=%d err=%v", code, err)
		}
		if string(wire.Settings["auto_resume_after_limit"]) != value {
			t.Fatal("JSON omitted or changed explicit boolean")
		}
	}
	if code, out := execVerb(t, "prefs", "auto_resume_after_limit", "--clear"); code != 0 {
		t.Fatalf("clear refused: exit=%d output=%q", code, out)
	}
	loaded, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AutoResumeAfterLimit != nil || !loaded.AutoResumeAfterLimitEnabled() {
		t.Fatal("clear did not restore inherited on")
	}
	raw, err := os.ReadFile(support.SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "auto_resume_after_limit") {
		t.Fatal("clear retained explicit value")
	}
	if code, out := execVerb(t, "prefs", "auto_resume_after_limit"); code != 0 || out != "true\n" {
		t.Fatalf("cleared getter did not resolve on: exit=%d output=%q", code, out)
	}
}

func TestAutoResumeAfterLimitCobraInvalidPreservesOff(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("POLARIS_HOME", "")
	if code, out := execVerb(t, "prefs", "auto_resume_after_limit", "false"); code != 0 {
		t.Fatalf("seed refused: exit=%d output=%q", code, out)
	}
	before, err := os.ReadFile(support.SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "0", "False", "off", "garbage"} {
		if code, out := execVerb(t, "prefs", "auto_resume_after_limit", value); code != 1 || !strings.Contains(out, "invalid value") {
			t.Errorf("invalid value accepted: exit=%d output=%q", code, out)
		}
		after, err := os.ReadFile(support.SettingsPath())
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Fatal("invalid input modified settings")
		}
	}
}

func TestAutoResumeAfterLimitPreferenceTemplate(t *testing.T) {
	if !isKnownPref("auto_resume_after_limit") {
		t.Fatal("preference absent from the complete surface")
	}
	if got := prefsTemplateExample("auto_resume_after_limit"); got != "true" {
		t.Fatalf("TOML template must use unquoted true: %q", got)
	}
	if !strings.Contains(settingsTemplate(), "# auto_resume_after_limit = true\n") {
		t.Fatal("settings template omitted preference")
	}
}
