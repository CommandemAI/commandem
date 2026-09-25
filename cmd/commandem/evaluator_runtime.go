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

func prepareIndependentEvaluator(cfg registry.ProjectConfig, seat roleRow) (evaluator.Querier, evaluator.Identity, error) {
	opts := llm.QueryOptions{
		Model: seat.Model, Effort: seat.Effort, Account: seat.Account,
		Project: cfg.Name, WorkingDir: cfg.WorkingDir,
	}
	provider, err := resolveEvaluatorLLM(seat.Agent, opts)
	if err != nil {
		return nil, evaluator.Identity{}, fmt.Errorf("resolve evaluator: %w", err)
	}
	if !provider.Available() {
		return nil, evaluator.Identity{}, fmt.Errorf("evaluator provider %s is unavailable", seat.Agent)
	}
	identity := evaluator.Identity{
		Provider: seat.Agent, Account: seat.Account, Model: seat.Model, Effort: seat.Effort,
	}
	return provider, identity, nil
}

// runIndependentEvaluation resolves one explicit evaluator seat and performs
// one stateless query. The caller must bind the roleRow's account first; live
// autopilot flag/config wiring is a separate slice.
func runIndependentEvaluation(cfg registry.ProjectConfig, seat roleRow, goal, evidence string) (evaluator.Result, error) {
	provider, identity, err := prepareIndependentEvaluator(cfg, seat)
	if err != nil {
		return evaluator.Result{}, err
	}
	return evaluator.Evaluate(provider, identity, goal, evidence)
}

func independentEvaluatorReviewer(provider evaluator.Querier, identity evaluator.Identity, goal string) func(string) (bool, string) {
	return func(lastText string) (bool, string) {
		result, err := evaluator.Evaluate(provider, identity, goal,
			"Worker final response (an unverified completion claim):\n"+lastText)
		if err != nil {
			return false, "Independent evaluator error; completion was not accepted: " + err.Error()
		}
		if !result.Verdict.Pass {
			return false, result.Verdict.Reasoning
		}
		return true, ""
	}
}
