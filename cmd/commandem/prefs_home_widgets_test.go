package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestPrefsHomeWidgetsValidation(t *testing.T) {
	// COMMANDEM_SUPPORT_DIR is not a settings-dir override (it's an
	// informational env var plugin.go hands to plugin subprocesses);
	// support.Dir() only honors COMMANDEM_HOME/POLARIS_HOME. Setting the
	// wrong name here left this test's SavePreferences calls landing on
	// the REAL ~/Library/Application Support/commandem/settings.toml --
	// the same isolation mistake behind the 2026-10-13 roles-vanishing
	// incident (fixed on main in 7a587c54 for internal/support's
	// TestSavePreferences_ValidModes; guardTestSettingsWrite now also
	// catches this one, but the right name is the right fix).
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if !isKnownPref("home_widgets") {
		t.Fatal("home_widgets missing from knownPrefs")
	}
	var prefs support.Preferences
	for _, raw := range []string{"fleet:false:compact,flow:true:wide", "committee:true:regular", ""} {
		if err := prefsSet(&prefs, "home_widgets", raw); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if err := support.SavePreferences(prefs); err != nil {
			t.Fatal(err)
		}
		loaded, err := support.LoadPreferences()
		if err != nil {
			t.Fatal(err)
		}
		if got := prefsGetValue(loaded, "home_widgets"); got != raw {
			t.Fatalf("got %q want %q", got, raw)
		}
		data, err := json.Marshal(loaded)
		if err != nil {
			t.Fatal(err)
		}
		if raw != "" && !strings.Contains(string(data), `"home_widgets":"`+raw+`"`) {
			t.Fatalf("missing JSON pref: %s", data)
		}
	}
	for _, raw := range []string{"fleet", "fleet:true", "fleet:yes:wide", "fleet:true:huge", "unknown:true:regular", "fleet:true:wide,fleet:false:compact", "fleet:true:wide,", "fleet:true:wide:extra"} {
		if err := prefsSet(&prefs, "home_widgets", raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
		if err := support.SavePreferences(support.Preferences{HomeWidgets: raw}); err == nil {
			t.Errorf("SavePreferences accepted %q", raw)
		}
	}
	prefs.HomeWidgets = "fleet:false:compact"
	if err := prefsClear(&prefs, "home_widgets"); err != nil || prefs.HomeWidgets != "" {
		t.Fatalf("clear: %v", err)
	}
}
