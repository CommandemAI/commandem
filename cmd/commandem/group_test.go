package main

import (
	"testing"

	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/registry"
)

func TestFilterByGroup(t *testing.T) {
	projects := []project.Project{
		{Name: "polaris", Group: "Personal"},
		{Name: "beacon", Group: "Personal"},
		{Name: "gamesim", Group: "Games"},
		{Name: "loner", Group: ""},
	}
	tests := []struct {
		group string
		want  []string
	}{
		{"", []string{"polaris", "beacon", "gamesim", "loner"}},
		{"Personal", []string{"polaris", "beacon"}},
		{"personal", []string{"polaris", "beacon"}}, // case-insensitive
		{"Games", []string{"gamesim"}},
		{"nope", nil},
	}
	for _, tt := range tests {
		got := filterByGroup(projects, tt.group)
		var names []string
		for _, p := range got {
			names = append(names, p.Name)
		}
		if len(names) != len(tt.want) {
			t.Errorf("filterByGroup(%q): got %v, want %v", tt.group, names, tt.want)
			continue
		}
		for i := range names {
			if names[i] != tt.want[i] {
				t.Errorf("filterByGroup(%q)[%d]: got %q, want %q", tt.group, i, names[i], tt.want[i])
			}
		}
	}
}

func TestFilterConfigsByGroup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := registry.SaveGroup(registry.Group{
		Name: "Personal", Members: []string{"polaris", "beacon"},
	}); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{
		{Name: "polaris"}, {Name: "beacon"}, {Name: "gamesim"},
	}

	got := filterConfigsByGroup(configs, "Personal")
	if len(got) != 2 {
		t.Fatalf("filterConfigsByGroup(Personal): got %d, want 2", len(got))
	}
	got = filterConfigsByGroup(configs, "personal") // case-insensitive
	if len(got) != 2 {
		t.Errorf("case-insensitive match failed: got %d, want 2", len(got))
	}
	if all := filterConfigsByGroup(configs, ""); len(all) != 3 {
		t.Errorf("empty group should pass all through: got %d, want 3", len(all))
	}
	if none := filterConfigsByGroup(configs, "nope"); len(none) != 0 {
		t.Errorf("unknown group should yield 0: got %d", len(none))
	}
}

func TestResolveGroupName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, n := range []string{"Personal", "Projects", "Games"} {
		if _, err := registry.SaveGroup(registry.Group{Name: n}); err != nil {
			t.Fatal(err)
		}
	}

	// Exact (case-insensitive).
	if got, ok, _ := resolveGroupName("games"); !ok || got != "Games" {
		t.Errorf("resolveGroupName(games) = %q,%v; want Games,true", got, ok)
	}
	// Unique prefix.
	if got, ok, _ := resolveGroupName("Pers"); !ok || got != "Personal" {
		t.Errorf("resolveGroupName(Pers) = %q,%v; want Personal,true", got, ok)
	}
	// Ambiguous prefix (Personal + Projects both start with "P").
	if _, ok, code := resolveGroupName("P"); ok || code != 1 {
		t.Errorf("resolveGroupName(P) should be ambiguous (ok=false, code=1), got ok=%v code=%d", ok, code)
	}
	// No match.
	if _, ok, code := resolveGroupName("zzz"); ok || code != 1 {
		t.Errorf("resolveGroupName(zzz) should miss, got ok=%v code=%d", ok, code)
	}
}

func TestCmdGroupLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// create
	if code := cmdGroup([]string{"create", "Personal", "--emoji", "⭐", "--desc", "personal stack"}); code != 0 {
		t.Fatalf("group create exit = %d, want 0", code)
	}
	g, ok, err := registry.FindGroup("Personal")
	if err != nil || !ok {
		t.Fatalf("group not persisted: ok=%v err=%v", ok, err)
	}
	if g.Emoji != "⭐" || g.Description != "personal stack" {
		t.Errorf("metadata not stored: %+v", g)
	}

	// duplicate create is rejected
	if code := cmdGroup([]string{"create", "Personal"}); code == 0 {
		t.Error("duplicate group create should fail")
	}

	// ls + show work (exit 0)
	if code := cmdGroup([]string{"ls"}); code != 0 {
		t.Errorf("group ls exit = %d", code)
	}
	if code := cmdGroup([]string{"show", "Pers"}); code != 0 { // prefix resolves
		t.Errorf("group show (prefix) exit = %d", code)
	}

	// delete
	if code := cmdGroup([]string{"delete", "Personal"}); code != 0 {
		t.Errorf("group delete exit = %d", code)
	}
	if _, ok, _ := registry.FindGroup("Personal"); ok {
		t.Error("group still present after delete")
	}

	// unknown subcommand -> exit 2
	if code := cmdGroup([]string{"frobnicate"}); code != 2 {
		t.Errorf("unknown subcommand exit = %d, want 2", code)
	}
}
