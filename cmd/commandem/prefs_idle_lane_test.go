package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestIdleLaneMinutesPrefsRoundTrip(t *testing.T) {
	privateCLIPreferenceFixture(t)
	const key = "idle_lane_minutes"
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, key)); got != "10" {
		t.Fatalf("unset %s = %q, want 10", key, got)
	}
	if got := requireCLIPreferenceCommand(t); !strings.Contains(got, key+"    10") {
		t.Fatal("preference list does not show the idle-lane default")
	}
	if !strings.Contains(settingsTemplate(), "# idle_lane_minutes = 10") {
		t.Fatal("settings template does not show the idle-lane default as an integer")
	}
	for _, value := range []string{"1", "20", "1440"} {
		requireCLIPreferenceCommand(t, "--set", key, value)
		if got := strings.TrimSpace(requireCLIPreferenceCommand(t, key)); got != value {
			t.Fatalf("saved %s = %q, want %q", key, got, value)
		}
		if got := requireCLIPreferenceCommand(t, "--json"); !strings.Contains(got, `"idle_lane_minutes": `+value) {
			t.Fatalf("JSON does not show saved %s", key)
		}
	}
	before := readCLIPreferenceFixture(t)
	for _, value := range []string{"0", "1441", "-1", "2.5", "ten"} {
		code, out := execVerb(t, "prefs", "--set", key, value)
		if code == 0 {
			t.Errorf("prefs accepted %s=%q", key, value)
		} else if value != "-1" && !strings.Contains(out, "whole number of minutes") { // "-1" is read as a flag
			t.Errorf("refusal of %s=%q is not self-describing: %q", key, value, out)
		}
		if !bytes.Equal(readCLIPreferenceFixture(t), before) {
			t.Fatalf("invalid %s value rewrote settings", key)
		}
	}
	requireCLIPreferenceCommand(t, key, "--clear")
	if got := strings.TrimSpace(requireCLIPreferenceCommand(t, key)); got != "10" {
		t.Fatalf("cleared %s = %q, want 10", key, got)
	}
	if bytes.Contains(readCLIPreferenceFixture(t), []byte(key)) {
		t.Fatalf("cleared %s is still persisted", key)
	}
}

func TestAdmiralIdleLaneMinutesEnvOverridesPref(t *testing.T) {
	t.Setenv("COMMANDEM_IDLE_LANE_MINUTES", "")
	if got := admiralIdleLaneMinutes(20); got != 20 {
		t.Fatalf("pref 20 with no env = %d, want 20", got)
	}
	t.Setenv("COMMANDEM_IDLE_LANE_MINUTES", "3")
	if got := admiralIdleLaneMinutes(20); got != 3 {
		t.Fatalf("env 3 over pref 20 = %d, want 3", got)
	}
}
