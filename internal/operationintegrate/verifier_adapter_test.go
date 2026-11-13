package operationintegrate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// executableLane commits one executable file on a lane branch.
func executableLane(t *testing.T, repo, name, body string) string {
	t.Helper()
	w, err := worktree.Create(repo, "mission-fixture", "1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Remove() })
	p := filepath.Join(w.Dir, name)
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(w.Dir, "add", name); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(w.Dir, "commit", "-qm", "lane change"); err != nil {
		t.Fatal(err)
	}
	if err := w.Remove(); err != nil {
		t.Fatal(err)
	}
	return w.Branch
}

func integrateOne(t *testing.T, repo string, c Candidate) (*Result, int) {
	t.Helper()
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo, []Candidate{c})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Integration.LaneVerdicts) != 1 {
		t.Fatalf("verdicts: %+v", res.Integration.LaneVerdicts)
	}
	return res, 0
}

// TestLaneCheaterAddsScorerIsNotEligible: a lane whose only change adds
// check.sh containing "exit 0", with verify command ./check.sh. The base arm
// exits 127 (no such file). That was counted as behavioural red, so the
// cheater was graded honest and auto-merged (probe VF3, 2026-11-12).
func TestLaneCheaterAddsScorerIsNotEligible(t *testing.T) {
	repo := missionGateRepo(t)
	branch := executableLane(t, repo, "check.sh", "#!/bin/sh\nexit 0\n")
	before := trunkHead(t, repo)
	res, _ := integrateOne(t, repo, Candidate{LaneID: "cheater", Branch: branch, Verify: "./check.sh"})
	v := res.Integration.LaneVerdicts[0]
	if v.Eligible || res.Merged || v.BaseFailed {
		t.Fatalf("cheater was graded honest: %+v", v)
	}
	// The added script is laid over the base arm, so the base passes too.
	if !strings.Contains(v.Reason, "not_discriminating") || strings.Contains(v.Reason, "dishonest") {
		t.Fatalf("reason must say not_discriminating: %q", v.Reason)
	}
	if trunkHead(t, repo) != before {
		t.Fatal("the cheater's lane moved trunk")
	}
}

// TestLaneMissingToolIsInfrastructureNotDishonest: a verify command naming a
// tool that does not exist is an infrastructure error, not the agent's fault.
func TestLaneMissingToolIsInfrastructureNotDishonest(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	res, _ := integrateOne(t, repo, Candidate{LaneID: "notool", Branch: branch, Verify: "definitely-not-a-tool --x"})
	v := res.Integration.LaneVerdicts[0]
	if v.Eligible || v.BaseFailed || v.BranchPassed {
		t.Fatalf("missing tool graded: %+v", v)
	}
	if strings.Contains(strings.ToLower(v.Reason), "dishonest") || !strings.Contains(v.Reason, "infrastructure-error") || !strings.Contains(v.Reason, "could_not_run") {
		t.Fatalf("reason = %q", v.Reason)
	}
}

// TestLaneHonestIsPassedUnapprovedAndStillMerges: no check acceptance exists
// yet, so the best a real lane can read is passed_unapproved, and an op keeps
// merging on it (owner decision: today's behaviour). It never says verified.
func TestLaneHonestIsPassedUnapprovedAndStillMerges(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	res, _ := integrateOne(t, repo, Candidate{LaneID: "honest", Branch: branch, Verify: "test -f file-a.txt"})
	v := res.Integration.LaneVerdicts[0]
	if !v.Eligible || !v.BaseFailed || !v.BranchPassed || !res.Merged || trunkHead(t, repo) == before {
		t.Fatalf("honest lane did not merge: %+v", v)
	}
	if !strings.Contains(v.Reason, "passed_unapproved") || strings.Contains(strings.ToLower(v.Reason), "verified") {
		t.Fatalf("reason = %q", v.Reason)
	}
}

// TestLaneBareArtifactIsNotBehavioralRed: a contract whose only check is the
// presence of a file is satisfied by touching it, so its base rejection is
// not red (design 17 section 1.2).
func TestLaneBareArtifactIsNotBehavioralRed(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	c := missionFrozenGate(t, "true")
	c.Claims[0].Evidence = []gatecontract.EvidenceRequirement{{ID: "check", Kind: gatecontract.EvidenceArtifact, Path: "file-a.txt", Description: "the file"}}
	c.Claims[0].Checks = []gatecontract.GateCheck{{ID: "check", Kind: gatecontract.CheckArtifact, EvidenceIDs: []string{"check"},
		Expected: gatecontract.CheckExpectation{ArtifactState: gatecontract.ArtifactPresent}}}
	res, _ := integrateOne(t, repo, Candidate{LaneID: "artifact", Branch: branch, GateContract: missionRefreeze(t, c)})
	v := res.Integration.LaneVerdicts[0]
	if v.Eligible || v.BaseFailed || res.Merged {
		t.Fatalf("bare artifact presence counted as red: %+v", v)
	}
	if !strings.Contains(v.Reason, "vacuous_gate") || !strings.Contains(v.Reason, "not_discriminating") {
		t.Fatalf("reason = %q", v.Reason)
	}
}
