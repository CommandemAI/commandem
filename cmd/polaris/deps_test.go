package main

import (
	"testing"

	"github.com/example-org/private-repo/internal/registry"
)

func TestParseGoModDepsFixture(t *testing.T) {
	// Uses this repo's own go.mod as a fixture.
	deps := parseGoModDeps("../../")
	if len(deps) == 0 {
		t.Fatal("expected at least one dependency from go.mod")
	}
	found := false
	for _, d := range deps {
		if d == "golang.org/x/sync" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected golang.org/x/sync in deps, got %v", deps)
	}
}

func TestGoModulePath(t *testing.T) {
	mod := goModulePath("../../")
	if mod != "github.com/example-org/private-repo" {
		t.Errorf("expected github.com/example-org/private-repo, got %q", mod)
	}
}

func TestNodePackageNameMissing(t *testing.T) {
	name := nodePackageName(t.TempDir())
	if name != "" {
		t.Errorf("expected empty name for dir without package.json, got %q", name)
	}
}

func TestBuildDepsGraphEmpty(t *testing.T) {
	graph := buildDepsGraph(nil)
	if len(graph) != 0 {
		t.Errorf("expected empty graph for nil projects, got %d entries", len(graph))
	}
}

func TestBuildDepsGraphNoDeps(t *testing.T) {
	projects := []registry.ProjectConfig{
		{Name: "alpha", WorkingDir: t.TempDir()},
		{Name: "beta", WorkingDir: t.TempDir()},
	}
	graph := buildDepsGraph(projects)
	if len(graph) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(graph))
	}
	for _, e := range graph {
		if len(e.DependsOn) != 0 {
			t.Errorf("%s: expected no deps, got %v", e.Name, e.DependsOn)
		}
		if len(e.UsedBy) != 0 {
			t.Errorf("%s: expected no used_by, got %v", e.Name, e.UsedBy)
		}
	}
}

func TestListOrNone(t *testing.T) {
	if got := listOrNone(nil); got != "(none)" {
		t.Errorf("expected (none), got %q", got)
	}
	if got := listOrNone([]string{"a", "b"}); got != "a, b" {
		t.Errorf("expected 'a, b', got %q", got)
	}
}
