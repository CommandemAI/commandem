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
		"DRAFT. Nothing authorized or spent.",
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

// RunsPerWindow is fed by --runs-per-week. It used to render as "x 5-hour
// window(s)", a wrong unit that also names a window weekly-only plans lack.
func TestRenderRunsPerWindowIsAWeeklyFigure(t *testing.T) {
	a := Candidate{Project: "alpha", MissionRef: ref("alpha", "0000000a"), Title: "A", Tier: TierNow}
	b := Candidate{Project: "beta", MissionRef: ref("beta", "0000000b"), Title: "B", Tier: TierNow}
	out := Render(Plan(PlanInput{Name: "w", Week: "2026-W45", Candidates: []Candidate{a, b}, RunsPerWindow: 1, Now: t0}))
	if !strings.Contains(out, "~2 week(s) (2 lane(s) / 1 per week") {
		t.Fatalf("missing weekly estimate:\n%s", out)
	}
	if strings.Contains(out, "5-hour") {
		t.Fatalf("estimate still names a 5-hour window:\n%s", out)
	}
}

// A theater-scoped plan must say its scope: it lists only opted-in Missions
// of theater-declaring Campaigns, unlike the whole-project theater totals.
func TestRenderTheaterPlanStatesScope(t *testing.T) {
	pr := PlanResult{Operation: &Operation{Name: "n", Theater: "web", Status: StatusDraft}}
	out := Render(pr)
	if !strings.Contains(out, "Scope: only [op]-opted-in Missions whose own Campaign declares theater web") {
		t.Fatalf("theater plan did not state its scope:\n%s", out)
	}
	if strings.Contains(Render(PlanResult{Operation: &Operation{Name: "n", Status: StatusDraft}}), "Scope:") {
		t.Fatal("unscoped plan must not claim a theater scope")
	}
}
