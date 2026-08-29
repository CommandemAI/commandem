package main

import (
	"encoding/json"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/smartgroup"
)

// The status --json wire must carry smart_groups ADDITIVELY: absent when no
// rules are configured (older consumers + the frozen "sources" shape
// unaffected), present with live matches once a rule exists.
func TestStatusJSONSmartGroupsAdditive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	projects := []project.Project{
		{Name: "dirtyproj", Git: &project.GitStatus{Dirty: true}},
		{Name: "cleanproj", Git: &project.GitStatus{Dirty: false}},
	}

	// No rules configured -> the key must be omitted entirely.
	out, err := wrapSourcesJSONWithFleet(projects, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	if err := json.Unmarshal(out, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["smart_groups"]; ok {
		t.Error("smart_groups must be omitted when no rules are configured")
	}

	// Configure one rule -> it appears with only the matching project.
	cfg := smartgroup.Config{}
	if err := cfg.Add("dirty-ones", "dirty"); err != nil {
		t.Fatal(err)
	}
	if err := smartgroup.Save(cfg); err != nil {
		t.Fatal(err)
	}

	out, err = wrapSourcesJSONWithFleet(projects, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &top); err != nil {
		t.Fatal(err)
	}
	raw, ok := top["smart_groups"]
	if !ok {
		t.Fatal("smart_groups must appear once a rule is configured")
	}
	// Round-trip into the typed shape and assert the membership.
	b, _ := json.Marshal(raw)
	var groups []smartGroupMembership
	if err := json.Unmarshal(b, &groups); err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Name != "dirty-ones" {
		t.Fatalf("expected one 'dirty-ones' group, got %+v", groups)
	}
	if len(groups[0].Matches) != 1 || groups[0].Matches[0] != "dirtyproj" {
		t.Errorf("dirty rule should match only dirtyproj, got %v", groups[0].Matches)
	}
}
