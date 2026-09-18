package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestPrefsHomeWidgetsValidation(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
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
