package main

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// Audit finding (2026-10-13): MutatePreferences (the route every
// `commandem prefs <key> <value>` write actually takes -- see cmdPrefs's
// MutatePreferences(func(p) { return prefsSet(p, key, value) }) call) called
// savePreferencesLocked directly, which never validated anything. prefsSet
// itself does not validate snooze_duration, focus_window,
// roadmap_sync_poll_interval, or agent_name (their case arms in prefs.go are
// explicitly commented "// SavePreferences validates ..."), so a bad value
// for any of them persisted uncaught. validatePreferences, now called from
// both SavePreferences and inside MutatePreferences's lock, closes this.
//
// Each test seeds a known-good value through the SAME MutatePreferences
// path, attempts an invalid set through it, and asserts both that the set is
// refused AND that the previously-saved good value survives untouched --
// disproving the exact "a bad value now persists" failure mode the audit
// described, not just that an error is returned in memory.

func mutatePrefsSet(t *testing.T, key, value string) error {
	t.Helper()
	return support.MutatePreferences(func(p *support.Preferences) error {
		return prefsSet(p, key, value)
	})
}

func TestMutatePreferencesRejectsInvalidSnoozeDuration(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	if err := mutatePrefsSet(t, "snooze_duration", "24h"); err != nil {
		t.Fatalf("seed valid snooze_duration: %v", err)
	}

	for _, bad := range []string{"banana", "-5h", "0s"} {
		if err := mutatePrefsSet(t, "snooze_duration", bad); err == nil {
			t.Errorf("snooze_duration %q: want a validation error, got nil (the audited bug: it would now persist)", bad)
		}
	}

	loaded, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SnoozeDuration != "24h" {
		t.Fatalf("a refused set corrupted the saved value: got %q, want unchanged %q", loaded.SnoozeDuration, "24h")
	}

	// Green: a second valid value still round-trips through the same path.
	if err := mutatePrefsSet(t, "snooze_duration", "4h"); err != nil {
		t.Fatalf("valid snooze_duration rejected: %v", err)
	}
	loaded, err = support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SnoozeDuration != "4h" {
		t.Fatalf("valid snooze_duration did not persist: got %q", loaded.SnoozeDuration)
	}
}

func TestMutatePreferencesRejectsAgentNameWithNewline(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	if err := mutatePrefsSet(t, "agent_name", "Commander"); err != nil {
		t.Fatalf("seed valid agent_name: %v", err)
	}

	// The exact hazard SavePreferences's own comment names: a newline would
	// corrupt the surgical TOML line edit.
	if err := mutatePrefsSet(t, "agent_name", "Commander\nmalicious_key = \"x\""); err == nil {
		t.Error("agent_name with an embedded newline: want a validation error, got nil")
	}
	if err := mutatePrefsSet(t, "agent_name", strings.Repeat("x", support.MaxAgentNameLen+1)); err == nil {
		t.Error("over-long agent_name: want a validation error, got nil")
	}

	loaded, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AgentName != "Commander" {
		t.Fatalf("a refused set corrupted the saved value: got %q, want unchanged %q", loaded.AgentName, "Commander")
	}
	raw, err := readSettingsFile(t)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "malicious_key") {
		t.Fatalf("the rejected newline-bearing value still reached disk:\n%s", raw)
	}
}

// TestMutatePreferencesRejectsInvalidFocusWindow and
// TestMutatePreferencesRejectsInvalidRoadmapSyncPollInterval cover the other
// two keys prefsSet explicitly defers to SavePreferences for (same audit
// finding; same mechanism).
func TestMutatePreferencesRejectsInvalidFocusWindow(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := mutatePrefsSet(t, "focus_window", "45m"); err != nil {
		t.Fatalf("seed valid focus_window: %v", err)
	}
	if err := mutatePrefsSet(t, "focus_window", "not-a-duration"); err == nil {
		t.Error("invalid focus_window: want a validation error, got nil")
	}
	loaded, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.FocusWindow != "45m" {
		t.Fatalf("a refused set corrupted the saved value: got %q", loaded.FocusWindow)
	}
}

func TestMutatePreferencesRejectsInvalidRoadmapSyncPollInterval(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := mutatePrefsSet(t, "roadmap_sync_poll_interval", "1h"); err != nil {
		t.Fatalf("seed valid roadmap_sync_poll_interval: %v", err)
	}
	if err := mutatePrefsSet(t, "roadmap_sync_poll_interval", "soon"); err == nil {
		t.Error("invalid roadmap_sync_poll_interval: want a validation error, got nil")
	}
	loaded, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.RoadmapSyncPollInterval != "1h" {
		t.Fatalf("a refused set corrupted the saved value: got %q", loaded.RoadmapSyncPollInterval)
	}
}

func readSettingsFile(t *testing.T) (string, error) {
	t.Helper()
	data, err := os.ReadFile(support.SettingsPath())
	if err != nil {
		return "", err
	}
	return string(data), nil
}
