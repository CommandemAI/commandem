package main

// op_route_theater_test.go is theater synergy #5's own authorization-time
// unit test: opRouteResolveRole must insert the theater layer (manifest >
// theater > global > default) exactly as roles.ResolveForTheater resolves
// it, using ONLY already-loaded cfg/prefs/lane data -- no provider I/O, so
// this needs none of the heavy catalog/Profile fixtures op_route_
// authorization_test.go's opCaptureLaneRoute tests require.

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestOpRouteResolveRoleAppliesTheaterLayer(t *testing.T) {
	prefs := support.Preferences{
		Roles: map[string]string{"worker": "claude/sonnet"},
		RolesByTheater: map[string]map[string]string{
			"web-presence": {"worker": "codex/gpt-5"},
		},
	}
	cfg := registry.ProjectConfig{Name: "demo"}

	// A lane with no explicit Agent/Model (so role resolution actually
	// picks the agent/model) and a Theater matching a declared binding:
	// the theater wins over global.
	row := opRouteResolveRole(cfg, prefs, operation.Lane{Task: "ship it", Theater: "web-presence"})
	if row.Agent != "codex" || row.Model != "gpt-5" || row.Source != "theater:web-presence" {
		t.Fatalf("theater-routed lane: %+v", row)
	}

	// No Theater on the lane at all: falls back to global, byte-identical
	// to this function's pre-theater behavior.
	row = opRouteResolveRole(cfg, prefs, operation.Lane{Task: "ship it"})
	if row.Agent != "claude" || row.Model != "sonnet" || row.Source != "global" {
		t.Fatalf("no-theater lane: %+v", row)
	}

	// The project's own manifest override still wins over the theater --
	// "a theater's declared agent/model/effort routes lanes WITHOUT their
	// own project override" (DESIGN.md section 5), never the reverse.
	cfg.Roles = map[string]string{"worker": "gemini/flash"}
	row = opRouteResolveRole(cfg, prefs, operation.Lane{Task: "ship it", Theater: "web-presence"})
	if row.Agent != "gemini" || row.Model != "flash" || row.Source != "manifest" {
		t.Fatalf("manifest-over-theater lane: %+v", row)
	}

	// An explicit lane Agent/Model (the project's own `agent =` manifest
	// field, carried through opCandidates as Candidate.Agent) still wins
	// outright, marked "explicit" -- the theater layer never overrides an
	// already-decided dispatch target.
	cfg.Roles = nil
	row = opRouteResolveRole(cfg, prefs, operation.Lane{Task: "ship it", Theater: "web-presence", Agent: "gemini", Model: "pro"})
	if row.Agent != "gemini" || row.Model != "pro" || row.Source != "explicit" {
		t.Fatalf("explicit-over-theater lane: %+v", row)
	}
}
