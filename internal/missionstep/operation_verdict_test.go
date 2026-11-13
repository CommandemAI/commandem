package missionstep

import (
	"context"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

func fixtureOperationVerdict(t *testing.T, id string) LaneVerdictEvidence {
	t.Helper()
	zero := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "mission-outcome", Title: "Mission outcome", Project: "demo", MissionRef: "demo@" + id,
		Goal:        "A feature check distinguishes the unchanged baseline from completion.",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		Limitations: []string{"Synthetic recorded evidence; no provider or owner repository is evaluated."},
		Provenance:  gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Claims: []gatecontract.CompletionClaim{{ID: "feature", Statement: "The feature check passes.",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "check-output", Kind: gatecontract.EvidenceObservation, Description: "Check exit status"}},
			Checks: []gatecontract.GateCheck{{ID: "feature-check", Kind: gatecontract.CheckCommand, Command: "fixture-never-executed",
				TimeoutSeconds: 2, EvidenceIDs: []string{"check-output"}, Expected: gatecontract.CheckExpectation{ExitCode: &zero}}}}},
	}
	frozen, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(frozen); len(issues) != 0 {
		t.Fatalf("invalid frozen fixture: %v", issues)
	}
	item := LaneVerdictEvidence{OperationID: "recorded-op", OperationSchema: operation.CurrentSchemaVersion,
		Lane: operation.Lane{ID: "s0-l0", Project: "demo", MissionRef: frozen.MissionRef, GateContract: &frozen, State: operation.LaneDispatched},
		// The verifier's verified outcome is on record: only that reads
		// verified. trust_rule_test.go covers the untagged record.
		Verdict: operation.LaneVerdict{LaneID: "s0-l0", BaseFailed: true, BranchPassed: true, Eligible: true, Reason: reasonVerified}}
	fixtureEvaluateOperation(t, &item, false)
	return item
}

// Results come from the actual evaluator. Command results legitimately keep
// declared EvidenceIDs without populating artifact Evidence references.
func fixtureEvaluateOperation(t *testing.T, item *LaneVerdictEvidence, mixedAny bool) {
	t.Helper()
	root := t.TempDir()
	evaluate := func(branch bool) *gatecontract.GateResult {
		calls := 0
		result := gatecontract.Evaluate(context.Background(), *item.Lane.GateContract, root, "", branch,
			func(_ context.Context, gotRoot string, check gatecontract.GateCheck, fixture, phase string) gatecontract.CommandExecution {
				calls++
				if gotRoot != root || fixture != "" || phase != "execution" {
					t.Fatal("frozen evaluator input was not delivered")
				}
				exit := 1
				if branch && (!mixedAny || check.ID == "second-check") {
					exit = 0
				}
				return gatecontract.CommandExecution{ExitCode: exit}
			})
		wantCalls := len(item.Lane.GateContract.Claims)
		if calls != wantCalls || len(result.Evidence) != 0 {
			t.Fatalf("unexpected real evaluator treatment: calls=%d want=%d evidence=%v", calls, wantCalls, result.Evidence)
		}
		return &result
	}
	item.Verdict.BaseGate, item.Verdict.BranchGate = evaluate(false), evaluate(true)
	if item.Verdict.BaseGate.Status != gatecontract.ResultRejected || item.Verdict.BranchGate.Status != gatecontract.ResultPassed {
		t.Fatalf("fixture did not discriminate baseline/branch: %+v", item.Verdict)
	}
}

func operationInput(item LaneVerdictEvidence) Input {
	return Input{Project: fixtureProject(), Mission: fixtureMission("m-00000001", "now"),
		VerdictByMission: map[string][]LaneVerdictEvidence{"demo@m-00000001": {item}}}
}

func TestOperationVerdictRejectsUntrustworthyRecordedEvidence(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*LaneVerdictEvidence)
	}{
		{"missing-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate = nil }},
		{"missing-branch", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate = nil }},
		{"vacuous-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Status = gatecontract.ResultVacuous }},
		{"already-passed-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Status = gatecontract.ResultPassed }},
		{"dishonest-branch", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Status = gatecontract.ResultRejected }},
		{"tampered-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Status = gatecontract.ResultTampered }},
		{"tampered-branch", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Status = gatecontract.ResultTampered }},
		{"inconclusive-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Status = gatecontract.ResultInconclusive }},
		{"inconclusive-branch", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Status = gatecontract.ResultInconclusive }},
		{"infrastructure-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Status = gatecontract.ResultInfrastructureError }},
		{"infrastructure-branch", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Status = gatecontract.ResultInfrastructureError }},
		{"ineligible", func(v *LaneVerdictEvidence) { v.Verdict.Eligible = false }},
		{"base-boolean-contradiction", func(v *LaneVerdictEvidence) { v.Verdict.BaseFailed = false }},
		{"branch-boolean-contradiction", func(v *LaneVerdictEvidence) { v.Verdict.BranchPassed = false }},
		{"refused-after-gate", func(v *LaneVerdictEvidence) {
			v.Verdict.Reason = "branch_gate_infrastructure-error: checked HEAD moved"
		}},
		{"different-lane", func(v *LaneVerdictEvidence) { v.Verdict.LaneID = "s0-l1" }},
		{"different-project", func(v *LaneVerdictEvidence) { v.Lane.Project = "other" }},
		{"different-mission", func(v *LaneVerdictEvidence) { v.Lane.MissionRef = "demo@m-00000002" }},
		{"ordinal-ref", func(v *LaneVerdictEvidence) { v.Lane.MissionRef = "demo#1" }},
		{"missing-contract", func(v *LaneVerdictEvidence) { v.Lane.GateContract = nil }},
		{"invalid-frozen-revision", func(v *LaneVerdictEvidence) { v.Lane.GateContract.Goal = "Changed after review" }},
		{"missing-frozen-revision", func(v *LaneVerdictEvidence) { v.Lane.GateContract.Revision = "" }},
		{"future-contract", func(v *LaneVerdictEvidence) { v.Lane.GateContract.SchemaVersion++ }},
		{"future-operation", func(v *LaneVerdictEvidence) { v.OperationSchema++ }},
		{"future-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.SchemaVersion++ }},
		{"future-branch", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.SchemaVersion++ }},
		{"wrong-base-format", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Format = "unknown" }},
		{"wrong-branch-format", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Format = "unknown" }},
		{"base-contract-id", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.ContractID = "unrelated" }},
		{"branch-contract-id", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.ContractID = "unrelated" }},
		{"different-base-revision", func(v *LaneVerdictEvidence) {
			v.Verdict.BaseGate.ContractRevision = "sha256:" + strings.Repeat("0", 64)
		}},
		{"different-branch-revision", func(v *LaneVerdictEvidence) {
			v.Verdict.BranchGate.ContractRevision = "sha256:" + strings.Repeat("0", 64)
		}},
		{"base-aggregation", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Aggregation = gatecontract.AggregateAny }},
		{"branch-aggregation", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Aggregation = gatecontract.AggregateAny }},
		{"legacy-base", func(v *LaneVerdictEvidence) { v.Verdict.BaseGate.Legacy = &gatecontract.LegacyProjection{} }},
		{"legacy-branch", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Legacy = &gatecontract.LegacyProjection{} }},
		{"missing-claims", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Claims = nil }},
		{"extra-claims", func(v *LaneVerdictEvidence) {
			v.Verdict.BranchGate.Claims = append(v.Verdict.BranchGate.Claims, v.Verdict.BranchGate.Claims[0])
		}},
		{"missing-checks", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Claims[0].Checks = nil }},
		{"extra-checks", func(v *LaneVerdictEvidence) {
			c := &v.Verdict.BranchGate.Claims[0]
			c.Checks = append(c.Checks, c.Checks[0])
		}},
		{"different-claim", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Claims[0].ClaimID = "unrelated" }},
		{"different-check", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Claims[0].Checks[0].CheckID = "unrelated" }},
		{"different-check-hash", func(v *LaneVerdictEvidence) {
			v.Verdict.BranchGate.Claims[0].Checks[0].CheckHash = "sha256:" + strings.Repeat("0", 64)
		}},
		{"different-evidence-reference", func(v *LaneVerdictEvidence) {
			v.Verdict.BranchGate.Claims[0].Checks[0].EvidenceIDs = []string{"unrelated"}
		}},
		{"unknown-check-status", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Claims[0].Checks[0].Status = "unknown" }},
		{"tampered-check-status", func(v *LaneVerdictEvidence) {
			v.Verdict.BranchGate.Claims[0].Checks[0].Status = gatecontract.ResultTampered
		}},
		{"claim-contradicts-check", func(v *LaneVerdictEvidence) { v.Verdict.BranchGate.Claims[0].Status = gatecontract.ResultRejected }},
		{"pass-contradicts-exit", func(v *LaneVerdictEvidence) { exit := 1; v.Verdict.BranchGate.Claims[0].Checks[0].ExitCode = &exit }},
		{"pass-contradicts-all-claims", func(v *LaneVerdictEvidence) {
			claim := &v.Verdict.BranchGate.Claims[0]
			claim.Status, claim.Checks[0].Status = gatecontract.ResultRejected, gatecontract.ResultRejected
			exit := 1
			claim.Checks[0].ExitCode = &exit
		}},
		{"extra-protected-input", func(v *LaneVerdictEvidence) {
			v.Verdict.BranchGate.ProtectedInputs = []gatecontract.ProtectedInputFinding{{Status: gatecontract.InputChanged}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := fixtureOperationVerdict(t, "m-00000001")
			tc.mutate(&item)
			got := Derive(operationInput(item))
			if got.Step != StepBuild || got.Trust != TrustIntegrityWarning || got.Source != SourceNone || len(got.Reasons) == 0 {
				t.Fatalf("untrustworthy op evidence promoted or hidden: %+v", got)
			}
		})
	}
}

func TestOperationVerdictAcceptsActualEvaluatorAndPreservesDisplayRules(t *testing.T) {
	item := fixtureOperationVerdict(t, "m-00000001")
	// This proves why applying the general result validator would be wrong:
	// real command results have declared references but no artifact rows.
	if len(gatecontract.ValidateResult(*item.Verdict.BranchGate)) == 0 {
		t.Fatal("fixture must exercise the evaluator's declared/actual evidence distinction")
	}
	in := operationInput(item)
	got := Derive(in)
	if got.Step != StepVerify || got.Trust != TrustVerified || got.Source != SourceGate || got.GateResult != item.Verdict.BranchGate {
		t.Fatalf("honest evaluator evidence not retained: %+v", got)
	}
	if got.LandedSHA != "" {
		t.Fatal("gate evidence invented a landing")
	}
	item.Verdict.BranchGate.Claims[0].Checks[0].ExitCode = nil
	if got := Derive(operationInput(item)); got.Trust != TrustVerified {
		t.Fatalf("optional historical exit observation became a new requirement: %+v", got)
	}
	in.Receipts = []agents.Receipt{{Project: "demo", MissionRef: item.Lane.MissionRef, Graded: "pass"}}
	if got := Derive(in); got.Source != SourceGate || got.GateResult != item.Verdict.BranchGate {
		t.Fatalf("outcome gate source lost behind project-test evidence: %+v", got)
	}
	in.Land = LandInfo{Landed: true, SHA: "fixture-land"}
	if got := Derive(in); got.Step != StepLand || got.Trust != TrustVerified {
		t.Fatalf("Land no longer independent of gate verification: %+v", got)
	}
	in.Mission.Status = "done"
	if got := Derive(in); got.Step != StepDone || got.Trust != TrustVerified {
		t.Fatalf("Done with landed evidence changed: %+v", got)
	}
	in.Land = LandInfo{}
	in.EarliestTrailerAt = fixtureCutoff
	in.Mission.Comments = []registry.MissionComment{{At: "2026-06-01T00:00:00Z"}}
	if got := Derive(in); got.Step != StepVerify || got.Trust != TrustUnverified || got.Source != SourceNone {
		t.Fatalf("verified op overrode declared-done-without-land warning: %+v", got)
	}
	in.Mission.Comments = nil
	if got := Derive(in); got.Trust != TrustLegacy {
		t.Fatalf("verified op changed legacy override: %+v", got)
	}
	in = operationInput(item)
	in.VerdictByMission[item.Lane.MissionRef][0].Verdict.Eligible = false
	in.Receipts = []agents.Receipt{{Project: "demo", MissionRef: item.Lane.MissionRef, Graded: "pass"}}
	// A passing project test still reaches the Verify step and stays in the
	// reasons, but it ran with no base arm: it cannot hide the refused op
	// verdict behind a better word (changed 2026-11-13; it read verified).
	if got := Derive(in); got.Step != StepVerify || got.Trust != TrustIntegrityWarning || got.Source != SourceNone ||
		!strings.Contains(strings.Join(got.Reasons, "|"), "project tests passed") {
		t.Fatalf("refused op verdict hidden behind, or erased, passing project tests: %+v", got)
	}
}

func TestOperationVerdictAcceptsAnyAggregationAndMissionIDBinding(t *testing.T) {
	item := fixtureOperationVerdict(t, "m-00000001")
	contract := *item.Lane.GateContract
	contract.ID, contract.MissionRef, contract.Aggregation = "m-00000001", "", gatecontract.AggregateAny
	second := contract.Claims[0]
	second.ID = "second-claim"
	second.Checks = append([]gatecontract.GateCheck(nil), second.Checks...)
	second.Checks[0].ID = "second-check"
	contract.Claims = append(contract.Claims, second)
	frozen, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(frozen); len(issues) != 0 {
		t.Fatalf("invalid any-aggregation fixture: %v", issues)
	}
	item.Lane.GateContract = &frozen
	fixtureEvaluateOperation(t, &item, true)
	if item.Verdict.BranchGate.Claims[0].Status != gatecontract.ResultRejected {
		t.Fatal("opposite claim outcome was not delivered to the real evaluator")
	}
	if got := Derive(operationInput(item)); got.Step != StepVerify || got.Trust != TrustVerified || got.Source != SourceGate {
		t.Fatalf("valid any-aggregation/Mission-ID binding refused: %+v", got)
	}
}

func TestVerdictIndexKeepsOperationStageAndProjectBindings(t *testing.T) {
	first := fixtureOperationVerdict(t, "m-00000001")
	second := fixtureOperationVerdict(t, "m-00000002")
	other := fixtureOperationVerdict(t, "m-00000001")
	other.Lane.Project, other.Lane.MissionRef = "other", "other@m-00000001"
	stage := func(item LaneVerdictEvidence) operation.Stage {
		return operation.Stage{Lanes: []operation.Lane{item.Lane}, Integration: &operation.Integration{LaneVerdicts: []operation.LaneVerdict{item.Verdict}}}
	}
	ops := []*operation.Operation{
		{ID: "first-op", SchemaVersion: operation.CurrentSchemaVersion, Stages: []operation.Stage{stage(first)}},
		{ID: "second-op", SchemaVersion: operation.CurrentSchemaVersion, Stages: []operation.Stage{stage(second), stage(other)}},
		nil,
		{Stages: []operation.Stage{
			{Lanes: []operation.Lane{first.Lane}},                                                                                                        // no integration
			{Integration: &operation.Integration{LaneVerdicts: []operation.LaneVerdict{first.Verdict}}},                                                  // orphan
			{Lanes: []operation.Lane{first.Lane, first.Lane}, Integration: &operation.Integration{LaneVerdicts: []operation.LaneVerdict{first.Verdict}}}, // ambiguous
			{Lanes: []operation.Lane{{ID: "s0-l0"}}, Integration: &operation.Integration{LaneVerdicts: []operation.LaneVerdict{first.Verdict}}},          // unlinked
		}},
	}
	idx := VerdictIndex(ops)
	if len(idx) != 3 || len(idx[first.Lane.MissionRef]) != 1 || len(idx[second.Lane.MissionRef]) != 1 || len(idx[other.Lane.MissionRef]) != 1 {
		t.Fatalf("stage-local index lost or contaminated Mission bindings: %+v", idx)
	}
	if idx[first.Lane.MissionRef][0].OperationID != "first-op" || idx[second.Lane.MissionRef][0].OperationID != "second-op" {
		t.Fatal("same lane IDs crossed operation boundaries")
	}
	if got := Derive(Input{Project: fixtureProject(), Mission: fixtureMission("m-00000003", "now"), VerdictByMission: idx}); got.Step != StepShape {
		t.Fatalf("unrelated Mission inherited another verdict: %+v", got)
	}
}

func TestVerdictIndexDuplicateVerdictsCannotGrantProof(t *testing.T) {
	honest := fixtureOperationVerdict(t, "m-00000001")
	other := fixtureOperationVerdict(t, "m-00000002")
	other.Lane.ID, other.Verdict.LaneID = "s0-l1", "s0-l1"
	refused := honest.Verdict
	refused.Eligible, refused.Reason = false, "vacuous_gate: contradictory duplicate"
	for _, verdicts := range [][]operation.LaneVerdict{
		{honest.Verdict, refused, other.Verdict}, {refused, honest.Verdict, other.Verdict},
	} {
		idx := VerdictIndex([]*operation.Operation{{SchemaVersion: operation.CurrentSchemaVersion,
			Stages: []operation.Stage{{Lanes: []operation.Lane{honest.Lane, other.Lane},
				Integration: &operation.Integration{LaneVerdicts: verdicts}}}}})
		if len(idx[honest.Lane.MissionRef]) != 1 || !idx[honest.Lane.MissionRef][0].Ambiguous {
			t.Fatalf("duplicate verdict ambiguity not retained: %+v", idx)
		}
		in := operationInput(honest)
		in.VerdictByMission = idx
		if got := Derive(in); got.Trust != TrustIntegrityWarning || got.Step != StepBuild {
			t.Fatalf("one honest duplicate granted proof despite contradiction: %+v", got)
		}
		in.Mission.Id = "m-00000002"
		if got := Derive(in); got.Trust != TrustVerified || got.Step != StepVerify {
			t.Fatalf("duplicate verdict contaminated an unrelated lane: %+v", got)
		}
	}
}

func TestOperationVerdictProtectedInputContradictionsCannotGrantProof(t *testing.T) {
	item := fixtureOperationVerdict(t, "m-00000001")
	contract := *item.Lane.GateContract
	contract.ProtectedInputs = []gatecontract.ProtectedInput{{Kind: gatecontract.ProtectedTest, Path: "tests/feature", SHA256: strings.Repeat("0", 64)}}
	frozen, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(frozen); len(issues) != 0 {
		t.Fatalf("invalid protected-input fixture: %v", issues)
	}
	item.Lane.GateContract = &frozen
	for _, result := range []*gatecontract.GateResult{item.Verdict.BaseGate, item.Verdict.BranchGate} {
		result.ContractRevision = frozen.Revision
		result.ProtectedInputs = []gatecontract.ProtectedInputFinding{{Kind: gatecontract.ProtectedTest,
			Path: "tests/feature", ExpectedSHA256: strings.Repeat("0", 64), Status: gatecontract.InputUnchanged}}
	}
	if got := Derive(operationInput(item)); got.Trust != TrustVerified {
		t.Fatalf("consistent protected-input metadata refused: %+v", got)
	}
	for _, status := range []gatecontract.InputStatus{gatecontract.InputChanged, gatecontract.InputMissing, "unknown"} {
		item.Verdict.BranchGate.ProtectedInputs[0].Status = status
		if got := Derive(operationInput(item)); got.Trust != TrustIntegrityWarning {
			t.Fatalf("protected-input %s contradicted PASS but granted proof: %+v", status, got)
		}
	}
}

func TestOperationVerdictDeriveAllScansLandOnceColdAndNeverWhenWarm(t *testing.T) {
	dir := newLandRepo(t)
	landCommit(t, dir, "fixture.txt", "fixture", "chore: project fixture without Mission trailer")
	first, second := fixtureOperationVerdict(t, "m-00000001"), fixtureOperationVerdict(t, "m-00000002")
	second.Verdict.Eligible, second.Verdict.Reason = false, "vacuous_gate: no change"
	ev := Evidence{VerdictByMission: map[string][]LaneVerdictEvidence{
		first.Lane.MissionRef: {first}, second.Lane.MissionRef: {second},
	}}
	project := registry.ProjectConfig{Name: "demo", WorkingDir: dir}
	missions := []registry.Mission{{Id: "m-00000001", Status: "now"}, {Id: "m-00000002", Status: "next"}}
	check := func(got map[string]Result) {
		t.Helper()
		if len(got) != 2 || got["m-00000001"].Trust != TrustVerified || got["m-00000002"].Trust != TrustIntegrityWarning {
			t.Fatalf("batch did not keep Mission verdicts separate: %+v", got)
		}
	}
	before := landScanCalls.Load()
	check(DeriveAll(project, missions, ev, "main"))
	if calls := landScanCalls.Load() - before; calls != 1 {
		t.Fatalf("uncached batch scanned Land %d times for two Missions, want one", calls)
	}
	cache := &LandCache{data: landCacheFile{Projects: map[string]LandCacheEntry{}}}
	before = landScanCalls.Load()
	check(DeriveAllCached(project, missions, ev, cache))
	if calls := landScanCalls.Load() - before; calls != 1 {
		t.Fatalf("cold cached batch scanned Land %d times, want one", calls)
	}
	check(DeriveAllCached(project, missions, ev, cache))
	if calls := landScanCalls.Load() - before; calls != 1 {
		t.Fatalf("warm cached batch added Land scans: total=%d, want one", calls)
	}
}

// Owner decision 2026-11-13: a check that failed on the base and passed on
// the work reads verified whether or not anyone approved it (this reverses
// the earlier "never reads verified"); integrity_warning stays for refused,
// tampered and could-not-run verdicts.
func TestOperationVerdictOutcomeTrust(t *testing.T) {
	cases := []struct {
		name, reason, trust, source string
	}{
		{"passed_unapproved reads verified from the gate",
			"passed_unapproved: passed a check nobody approved (verifier outcome: passed_unapproved)", TrustVerified, SourceGate},
		{"approved and passed reads verified",
			"verified: an approved check passed (verifier outcome: verified)", TrustVerified, SourceGate},
		{"tampered stays an integrity warning",
			"branch_gate_tampered: check files changed (verifier outcome: tampered)", TrustIntegrityWarning, SourceNone},
		{"could not run stays an integrity warning",
			"branch_gate_infrastructure-error: tool missing (verifier outcome: could_not_run)", TrustIntegrityWarning, SourceNone},
		{"not discriminating stays an integrity warning",
			"vacuous_gate: bare artifact (verifier outcome: not_discriminating)", TrustIntegrityWarning, SourceNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			item := fixtureOperationVerdict(t, "m-00000001")
			item.Verdict.Reason = c.reason
			got := Derive(operationInput(item))
			if got.Trust != c.trust || got.Source != c.source {
				t.Fatalf("trust/source = %s/%s, want %s/%s: %+v", got.Trust, got.Source, c.trust, c.source, got)
			}
			if c.trust == TrustUnverified {
				if got.Step != StepVerify || !strings.Contains(strings.Join(got.Reasons, "|"), "passed a check nobody approved") {
					t.Fatalf("unapproved reason or step missing: %+v", got)
				}
			}
		})
	}
}
