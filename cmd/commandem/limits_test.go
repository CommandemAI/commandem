package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestLimitsSetWritesValidatedGlobalRule(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	input, err := os.CreateTemp(t.TempDir(), "limits-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if _, err := input.WriteString(`{"on_exhausted":"failover","wait_max":"2h","failover":["model:small","account:personal"],"then":"queue","notify":false,"windows":{"seven_day":"wait"},"near":{"action":"prepare","max_signal_age":"90s","destination_max_used_pct":75,"thresholds":{"five_hour":88,"seven_day":93}},"handback":{"mode":"offer","max_signal_age":"3m"}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := input.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = oldStdin })

	code, output := execVerb(t, "limits", "set", "--json")
	if code != 0 {
		t.Fatalf("limits set: exit=%d output=%s", code, output)
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if prefs.Limits.OnExhausted != "failover" || prefs.Limits.Then != "queue" || len(prefs.Limits.Failover) != 2 || prefs.Limits.Notify == nil || *prefs.Limits.Notify ||
		prefs.Limits.Near.Thresholds["five_hour"] != 88 || prefs.Limits.Handback.MaxSignalAge != "3m" {
		t.Fatalf("limits did not round-trip: %+v", prefs.Limits)
	}
	raw, _ := os.ReadFile(support.SettingsPath())
	for _, fragment := range []string{"[limits]", `on_exhausted = "failover"`, "[limits.windows]", `seven_day = "wait"`,
		"[limits.near]", `destination_max_used_pct = 75`, "[limits.near.thresholds]", "[limits.handback]"} {
		if !strings.Contains(string(raw), fragment) {
			t.Fatalf("settings missing %q:\n%s", fragment, raw)
		}
	}
}

func TestLimitsSetRefusesInvalidRuleWithoutWriting(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	input, err := os.CreateTemp(t.TempDir(), "limits-invalid-*.json")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	_, _ = input.WriteString(`{"on_exhausted":"teleport"}`)
	_, _ = input.Seek(0, 0)
	oldStdin := os.Stdin
	os.Stdin = input
	t.Cleanup(func() { os.Stdin = oldStdin })

	code, _ := execVerb(t, "limits", "set")
	if code != 2 {
		t.Fatalf("invalid rule exit=%d, want 2", code)
	}
	if _, err := os.Stat(support.SettingsPath()); !os.IsNotExist(err) {
		t.Fatalf("invalid rule wrote settings: %v", err)
	}
}

// The Settings editor offers a window picker. The window vocabulary belongs to
// the Go core (limitpolicy.validWindow), so `limits --json` publishes it
// rather than the shell keeping its own guess.
func TestLimitsJSONPublishesKnownWindows(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	code, out := execVerbStdout(t, "limits", "--json")
	if code != 0 {
		t.Fatalf("limits --json: exit=%d output=%s", code, out)
	}
	var got struct {
		KnownWindows []string `json:"known_windows"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("limits --json is not JSON: %v\n%s", err, out)
	}
	want := []string{"five_hour", "seven_day", "daily", "unknown"}
	if strings.Join(got.KnownWindows, ",") != strings.Join(want, ",") {
		t.Fatalf("known_windows = %v, want %v", got.KnownWindows, want)
	}
	// Every published name must be one Validate accepts, so the list cannot
	// drift from the validator.
	for _, w := range got.KnownWindows {
		r := limitpolicy.Resolved{OnExhausted: limitpolicy.Wait, WaitMax: "1h", Then: limitpolicy.Stop,
			Windows:  map[string]limitpolicy.Action{w: limitpolicy.Wait},
			Near:     limitpolicy.NearResolved{Action: limitpolicy.NearIgnore, MaxSignalAge: "1m", DestinationMaxUsedPct: 80},
			Handback: limitpolicy.HandbackResolved{Mode: limitpolicy.HandbackOff, MaxSignalAge: "1m"}}
		if err := r.Validate(); err != nil {
			t.Fatalf("published window %q fails Validate: %v", w, err)
		}
	}
}
