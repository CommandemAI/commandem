package operation

import (
	"testing"
)

func ref(project, suffix string) string { return project + "@m-" + suffix }

func intp(n int) *int         { return &n }
func usdp(v float64) *float64 { return &v }

func findWarning(warnings []PlanWarning, kind, ref string) *PlanWarning {
	for i := range warnings {
		if warnings[i].Kind == kind && warnings[i].MissionRef == ref {
			return &warnings[i]
		}
	}
	return nil
}

func stageIndexOf(c *Operation, missionRef string) (int, bool) {
	for _, g := range c.Stages {
		for _, l := range g.Lanes {
			if l.MissionRef == missionRef {
				return g.Index, true
			}
		}
	}
	return -1, false
}

// TestPlanExcludesCyclicCandidates is the P1 acceptance test "a cycle
// refused": A and B depend on each other; the planner must exclude both
// (never silently pick one side) and name the cycle in a warning, while an
// unrelated candidate C is unaffected. Reuses internal/roadmap's own cycle
// detector (roadmap.AnnotateDependencyIssues) rather than reimplementing it.
func TestPlanExcludesCyclicCandidates(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow, DependsOn: []string{ref("b", "0000000b")}}
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow, DependsOn: []string{ref("a", "0000000a")}}
	c := Candidate{Project: "c", MissionRef: ref("c", "0000000c"), Title: "C", Tier: TierNow}

	pr := Plan(PlanInput{Name: "w", Week: "2026-W42", Candidates: []Candidate{a, b, c}, Now: t0})

	if len(pr.Excluded) != 2 {
		t.Fatalf("Excluded = %d candidates, want 2 (a and b, the cycle)", len(pr.Excluded))
	}
	if findWarning(pr.Warnings, "cycle", a.MissionRef) == nil {
		t.Fatalf("no cycle warning for %s; warnings=%+v", a.MissionRef, pr.Warnings)
	}
	if findWarning(pr.Warnings, "cycle", b.MissionRef) == nil {
		t.Fatalf("no cycle warning for %s; warnings=%+v", b.MissionRef, pr.Warnings)
	}
	if _, ok := stageIndexOf(pr.Operation, a.MissionRef); ok {
		t.Fatal("cyclic candidate a was placed into a stage; want excluded")
	}
	if _, ok := stageIndexOf(pr.Operation, b.MissionRef); ok {
		t.Fatal("cyclic candidate b was placed into a stage; want excluded")
	}
	if _, ok := stageIndexOf(pr.Operation, c.MissionRef); !ok {
		t.Fatal("unrelated candidate c was excluded by an unrelated cycle; want it placed")
	}
}

// TestPlanRespectsDependencyOrder is the P1 acceptance test "planner
// ordering respects dependencies": a chain A <- B <- C must land in three
// strictly increasing stages, never collapsed into one.
func TestPlanRespectsDependencyOrder(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow}
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow, DependsOn: []string{a.MissionRef}}
	c := Candidate{Project: "c", MissionRef: ref("c", "0000000c"), Title: "C", Tier: TierNow, DependsOn: []string{b.MissionRef}}

	pr := Plan(PlanInput{Name: "w", Week: "2026-W42", Candidates: []Candidate{c, a, b}, Now: t0}) // deliberately out of order

	ga, _ := stageIndexOf(pr.Operation, a.MissionRef)
	gb, _ := stageIndexOf(pr.Operation, b.MissionRef)
	gc, _ := stageIndexOf(pr.Operation, c.MissionRef)
	if !(ga < gb && gb < gc) {
		t.Fatalf("stage order = a:%d b:%d c:%d, want strictly increasing (dependency order)", ga, gb, gc)
	}
	if ga != 0 {
		t.Fatalf("a (no deps) landed in stage %d, want 0", ga)
	}
	if len(pr.Warnings) != 3 {
		t.Fatalf("clean dependency chain without Mission gates must disclose three vacuous gates: %+v", pr.Warnings)
	}
	for _, candidate := range []Candidate{a, b, c} {
		if findWarning(pr.Warnings, "vacuous_gate", candidate.MissionRef) == nil {
			t.Fatalf("missing vacuous gate for %s: %+v", candidate.MissionRef, pr.Warnings)
		}
	}
	for _, warning := range pr.Warnings {
		if warning.Kind != "vacuous_gate" {
			t.Fatalf("unexpected dependency warning for a clean chain: %+v", warning)
		}
	}
}

// TestPlanRespectsQuotaCaps is the P1 acceptance test "planner ... respects
// ... quota caps": five independent, equally-ranked candidates on one
// account with headroom for only three must admit exactly three and defer
// the rest with a quota_deferred warning -- never silently overspend the
// account the caller told it about.
func TestPlanRespectsQuotaCaps(t *testing.T) {
	var candidates []Candidate
	for _, p := range []string{"p1", "p2", "p3", "p4", "p5"} {
		candidates = append(candidates, Candidate{
			Project: p, MissionRef: ref(p, "0000000a"), Title: "T", Tier: TierNow,
			Account: "claude", EstCostUSD: 1,
		})
	}
	pr := Plan(PlanInput{
		Name: "w", Week: "2026-W42", Candidates: candidates,
		Budgets: []AccountBudget{{Account: "claude", MaxRuns: intp(3)}},
		Now:     t0,
	})

	if got := pr.Operation.LaneCount(); got != 3 {
		t.Fatalf("admitted lane count = %d, want 3 (the account's MaxRuns)", got)
	}
	if len(pr.Deferred) != 2 {
		t.Fatalf("deferred count = %d, want 2", len(pr.Deferred))
	}
	for _, d := range pr.Deferred {
		if findWarning(pr.Warnings, "quota_deferred", d.MissionRef) == nil {
			t.Fatalf("deferred candidate %s has no quota_deferred warning: %+v", d.MissionRef, pr.Warnings)
		}
	}
}

// TestPlanRespectsCostCap mirrors the run-count cap with a dollar ceiling:
// three $4 lanes against a $10 account cap admits only two.
func TestPlanRespectsCostCap(t *testing.T) {
	var candidates []Candidate
	for _, p := range []string{"p1", "p2", "p3"} {
		candidates = append(candidates, Candidate{
			Project: p, MissionRef: ref(p, "0000000a"), Title: "T", Tier: TierNow,
			Account: "claude", EstCostUSD: 4,
		})
	}
	pr := Plan(PlanInput{
		Name: "w", Week: "2026-W42", Candidates: candidates,
		Budgets: []AccountBudget{{Account: "claude", MaxCostUSD: usdp(10)}},
		Now:     t0,
	})
	if got := pr.Operation.LaneCount(); got != 2 {
		t.Fatalf("admitted lane count = %d, want 2 (2*$4=$8 fits under $10, a third would reach $12)", got)
	}
}

// TestPlanPrioritizesCarryoverThenCommittedThenNowThenNext confirms the
// tier walk order (section 4 step 2) decides WHICH candidates survive a
// quota cut, not insertion order.
func TestPlanPrioritizesCarryoverThenCommittedThenNowThenNext(t *testing.T) {
	next := Candidate{Project: "next", MissionRef: ref("next", "0000000a"), Title: "Next", Tier: TierNext, Account: "claude", EstCostUSD: 1}
	now := Candidate{Project: "now", MissionRef: ref("now", "0000000b"), Title: "Now", Tier: TierNow, Account: "claude", EstCostUSD: 1}
	carry := Candidate{Project: "carry", MissionRef: ref("carry", "0000000c"), Title: "Carry", Tier: TierCarryover, Account: "claude", EstCostUSD: 1}

	pr := Plan(PlanInput{
		Name: "w", Week: "2026-W42", Candidates: []Candidate{next, now, carry}, // insertion order deliberately reversed from priority
		Budgets: []AccountBudget{{Account: "claude", MaxRuns: intp(2)}},
		Now:     t0,
	})
	if _, ok := stageIndexOf(pr.Operation, carry.MissionRef); !ok {
		t.Fatal("carryover candidate was deferred; want it admitted first")
	}
	if _, ok := stageIndexOf(pr.Operation, now.MissionRef); !ok {
		t.Fatal("now candidate was deferred; want it admitted second")
	}
	if _, ok := stageIndexOf(pr.Operation, next.MissionRef); ok {
		t.Fatal("next-tier candidate was admitted despite the cap; want it the one deferred")
	}
}

// TestPlanCascadesDeferralAcrossDependency: if a dependency itself gets cut
// by quota, its dependent must not dispatch standing on nothing -- it is
// deferred too, even though the dependent's OWN account has headroom.
func TestPlanCascadesDeferralAcrossDependency(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow, Account: "claude", EstCostUSD: 1}
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow, Account: "other", EstCostUSD: 1, DependsOn: []string{a.MissionRef}}

	pr := Plan(PlanInput{
		Name: "w", Week: "2026-W42", Candidates: []Candidate{a, b},
		Budgets: []AccountBudget{{Account: "claude", MaxRuns: intp(0)}}, // claude has zero headroom: a is deferred
		Now:     t0,
	})
	if _, ok := stageIndexOf(pr.Operation, a.MissionRef); ok {
		t.Fatal("a was admitted despite a zero-run budget")
	}
	if _, ok := stageIndexOf(pr.Operation, b.MissionRef); ok {
		t.Fatal("b (depends on deferred a) was admitted; want it deferred too (cascade)")
	}
	if findWarning(pr.Warnings, "blocked_by_dependency", b.MissionRef) == nil {
		t.Fatalf("no blocked_by_dependency warning for b; warnings=%+v", pr.Warnings)
	}
}

// TestPlanOutOfBatchDependencyWarnsButIncludesCandidate: a dependency this
// week's batch does not contain is noted, never chased, and never excludes
// the candidate that named it (section 4 step 3).
func TestPlanOutOfBatchDependencyWarnsButIncludesCandidate(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow, DependsOn: []string{ref("elsewhere", "00000fff")}}
	pr := Plan(PlanInput{Name: "w", Week: "2026-W42", Candidates: []Candidate{a}, Now: t0})
	if _, ok := stageIndexOf(pr.Operation, a.MissionRef); !ok {
		t.Fatal("candidate with only an out-of-batch dependency was excluded; want it placed in stage 0")
	}
	if findWarning(pr.Warnings, "out_of_batch_dependency", a.MissionRef) == nil {
		t.Fatalf("no out_of_batch_dependency warning; warnings=%+v", pr.Warnings)
	}
}

func TestPlanExcludesInvalidCandidates(t *testing.T) {
	bad := Candidate{Project: "a", MissionRef: "not-a-valid-ref", Title: "A"}
	pr := Plan(PlanInput{Name: "w", Week: "2026-W42", Candidates: []Candidate{bad}, Now: t0})
	if len(pr.Excluded) != 1 {
		t.Fatalf("Excluded = %d, want 1 (malformed mission ref)", len(pr.Excluded))
	}
	if findWarning(pr.Warnings, "invalid_candidate", bad.MissionRef) == nil {
		t.Fatalf("no invalid_candidate warning: %+v", pr.Warnings)
	}
	if pr.Operation.LaneCount() != 0 {
		t.Fatalf("lane count = %d, want 0", pr.Operation.LaneCount())
	}
}

func TestPlanIsDraftAndUnauthorized(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow}
	pr := Plan(PlanInput{Name: "w", Week: "2026-W42", Candidates: []Candidate{a}, Now: t0})
	if pr.Operation.Status != StatusDraft {
		t.Fatalf("Plan() produced status %s, want draft (never auto-authorized)", pr.Operation.Status)
	}
}

// TestPlanFreezesTheaterIntoRecord is the planner half of P4 (task
// t-34453b15, owner decision 5): PlanInput.Theater is caller-supplied DATA
// (the caller, opsource.go's opCandidates, already filtered Candidates to
// that theater before Plan() ever sees them) that must be carried through
// to the draft Operation record unchanged -- the same "frozen at plan time"
// treatment Name/Week already get -- so a later read (`op show`) can see
// what scoped the plan without re-deriving it. An empty Theater (the
// ordinary, unscoped case) must round-trip as empty too.
func TestPlanFreezesTheaterIntoRecord(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow}

	scoped := Plan(PlanInput{Name: "w", Week: "2026-W42", Theater: "clients", Candidates: []Candidate{a}, Now: t0})
	if scoped.Operation.Theater != "clients" {
		t.Fatalf("Operation.Theater = %q, want %q", scoped.Operation.Theater, "clients")
	}

	unscoped := Plan(PlanInput{Name: "w", Week: "2026-W42", Candidates: []Candidate{a}, Now: t0})
	if unscoped.Operation.Theater != "" {
		t.Fatalf("Operation.Theater = %q, want empty for an unscoped plan", unscoped.Operation.Theater)
	}
}
