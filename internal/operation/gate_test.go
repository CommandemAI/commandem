package operation

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// New fields enter through JSON and existing APIs, so the original core can
// compile these controls and fail semantically rather than on missing symbols.
func TestMissionGatePlanAndStoreRetainFrozenNamedFields(t *testing.T) {
	contract := opGateFixture(t)
	candidate := opGateCandidate(t, contract, "printf legacy")
	plan := Plan(PlanInput{Candidates: []Candidate{candidate}, Now: t0})
	if len(plan.Operation.Stages) != 1 || len(plan.Operation.Stages[0].Lanes) != 1 {
		t.Fatalf("frozen Mission gate was not admitted: %+v", plan)
	}
	lane := plan.Operation.Stages[0].Lanes[0]
	if lane.Verify != "printf legacy" {
		t.Fatal("the explicit legacy Verify field must remain unchanged")
	}
	if plan.Operation.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("operation schema = %d, want %d", plan.Operation.SchemaVersion, CurrentSchemaVersion)
	}
	want, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := json.Marshal(opGateLaneContract(t, &lane)); err != nil || string(got) != string(want) {
		t.Fatalf("Plan changed the frozen definition: %s; %v", got, err)
	}
	store := OpenAt(t.TempDir())
	if err := store.Create(plan.Operation); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(plan.Operation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("stored schema = %d, want %d", loaded.SchemaVersion, CurrentSchemaVersion)
	}
	if got, err := json.Marshal(opGateLaneContract(t, &loaded.Stages[0].Lanes[0])); err != nil || string(got) != string(want) {
		t.Fatalf("Store lost frozen definition: %s; %v", got, err)
	}
}

func TestMissionGatePlannerFreezesNestedValuesWithoutAliasingCandidate(t *testing.T) {
	candidate := opGateCandidate(t, opGateFixture(t), "")
	source := opGateField(t, &candidate, "GateContract").Interface().(*gatecontract.GateContract)
	plan := Plan(PlanInput{Candidates: []Candidate{candidate}, Now: t0})
	frozen := opGateLaneContract(t, &plan.Operation.Stages[0].Lanes[0])
	before, err := json.Marshal(frozen)
	if err != nil {
		t.Fatal(err)
	}
	source.Claims[0].Evidence[0].Description = "changed source evidence"
	source.Claims[0].Checks[0].Command = "changed source command"
	source.Claims[0].Checks[0].EvidenceIDs[0] = "changed-source-id"
	*source.Claims[0].Checks[0].Expected.ExitCode = 7
	source.Claims[0].Checks[0].NegativeControl.Fixture = "changed-fixture"
	source.MutationPolicy.Change[0] = "changed-path"
	source.Limitations[0] = "changed limitation"
	*source.Provenance.ReviewedAt = t0.AddDate(1, 0, 0)
	source.Preflight.Checks[0].Negative.OutputExcerpt = "changed source excerpt"
	*source.Preflight.Checks[0].Negative.ExitCode = 9
	source.Preflight.Diagnostics[0].Message = "changed diagnostic"
	source.Preflight.ProtectedInputs[0].Detail = "changed snapshot"
	after, err := json.Marshal(frozen)
	if err != nil || string(before) != string(after) {
		t.Fatalf("candidate mutation changed owner-reviewed operation definition: %v", err)
	}
}

func TestMissionGateValidationRejectsInvalidBindingsWithoutLegacyFallback(t *testing.T) {
	cases := []struct {
		name string
		edit func(*gatecontract.GateContract)
	}{
		{"project", func(c *gatecontract.GateContract) { c.Project = "other" }},
		{"mission", func(c *gatecontract.GateContract) { c.MissionRef = "fixture@m-0000000b" }},
		{"invalid-id", func(c *gatecontract.GateContract) { c.ID = "UPPER" }},
		{"missing-revision", func(c *gatecontract.GateContract) { c.Revision = "" }},
		{"stale-revision", func(c *gatecontract.GateContract) { c.Goal = "changed authored goal" }},
		{"future-contract", func(c *gatecontract.GateContract) { c.SchemaVersion = 2 }},
		{"old-contract", func(c *gatecontract.GateContract) { c.SchemaVersion = 0 }},
		{"malformed-check", func(c *gatecontract.GateContract) { c.Claims[0].Checks[0].Command = "" }},
		{"unrelated-unscoped-id", func(c *gatecontract.GateContract) { c.MissionRef = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			contract := opGateFixture(t)
			tc.edit(contract)
			if tc.name != "missing-revision" && tc.name != "stale-revision" && contract.SchemaVersion == 1 {
				contract.Revision, _ = contract.ComputeRevision()
			}
			op := opGateOperation(t, contract)
			if err := op.Validate(); err == nil {
				t.Fatal("invalid frozen gate must refuse despite a nonempty legacy Verify")
			}
		})
	}
}

func TestMissionGateExactReferenceAndDurableIDConventionRemainValid(t *testing.T) {
	for _, convention := range []bool{false, true} {
		contract := opGateFixture(t)
		if convention {
			contract.ID, contract.MissionRef = "m-0000000a", ""
			contract.Revision, _ = contract.ComputeRevision()
		}
		if err := opGateOperation(t, contract).Validate(); err != nil {
			t.Fatalf("valid Mission binding refused: %v", err)
		}
	}
}

func TestMissionGateLegacyRecordsRemainReadableAndFutureSchemaRefuses(t *testing.T) {
	for _, schema := range []int{1, 2, 3, CurrentSchemaVersion, CurrentSchemaVersion + 1} {
		op := opGateOperation(t, nil)
		op.SchemaVersion = schema
		err := op.Validate()
		if schema <= CurrentSchemaVersion && err != nil {
			t.Fatalf("legacy/current schema %d refused: %v", schema, err)
		}
		if schema > CurrentSchemaVersion && !errors.Is(err, ErrNewerSchema) {
			t.Fatalf("future execution/write schema must refuse with ErrNewerSchema, got %v", err)
		}
	}
}

func TestMissionGateWarningsAreDerivedForPlanShowAndReportWithoutDuplicates(t *testing.T) {
	plan := Plan(PlanInput{Candidates: []Candidate{opGateCandidate(t, nil, "")}, Now: t0})
	if len(plan.Warnings) != 1 || plan.Warnings[0].Kind != "vacuous_gate" {
		t.Fatalf("missing source finding: %+v", plan.Warnings)
	}
	for _, view := range []PlanResult{plan, {Operation: plan.Operation}} {
		out := Render(view)
		if strings.Count(out, "[vacuous_gate]") != 1 || !strings.Contains(out, "repo-health evidence only") {
			t.Fatalf("show/report must derive exactly one honest source finding:\n%s", out)
		}
	}
	for _, candidate := range []Candidate{opGateCandidate(t, nil, "printf explicit"), opGateCandidate(t, opGateFixture(t), "")} {
		if got := Plan(PlanInput{Candidates: []Candidate{candidate}, Now: t0}); len(got.Warnings) != 0 {
			t.Fatalf("explicit/structured gate should not report absent Mission proof: %+v", got.Warnings)
		}
	}
}

func TestMissionGateResultBoundClonesOutputsButPreservesAuthoredIdentity(t *testing.T) {
	op := opGateOperation(t, opGateFixture(t))
	long := strings.Repeat("λ", (4<<10)+100)
	result := gatecontract.GateResult{
		ContractID: "outcome-a", ContractRevision: "sha256:" + strings.Repeat("a", 64),
		Status: gatecontract.ResultRejected,
		Claims: []gatecontract.ClaimResult{{ClaimID: "claim", Statement: "unchanged authored statement", Detail: long,
			Checks: []gatecontract.CheckResult{{CheckID: "check", CheckHash: "sha256:" + strings.Repeat("b", 64), Detail: long,
				EvidenceIDs: []string{"unchanged-evidence"}}}}},
		Evidence: []gatecontract.EvidenceReference{{ID: "unchanged-evidence", Path: "unchanged/path.txt"}},
	}
	opGateSetVerdict(t, op, result)
	source := opGateField(t, &op.Stages[0].Integration.LaneVerdicts[0], "BaseGate").Interface().(*gatecontract.GateResult)
	contractBefore, _ := json.Marshal(opGateLaneContract(t, &op.Stages[0].Lanes[0]))
	op.Bound()
	bounded := opGateField(t, &op.Stages[0].Integration.LaneVerdicts[0], "BaseGate").Interface().(*gatecontract.GateResult)
	if bounded == source || source.Claims[0].Checks[0].Detail != long {
		t.Fatal("Bound must copy result storage rather than mutate an aliased evaluator receipt")
	}
	for _, detail := range []string{bounded.Claims[0].Detail, bounded.Claims[0].Checks[0].Detail} {
		if len(detail) > 4<<10 || !utf8.ValidString(detail) || !strings.HasSuffix(detail, TruncationMarker) {
			t.Fatalf("output bound must retain a rune-safe truncation marker: %d bytes", len(detail))
		}
	}
	if bounded.ContractRevision != result.ContractRevision || bounded.Claims[0].Checks[0].CheckHash != result.Claims[0].Checks[0].CheckHash || !reflect.DeepEqual(bounded.Evidence, result.Evidence) {
		t.Fatal("result bounds must preserve revisions, hashes and evidence")
	}
	contractAfter, _ := json.Marshal(opGateLaneContract(t, &op.Stages[0].Lanes[0]))
	if string(contractBefore) != string(contractAfter) {
		t.Fatal("Bound changed the authored frozen contract")
	}
	out := Render(PlanResult{Operation: op})
	if !strings.Contains(out, "base-gate=rejected") || !strings.Contains(out, "branch-gate=unknown") {
		t.Fatalf("report must retain typed gate status instead of inferring it from booleans:\n%s", out)
	}
}

func TestMissionGateNewPayloadBoundsRejectDefinitionEvidenceAndAggregateOverflow(t *testing.T) {
	t.Run("authored-definition", func(t *testing.T) {
		contract := opGateFixture(t)
		contract.Goal = strings.Repeat("x", (1<<20)+1)
		contract.Revision, _ = contract.ComputeRevision()
		if err := opGateOperation(t, contract).Validate(); err == nil || !strings.Contains(err.Error(), "payload bound") {
			t.Fatalf("oversized authored definition must refuse, got %v", err)
		}
	})
	t.Run("result-evidence", func(t *testing.T) {
		op := opGateOperation(t, nil)
		opGateSetVerdict(t, op, gatecontract.GateResult{Evidence: []gatecontract.EvidenceReference{{ID: strings.Repeat("x", (1<<20)+1)}}})
		if err := op.Validate(); err == nil || !strings.Contains(err.Error(), "payload bound") {
			t.Fatalf("oversized evidence must refuse rather than truncate identity, got %v", err)
		}
	})
	t.Run("aggregate-new-fields-only", func(t *testing.T) {
		op := opGateOperation(t, nil)
		var lanes []Lane
		for i := 0; i < 20; i++ {
			contract := opGateFixture(t)
			contract.Goal = strings.Repeat("x", 850000)
			contract.Revision, _ = contract.ComputeRevision()
			lane := opGateOperation(t, contract).Stages[0].Lanes[0]
			lane.ID = fmt.Sprintf("s0-l%d", i)
			lanes = append(lanes, lane)
		}
		op.Stages[0].Lanes = lanes
		if err := op.Validate(); err == nil || !strings.Contains(err.Error(), "aggregate bound") {
			t.Fatalf("new gate fields over 16MiB must refuse, got %v", err)
		}
	})
}

func opGateFixture(t *testing.T) *gatecontract.GateContract {
	t.Helper()
	exit, controlExit := 0, 1
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: 1, ID: "outcome-a", Title: "Mission outcome",
		Project: "fixture", MissionRef: "fixture@m-0000000a", Goal: "Prove the Mission outcome",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		Limitations: []string{"Does not prove deployment"}, MutationPolicy: gatecontract.MutationPolicy{Change: []string{"src/**"}},
		Provenance: gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true, ReviewedAt: &t0},
		Claims: []gatecontract.CompletionClaim{{ID: "claim", Statement: "Required file exists",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "output", Kind: gatecontract.EvidenceTest, Description: "Check output"}},
			Checks: []gatecontract.GateCheck{{ID: "check", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"output"},
				Command: "test -f file-a.txt", TimeoutSeconds: 5, Expected: gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: "fixtures/control.txt", FixtureSHA256: strings.Repeat("a", 64), Expected: gatecontract.ControlRed}}}}},
	}
	contract.Revision, _ = contract.ComputeRevision()
	contract.Preflight = &gatecontract.GatePreflight{Checks: []gatecontract.PreflightCheck{{Negative: &gatecontract.ControlEvidence{ExitCode: &controlExit, OutputExcerpt: "negative control"}}},
		Diagnostics: []gatecontract.PreflightDiagnostic{{Message: "fixture diagnostic"}}, ProtectedInputs: []gatecontract.ProtectedInputSnapshot{{Detail: "fixture snapshot"}}}
	if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
		t.Fatal(issues)
	}
	return &contract
}

func opGateCandidate(t *testing.T, contract *gatecontract.GateContract, verify string) Candidate {
	t.Helper()
	value := map[string]any{"Project": "fixture", "MissionRef": "fixture@m-0000000a", "Title": "Mission outcome", "Tier": TierNow, "Verify": verify}
	if contract != nil {
		value["gate_contract"] = contract
	}
	var candidate Candidate
	opGateDecode(t, value, &candidate)
	return candidate
}

func opGateOperation(t *testing.T, contract *gatecontract.GateContract) *Operation {
	t.Helper()
	lane := map[string]any{"id": "s0-l1", "project": "fixture", "mission_ref": "fixture@m-0000000a", "verify": "printf legacy", "state": LanePlanned}
	if contract != nil {
		lane["gate_contract"] = contract
	}
	op := New("gate-fixture", "2026-W42", t0)
	opGateDecode(t, map[string]any{"schema_version": 3, "stages": []any{map[string]any{"index": 0, "lanes": []any{lane}}}}, op)
	return op
}

func opGateSetVerdict(t *testing.T, op *Operation, result gatecontract.GateResult) {
	t.Helper()
	var integration Integration
	opGateDecode(t, map[string]any{"status": "awaiting_review", "lane_verdicts": []any{map[string]any{"lane_id": "s0-l1", "base_gate": result}}}, &integration)
	op.Stages[0].Integration = &integration
}

func opGateDecode(t *testing.T, value, out any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err == nil {
		err = json.Unmarshal(data, out)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func opGateField(t *testing.T, value any, name string) reflect.Value {
	t.Helper()
	field := reflect.ValueOf(value).Elem().FieldByName(name)
	if !field.IsValid() || field.IsNil() {
		t.Fatalf("named frozen field %s is missing", name)
	}
	return field
}

func opGateLaneContract(t *testing.T, lane *Lane) *gatecontract.GateContract {
	t.Helper()
	return opGateField(t, lane, "GateContract").Interface().(*gatecontract.GateContract)
}
