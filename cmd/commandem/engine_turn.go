package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// engineSurface names which execute seam is asking an engine to run.
type engineSurface string

const (
	engineSurfaceAutopilot engineSurface = "autopilot"
	engineSurfaceRunner    engineSurface = "runner"
	engineSurfaceApprove   engineSurface = "approve"
	engineSurfaceFanout    engineSurface = "fan-out"
)

type enginePhase int

const (
	enginePlan enginePhase = iota
	engineExecute
)

// engineAdmission is everything the pre-spawn checks need. Admission runs
// BEFORE any worktree, run record or spend exists.
type engineAdmission struct {
	Agent    string
	Surface  engineSurface
	Phase    enginePhase
	AllowWeb bool
	Allow    []string
	Verify   string
	Force    bool
	// BudgetCapUSD is an EXPLICITLY requested dollar cap (0 = none asked for).
	BudgetCapUSD float64
	// Preadmitted skips only the verify-floor check, for a seam whose caller
	// already admitted the same run with its real verifier.
	Preadmitted bool
}

// admitFallbackRows admits every row of a resolved limits.failover chain whose
// engine differs from the primary's, with the real surface, verifier and cap
// of the run. Without this a claude worker that hits quota could continue on
// goose or a verify-less codex that the primary route would have refused
// (audit H2): worker turns are built Preadmitted and skip the primary checks.
func admitFallbackRows(primary roleRow, rows []roleRow, a engineAdmission) error {
	for _, r := range rows {
		if strings.EqualFold(r.Agent, primary.Agent) {
			continue
		}
		fa := a
		fa.Agent, fa.Preadmitted = r.Agent, false
		if _, err := admitEngine(fa); err != nil {
			return fmt.Errorf("limits.failover to %s: %w", r.Agent, err)
		}
	}
	return nil
}

// admitEngine is the one place the pre-spawn rules for an unattended engine
// live. It returns the turn adapter (nil means claude).
func admitEngine(a engineAdmission) (agents.TurnAgent, error) {
	adapter, err := resolveAutopilotAgent(a.Agent)
	if err != nil {
		return nil, err
	}
	// A Preadmitted turn was already checked against the surface it was really
	// asked from (a worker turn is always built as fan-out even under
	// autopilot, which allows a verified goose/antigravity run).
	if !a.Preadmitted {
		if err := refuseUnverifiedSandboxEngine(a.Agent, a.Surface); err != nil {
			return nil, err
		}
	}
	if a.Phase == engineExecute {
		if err := refuseDollarCapForCostlessEngine(a.Agent, a.BudgetCapUSD); err != nil {
			return nil, err
		}
		if err := refuseToollessUnattended(a.Agent); err != nil {
			return nil, err
		}
		// Preadmitted waives ONLY the verify requirement (force=true here): the
		// caller admitted this exact route with its real verifier. Every other
		// rule, including the claude-only flags being inert for another engine,
		// still applies.
		if err := validateAgentFlags(a.Agent, false, a.AllowWeb, a.Allow, nil, a.Verify, a.Force || a.Preadmitted); err != nil {
			return nil, err
		}
	}
	return adapter, nil
}

// engineTurnSpec describes one engine binding for the shared turn seam.
type engineTurnSpec struct {
	Row      roleRow
	Project  string
	Surface  engineSurface
	Phase    enginePhase
	Verify   string
	Force    bool
	AllowWeb bool
	Allow    []string
	// Preadmitted: see engineAdmission.Preadmitted.
	Preadmitted bool
	// BudgetCapUSD: see engineAdmission.
	BudgetCapUSD float64
}

// engineTurn builds every provider turn the unattended seams run. It is the
// only place that chooses between the claude path and a TurnAgent adapter, so
// a new engine rule lands once. Posture is what the turn is actually run as.
type engineTurn struct {
	spec    engineTurnSpec
	adapter agents.TurnAgent // nil means claude
	Posture agents.EnginePosture
}

// newEngineTurn admits the engine (before any worktree, run record or spend)
// and returns the builder. claudeMode is what the claude path will be handed;
// it only affects the returned posture.
func newEngineTurn(spec engineTurnSpec, claudeMode string) (*engineTurn, error) {
	adapter, err := admitEngine(engineAdmission{Agent: spec.Row.Agent, Surface: spec.Surface, Phase: spec.Phase,
		AllowWeb: spec.AllowWeb, Allow: spec.Allow, Verify: spec.Verify, Force: spec.Force, Preadmitted: spec.Preadmitted,
		BudgetCapUSD: spec.BudgetCapUSD})
	if err != nil {
		return nil, err
	}
	posture := agents.PostureFor(spec.Row.Agent, spec.Phase == enginePlan, claudeMode)
	if spec.Surface == engineSurfaceRunner || spec.Surface == engineSurfaceApprove {
		// One provider invocation per phase, no autopilot loop: no turn cap exists.
		posture = posture.SingleInvocation()
	}
	return &engineTurn{spec: spec, adapter: adapter, Posture: posture}, nil
}

func (e *engineTurn) effort(effort string) string {
	if effort == "" {
		return e.spec.Row.Effort
	}
	return effort
}

// Plan runs one read-only planning turn.
func (e *engineTurn) Plan(ctx context.Context, dir, task, model, effort string, mem int) (string, float64, error) {
	r := e.spec.Row
	if e.adapter != nil {
		out, _, cost, err := agents.PlanAgentTurnWithAccount(ctx, e.adapter, e.spec.Project, dir, model, effort, task, r.Account, r.accountHome)
		return out, cost, err
	}
	return agents.PlanWithAccount(ctx, dir, task, model, effort, mem, r.Account, r.accountHome)
}

// Execute runs one queued-run execute turn (runner). A claude resume keeps
// the stored mode and the persistent-session path.
func (e *engineTurn) Execute(ctx context.Context, dir, task, mode, model, effort, resume string, mem int) (string, string, float64, error) {
	r := e.spec.Row
	if e.adapter != nil {
		return agents.UnattendedTurnWithAccount(ctx, e.adapter, e.spec.Project, dir, model, effort, task, resume, r.Account, r.accountHome)
	}
	if resume != "" {
		return agents.RunTurnWithAccount(ctx, dir, task, mode, model, effort, resume, mem, false, nil, r.Account, r.accountHome)
	}
	return agents.ExecuteTurnWithAccount(ctx, dir, task, mode, model, effort, mem, r.Account, r.accountHome)
}

// Approved runs the turn of a human-approved run: claude's stored default
// mode upgrades to acceptEdits (agents.ApprovedExecuteMode).
func (e *engineTurn) Approved(dir, mode, effort string, mem int) autopilot.TurnFunc {
	r := e.spec.Row
	return func(ctx context.Context, task, resume string) (string, string, float64, error) {
		if e.adapter != nil {
			return agents.UnattendedTurnWithAccount(ctx, e.adapter, e.spec.Project, dir, r.Model, effort, task, resume, r.Account, r.accountHome)
		}
		return agents.ExecuteTurnWithAccount(ctx, dir, task, agents.ApprovedExecuteMode(mode), r.Model, effort, mem, r.Account, r.accountHome)
	}
}

// Worker runs a fan-out / autopilot-style worker turn: claude under
// bypassPermissions behind the deny-list floor, any other engine under its
// native unattended mode.
func (e *engineTurn) Worker(dir, effort string, mem int) autopilot.TurnFunc {
	r := e.spec.Row
	return func(ctx context.Context, task, resume string) (string, string, float64, error) {
		ctx = autopilotProviderBudget(ctx, r.Agent)
		if e.adapter == nil {
			return agents.RunTurnWithAccount(ctx, dir, task, "bypassPermissions", r.Model, e.effort(effort), resume, mem, e.spec.AllowWeb, e.spec.Allow, r.Account, r.accountHome)
		}
		return agents.UnattendedTurnWithAccount(ctx, e.adapter, e.spec.Project, dir, r.Model, e.effort(effort), task, resume, r.Account, r.accountHome)
	}
}

// engineMechanismLine says, in plain words, what really confines an engine's
// unattended worker. It is derived from the one posture table so the prompt an
// owner confirms cannot claim a floor the engine does not have.
func engineMechanismLine(agent string) string {
	p := agents.PostureFor(agent, false, "bypassPermissions")
	switch p.Enforcement {
	case "deny_list":
		return fmt.Sprintf("%s: every tool auto-approved (%s) behind the deny-by-name egress floor (best effort, a wrapper can slip past it).", p.Engine, p.ModeUsed)
	case "agent_sandbox":
		return fmt.Sprintf("%s: runs under its own native sandbox (mode %s). The claude deny-list floor does not apply; the --verify gate is required.", p.Engine, p.ModeUsed)
	case "kernel_sandbox":
		return fmt.Sprintf("%s: Commandem's macOS seatbelt confines worker writes to the workspace, provider state and private scratch (mode %s). Network egress is not confined by this profile; the --verify gate is required.", p.Engine, p.ModeUsed)
	case "none":
		return fmt.Sprintf("%s: NO sandbox and no tool floor (mode %s). Only the --verify gate guards it.", p.Engine, p.ModeUsed)
	}
	return fmt.Sprintf("%s: confinement is NOT verified (mode %s). Only the --verify gate guards it.", p.Engine, p.ModeUsed)
}

// printFanoutConfirm prints the confirmation header for a fan-out. An
// all-claude roster keeps the original three lines byte for byte; any other
// roster names each distinct engine's real mechanism instead.
func printFanoutConfirm(engines []string, claudeLines [3]string, count, fanout int, scope string) {
	allClaude := true
	seen := map[string]bool{}
	var distinct []string
	for _, e := range engines {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			e = "claude"
		}
		if e != "claude" {
			allClaude = false
		}
		if !seen[e] {
			seen[e] = true
			distinct = append(distinct, e)
		}
	}
	if allClaude {
		for _, l := range claudeLines {
			fmt.Println(l)
		}
		return
	}
	fmt.Printf("\ncommandem: this runs %d UNATTENDED agents (up to %d at once)%s. Each runs in an isolated\n", count, fanout, scope)
	fmt.Println("  worktree branch you review afterward. What confines each engine:")
	for _, e := range distinct {
		fmt.Println("  - " + engineMechanismLine(e))
	}
}

// refuseUnverifiedSandboxEngine admits Antigravity workers only when the OS
// write wall is available. Goose remains limited to standalone autopilot.
func refuseUnverifiedSandboxEngine(agent string, surface engineSurface) error {
	n := strings.ToLower(strings.TrimSpace(agent))
	switch n {
	case "goose":
		if surface != engineSurfaceAutopilot {
			return fmt.Errorf("--agent goose is refused in %s runs: goose has no sandbox (it can write outside the working directory). Run it one at a time with `commandem autopilot <project> <goal> --agent goose --verify <cmd>`, or use claude, codex or gemini here", surface)
		}
	case "antigravity":
		if !sandbox.Available() {
			return fmt.Errorf("--agent antigravity is refused in %s runs: Antigravity workers require macOS seatbelt (sandbox-exec)", surface)
		}
	}
	return nil
}

// refuseDollarCapForCostlessEngine is owner decision D1 (2026-11-12). A dollar
// cap on an engine that reports no cost could never trip, so it is refused
// rather than accepted and left inert. Only an explicit cap is refused.
func refuseDollarCapForCostlessEngine(agent string, capUSD float64) error {
	if capUSD <= 0 || agents.PostureFor(agent, false, "").CostReported == "yes" {
		return nil
	}
	n := strings.ToLower(strings.TrimSpace(agent))
	return fmt.Errorf("--max-budget-usd: %s does not report what it spends, so a dollar cap could never stop it. Limit it with --max-turns instead", n)
}
