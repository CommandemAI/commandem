package agents

import (
	"context"
	"fmt"
	"strings"
)

// UnattendedAgentMode is the permission mode an unattended caller hands a
// resume-per-turn adapter. It maps to each agent's NATIVE sandbox (codex
// workspace-write, which blocks network at the kernel; the gemini/local
// seatbelt), never to the vendor's full-access mode. Chosen explicitly rather
// than "bypassPermissions"+cap so the guardrail does not depend on an env
// marker the parent process does not carry (see ChatOpts.Unattended).
const UnattendedAgentMode = "acceptEdits"

// UnattendedTurn adapts a resume-per-turn TurnAgent (codex, gemini, local,
// ...) to autopilot's TurnFunc shape: run ONE headless turn in workingDir and
// return the assistant's text, the session id to resume next turn, and the
// cost the agent reported.
//
// This is the seam that makes the unattended runtime agent-agnostic. Before
// it, cmd/commandem/autopilot.go built its turn from agents.RunTurn (claude)
// unconditionally while the adapters below already had live-verified
// per-agent sandbox parity in interactive chat -- the "unattended stays
// claude-only because --disallowedTools does not port" doctrine had gone
// stale the day that parity shipped. Everything downstream of the TurnFunc
// (sentinel, --verify + pristine tests, --worktree, kill, caps, receipts,
// steer and the A2A placement seam) inherits unchanged. A2A delivery itself
// remains provider-gated by the command layer until each vendor battery passes.
//
// The result string is the CONCATENATED assistant messages of the turn, not
// the terminal result event: codex's turn.completed carries no text, and the
// loop's ContainsSentinel/ContainsBlocked read the string this returns.
//
// Cost is whatever the adapter reports on its result event; codex under a
// subscription reports none, so --max-budget-usd cannot bound such a run and
// --max-turns is the operative cap (disclosed by the caller).
func UnattendedTurn(ctx context.Context, agent TurnAgent, project, workingDir, model, effort, task, resumeID string) (result, sessionID string, costUSD float64, err error) {
	return headlessAgentTurn(ctx, agent, project, workingDir, model, effort, task, resumeID, UnattendedAgentMode)
}

// PlanAgentTurn preserves read-only planning for role-selected adapters.
func PlanAgentTurn(ctx context.Context, agent TurnAgent, project, workingDir, model, effort, task string) (string, string, float64, error) {
	return headlessAgentTurn(ctx, agent, project, workingDir, model, effort, task, "", "plan")
}

func headlessAgentTurn(ctx context.Context, agent TurnAgent, project, workingDir, model, effort, task, resumeID, mode string) (result, sessionID string, costUSD float64, err error) {
	opts := ChatOpts{
		Project:    project,
		WorkingDir: workingDir,
		Mode:       mode,
		Model:      model,
		Effort:     effort,
		Unattended: true,
	}
	var text strings.Builder
	var turnErr string
	emit := func(e ChatEvent) {
		switch e.Event {
		case "message":
			if e.Role == "assistant" && e.Text != "" {
				if text.Len() > 0 {
					text.WriteString("\n")
				}
				text.WriteString(e.Text)
			}
		case "result":
			costUSD = e.CostUSD
		case "error":
			turnErr = e.Message
		}
	}
	sid, err := runAgentTurn(ctx, agent, opts, resumeID, task, emit)
	if err != nil {
		return text.String(), sid, costUSD, err
	}
	if turnErr != "" {
		return text.String(), sid, costUSD, fmt.Errorf("%s: %s", agent.Name(), turnErr)
	}
	return text.String(), sid, costUSD, nil
}
