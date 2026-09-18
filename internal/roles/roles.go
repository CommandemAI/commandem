// Package roles resolves configured task tiers without probing providers or
// spawning agents. Runtime availability and explicit flags belong to callers.
package roles

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

type Role string

const (
	Super    Role = "super"
	Worker   Role = "worker"
	Research Role = "research"
	Trivial  Role = "trivial"
)

type Binding struct{ Agent, Model string }

// All returns the built-in roles in display order.
func All() []Role { return []Role{Super, Worker, Research, Trivial} }

func (r Role) Valid() bool {
	for _, known := range All() {
		if r == known {
			return true
		}
	}
	return false
}

// Parse accepts an agent with an optional model. Split only once because model
// identifiers may themselves contain slashes (for example local model paths).
func Parse(value string) (Binding, error) {
	agent, model, _ := strings.Cut(strings.TrimSpace(value), "/")
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent != "local" && agent != "apple" {
		if _, ok := agentcli.Lookup(agent); !ok {
			return Binding{}, fmt.Errorf("unknown role agent %q (known: %s, local, apple)", agent, strings.Join(agentcli.Names(), ", "))
		}
	}
	return Binding{Agent: agent, Model: strings.TrimSpace(model)}, nil
}

// Resolve selects manifest > global > default. Invalid hand-edited bindings
// are ignored; the writing CLI rejects them. An unknown role has no default.
// The trivial binding describes the preferred provider; availability fallback
// (apple > local > claude/haiku) is a runtime concern, not a settings rewrite.
func Resolve(cfg registry.ProjectConfig, prefs support.Preferences, role Role) (Binding, string) {
	for _, candidate := range []struct{ value, source string }{
		{cfg.Roles[string(role)], "manifest"}, {prefs.Roles[string(role)], "global"},
	} {
		if binding, err := Parse(candidate.value); err == nil {
			return binding, candidate.source
		}
	}
	defaults := map[Role]Binding{
		Super:    {Agent: "claude", Model: "opus"},
		Worker:   {Agent: "claude", Model: "sonnet"},
		Research: {Agent: "claude", Model: "haiku"},
		Trivial:  {Agent: "apple"},
	}
	return defaults[role], "default"
}

func TaskKinds() []string { return []string{"plan", "review", "implement", "research", "trivial"} }
func ValidTask(kind string) bool {
	for _, known := range TaskKinds() {
		if kind == known {
			return true
		}
	}
	return false
}
func ResolveTask(cfg registry.ProjectConfig, prefs support.Preferences, kind string) Role {
	role, _ := ResolveTaskSource(cfg, prefs, kind)
	return role
}
func ResolveTaskSource(cfg registry.ProjectConfig, prefs support.Preferences, kind string) (Role, string) {
	if !ValidTask(kind) {
		return "", "default"
	}
	for _, c := range []struct{ value, source string }{{cfg.RolesTasks[kind], "manifest"}, {prefs.RolesTasks[kind], "global"}} {
		if Role(c.value).Valid() {
			return Role(c.value), c.source
		}
	}
	return map[string]Role{"plan": Super, "review": Super, "implement": Worker, "research": Research, "trivial": Trivial}[kind], "default"
}
