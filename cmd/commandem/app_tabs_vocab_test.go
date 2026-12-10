package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The phone and web shells share one tab vocabulary (Mission "One layout
// across iOS, Android and web", stage 1). The ids, their ORDER and their
// labels are wire vocabulary: Swift, Kotlin and the web client each assert
// against contract/vocab.json, and this test pins the file itself so a drift
// is caught at the source rather than in three shells.
func TestAppTabsVocabIsPinned(t *testing.T) {
	var v struct {
		Tabs        []string          `json:"app_tabs"`
		TabLabels   map[string]string `json:"app_tab_labels"`
		Extra       []string          `json:"web_extra_sections"`
		ExtraLabels map[string]string `json:"web_extra_section_labels"`
		Screens     map[string]string `json:"web_screen_labels"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if want := []string{"needs_you", "chats", "fleet", "bridge"}; !reflect.DeepEqual(v.Tabs, want) {
		t.Errorf("app_tabs = %v, want %v (order is significant)", v.Tabs, want)
	}
	wantLabels := map[string]string{"needs_you": "Needs you", "chats": "Chats", "fleet": "Fleet", "bridge": "Bridge"}
	if !reflect.DeepEqual(v.TabLabels, wantLabels) {
		t.Errorf("app_tab_labels = %v, want %v", v.TabLabels, wantLabels)
	}
	if want := []string{"plan", "bridge", "review", "squadrons"}; !reflect.DeepEqual(v.Extra, want) {
		t.Errorf("web_extra_sections = %v, want %v (order is significant)", v.Extra, want)
	}
	wantExtra := map[string]string{"plan": "Plan", "bridge": "Bridge", "review": "Review", "squadrons": "Squadrons"}
	if !reflect.DeepEqual(v.ExtraLabels, wantExtra) {
		t.Errorf("web_extra_section_labels = %v, want %v", v.ExtraLabels, wantExtra)
	}
	// Screens reached from another screen (not a nav section) carry their
	// label here. Bots is opened from Fleet, so it is not in web_extra_sections.
	wantScreens := map[string]string{"bots": "Bots"}
	if !reflect.DeepEqual(v.Screens, wantScreens) {
		t.Errorf("web_screen_labels = %v, want %v", v.Screens, wantScreens)
	}
	for id := range v.Screens {
		for _, x := range v.Extra {
			if x == id {
				t.Errorf("screen %q is also a nav section; keep one home for its label", id)
			}
		}
	}
	// Every id has a label and no label is orphaned.
	for _, id := range v.Tabs {
		if _, ok := v.TabLabels[id]; !ok {
			t.Errorf("app tab %q has no label", id)
		}
	}
	if len(v.TabLabels) != len(v.Tabs) {
		t.Errorf("app_tab_labels has %d entries for %d tabs", len(v.TabLabels), len(v.Tabs))
	}
}

// concept_labels is the owner-approved product vocabulary (2026-12-03): the
// singular and plural user-facing name of each concept. Verbs, flags and
// stored fields keep their old names; only labels use these.
func TestConceptLabelsVocabIsPinned(t *testing.T) {
	var v struct {
		Concepts map[string]struct {
			Singular string `json:"singular"`
			Plural   string `json:"plural"`
		} `json:"concept_labels"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"account":           {"Account", "Accounts"},
		"profile":           {"Profile", "Profiles"},
		"persona":           {"Persona", "Personas"},
		"guardrails":        {"Guardrails", "Guardrails"},
		"member":            {"Member", "Members"},
		"squadron_template": {"Squadron template", "Squadron templates"},
		"standing_squadron": {"Admiral's Guard", "Admiral's Guards"},
		"tier":              {"Tier", "Tiers"},
		"loadout":           {"Loadout", "Loadouts"},
	}
	if len(v.Concepts) != len(want) {
		t.Errorf("concept_labels has %d concepts, want %d", len(v.Concepts), len(want))
	}
	for k, w := range want {
		got := v.Concepts[k]
		if got.Singular != w[0] || got.Plural != w[1] {
			t.Errorf("concept_labels.%s = %q/%q, want %q/%q", k, got.Singular, got.Plural, w[0], w[1])
		}
	}
}
