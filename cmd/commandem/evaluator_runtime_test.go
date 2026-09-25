package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/registry"
)

type evaluatorProviderFixture struct {
	available bool
	response  string
	calls     int
}

func (p *evaluatorProviderFixture) Name() string                  { return "fixture" }
func (p *evaluatorProviderFixture) Available() bool               { return p.available }
func (p *evaluatorProviderFixture) CostPerMillionTokens() float64 { return 0 }
func (p *evaluatorProviderFixture) Query(string, int) (string, error) {
	p.calls++
	return p.response, nil
}

func TestRunIndependentEvaluationPinsExplicitSeat(t *testing.T) {
	original := resolveEvaluatorLLM
	defer func() { resolveEvaluatorLLM = original }()
	provider := &evaluatorProviderFixture{available: true, response: `{"pass":true,"reasoning":"Evidence is sufficient."}`}
	var gotAgent string
	var gotOpts llm.QueryOptions
	resolveEvaluatorLLM = func(agent string, opts llm.QueryOptions) (llm.Provider, error) {
		gotAgent, gotOpts = agent, opts
		return provider, nil
	}
	cfg := registry.ProjectConfig{Name: "Project", WorkingDir: "/tmp/project"}
	seat := roleRow{Agent: "codex", Account: "release", Model: "judge-model", Effort: "high"}
	result, err := runIndependentEvaluation(cfg, seat, "goal", "evidence")
	if err != nil {
		t.Fatal(err)
	}
	if gotAgent != "codex" || gotOpts.Account != "release" || gotOpts.Model != "judge-model" || gotOpts.Effort != "high" ||
		gotOpts.Project != cfg.Name || gotOpts.WorkingDir != cfg.WorkingDir {
		t.Fatalf("evaluator seat was not pinned: agent=%q opts=%+v", gotAgent, gotOpts)
	}
	if provider.calls != 1 || result.Identity.Provider != "codex" || result.Identity.Account != "release" || !result.Verdict.Pass {
		t.Fatalf("evaluation lost freshness or attribution: calls=%d result=%+v", provider.calls, result)
	}
}

func TestRunIndependentEvaluationRefusesResolutionAndAvailabilityFailures(t *testing.T) {
	original := resolveEvaluatorLLM
	defer func() { resolveEvaluatorLLM = original }()
	for _, tt := range []struct {
		name string
		fn   func(string, llm.QueryOptions) (llm.Provider, error)
		want string
	}{
		{name: "resolution", fn: func(string, llm.QueryOptions) (llm.Provider, error) {
			return nil, errors.New("unknown Profile")
		}, want: "resolve evaluator: unknown Profile"},
		{name: "unavailable", fn: func(string, llm.QueryOptions) (llm.Provider, error) {
			return &evaluatorProviderFixture{}, nil
		}, want: "is unavailable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resolveEvaluatorLLM = tt.fn
			_, err := runIndependentEvaluation(registry.ProjectConfig{}, roleRow{Agent: "claude"}, "goal", "evidence")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want containing %q", err, tt.want)
			}
		})
	}
}
