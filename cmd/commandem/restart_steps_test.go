package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestBaseProjectsCollapsesWorkbenchCopiesToTheirBase(t *testing.T) {
	configs := []registry.ProjectConfig{
		{Name: "AgenticBot", WorkingDir: "/c/AgenticBot"},
		{Name: "AgenticBot-claude", WorkingDir: "/w/agenticbot-claude", Tags: []string{"agent-worktree"}},
		{Name: "AgenticBot-claude-2", WorkingDir: "/w/agenticbot-claude-2", Tags: []string{"agent-worktree"}},
		{Name: "Orphan-codex", WorkingDir: "/w/orphan-codex", Tags: []string{"agent-worktree"}},
		{Name: "Pathem", WorkingDir: "/c/Pathem"},
	}
	var names []string
	for _, c := range baseProjects(configs) {
		names = append(names, c.Name)
	}
	want := []string{"AgenticBot", "Orphan-codex", "Pathem"}
	if len(names) != len(want) {
		t.Fatalf("three AgenticBot copies must collapse to one; got %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("got %v want %v", names, want)
		}
	}
}
