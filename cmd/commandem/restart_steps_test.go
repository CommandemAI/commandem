package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestBaseProjectsCollapsesWorkbenchCopiesToTheirBase(t *testing.T) {
	configs := []registry.ProjectConfig{
		{Name: "Projectq", WorkingDir: "/c/Projectq"},
		{Name: "Projectq-claude", WorkingDir: "/w/projectq-claude", Tags: []string{"agent-worktree"}},
		{Name: "Projectq-claude-2", WorkingDir: "/w/projectq-claude-2", Tags: []string{"agent-worktree"}},
		{Name: "Orphan-codex", WorkingDir: "/w/orphan-codex", Tags: []string{"agent-worktree"}},
		{Name: "Pathem", WorkingDir: "/c/Pathem"},
	}
	var names []string
	for _, c := range baseProjects(configs) {
		names = append(names, c.Name)
	}
	want := []string{"Projectq", "Orphan-codex", "Pathem"}
	if len(names) != len(want) {
		t.Fatalf("three Projectq copies must collapse to one; got %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("got %v want %v", names, want)
		}
	}
}
