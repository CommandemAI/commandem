package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLaneLiveMinutesPrefsRoundTrip(t *testing.T) {
	privateCLIPreferenceFixture(t)
	const key = "lane_live_minutes"
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, key)); got != "20" {
		t.Fatalf("unset %s = %q, want 20", key, got)
	}
	if got := requireCLIPreferenceCommand(t); !strings.Contains(got, "lane_live_minutes    20") {
		t.Fatal("preference list does not show the liveness default")
	}
	if !strings.Contains(settingsTemplate(), "# lane_live_minutes = 20") {
		t.Fatal("settings template does not show the liveness default as an integer")
	}
	for _, value := range []string{"1", "1440"} {
		requireCLIPreferenceCommand(t, "--set", key, value)
		if got := strings.TrimSpace(requireCLIPreferenceCommand(t, key)); got != value {
			t.Fatalf("saved %s = %q, want %q", key, got, value)
		}
		if got := requireCLIPreferenceCommand(t, "--json"); !strings.Contains(got, `"lane_live_minutes": `+value) {
			t.Fatalf("JSON does not show saved %s", key)
		}
	}
	before := readCLIPreferenceFixture(t)
	for _, value := range []string{"0", "1441", "-1", "2.5"} {
		if code, _ := execVerb(t, "prefs", "--set", key, value); code == 0 {
			t.Errorf("prefs accepted %s=%q", key, value)
		}
		if !bytes.Equal(readCLIPreferenceFixture(t), before) {
			t.Fatalf("invalid %s value rewrote settings", key)
		}
	}
	requireCLIPreferenceCommand(t, key, "--clear")
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, key)); got != "20" {
		t.Fatalf("cleared %s = %q, want 20", key, got)
	}
	if bytes.Contains(readCLIPreferenceFixture(t), []byte(key)) {
		t.Fatalf("cleared %s is still persisted", key)
	}
}
