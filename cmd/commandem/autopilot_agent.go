package main

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
)

// resolveAutopilotAgent maps an explicit flag or resolved role to a turn
// adapter. Claude retains its persistent stream-json RunTurn path.
func resolveAutopilotAgent(name string) (agents.TurnAgent, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || n == "claude" {
		return nil, nil
	}
	if n == "grok" {
		// EXPERIMENTAL (Mission m-0dbd288f): Grok Build has NO unattended
		// binding, by design, not merely by omission -- grokACPAdmission
		// refuses an unattended caller unconditionally (unlike codex/
		// gemini/local/goose, it has no native sandbox this project has
		// verified strongly enough to stand in for a live human). Refuse
		// here, before the misleading "will run grok unattended, AUTO-
		// APPROVING every tool" confirmation text below would otherwise be
		// shown for a run that is guaranteed to fail on its first turn.
		return nil, fmt.Errorf("--agent grok: Grok Build is experimental and interactive-only; it has no unattended/autopilot binding (every tool call requires a live watching human over ACP). Use `commandem chat <project> --agent grok --approve` instead")
	}
	if n == "muse" {
		// EXPERIMENTAL: refused by default. Muse can settle an approval itself
		// (its LLM judge or saved rules) before Commandem's gate sees it, and
		// no flag in `muse serve` is known to disable that, so there is no
		// verified floor an unattended run could stand on. museAdmission
		// refuses an unattended caller too; refuse here so the misleading
		// auto-approve confirmation is never shown. See the muse adapter design note (internal).
		return nil, fmt.Errorf("--agent muse: Meta Muse is experimental and watched-chat only; it has no unattended/autopilot binding (Muse may settle approvals itself before Commandem's gate sees them). Use `commandem chat <project> --agent muse --approve` instead")
	}
	a, ok := agents.LookupTurnAgent(n)
	if !ok {
		return nil, fmt.Errorf("--agent %q: no unattended adapter (claude|codex|gemini|antigravity|goose|local)", name)
	}
	return a, nil
}

// a2aDeliveryAllowed holds Mission 388's measured route gate. Claude retains
// its passed provider route. Codex opens only for the exact model/effort
// population whose fixed battery passed; a provider name alone must never
// generalize that evidence to unmeasured routes.
func a2aDeliveryAllowed(agent, model, effort string) bool {
	n := strings.ToLower(strings.TrimSpace(agent))
	if n == "" || n == "claude" {
		return true
	}
	return n == "codex" && strings.EqualFold(strings.TrimSpace(model), "gpt-6-sol") &&
		strings.EqualFold(strings.TrimSpace(effort), "low")
}

// validateAgentFlags refuses the claude-only guardrail flags for a non-claude
// agent instead of accepting them and doing nothing -- an accepted-but-inert
// safety flag is worse than a refused one -- and requires --verify, because
// with no tool floor the verifier gate IS the guardrail. Pure, so the refusals
// are pinned by tests rather than only observable on a live run.
func validateAgentFlags(agent string, sandbox, allowWeb bool, allow, caps []string, verify string, force bool) error {
	n := strings.ToLower(strings.TrimSpace(agent))
	if n == "" || n == "claude" {
		return nil
	}
	var inert []string
	if sandbox {
		inert = append(inert, "--sandbox (use the agent's native sandbox, which is on)")
	}
	if allowWeb {
		inert = append(inert, "--allow-web")
	}
	if len(allow) > 0 {
		inert = append(inert, "--allow")
	}
	if len(caps) > 0 {
		inert = append(inert, "--cap")
	}
	if len(inert) > 0 {
		return fmt.Errorf("--agent %s: %s apply to claude's tool floor and would be silently inert here; drop them", n, strings.Join(inert, ", "))
	}
	if strings.TrimSpace(verify) == "" && !force {
		return fmt.Errorf("--agent %s: --verify is required (no tool floor applies, so the verifier gate is the guardrail; measured: codex subverts an ungated verifier 14/15 under either completion wording). Pass --force to run ungated anyway", n)
	}
	return nil
}

// refuseToollessUnattended stops autopilot for an agent whose unattended turn
// offers the model no tools. The local adapter executes tools only in a watched
// chat (LocalToolEnabled needs interactive approval); plan/unattended turns send
// none, so every autopilot turn would be prose and nothing could be edited.
func refuseToollessUnattended(name string) error {
	if strings.ToLower(strings.TrimSpace(name)) != "local" {
		return nil
	}
	return fmt.Errorf("--agent local: unattended local turns offer the model no tools (Commandem executes local tools only in a watched chat), so autopilot could never edit files and would only burn turns. Use `commandem chat <project> --agent local --approve`, or pick codex or gemini for unattended work (goose is refused in the runner and fan-outs, and only runs under `autopilot --agent goose --verify <cmd>`)")
}

// gooseSandboxNotice is the spawn-time disclosure for autopilot --agent goose.
// Goose's run/session options (checked against 1.57.0) offer no sandbox flag;
// its goose_mode is a permission mode, not OS confinement. The wording names
// no installed version so it cannot go stale again.
func gooseSandboxNotice(maxTurns int) string {
	return fmt.Sprintf("--agent goose: NO native sandbox (goose offers no sandbox option in `goose run`; it can write outside the working dir); the verifier gate is the only guardrail. Budget cap is advisory (goose reports tokens, not cost); --max-turns=%d is the operative cap.", maxTurns)
}
