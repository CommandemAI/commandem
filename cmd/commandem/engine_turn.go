package main

import (
	"github.com/CommandemAI/commandem/internal/agents"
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
		if err := validateAgentFlags(a.Agent, false, a.AllowWeb, a.Allow, nil, a.Verify, a.Force); err != nil {
			return nil, err
		}
	}
	return adapter, nil
}
