package main

import (
	"fmt"

	"github.com/CommandemAI/commandem/internal/evaluator"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
)

// resolveEvaluatorLLM is injectable so the Profile/model/effort handoff is
// proven without spending a provider turn.
var resolveEvaluatorLLM = llm.ResolveConfigured

// runIndependentEvaluation resolves one explicit evaluator seat and performs
// one stateless query. The caller must bind the roleRow's account first; live
// autopilot flag/config wiring is a separate slice.
func runIndependentEvaluation(cfg registry.ProjectConfig, seat roleRow, goal, evidence string) (evaluator.Result, error) {
	opts := llm.QueryOptions{
		Model: seat.Model, Effort: seat.Effort, Account: seat.Account,
		Project: cfg.Name, WorkingDir: cfg.WorkingDir,
	}
	provider, err := resolveEvaluatorLLM(seat.Agent, opts)
	if err != nil {
		return evaluator.Result{}, fmt.Errorf("resolve evaluator: %w", err)
	}
	if !provider.Available() {
		return evaluator.Result{}, fmt.Errorf("evaluator provider %s is unavailable", seat.Agent)
	}
	identity := evaluator.Identity{
		Provider: seat.Agent, Account: seat.Account, Model: seat.Model, Effort: seat.Effort,
	}
	return evaluator.Evaluate(provider, identity, goal, evidence)
}
