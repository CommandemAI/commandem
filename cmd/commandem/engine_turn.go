package main

import (
	"context"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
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
	// Preadmitted skips only the verify-floor check, for a seam whose caller
	// already admitted the same run with its real verifier.
	Preadmitted bool
}

// admitEngine is the one place the pre-spawn rules for an unattended engine
// live. It returns the turn adapter (nil means claude).
func admitEngine(a engineAdmission) (agents.TurnAgent, error) {
	adapter, err := resolveAutopilotAgent(a.Agent)
	if err != nil {
		return nil, err
	}
	if a.Phase == engineExecute {
		if err := refuseToollessUnattended(a.Agent); err != nil {
			return nil, err
		}
		if a.Preadmitted {
			return adapter, nil
		}
		if err := validateAgentFlags(a.Agent, false, a.AllowWeb, a.Allow, nil, a.Verify, a.Force); err != nil {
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
		AllowWeb: spec.AllowWeb, Allow: spec.Allow, Verify: spec.Verify, Force: spec.Force, Preadmitted: spec.Preadmitted})
	if err != nil {
		return nil, err
	}
	return &engineTurn{spec: spec, adapter: adapter,
		Posture: agents.PostureFor(spec.Row.Agent, spec.Phase == enginePlan, claudeMode)}, nil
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
