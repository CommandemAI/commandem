package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// Explicit fields win. Never apply a different agent family's model to an
// explicit agent; an omitted model then means that agent's own default.
func resolveRunRole(cfg registry.ProjectConfig, role roles.Role, agent, model string) roleRow {
	agent = strings.ToLower(strings.TrimSpace(agent))
	// Registry entries can lag roles set's manifest-only writes. Resolve from
	// the live manifest at each spawn, as the roles inspection verb does.
	if cfg.WorkingDir != "" {
		if manifest, err := registry.LoadManifest(cfg.WorkingDir); err == nil {
			cfg.Roles = manifest.Roles
		}
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: role preferences unavailable: %v\n", err)
	}
	b, source := roles.Resolve(cfg, prefs, role)
	if agent != "" {
		if agent != b.Agent {
			b.Model = ""
			b.Effort = ""
		}
		b.Agent = agent
	}
	if model != "" {
		b.Model = model
	}
	if agent != "" || model != "" {
		source = "explicit"
	}
	return roleRow{Role: role, Agent: b.Agent, Model: b.Model, Effort: b.Effort, Source: source}
}
func discloseRole(r roleRow, turn ...string) {
	label := ""
	if len(turn) > 0 {
		label = " (" + turn[0] + ")"
	}
	fmt.Fprintf(os.Stderr, "commandem: role %s -> %s (%s)%s\n", r.Role, (roles.Binding{Agent: r.Agent, Model: r.Model, Effort: r.Effort}).String(), r.Source, label)
}
func commandRole(cmd *cobra.Command, fallback roles.Role) (roles.Role, error) {
	value, _ := cmd.Flags().GetString("role")
	if value == "" {
		value = string(fallback)
	}
	role := roles.Role(value)
	if !role.Valid() {
		return role, fmt.Errorf("unknown role %q (super|worker|research|trivial)", value)
	}
	return role, nil
}

// A seam for fake providers; production routes first, then configures the
// selected provider's model instead of silently using its ambient default.
var routeRoleProvider = func(r roleRow) (llm.Provider, error) {
	_, _, err := llm.Route(llm.RoutePref{Prefer: r.Agent})
	if err != nil {
		return nil, err
	}
	return llm.ResolveConfigured(r.Agent, llm.QueryOptions{Model: r.Model, Effort: r.Effort})
}

func runnerRole(cfg registry.ProjectConfig, run *agents.AgentRun, autoExec bool) roleRow {
	role := roles.Role(run.Role)
	if role == "" {
		role = resolveTaskRole(cfg, "implement")
		if !autoExec {
			role = resolveTaskRole(cfg, "research")
		}
	}
	return resolveRunRole(cfg, role, run.Agent, run.Model)
}
func roleWorkerTurn(r roleRow, project, dir, effort string, mem int, allowWeb bool, allow []string) func(context.Context, string, string) (string, string, float64, error) {
	if effort == "" {
		effort = r.Effort
	}
	return func(ctx context.Context, task, resume string) (string, string, float64, error) {
		if r.Agent == "claude" {
			return agents.RunTurn(ctx, dir, task, "bypassPermissions", r.Model, effort, resume, mem, allowWeb, allow)
		}
		a, err := resolveAutopilotAgent(r.Agent)
		if err != nil {
			return "", "", 0, err
		}
		return agents.UnattendedTurn(ctx, a, project, dir, r.Model, effort, task, resume)
	}
}

func resolveTaskRole(cfg registry.ProjectConfig, kind string) roles.Role {
	if cfg.WorkingDir != "" {
		if manifest, err := registry.LoadManifest(cfg.WorkingDir); err == nil {
			cfg.RolesTasks = manifest.RolesTasks
		}
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: task preferences unavailable: %v\n", err)
	}
	return roles.ResolveTask(cfg, prefs, kind)
}
