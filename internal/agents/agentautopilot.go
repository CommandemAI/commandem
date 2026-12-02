package agents

import (
	"context"
	"fmt"
	"os"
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
	return UnattendedTurnWithAccount(ctx, agent, project, workingDir, model, effort, task, resumeID, "", "")
}

// UnattendedTurnWithAccount is UnattendedTurn bound to one already-resolved
// provider Profile. account is the non-secret durable name; agentHome is the
// provider-owned runtime root. Resolution belongs to the command layer so an
// unknown Profile is refused before this execution seam is reached.
func UnattendedTurnWithAccount(ctx context.Context, agent TurnAgent, project, workingDir, model, effort, task, resumeID, account, agentHome string) (result, sessionID string, costUSD float64, err error) {
	return headlessAgentTurn(ctx, agent, project, workingDir, model, effort, task, resumeID, UnattendedAgentMode, account, agentHome)
}

// PlanAgentTurn preserves read-only planning for role-selected adapters.
func PlanAgentTurn(ctx context.Context, agent TurnAgent, project, workingDir, model, effort, task string) (string, string, float64, error) {
	return headlessAgentTurn(ctx, agent, project, workingDir, model, effort, task, "", "plan", "", "")
}

// PlanAgentTurnWithAccount is the profile-bound planning sibling used by the
// queued runner before an execution is approved.
func PlanAgentTurnWithAccount(ctx context.Context, agent TurnAgent, project, workingDir, model, effort, task, account, agentHome string) (string, string, float64, error) {
	return headlessAgentTurn(ctx, agent, project, workingDir, model, effort, task, "", "plan", account, agentHome)
}

// unattendedNoticeSink receives provider diagnostics an unattended turn would
// otherwise drop (this loop only reads message/result/error events). Antigravity
// auto-denies a tool that needs approval and still ends the turn with SUCCESS,
// so the denial exists only in its stderr diagnostic; without surfacing it a
// run that could never use its tools read as an ordinary quiet turn (live test
// 2026-11-05, finding 3). A var so tests can capture it.
var unattendedNoticeSink = func(text string) { fmt.Fprintln(os.Stderr, "commandem: "+text) }

// surfaceUnattendedNotice forwards only the notices that report a blocked or
// denied tool; session-start posture notices stay out of the run log.
func surfaceUnattendedNotice(agentName, text string) {
	if agentName == "antigravity" && (strings.HasPrefix(text, "Antigravity diagnostic") ||
		strings.HasPrefix(text, "Antigravity tool call denied")) {
		unattendedNoticeSink(antigravityRedactedNotice(text))
	}
}

func headlessAgentTurn(ctx context.Context, agent TurnAgent, project, workingDir, model, effort, task, resumeID, mode, account, agentHome string) (result, sessionID string, costUSD float64, err error) {
	// This adapter cannot receive the remaining per-turn dollar budget.
	// Refuse before any provider request, including a late ESCALATE/failover.
	if RunBudgetFrom(ctx) != nil {
		return "", "", 0, fmt.Errorf("%w: --max-budget-usd is not enforceable through agent %q: this adapter cannot enforce the remaining per-turn budget", ErrRunBudget, agent.Name())
	}

	if agent.Name() == "antigravity" {
		confined, cleanup, err := prepareAntigravitySeatbelt(ctx, agentHome, workingDir, mode)
		if err != nil {
			return "", "", 0, err
		}
		defer cleanup()
		ctx = confined
	}
	opts := ChatOpts{
		Project:       project,
		WorkingDir:    workingDir,
		AgentHome:     agentHome,
		Account:       account,
		AccountSource: "registry_home",
		Mode:          mode,
		Model:         model,
		Effort:        effort,
		Unattended:    true,
	}
	var text strings.Builder
	var turnErr string
	var finalError bool
	emit := func(e ChatEvent) {
		switch e.Event {
		case "message":
			if e.Role == "assistant" && e.Text != "" {
				if text.Len() > 0 {
					text.WriteString("\n")
				}
				text.WriteString(e.Text)
			}
		case "delta":
			if agent.Name() == "gemini" {
				text.WriteString(e.Text)
			}
		case "result":
			finalError = false
			costUSD = e.CostUSD
			// Token totals for the run receipt: cost is zero under a
			// subscription, so usage is the only size signal there.
			var cached *int64
			if e.CachedTokens != nil {
				v := int64(*e.CachedTokens)
				cached = &v
			}
			TallyFrom(ctx).AddUsage(int64(e.PromptTokens), cached, int64(e.OutputTokens))
			TallyFrom(ctx).SetActualModel(e.ActualModel)
		case "notice":
			surfaceUnattendedNotice(agent.Name(), e.Text)
		case "tool_result":
			ScreenForInjection(opts.Project, "tool_result", e.Text)
		case "error":
			finalError = true
			turnErr = e.Message
		}
	}
	sid, err := runAgentTurn(ctx, agent, opts, resumeID, task, emit)
	if ctx.Err() == nil {
		if err != nil {
			if detail := finalProviderDiagnostic(err); detail != "" {
				emitFinalAuthFailure(agent.Name(), opts, detail)
			}
		} else if finalError {
			emitFinalAuthFailure(agent.Name(), opts, turnErr)
		}
	}
	if err != nil {
		return text.String(), sid, costUSD, ClassifyQuotaError(agent.Name(), account, err)
	}
	if turnErr != "" {
		return text.String(), sid, costUSD, ClassifyQuotaError(agent.Name(), account,
			fmt.Errorf("%s: %s", agent.Name(), turnErr))
	}
	return text.String(), sid, costUSD, nil
}
