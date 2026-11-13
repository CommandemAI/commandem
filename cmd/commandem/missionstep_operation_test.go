package main

// These controls use only the pre-treatment APIs. The store and production
// evidence loader must preserve the distinction between an authored gate and
// its recorded baseline/branch verdict; a receipt is deliberately absent.
import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

func missionStepOperationHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, home)
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
}

func missionStepOperationLane(t *testing.T, id string, baseExit, branchExit int) (operation.Lane, operation.LaneVerdict) {
	t.Helper()
	zero := 0
	c := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "mission-outcome", Title: "Mission outcome", Project: "fixture", MissionRef: "fixture@" + id,
		Goal:        "The Mission check distinguishes unchanged work from completion.",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		Limitations: []string{"Recorded fixture verdict only; no provider or live project was evaluated."},
		Provenance:  gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Claims: []gatecontract.CompletionClaim{{ID: "feature", Statement: "The feature check passes.",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "check-output", Kind: gatecontract.EvidenceObservation, Description: "Check exit status"}},
			Checks: []gatecontract.GateCheck{{ID: "feature-check", Kind: gatecontract.CheckCommand,
				Command: "fixture-check-never-executed", TimeoutSeconds: 2, EvidenceIDs: []string{"check-output"},
				Expected: gatecontract.CheckExpectation{ExitCode: &zero}}}}},
	}
	frozen, err := c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(frozen); len(issues) != 0 {
		t.Fatalf("invalid authored fixture: %v", issues)
	}
	root := t.TempDir()
	evaluate := func(exit int, changed bool, run string) gatecontract.GateResult {
		calls := 0
		result := gatecontract.Evaluate(context.Background(), frozen, root, run, changed,
			func(_ context.Context, gotRoot string, check gatecontract.GateCheck, fixture, phase string) gatecontract.CommandExecution {
				calls++
				if gotRoot != root || check.Command != frozen.Claims[0].Checks[0].Command || fixture != "" || phase != "execution" {
					t.Fatal("evaluator did not deliver the frozen execution check")
				}
				return gatecontract.CommandExecution{ExitCode: exit}
			})
		if calls != 1 || len(result.Claims) != 1 || len(result.Claims[0].Checks[0].EvidenceIDs) != 1 || len(result.Evidence) != 0 {
			t.Fatalf("unexpected evaluator execution/evidence: calls=%d result=%+v", calls, result)
		}
		return result
	}
	base := evaluate(baseExit, false, "baseline")
	branch := evaluate(branchExit, true, "branch")
	v := operation.LaneVerdict{LaneID: "s0-l0", BaseGate: &base, BranchGate: &branch,
		BaseFailed: base.Status == gatecontract.ResultRejected, BranchPassed: branch.Status == gatecontract.ResultPassed}
	v.Eligible = v.BaseFailed && v.BranchPassed
	if !v.BaseFailed {
		v.Reason = "vacuous_gate: Mission checks already pass on unchanged trunk"
	} else if !v.BranchPassed {
		v.Reason = "branch_gate_rejected: Mission completion was not established"
	}
	return operation.Lane{ID: v.LaneID, Project: "fixture", MissionRef: frozen.MissionRef,
		GateContract: &frozen, State: operation.LaneDispatched, RunID: "recorded-lane"}, v
}

func missionStepStoreOperation(t *testing.T, lane operation.Lane, verdict *operation.LaneVerdict) {
	t.Helper()
	op := operation.New("Mission step fixture", "2026-W43", time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC))
	op.Stages = []operation.Stage{{Index: 0, Lanes: []operation.Lane{lane}}}
	if verdict != nil {
		op.Stages[0].Integration = &operation.Integration{Status: "awaiting_review",
			LaneVerdicts: []operation.LaneVerdict{*verdict},
			SuiteRuns:    []operation.SuiteRun{{Command: "healthy-suite-never-executed", Passed: true}}}
	}
	if err := operation.Open().Create(op); err != nil {
		t.Fatal(err)
	}
	loaded, err := operation.Open().Load(op.ID)
	if err != nil || len(loaded.Stages) != 1 || loaded.Stages[0].Lanes[0].GateContract.Revision != lane.GateContract.Revision {
		t.Fatalf("operation store did not preserve the frozen lane: %+v (%v)", loaded, err)
	}
}

func TestMissionStepOperationRecordedGateVerdicts(t *testing.T) {
	cases := []struct {
		name                string
		base, branch        int
		reason              string
		step, trust, source string
	}{
		// Red on base and green on branch, but written with no verifier
		// outcome: nothing says the check was approved, so it is not verified.
		{"honest", 1, 0, "", missionstep.StepVerify, missionstep.TrustUnverified, missionstep.SourceGate},
		// The same evidence with the verifier's verified outcome on record.
		{"honest-approved", 1, 0, "verified: an approved check passed (verifier outcome: verified)", missionstep.StepVerify, missionstep.TrustVerified, missionstep.SourceGate},
		{"vacuous", 0, 0, "", missionstep.StepBuild, missionstep.TrustIntegrityWarning, missionstep.SourceNone},
		{"dishonest", 1, 1, "", missionstep.StepBuild, missionstep.TrustIntegrityWarning, missionstep.SourceNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			missionStepOperationHome(t)
			lane, verdict := missionStepOperationLane(t, "m-00000001", tc.base, tc.branch)
			if tc.reason != "" {
				verdict.Reason = tc.reason
			}
			missionStepStoreOperation(t, lane, &verdict)
			ev := loadMissionStepEvidence()
			if len(ev.Receipts) != 0 || len(ev.LaneByMission[lane.MissionRef]) != 1 {
				t.Fatalf("fixture must link through its stored op lane alone: %+v", ev)
			}
			got := missionstep.DeriveAll(registry.ProjectConfig{Name: "fixture", WorkingDir: t.TempDir()},
				[]registry.Mission{{Id: "m-00000001", Status: "now"}}, ev, "main")["m-00000001"]
			if got.Step != tc.step || got.Trust != tc.trust || got.Source != tc.source {
				t.Fatalf("stored %s op verdict = %s/%s/%s, want %s/%s/%s; reasons=%v", tc.name,
					got.Step, got.Trust, got.Source, tc.step, tc.trust, tc.source, got.Reasons)
			}
			if strings.HasPrefix(tc.name, "honest") && (got.GateResult == nil || got.GateResult.ContractRevision != lane.GateContract.Revision || got.GateResult.Status != gatecontract.ResultPassed) {
				t.Fatalf("verified display lost the executed branch gate evidence: %+v", got)
			}
		})
	}
}

func TestMissionStepOperationAuthoredGateAndRepeatedLaneIDs(t *testing.T) {
	missionStepOperationHome(t)
	honest, honestVerdict := missionStepOperationLane(t, "m-00000001", 1, 0)
	vacuous, vacuousVerdict := missionStepOperationLane(t, "m-00000002", 0, 0)
	authored, _ := missionStepOperationLane(t, "m-00000003", 1, 0)
	// Each operation reuses s0-l0. A global LaneID map can attach the honest
	// verdict to the wrong Mission or discard one of the recorded outcomes.
	missionStepStoreOperation(t, honest, &honestVerdict)
	missionStepStoreOperation(t, vacuous, &vacuousVerdict)
	missionStepStoreOperation(t, authored, nil)
	got := missionstep.DeriveAll(registry.ProjectConfig{Name: "fixture", WorkingDir: t.TempDir()},
		[]registry.Mission{{Id: "m-00000001", Status: "now"}, {Id: "m-00000002", Status: "now"}, {Id: "m-00000003", Status: "next"}}, loadMissionStepEvidence(), "main")
	for id, want := range map[string]string{"m-00000001": missionstep.TrustUnverified, "m-00000002": missionstep.TrustIntegrityWarning, "m-00000003": missionstep.TrustUngated} {
		if got[id].Trust != want {
			t.Errorf("Mission %s trust=%s, want %s; same LaneID must stay operation-local", id, got[id].Trust, want)
		}
	}
	if got["m-00000003"].Step != missionstep.StepBuild || got["m-00000003"].Source != missionstep.SourceNone {
		t.Fatalf("authored gate without a verdict became verification: %+v", got["m-00000003"])
	}
}
