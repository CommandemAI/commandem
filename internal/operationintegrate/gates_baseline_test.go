package operationintegrate

// These controls intentionally compile against the old public API. Unknown
// candidate fields travel through wire JSON, so baseline RED is behavioral,
// never an undefined-symbol failure. Keep this file unchanged for treatment.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/worktree"
)

func missionGateRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for key, value := range map[string]string{
		"GIT_AUTHOR_NAME": "fixture", "GIT_COMMITTER_NAME": "fixture",
		"GIT_AUTHOR_EMAIL": "fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL": "fixture@users.noreply.github.com",
	} {
		t.Setenv(key, value)
	}
	for _, key := range []string{"GIT_DIR", "GIT_INDEX_FILE", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
		// t.Setenv registers exact restoration; Git requires absence rather
		// than an empty path for these variables during the fixture.
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	repo := testRepo(t)
	if _, err := runGit(repo, "config", "core.hooksPath", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return repo
}

func missionGateLane(t *testing.T, repo, filename string) string {
	t.Helper()
	w, err := worktree.Create(repo, "mission-fixture", "1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Remove() })
	if filename != "" {
		if err := os.WriteFile(filepath.Join(w.Dir, filename), []byte("feature\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(w.Dir, "add", filename); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(w.Dir, "commit", "-qm", "fixture feature"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Remove(); err != nil {
		t.Fatal(err)
	}
	return w.Branch
}

func missionFrozenGate(t *testing.T, command string) gatecontract.GateContract {
	t.Helper()
	exit := 0
	c := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "mission-fixture", Title: "Feature exists", Project: "fixture", MissionRef: "fixture@m-fixture",
		Goal: "The feature file exists.", Limitations: []string{"Does not establish behavior outside the fixture."}, Aggregation: gatecontract.AggregateAll,
		FailurePolicy: gatecontract.FailureStop,
		Provenance:    gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Claims: []gatecontract.CompletionClaim{{ID: "feature", Statement: "Feature exists",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "check", Kind: gatecontract.EvidenceObservation, Description: "Feature check exit status"}},
			Checks: []gatecontract.GateCheck{{ID: "check", Kind: gatecontract.CheckCommand, Command: command,
				EvidenceIDs: []string{"check"}, TimeoutSeconds: 2, Expected: gatecontract.CheckExpectation{ExitCode: &exit}}}}},
	}
	frozen, err := c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(frozen); len(issues) != 0 {
		t.Fatalf("INVALID gate fixture: %v", issues)
	}
	return frozen
}

func missionWireCandidate(t *testing.T, branch, verify string, contract *gatecontract.GateContract, reviewOnly bool) Candidate {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"LaneID": "lane-fixture", "Branch": branch, "Verify": verify,
		"gate_contract": contract, "review_only": reviewOnly})
	if err != nil {
		t.Fatal(err)
	}
	var c Candidate
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMissionGateWireContractIntegratesAgainstHealthySuite(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	contract := missionFrozenGate(t, "test -f file-a.txt")
	c := missionWireCandidate(t, branch, "", &contract, false)
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo, []Candidate{c})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Merged || res.Integration.Status != "passed" {
		t.Fatalf("Mission gate RED/GREEN should merge despite independently healthy suite: %+v", res.Integration)
	}
	if trunkHead(t, repo) == before {
		t.Fatal("reported merge did not move trunk")
	}
	if _, err := os.Stat(filepath.Join(repo, "file-a.txt")); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(res.Integration.LaneVerdicts[0])
	if err != nil {
		t.Fatal(err)
	}
	var verdict struct {
		Base   *gatecontract.GateResult `json:"base_gate"`
		Branch *gatecontract.GateResult `json:"branch_gate"`
	}
	if err := json.Unmarshal(data, &verdict); err != nil {
		t.Fatal(err)
	}
	if verdict.Base == nil || verdict.Branch == nil || verdict.Base.Status != gatecontract.ResultRejected || verdict.Branch.Status != gatecontract.ResultPassed {
		t.Fatalf("missing typed behavioral evidence: %s", data)
	}
	if verdict.Base.ContractRevision != contract.Revision || verdict.Branch.ContractRevision != contract.Revision {
		t.Fatal("frozen revision lost")
	}
}

func TestMissionGateReviewOnlyHealthCannotAuthorizeMerge(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	// Even accidentally discriminating repo-health fallback is not Mission proof.
	c := missionWireCandidate(t, branch, "test -f file-a.txt", nil, true)
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo, []Candidate{c})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || res.Integration.Status != "awaiting_review" {
		t.Fatalf("fallback health authorized merge: %+v", res.Integration)
	}
	v := res.Integration.LaneVerdicts[0]
	if !v.BaseFailed || !v.BranchPassed || v.Eligible || !strings.Contains(v.Reason, "vacuous_gate") {
		t.Fatalf("health evidence/causal refusal lost: %+v", v)
	}
	if trunkHead(t, repo) != before {
		t.Fatal("fallback moved trunk")
	}
}

func TestMissionGateLegacyChecksNeverExecuteInPrimary(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	var dirs []string
	gate := func(ctx context.Context, dir, command string) GateRun {
		dirs = append(dirs, dir)
		return DefaultRunGate(ctx, dir, command)
	}
	res, err := IntegrateProject(context.Background(), Config{SuiteCommand: "true", RunGate: gate}, repo,
		[]Candidate{{LaneID: "legacy", Branch: branch, Verify: "touch .gate-cwd-marker; test -f file-a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || !res.Integration.LaneVerdicts[0].Eligible {
		t.Fatalf("legacy explicit command semantics changed: %+v", res.Integration)
	}
	if _, err := os.Stat(filepath.Join(repo, ".gate-cwd-marker")); !os.IsNotExist(err) {
		t.Fatalf("gate wrote primary marker: %v", err)
	}
	if trunkHead(t, repo) != before {
		t.Fatal("manual review moved trunk")
	}
	for _, dir := range dirs {
		if dir == repo {
			t.Error("gate executed in primary checkout")
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("scratch checkout left behind: %s (%v)", dir, err)
		}
	}
	if out, err := runGit(repo, "worktree", "list", "--porcelain"); err != nil || strings.Count(out, "worktree ") != 1 {
		t.Fatalf("scratch registrations remain: %s (%v)", out, err)
	}
}

// This control uses only the existing legacy Verify/RunGate API. The lane
// gate proves the intended feature, then the suite commits DIFFERENT code
// after those per-lane checks. A reported passing suite cannot authorize
// landing a commit that the integrator never pinned as its tested stack.
func TestMissionGateStackSuiteCannotChangeTestedCommit(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	suiteRan := false
	run := func(ctx context.Context, dir, command string) GateRun {
		if command != "fixture-suite-commit" {
			return DefaultRunGate(ctx, dir, command)
		}
		suiteRan = true
		if dir == repo {
			t.Fatal("suite unexpectedly executed in primary")
		}
		if err := os.WriteFile(filepath.Join(dir, ".suite-sentinel"), []byte("not covered by the lane gate\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(dir, "add", ".suite-sentinel"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(dir, "commit", "-qm", "fixture suite changes tested stack"); err != nil {
			t.Fatal(err)
		}
		return GateRun{Command: command, Passed: true}
	}
	res, err := IntegrateProject(context.Background(), Config{
		AutoIntegrate: true, SuiteCommand: "fixture-suite-commit", RunGate: run,
	}, repo, []Candidate{{LaneID: "suite-drift", Branch: branch, Verify: "test -f file-a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if !suiteRan {
		t.Fatal("INVALID discriminator: the suite mutation was never delivered")
	}
	if len(res.Integration.LaneVerdicts) != 1 || !res.Integration.LaneVerdicts[0].Eligible {
		t.Fatalf("INVALID discriminator: the intended lane lacked baseline RED/branch GREEN evidence: %+v", res.Integration)
	}
	if res.Merged {
		t.Error("suite changed the tested stack commit, but integration still merged it")
	}
	if after := trunkHead(t, repo); after != before {
		t.Errorf("primary HEAD moved after suite commit drift: %s -> %s", before, after)
	}
	if _, err := os.Stat(filepath.Join(repo, ".suite-sentinel")); !os.IsNotExist(err) {
		t.Errorf("suite-only committed sentinel reached primary: %v", err)
	}
}

// HEAD/ref pinning alone cannot detect a suite testing different tracked
// source. Both index and worktree edits leave the commit object unchanged.
func TestMissionGateStackSuiteCannotTestModifiedTrackedSource(t *testing.T) {
	for _, staged := range []bool{false, true} {
		name := "unstaged"
		if staged {
			name = "staged"
		}
		t.Run(name, func(t *testing.T) {
			repo := missionGateRepo(t)
			branch := missionGateLane(t, repo, "file-a.txt")
			before := trunkHead(t, repo)
			suiteRan := false
			mutationObserved := false
			run := func(ctx context.Context, dir, command string) GateRun {
				if command != "fixture-suite-tracked-edit" {
					return DefaultRunGate(ctx, dir, command)
				}
				suiteRan = true
				if dir == repo {
					t.Fatal("INVALID discriminator: suite ran in primary")
				}
				if _, err := runGit(dir, "ls-files", "--error-unmatch", "file-a.txt"); err != nil {
					t.Fatalf("INVALID discriminator: suite input was not already tracked: %v", err)
				}
				suiteHead := trunkHead(t, dir)
				original, err := os.ReadFile(filepath.Join(dir, "file-a.txt"))
				if err != nil || string(original) == "suite-modified\n" {
					t.Fatalf("INVALID discriminator: initial suite input: %q (%v)", original, err)
				}
				if err := os.WriteFile(filepath.Join(dir, "file-a.txt"), []byte("suite-modified\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if staged {
					if _, err := runGit(dir, "add", "file-a.txt"); err != nil {
						t.Fatal(err)
					}
				}
				args := []string{"diff", "--name-only"}
				if staged {
					args = append(args, "--cached")
				}
				args = append(args, "--", "file-a.txt")
				diff, err := runGit(dir, args...)
				if err != nil || strings.TrimSpace(diff) != "file-a.txt" {
					t.Fatalf("INVALID discriminator: %s tracked edit was not delivered: %q (%v)", name, diff, err)
				}
				if trunkHead(t, dir) != suiteHead {
					t.Fatal("INVALID discriminator: suite changed its commit instead of only tracked source")
				}
				// Exercise the observed modified bytes through the real shell
				// runner; this assertion fails on the original committed file.
				proof := DefaultRunGate(ctx, dir, `test "$(cat file-a.txt)" = suite-modified`)
				if !proof.Passed || proof.Err != "" {
					t.Fatalf("INVALID discriminator: suite did not pass on modified tracked bytes: %+v", proof)
				}
				mutationObserved = true
				proof.Command = command
				return proof
			}
			res, err := IntegrateProject(context.Background(), Config{
				AutoIntegrate: true, SuiteCommand: "fixture-suite-tracked-edit", RunGate: run,
			}, repo, []Candidate{{LaneID: "tracked-suite-drift", Branch: branch, Verify: "test -f file-a.txt"}})
			if err != nil {
				t.Fatal(err)
			}
			if !suiteRan || !mutationObserved {
				t.Fatal("INVALID discriminator: suite did not observe the tracked-source treatment")
			}
			if len(res.Integration.LaneVerdicts) != 1 || !res.Integration.LaneVerdicts[0].Eligible {
				t.Fatalf("INVALID discriminator: lane lacked baseline RED/branch GREEN: %+v", res.Integration)
			}
			if res.Merged {
				t.Errorf("suite tested %s tracked edits outside the pinned commit, but integration merged", name)
			}
			if after := trunkHead(t, repo); after != before {
				t.Errorf("primary HEAD moved after %s tracked suite edits: %s -> %s", name, before, after)
			}
		})
	}
}
