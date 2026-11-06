package main

import (
	"context"

	"github.com/CommandemAI/commandem/internal/agents"
)

type autopilotBudgetKey struct{}

// One ledger per loop turn uses the current effective cap, including owner
// overrides, while unknown-cost refusals remain sticky across subsequent turns.
// Retries/failover within that turn share the same ledger.
func autopilotBudgetContexts() func(context.Context, float64, float64) context.Context {
	unreported := 0
	return func(ctx context.Context, capUSD, spentUSD float64) context.Context {
		if capUSD <= 0 {
			return ctx
		}
		b := agents.NewRunBudget(capUSD, spentUSD, unreported, func(_ float64, u int) { unreported = u })
		return context.WithValue(ctx, autopilotBudgetKey{}, b)
	}
}

func autopilotProviderBudget(ctx context.Context, agent string) context.Context {
	// Other providers retain the explicitly disclosed advisory-cap contract.
	// Do not strip or alter an independently supplied hard RunBudget context.
	if agent == "claude" {
		if b, ok := ctx.Value(autopilotBudgetKey{}).(*agents.RunBudget); ok {
			return agents.WithRunBudget(ctx, b)
		}
	}
	return ctx
}
