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
