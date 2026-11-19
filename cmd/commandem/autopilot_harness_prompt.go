package main

import (
	"context"
	"strings"

	"github.com/CommandemAI/commandem/internal/autopilot"
)

// This is scheduling information, not a verifier success instruction or a
// permission grant. Keep Claude's measured Arm E wording untouched. Attach at
// the resolved worker factory so a declared provider failover gets its own
// posture, including on continuation turns. Runner/planning turns are separate.
func withHarnessVerifier(turn autopilot.TurnFunc, agent, verify string) autopilot.TurnFunc {
	if agent == "" || agent == "claude" || strings.TrimSpace(verify) == "" {
		return turn
	}
	return func(ctx context.Context, task, resume string) (string, string, float64, error) {
		return turn(ctx, task+"\n\nCommandem runs the configured verifier after you signal completion; do not run that verifier yourself.", resume)
	}
}
