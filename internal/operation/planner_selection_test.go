package operation

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// EXTERNAL candidate-API proposal. RequireSelectedDependencies does not exist
// on the original API; these are additional candidate controls, not claimed
// baseline REDs. The command boundary's unchanged-source controls are separate.
func selectedPlanDeferredRefs(candidates []Candidate) []string {
	refs := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		refs = append(refs, candidate.MissionRef)
	}
	sort.Strings(refs)
	return refs
}

func selectedPlanWithoutGeneratedID(op *Operation) Operation {
	// New assigns a random durable ID even when PlanInput.Now is fixed.
	// Compare every other returned policy field without that unrelated nonce.
	copy := *op
	copy.ID = ""
	return copy
}

func TestPlanSelectedDependenciesFlagPreservesLegacyButDefersExactSelection(t *testing.T) {
	missing := ref("outside", "0000000a")
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow, DependsOn: []string{missing}}
	c := Candidate{Project: "c", MissionRef: ref("c", "0000000c"), Title: "C", Tier: TierNow, DependsOn: []string{b.MissionRef}}
	d := Candidate{Project: "d", MissionRef: ref("d", "0000000d"), Title: "D", Tier: TierNow}
	input := PlanInput{Name: "selection", Week: "2026-W43", Candidates: []Candidate{c, d, b}, Now: t0}
	legacy := Plan(input)
	if legacy.Operation.LaneCount() != 3 || len(legacy.Deferred) != 0 || len(legacy.Excluded) != 0 {
		t.Fatalf("flag-off planner changed its existing warn-and-admit behavior: %+v", legacy)
	}
	if findWarning(legacy.Warnings, "out_of_batch_dependency", b.MissionRef) == nil {
		t.Fatalf("legacy warning disappeared: %+v", legacy.Warnings)
	}
	input.RequireSelectedDependencies = true
	selected := Plan(input)
	if selected.Operation.LaneCount() != 1 || len(selected.Excluded) != 0 {
		t.Fatalf("only the independent selected lane may be admitted: %+v", selected)
	}
	if _, found := stageIndexOf(selected.Operation, d.MissionRef); !found {
		t.Fatal("an unrelated selected lane was lost")
	}
	if _, found := stageIndexOf(selected.Operation, missing); found {
		t.Fatal("the planner expanded an exact selection by adding its missing prerequisite")
	}
	if got := selectedPlanDeferredRefs(selected.Deferred); !reflect.DeepEqual(got, []string{b.MissionRef, c.MissionRef}) {
		t.Fatalf("selected deferral must cascade exactly to B/C: %v", got)
	}
	warning := findWarning(selected.Warnings, "unselected_dependency", b.MissionRef)
	if warning == nil || !strings.Contains(warning.Detail, missing) {
		t.Fatalf("the direct deferral must name its actual absent prerequisite: %+v", selected.Warnings)
	}
	if findWarning(selected.Warnings, "blocked_by_dependency", c.MissionRef) == nil {
		t.Fatalf("the selected descendant's deferral cause is missing: %+v", selected.Warnings)
	}
	if findWarning(selected.Warnings, "out_of_batch_dependency", b.MissionRef) != nil {
		t.Fatal("an exact-selection refusal must not retain the legacy warn-and-include claim")
	}
}

func TestPlanSelectedUnresolvedDependencyNeverMeansCompleted(t *testing.T) {
	for _, dependency := range []string{ref("outside", "0000000a"), "not-a-canonical-ref"} {
		t.Run(dependency, func(t *testing.T) {
			b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow,
				DependsOn: []string{dependency}}
			input := PlanInput{Candidates: []Candidate{b}, Now: t0}
			legacy := Plan(input)
			if legacy.Operation.LaneCount() != 1 || findWarning(legacy.Warnings, "out_of_batch_dependency", b.MissionRef) == nil {
				t.Fatalf("INVALID legacy opposite for unresolved dependency: %+v", legacy)
			}
			input.RequireSelectedDependencies = true
			selected := Plan(input)
			if selected.Operation.LaneCount() != 0 || len(selected.Deferred) != 1 || len(selected.Excluded) != 0 ||
				selected.Deferred[0].MissionRef != b.MissionRef {
				t.Fatalf("unresolved dependency was treated as fulfilled or silently dropped: %+v", selected)
			}
			warning := findWarning(selected.Warnings, "unselected_dependency", b.MissionRef)
			if warning == nil || !strings.Contains(warning.Detail, dependency) {
				t.Fatalf("missing exact unresolved dependency in the disclosed cause: %+v", selected.Warnings)
			}
		})
	}
}

func TestPlanSelectedCompleteBatchRetainsExistingDependencyOrder(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow}
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow, DependsOn: []string{a.MissionRef}}
	c := Candidate{Project: "c", MissionRef: ref("c", "0000000c"), Title: "C", Tier: TierNow, DependsOn: []string{b.MissionRef}}
	input := PlanInput{Name: "complete", Week: "2026-W43", Candidates: []Candidate{c, b, a}, Now: t0}
	legacy := Plan(input)
	input.RequireSelectedDependencies = true
	selected := Plan(input)
	if len(selected.Deferred) != 0 || len(selected.Excluded) != 0 || selected.Operation.LaneCount() != 3 {
		t.Fatalf("complete selected batch was not admitted: %+v", selected)
	}
	ga, oka := stageIndexOf(selected.Operation, a.MissionRef)
	gb, okb := stageIndexOf(selected.Operation, b.MissionRef)
	gc, okc := stageIndexOf(selected.Operation, c.MissionRef)
	if !oka || !okb || !okc || !(ga == 0 && ga < gb && gb < gc) {
		t.Fatalf("selected dependency stage order A/B/C = %d/%d/%d (%v/%v/%v)", ga, gb, gc, oka, okb, okc)
	}
	if !reflect.DeepEqual(selectedPlanWithoutGeneratedID(selected.Operation), selectedPlanWithoutGeneratedID(legacy.Operation)) || !reflect.DeepEqual(selected.Warnings, legacy.Warnings) {
		t.Fatalf("the flag changed a complete batch's existing ordering or lane policy:\nselected=%+v\nlegacy=%+v", selected, legacy)
	}
}

func TestPlanSelectedQuotaZeroStillCascadesWithoutInventingMissingDependencies(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow, Account: "zero", EstCostUSD: 1}
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow, Account: "other",
		DependsOn: []string{a.MissionRef}}
	c := Candidate{Project: "c", MissionRef: ref("c", "0000000c"), Title: "C", Tier: TierNow, Account: "other",
		DependsOn: []string{b.MissionRef}}
	d := Candidate{Project: "d", MissionRef: ref("d", "0000000d"), Title: "D", Tier: TierNow, Account: "other"}
	input := PlanInput{Candidates: []Candidate{c, b, a, d}, Budgets: []AccountBudget{{Account: "zero", MaxRuns: intp(0)}}, Now: t0}
	legacy := Plan(input)
	input.RequireSelectedDependencies = true
	selected := Plan(input)
	if !reflect.DeepEqual(selectedPlanWithoutGeneratedID(selected.Operation), selectedPlanWithoutGeneratedID(legacy.Operation)) || !reflect.DeepEqual(selected.Deferred, legacy.Deferred) ||
		!reflect.DeepEqual(selected.Warnings, legacy.Warnings) {
		t.Fatal("an explicit selection of all prerequisites changed the existing quota cascade")
	}
	if selected.Operation.LaneCount() != 1 || len(selected.Deferred) != 3 {
		t.Fatalf("zero-budget A must defer A/B/C while independent D stays admitted: %+v", selected)
	}
	if _, found := stageIndexOf(selected.Operation, d.MissionRef); !found {
		t.Fatal("independent selected D lost its admission")
	}
	for _, expected := range []struct{ kind, ref string }{
		{"quota_deferred", a.MissionRef}, {"blocked_by_dependency", b.MissionRef}, {"blocked_by_dependency", c.MissionRef},
	} {
		if findWarning(selected.Warnings, expected.kind, expected.ref) == nil {
			t.Fatalf("missing existing cascade reason %s/%s: %+v", expected.kind, expected.ref, selected.Warnings)
		}
		if findWarning(selected.Warnings, "unselected_dependency", expected.ref) != nil {
			t.Fatalf("a selected but quota-deferred prerequisite is not an unselected prerequisite: %+v", selected.Warnings)
		}
	}
}

func TestPlanSelectedCycleExclusionDefersItsSelectedDependent(t *testing.T) {
	a := Candidate{Project: "a", MissionRef: ref("a", "0000000a"), Title: "A", Tier: TierNow, DependsOn: []string{ref("b", "0000000b")}}
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNow, DependsOn: []string{a.MissionRef}}
	c := Candidate{Project: "c", MissionRef: ref("c", "0000000c"), Title: "C", Tier: TierNow, DependsOn: []string{a.MissionRef}}
	d := Candidate{Project: "d", MissionRef: ref("d", "0000000d"), Title: "D", Tier: TierNow}
	input := PlanInput{Candidates: []Candidate{c, d, b, a}, Now: t0}
	legacy := Plan(input)
	if _, found := stageIndexOf(legacy.Operation, c.MissionRef); !found {
		t.Fatal("INVALID legacy opposite: cycle-excluded prerequisite historically warns but admits C")
	}
	input.RequireSelectedDependencies = true
	selected := Plan(input)
	if got := selectedPlanDeferredRefs(selected.Excluded); !reflect.DeepEqual(got, []string{a.MissionRef, b.MissionRef}) {
		t.Fatalf("the existing cycle detector must still exclude exactly A/B: %v", got)
	}
	if got := selectedPlanDeferredRefs(selected.Deferred); !reflect.DeepEqual(got, []string{c.MissionRef}) {
		t.Fatalf("selected C may not run on a cycle-excluded prerequisite: %v", got)
	}
	if selected.Operation.LaneCount() != 1 {
		t.Fatalf("only independent selected D may remain: %+v", selected)
	}
	for _, candidate := range []Candidate{a, b} {
		if findWarning(selected.Warnings, "cycle", candidate.MissionRef) == nil {
			t.Fatalf("the cycle diagnosis disappeared for %s: %+v", candidate.MissionRef, selected.Warnings)
		}
	}
	warning := findWarning(selected.Warnings, "unselected_dependency", c.MissionRef)
	if warning == nil || !strings.Contains(warning.Detail, a.MissionRef) {
		t.Fatalf("selected C needs a disclosed unresolved prerequisite, not inferred completion: %+v", selected.Warnings)
	}
}

func TestPlanSelectedDependencyModePreservesInputsAndAdmittedLanePolicies(t *testing.T) {
	a := opGateCandidate(t, opGateFixture(t), "printf synthetic-verify")
	a.Account, a.Agent, a.Model, a.ResourceClass = "fixture-account", "codex", "fixture-model", "native-build"
	a.MaxTurns, a.MaxBudgetUSD, a.EstCostUSD = 9, 5.5, 2.25
	a.Task = "  Preserve this exact reviewed synthetic task.  "
	a.StudyIntents = []StudyIntent{{Ref: "fixture::synthetic-study", Phase: "sample"}}
	a.Priority = intp(2)
	b := Candidate{Project: "b", MissionRef: ref("b", "0000000b"), Title: "B", Tier: TierNext,
		DependsOn: []string{ref("outside", "0000000f")}, Agent: "gemini", Model: "other-hint", Account: "other-account"}
	input := PlanInput{Name: "policy", Week: "2026-W43", Theater: "synthetic-theater", Candidates: []Candidate{b, a},
		Budgets: []AccountBudget{{Account: "fixture-account", MaxRuns: intp(2), MaxCostUSD: usdp(10)}}, Fanout: 2, Now: t0,
		RequireSelectedDependencies: true}
	before, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	selected := Plan(input)
	after, err := json.Marshal(input)
	if err != nil || string(after) != string(before) {
		t.Fatalf("planning mutated the input selection/route/budget/gate data: before%s after%s error%v", before, after, err)
	}
	if selected.Operation.Status != StatusDraft || selected.Operation.LaneCount() != 1 || selected.Operation.AutoIntegrate ||
		selected.Operation.Caps.Fanout != 2 || selected.Operation.Theater != input.Theater {
		t.Fatalf("new selection mode changed draft authorization or policy: %+v", selected.Operation)
	}
	lane := selected.Operation.Stages[0].Lanes[0]
	if lane.MissionRef != a.MissionRef || lane.Project != a.Project || lane.Agent != a.Agent || lane.Model != a.Model ||
		lane.Account != a.Account || lane.ResourceClass != a.ResourceClass || lane.Task != a.Task || lane.Verify != a.Verify ||
		lane.MaxTurns != a.MaxTurns || lane.MaxBudgetUSD != a.MaxBudgetUSD || lane.EstCostUSD != a.EstCostUSD ||
		!reflect.DeepEqual(lane.DependsOn, a.DependsOn) || !reflect.DeepEqual(lane.StudyIntents, a.StudyIntents) ||
		!reflect.DeepEqual(lane.GateContract, a.GateContract) {
		t.Fatalf("selection admission rewrote the admitted lane's existing route or per-lane policy: %+v", lane)
	}
	// The result remains a detached snapshot, including nested owner-reviewed
	// gate data, not another mutable view onto its candidate.
	lane.StudyIntents[0].Phase = "changed-result-only"
	lane.GateContract.Claims[0].Statement = "changed result only"
	afterResultMutation, err := json.Marshal(input)
	if err != nil || string(afterResultMutation) != string(before) {
		t.Fatalf("result aliasing mutated the supplied selection: %v", err)
	}
}
