package correction

import (
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func cfgs() []registry.ProjectConfig {
	no := false
	return []registry.ProjectConfig{
		{Name: "Commandem"},
		{Name: "Commandem-claude-5", Tags: []string{"agent-worktree"}},
		{Name: "Pathem"},
		{Name: "Secret", Memory: registry.MemoryConfig{Share: &no}},
		{Name: "Secret-claude-1", Tags: []string{"agent-worktree"}},
	}
}

func TestWorkbenchMapsToBase(t *testing.T) {
	p, err := Resolve(cfgs(), "Commandem-claude-5", false)
	if err != nil || p.Base != "Commandem" {
		t.Fatalf("base = %q err=%v, want Commandem", p.Base, err)
	}
}

func TestProjectScopeStaysInFamily(t *testing.T) {
	p, _ := Resolve(cfgs(), "Commandem", false)
	want := []string{"Commandem", "Commandem-claude-5"}
	if !reflect.DeepEqual(p.Recipients, want) || p.Scope != ScopeProject {
		t.Fatalf("got %+v want %v", p, want)
	}
}

func TestFleetReachesOtherProjectsButNotPrivate(t *testing.T) {
	p, _ := Resolve(cfgs(), "Commandem-claude-5", true)
	got := strings.Join(p.Recipients, ",")
	if got != "Commandem,Commandem-claude-5,Pathem" || p.Scope != ScopeFleet {
		t.Fatalf("got %s (%s)", got, p.Scope)
	}
}

func TestPrivateProjectNeverLeaves(t *testing.T) {
	if _, err := Resolve(cfgs(), "Secret-claude-1", true); err == nil {
		t.Fatal("fleet correction from a non-sharing project must be refused")
	}
	p, err := Resolve(cfgs(), "Secret-claude-1", false)
	if err != nil || p.Scope != ScopePrivate || strings.Join(p.Recipients, ",") != "Secret,Secret-claude-1" {
		t.Fatalf("got %+v err=%v", p, err)
	}
}

func TestUnknownSourceFailsClosed(t *testing.T) {
	if _, err := Resolve(cfgs(), "Nope", true); err == nil {
		t.Fatal("unregistered source must not route")
	}
}
