package persona

import (
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
)

// Active-preset recognition is a security disclosure: every changed directive
// setting and floor/autonomy choice must remain visible as a custom posture.
// A positive control precedes each single-dimension negative so a matcher that
// always rejects cannot satisfy this contract either.
func TestMatchesRejectsEveryChangedPostureDimension(t *testing.T) {
	changes := []struct {
		name  string
		apply func(*brief.ModuleConfig, *bool, *string, *string)
	}{
		{"privacy enabled", func(m *brief.ModuleConfig, _ *bool, _, _ *string) { m.Privacy.Enabled = !m.Privacy.Enabled }},
		{"privacy pseudonym", func(m *brief.ModuleConfig, _ *bool, _, _ *string) { m.Privacy.Pseudonym = "fixture-alias" }},
		{"privacy hide email", func(m *brief.ModuleConfig, _ *bool, _, _ *string) { m.Privacy.HideEmail = !m.Privacy.HideEmail }},
		{"secrets enabled", func(m *brief.ModuleConfig, _ *bool, _, _ *string) { m.Secrets.Enabled = !m.Secrets.Enabled }},
		{"verification enabled", func(m *brief.ModuleConfig, _ *bool, _, _ *string) {
			m.FinishHonestly.Enabled = !m.FinishHonestly.Enabled
		}},
		{"verification location", func(m *brief.ModuleConfig, _ *bool, _, _ *string) { m.FinishHonestly.Tests = "remote" }},
		{"commit hygiene enabled", func(m *brief.ModuleConfig, _ *bool, _, _ *string) { m.CommitHygiene.Enabled = !m.CommitHygiene.Enabled }},
		{"lifted floor", func(_ *brief.ModuleConfig, lifted *bool, _, _ *string) { *lifted = !*lifted }},
		{"autonomy tier", func(_ *brief.ModuleConfig, _ *bool, autonomy, _ *string) {
			if *autonomy == "full" {
				*autonomy = "standard"
			} else {
				*autonomy = "full"
			}
		}},
		{"floor hardness", func(_ *brief.ModuleConfig, _ *bool, _, mode *string) {
			if *mode == "hard" {
				*mode = "disclosed"
			} else {
				*mode = "hard"
			}
		}},
	}
	for _, preset := range Builtins() {
		t.Run(preset.ID, func(t *testing.T) {
			if !preset.Matches(preset.Modules, preset.FloorLifted, preset.Autonomy, preset.EffectiveFloorMode()) {
				t.Fatal("preset does not recognize its complete own posture")
			}
			for _, change := range changes {
				t.Run(change.name, func(t *testing.T) {
					modules, lifted := preset.Modules, preset.FloorLifted
					autonomy, mode := preset.Autonomy, preset.EffectiveFloorMode()
					change.apply(&modules, &lifted, &autonomy, &mode)
					if preset.Matches(modules, lifted, autonomy, mode) {
						t.Fatalf("changed %s was incorrectly disclosed as preset %q", change.name, preset.ID)
					}
				})
			}
		})
	}
}

func TestPersonaDefaultsStayHardAndRejectUnknownStates(t *testing.T) {
	for _, test := range []struct{ stored, want string }{{"", "hard"}, {"hard", "hard"}, {"disclosed", "disclosed"}} {
		if got := (Persona{FloorMode: test.stored}).EffectiveFloorMode(); got != test.want {
			t.Errorf("stored floor mode %q resolves to %q, want %q", test.stored, got, test.want)
		}
	}
	custom := Persona{Modules: brief.DefaultModuleConfig(), Autonomy: "standard"}
	if !custom.Matches(custom.Modules, false, "", "") || custom.Matches(custom.Modules, false, "standard", "disclosed") {
		t.Fatal("an omitted persona floor must default to hard, matching omitted effective state and refusing disclosed state")
	}
	balanced, ok := Find("balanced")
	if !ok {
		t.Fatal("balanced preset is missing")
	}
	for _, autonomy := range []string{"future-tier", "STANDARD", " standard "} {
		if balanced.Matches(balanced.Modules, false, autonomy, "hard") {
			t.Errorf("unrecognized autonomy %q was normalized into a shipped preset", autonomy)
		}
	}
	for _, floorMode := range []string{"future-mode", "HARD", " hard "} {
		if balanced.Matches(balanced.Modules, false, "standard", floorMode) {
			t.Errorf("unrecognized floor mode %q was normalized into a shipped preset", floorMode)
		}
	}
}

func TestFindReturnsExactDescriptorAndRejectsNonIDs(t *testing.T) {
	for _, expected := range Builtins() {
		got, found := Find(expected.ID)
		if !found || got != expected {
			t.Errorf("Find(%q) did not return that exact builtin descriptor", expected.ID)
		}
	}
	for _, id := range []string{"", "SOLO", "solo ", " regulated", "reg", "regulated-extra", "custom"} {
		got, found := Find(id)
		if found || got != (Persona{}) {
			t.Errorf("Find(%q) accepted a non-ID or retained a persona on lookup failure", id)
		}
	}
}

func TestPersonaReturnedValuesCannotAlterShippedPresets(t *testing.T) {
	wantIDs := []string{"regulated", "balanced", "oss", "solo"}
	ids := IDs()
	if !reflect.DeepEqual(ids, wantIDs) {
		t.Fatalf("persona help/display order changed: got=%v want=%v", ids, wantIDs)
	}
	expected := Builtins()
	returned := Builtins()
	returned[0].ID = "custom"
	returned[0].Modules.Secrets.Enabled = false
	returned[0].FloorLifted = true
	ids[0] = "custom"
	selected, found := Find("regulated")
	if !found {
		t.Fatal("regulated preset is missing")
	}
	selected.Modules.Privacy.Enabled = false
	selected.FloorMode = "disclosed"
	if !reflect.DeepEqual(Builtins(), expected) || !reflect.DeepEqual(IDs(), wantIDs) {
		t.Fatal("mutating returned descriptors or IDs changed later shipped presets")
	}
	for _, preset := range expected {
		got, found := Find(preset.ID)
		if !found || got != preset {
			t.Errorf("mutating returned values poisoned later Find(%q)", preset.ID)
		}
	}
}
