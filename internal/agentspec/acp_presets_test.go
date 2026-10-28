package agentspec

import (
	"reflect"
	"testing"
)

func TestACPPresetsArePassiveIndependentRecipes(t *testing.T) {
	before := Registry()
	presets := ACPPresets()
	if len(presets) != 3 {
		t.Fatalf("got %d recipes", len(presets))
	}
	for _, p := range presets {
		if p.NativeQualification != "unverified" || len(p.Args) != 1 {
			t.Fatalf("invalid qualification or argv: %s", p.Name)
		}
		if _, ok := Lookup(p.Name); ok {
			t.Fatalf("preset promoted to builtin: %s", p.Name)
		}
		got, ok := LookupACPPreset(p.Name)
		if !ok || !reflect.DeepEqual(p, got) {
			t.Fatalf("lookup changed %s", p.Name)
		}
	}
	presets[0].Args[0] = "mutated"
	presets[0].Label = "mutated"
	one, _ := LookupACPPreset("cursor")
	if one.Args[0] != "acp" || one.Label != "Cursor" {
		t.Fatal("mutable declaration aliases registry")
	}
	one.Args[0] = "mutated-again"
	two, _ := LookupACPPreset("cursor")
	if two.Args[0] != "acp" {
		t.Fatal("lookup exposes shared argv")
	}
	if _, ok := LookupACPPreset("Cursor"); ok {
		t.Fatal("lookup must match exact routing id")
	}
	if !reflect.DeepEqual(before, Registry()) {
		t.Fatal("built-in catalog changed")
	}
}
