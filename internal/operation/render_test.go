package operation

import (
	"strings"
	"testing"
)

func TestRenderShowsStagesLanesWarningsAndTotal(t *testing.T) {
	a := Candidate{Project: "alpha", MissionRef: ref("alpha", "0000000a"), Title: "Ship the thing", Tier: TierNow, EstCostUSD: 2.5}
	b := Candidate{Project: "beta", MissionRef: ref("beta", "0000000b"), Title: "Follow up", Tier: TierNow, EstCostUSD: 1.5, DependsOn: []string{a.MissionRef}}
	cyc1 := Candidate{Project: "gamma", MissionRef: ref("gamma", "0000000c"), Title: "G", Tier: TierNow, DependsOn: []string{ref("delta", "0000000d")}}
	cyc2 := Candidate{Project: "delta", MissionRef: ref("delta", "0000000d"), Title: "D", Tier: TierNow, DependsOn: []string{cyc1.MissionRef}}

	pr := Plan(PlanInput{
		Name: "Week of 2026-W42", Week: "2026-W42",
		Candidates:    []Candidate{a, b, cyc1, cyc2},
		RunsPerWindow: 2,
		Now:           t0,
	})
	out := Render(pr)

	for _, want := range []string{
		"Week of 2026-W42",
		"draft",
		"Stage 0",
		"alpha",
		"Ship the thing",
		"Stage 1",
		"beta",
		"depends on " + a.MissionRef,
		"Warnings:",
		"cycle",
		"Estimated total",
		"DRY-RUN",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("Render() missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderEmptyPlan(t *testing.T) {
	pr := Plan(PlanInput{Name: "empty", Week: "2026-W42", Now: t0})
	out := Render(pr)
	if !strings.Contains(out, "No candidates survived into this plan.") {
		t.Fatalf("Render() of an empty plan missing the empty-plan note:\n%s", out)
	}
}
