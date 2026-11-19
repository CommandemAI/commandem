package main

import "github.com/CommandemAI/commandem/internal/operation"

// This is a projection of the actual planner inputs, not a quota refresh or
// dispatch route resolution. Missing caps are explicit nulls, not zero.
type opPlanBudgetProjection struct {
	Account         string   `json:"account"`
	Provider        string   `json:"provider"`
	MaxRuns         *int     `json:"max_runs"`
	MaxCostUSD      *float64 `json:"max_cost_usd"`
	HeadroomPercent int      `json:"headroom_percent"`
	Source          string   `json:"source"`
}
type opPlanSizingProjection struct {
	Budgets               []opPlanBudgetProjection `json:"budgets"`
	RunsPerWeek           int                      `json:"runs_per_week"`
	AssumedCostPerLaneUSD float64                  `json:"assumed_cost_per_lane_usd"`
	OperationBudgetUSD    float64                  `json:"operation_budget_usd"`
}
type opPlanRouteProjection struct {
	MissionRef        string `json:"mission_ref"`
	ConfiguredAgent   string `json:"configured_agent"`
	ConfiguredModel   string `json:"configured_model"`
	ConfiguredAccount string `json:"configured_account"`
	Resolution        string `json:"resolution"`
	Editable          bool   `json:"editable"`
	// Theater is a PASSTHROUGH of Candidate.Theater (theater synergy #5) --
	// never resolved here, same WithoutResolution doctrine as every other
	// field on this projection. It discloses which theater's role-binding
	// layer WILL apply at dispatch when the agent/model above are empty
	// (role-resolved); it is not itself a resolved agent/model.
	Theater string `json:"theater,omitempty"`
}

func opPlanSizing(budgets []operation.AccountBudget, runsPerWeek int, avgCost, operationBudget float64) opPlanSizingProjection {
	out := opPlanSizingProjection{Budgets: make([]opPlanBudgetProjection, 0, len(budgets)), RunsPerWeek: runsPerWeek, AssumedCostPerLaneUSD: avgCost, OperationBudgetUSD: operationBudget}
	for _, b := range budgets {
		out.Budgets = append(out.Budgets, opPlanBudgetProjection{Account: b.Account, Provider: b.Provider, MaxRuns: b.MaxRuns, MaxCostUSD: b.MaxCostUSD, HeadroomPercent: b.HeadroomPct, Source: b.Source})
	}
	return out
}
func opPlanRoutes(candidates []operation.Candidate) []opPlanRouteProjection {
	out := make([]opPlanRouteProjection, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, opPlanRouteProjection{MissionRef: c.MissionRef, ConfiguredAgent: c.Agent, ConfiguredModel: c.Model, ConfiguredAccount: c.Account, Resolution: "resolved_at_dispatch", Editable: opRouteEditable(c.Agent), Theater: c.Theater})
	}
	return out
}
