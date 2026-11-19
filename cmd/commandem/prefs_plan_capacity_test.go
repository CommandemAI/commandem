package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestPlanHumanHoursPreferenceRoundTripAndValidation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	prefs := support.Preferences{}
	if err := prefsSet(&prefs, "plan_human_hours_week", "12"); err != nil {
		t.Fatal(err)
	}
	// prefsSet only mutates in place now (the save moved to the caller, via
	// MutatePreferences, to close a cross-process staleness race -- see
	// MutatePreferences's doc comment); persist explicitly here like a real
	// caller would.
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PlanHumanHoursWeek != 12 || prefsGetValue(loaded, "plan_human_hours_week") != "12" {
		t.Fatalf("round trip = %#v", loaded)
	}
	for _, bad := range []string{"0", "169", "twelve"} {
		if err := prefsSet(&prefs, "plan_human_hours_week", bad); err == nil {
			t.Errorf("accepted invalid weekly hours %q", bad)
		}
	}
	if err := prefsClear(&prefs, "plan_human_hours_week"); err != nil {
		t.Fatal(err)
	}
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err = support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PlanHumanHoursWeek != 0 {
		t.Fatalf("clear left weekly hours = %d", loaded.PlanHumanHoursWeek)
	}
}
