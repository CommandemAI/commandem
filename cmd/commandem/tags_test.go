package main

import (
	"testing"

	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/registry"
)

func TestFilterByTag(t *testing.T) {
	projects := []project.Project{
		{Name: "alpha", Tags: []string{"backend", "work"}},
		{Name: "beta", Tags: []string{"frontend", "work"}},
		{Name: "gamma", Tags: []string{"backend"}},
		{Name: "delta", Tags: nil},
	}

	tests := []struct {
		tag  string
		want []string
	}{
		{"", []string{"alpha", "beta", "gamma", "delta"}},
		{"backend", []string{"alpha", "gamma"}},
		{"work", []string{"alpha", "beta"}},
		{"frontend", []string{"beta"}},
		{"Backend", []string{"alpha", "gamma"}}, // case-insensitive
		{"WORK", []string{"alpha", "beta"}},     // case-insensitive
		{"nonexistent", nil},
	}

	for _, tt := range tests {
		got := filterByTag(projects, tt.tag)
		var names []string
		for _, p := range got {
			names = append(names, p.Name)
		}
		if tt.want == nil && len(names) == 0 {
			continue
		}
		if len(names) != len(tt.want) {
			t.Errorf("filterByTag(%q): got %v, want %v", tt.tag, names, tt.want)
			continue
		}
		for i := range names {
			if names[i] != tt.want[i] {
				t.Errorf("filterByTag(%q)[%d]: got %q, want %q", tt.tag, i, names[i], tt.want[i])
			}
		}
	}
}

func TestFilterConfigsByTag(t *testing.T) {
	configs := []registry.ProjectConfig{
		{Name: "alpha", Tags: []string{"backend", "work"}},
		{Name: "beta", Tags: []string{"frontend"}},
		{Name: "gamma", Tags: nil},
	}

	got := filterConfigsByTag(configs, "backend")
	if len(got) != 1 || got[0].Name != "alpha" {
		t.Errorf("filterConfigsByTag(backend): got %d results, want 1 (alpha)", len(got))
	}

	got = filterConfigsByTag(configs, "")
	if len(got) != 3 {
		t.Errorf("filterConfigsByTag(empty): got %d results, want 3", len(got))
	}

	got = filterConfigsByTag(configs, "nonexistent")
	if len(got) != 0 {
		t.Errorf("filterConfigsByTag(nonexistent): got %d results, want 0", len(got))
	}
}
