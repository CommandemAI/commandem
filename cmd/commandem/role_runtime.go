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
			b.Account = ""
			b.FallbackAccount = ""
		}
		b.Agent = agent
	}
	if model != "" {
		b.Model = model
	}
	if agent != "" || model != "" {
		source = "explicit"
	}
	return roleRow{Role: role, Agent: b.Agent, Model: b.Model, Effort: b.Effort,
		Account: b.Account, FallbackAccount: b.FallbackAccount, Source: source}
}
func discloseRole(r roleRow, turn ...string) {
	label := ""
	if len(turn) > 0 {
		label = " (" + turn[0] + ")"
	}
	fmt.Fprintf(os.Stderr, "commandem: role %s -> %s (%s)%s\n", r.Role,
		(roles.Binding{Agent: r.Agent, Model: r.Model, Effort: r.Effort, Account: r.Account, FallbackAccount: r.FallbackAccount}).String(), r.Source, label)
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

// runVerificationFloor names whether an unattended execution has a real
// post-run verifier. A frozen Gate is at least as strong a floor as --verify:
// it evaluates its reviewed checks after execution and records the result.
// The returned string is an authorization marker only; callers retain the
// actual command separately and must never try to execute this marker.
func runVerificationFloor(run *agents.AgentRun, fallback string) string {
	if strings.TrimSpace(run.VerifyCmd) != "" {
		return run.VerifyCmd
	}
	if run.GateContract != nil && strings.TrimSpace(run.GateContractRevision) != "" {
		return "frozen-gate:" + run.GateContractRevision
	}
	return fallback
}

// A seam for fake providers; production routes first, then configures the
// selected provider's model instead of silently using its ambient default.
func configuredRoleProvider(r roleRow) (llm.Provider, error) {
	if r.Role == roles.Trivial && r.Agent == "apple" {
		for _, agent := range []string{"apple", "local", "claude"} {
			opts := llm.QueryOptions{}
			if agent == "claude" {
				opts.Model, opts.Effort = "haiku", "low"
			}
			p, err := llm.ResolveConfigured(agent, opts)
			if err == nil && (agent == "claude" || p.Available()) {
				if agent != "apple" {
					fmt.Fprintf(os.Stderr, "commandem: trivial provider unavailable; using %s/%s\n", agent, opts.Model)
				}
				return p, nil
			}
		}
		return nil, fmt.Errorf("no trivial provider available (apple, local, claude/haiku)")
	}
	return llm.ResolveConfigured(r.Agent, llm.QueryOptions{Model: r.Model, Effort: r.Effort, Account: r.Account})
}

var routeRoleProvider = func(r roleRow) (llm.Provider, error) {
	p, err := configuredRoleProvider(r)
	if err != nil {
		return nil, err
	}
	if !p.Available() {
		return nil, fmt.Errorf("role %s provider %s unavailable", r.Role, p.Name())
	}
	return p, nil
}

func runnerRole(cfg registry.ProjectConfig, run *agents.AgentRun, autoExec bool) roleRow {
	role := roles.Role(run.Role)
	if role == "" {
		role = resolveTaskRole(cfg, "implement")
		if !autoExec {
			role = resolveTaskRole(cfg, "research")
		}
	}
	kind := "implement"
	if !autoExec {
		kind = "research"
	}
	if run.Role != "" {
		row := resolveRunRole(cfg, role, run.Agent, run.Model)
		// A queued run is the durable record of the route the operator
		// reviewed. Do not let a later role/default change replace its
		// explicitly stored effort at execution time.
		if run.Effort != "" {
			row.Effort = run.Effort
		}
		if role == roles.Trivial && row.Effort == "" {
			row.Effort = "low"
		}
		return row
	}
	return resolveTaskRunRole(cfg, kind, run.Task, run.Agent, run.Model, "")
}
func roleWorkerTurn(r roleRow, project, dir, effort string, mem int, allowWeb bool, allow []string) func(context.Context, string, string) (string, string, float64, error) {
	return func(ctx context.Context, task, resume string) (string, string, float64, error) {
		// Callers admitted this exact route (with its real verifier) before any
		// worktree or run record existed; here we only resolve the engine.
		et, err := newEngineTurn(engineTurnSpec{Row: r, Project: project, Surface: engineSurfaceFanout, Phase: engineExecute,
			AllowWeb: allowWeb, Allow: allow, Preadmitted: true}, "bypassPermissions")
		if err != nil {
			return "", "", 0, err
		}
		return et.Worker(dir, effort, mem)(ctx, task, resume)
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

// resolveTaskRunRole keeps explicit invocations intact and scores only the
// task itself, before runtime envelopes add instructions and context.
func resolveTaskRunRole(cfg registry.ProjectConfig, kind, task, agent, model, explicitRole string) roleRow {
	role := resolveTaskRole(cfg, kind)
	if explicitRole != "" {
		role = roles.Role(explicitRole)
	}
	if role != roles.Super || agent != "" || model != "" || explicitRole != "" || strings.TrimSpace(task) == "" {
		return resolveRunRole(cfg, role, agent, model)
	}
	if cfg.WorkingDir != "" {
		if live, err := registry.LoadManifest(cfg.WorkingDir); err == nil {
			cfg.RolesSuperFloor = live.RolesSuperFloor
		}
	}
	prefs, _ := support.LoadPreferences()
	estimate := llm.EstimateComplexity(task)
	next, effort, reason := roles.Demote(role, estimate.Tier, kind, roles.SuperFloor(cfg, prefs))
	row := resolveRunRole(cfg, next, "", "")
	if next != role {
		if effort != "" {
			row.Effort = effort
		}
		fmt.Fprintf(os.Stderr, "commandem: role super demoted to %s (%s: %s); pass --role super to insist\n", next, estimate.Tier, reason)
		agents.AuditRoleRouting(cfg.Name, "demote", fmt.Sprintf("super -> %s (%s: %s)", next, estimate.Tier, reason))
	}
	return row
}

// Review judges only qualify for demotion when the actual patch has fewer
// than 20 changed lines. Context and file headers are not changed lines.
func reviewRole(cfg registry.ProjectConfig, diff, explicitRole string) roleRow {
	if explicitRole != "" {
		return resolveRunRole(cfg, roles.Role(explicitRole), "", "")
	}
	changed := 0
	for _, line := range strings.Split(diff, "\n") {
		if (strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++")) ||
			(strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---")) {
			changed++
		}
	}
	if changed == 0 || changed >= 20 {
		return resolveRunRole(cfg, resolveTaskRole(cfg, "review"), "", "")
	}
	return resolveTaskRunRole(cfg, "review", "review this small change\n"+diff, "", "", explicitRole)
}

func explicitCommandRole(cmd *cobra.Command) string {
	if cmd.Flags().Changed("role") {
		value, _ := cmd.Flags().GetString("role")
		return value
	}
	return ""
}

// Escalation inherits the run's permission floor and verifies a non-Claude
// destination before spending. Each call creates a fresh super turn.
func roleEscalation(cfg registry.ProjectConfig, dir, verify string, mem int, allowWeb bool, allow []string, account string) func(context.Context, string, string) (string, string, float64, error) {
	return func(ctx context.Context, task, resume string) (string, string, float64, error) {
		r := resolveRunRole(cfg, roles.Super, "", "")
		var err error
		r, err = bindDispatchAccount(r, account)
		if err != nil {
			return "", "", 0, fmt.Errorf("super Profile: %w", err)
		}
		if _, err := admitEngine(engineAdmission{Agent: r.Agent, Surface: engineSurfaceFanout, Phase: engineExecute,
			AllowWeb: allowWeb, Allow: allow, Verify: verify}); err != nil {
			return "", "", 0, err
		}
		fmt.Fprintln(os.Stderr, "commandem: worker requested escalation; running one super turn, then returning to worker")
		discloseRole(r, "escalate")
		agents.AuditRoleRouting(cfg.Name, "escalate", "worker requested one super turn")
		return roleWorkerTurn(r, cfg.Name, dir, r.Effort, mem, allowWeb, allow)(ctx, task, "")
	}
}

// The on-device provider has no file-editing turn adapter. Preserve the
// trivial role while falling back to its documented capable runtime tier.
func executionRole(r roleRow) roleRow {
	if r.Role == roles.Trivial && r.Agent == "apple" && r.Source != "explicit" {
		fmt.Fprintln(os.Stderr, "commandem: trivial on-device binding has no tool adapter; using claude/haiku@low for this agent turn")
		r.Agent, r.Model, r.Effort = "claude", "haiku", "low"
	}
	return r
}
