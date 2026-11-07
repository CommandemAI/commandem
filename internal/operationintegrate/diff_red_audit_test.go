package operationintegrate

import (
	"context"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"testing"
)

func TestAuditDiffAloneCannotSupplyBehavioralRed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	c := missionFrozenGate(t, "true")
	c.Claims[0].Evidence = append(c.Claims[0].Evidence, gatecontract.EvidenceRequirement{ID: "diff", Kind: gatecontract.EvidenceDiff, Description: "committed change"})
	c.Claims[0].Checks = append(c.Claims[0].Checks, gatecontract.GateCheck{ID: "diff", Kind: gatecontract.CheckDiff, EvidenceIDs: []string{"diff"}, Expected: gatecontract.CheckExpectation{DiffState: gatecontract.DiffChanged}})
	result, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo, []Candidate{{LaneID: "diff-only-red", Branch: branch, GateContract: missionRefreeze(t, c)}})
	if err != nil {
		t.Fatal(err)
	}
	verdict := result.Integration.LaneVerdicts[0]
	if result.Merged || verdict.Eligible || verdict.BaseFailed {
		t.Fatalf("diff manufactured RED for passing behavior: merged=%t verdict=%+v", result.Merged, verdict)
	}
	if verdict.BaseGate.Status != gatecontract.ResultRejected || verdict.BranchGate.Status != gatecontract.ResultPassed {
		t.Fatal("diff check must still report its real outcomes")
	}
}
