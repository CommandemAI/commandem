package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

func TestStatusPatternScopesToOneProject(t *testing.T) {
	projects := []project.Project{{Name: "Commandem"}, {Name: "Pathem"}}

	all, ok := scopeStatusProjects(projects, "")
	if !ok || len(all) != 2 {
		t.Fatalf("empty scope = %+v, %v; want both projects", all, ok)
	}

	matched, ok := scopeStatusProjects(projects, "comm")
	if !ok || len(matched) != 1 || matched[0].Name != "Commandem" {
		t.Fatalf("pattern scope = %+v, %v; want Commandem only", matched, ok)
	}

	if missing, ok := scopeStatusProjects(projects, "missing"); ok || missing != nil {
		t.Fatalf("missing scope = %+v, %v; want nil, false", missing, ok)
	}
}
