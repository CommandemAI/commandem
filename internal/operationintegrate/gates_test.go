package operationintegrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/worktree"
)

func missionRefreeze(t *testing.T, c gatecontract.GateContract) *gatecontract.GateContract {
	t.Helper()
	frozen, err := c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(frozen); len(issues) != 0 {
		t.Fatalf("INVALID gate fixture: %v", issues)
	}
	return &frozen
}

func missionCommitFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "add", name); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(dir, "commit", "-qm", "fixture input"); err != nil {
		t.Fatal(err)
	}
}

func missionRequireCleanups(t *testing.T, repo string, dirs []string) {
	t.Helper()
	for _, dir := range dirs {
		if dir == repo {
			t.Error("Mission gate ran in primary")
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("gate scratch checkout not removed: %s (%v)", dir, err)
		}
	}
	out, err := runGit(repo, "worktree", "list", "--porcelain")
	if err != nil || strings.Count(out, "worktree ") != 1 {
		t.Fatalf("scratch registrations remain: %s (%v)", out, err)
	}
	out, err = runGit(repo, "for-each-ref", "--format=%(refname)", "refs/heads/polaris/op-gate-", "refs/heads/polaris/op-integrate-")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("owned scratch branches remain: %s (%v)", out, err)
	}
}

func TestMissionGateDefaultRunnerPreservesWorkingDirectoryAndExpectedExit(t *testing.T) {
	repo := missionGateRepo(t)
	missionCommitFile(t, repo, "checks/.keep", "fixture\n")
	branch := missionGateLane(t, repo, "file-a.txt")
	c := missionFrozenGate(t, "if test -f ../file-a.txt; then exit 7; else exit 3; fi")
	c.Claims[0].Checks[0].WorkingDirectory = "checks"
	exit := 7
	c.Claims[0].Checks[0].Expected.ExitCode = &exit
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo,
		[]Candidate{{LaneID: "working-directory", Branch: branch, GateContract: missionRefreeze(t, c)}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Merged {
		t.Fatalf("expected exit/workdir lost: %+v", res.Integration)
	}
	v := res.Integration.LaneVerdicts[0]
	if *v.BaseGate.Claims[0].Checks[0].ExitCode != 3 || *v.BranchGate.Claims[0].Checks[0].ExitCode != 7 {
		t.Fatalf("wrong check exits: %+v", v)
	}
}

func TestMissionGatePreservesArtifactAndAggregationSemantics(t *testing.T) {
	for _, aggregation := range []gatecontract.AggregationRule{gatecontract.AggregateAll, gatecontract.AggregateAny} {
		t.Run(string(aggregation), func(t *testing.T) {
			repo := missionGateRepo(t)
			branch := missionGateLane(t, repo, "file-a.txt")
			before := trunkHead(t, repo)
			c := missionFrozenGate(t, "false")
			artifact := gatecontract.CompletionClaim{ID: "artifact", Statement: "Feature artifact exists",
				Evidence: []gatecontract.EvidenceRequirement{{ID: "feature-file", Kind: gatecontract.EvidenceArtifact, Path: "file-a.txt", Description: "Feature file"}},
				Checks:   []gatecontract.GateCheck{{ID: "exists", Kind: gatecontract.CheckArtifact, EvidenceIDs: []string{"feature-file"}, Expected: gatecontract.CheckExpectation{ArtifactState: gatecontract.ArtifactPresent}}}}
			c.Claims = append(c.Claims, artifact)
			c.Aggregation = aggregation
			res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo,
				[]Candidate{{LaneID: "artifact", Branch: branch, GateContract: missionRefreeze(t, c)}})
			if err != nil {
				t.Fatal(err)
			}
			wantMerge := aggregation == gatecontract.AggregateAny
			if res.Merged != wantMerge {
				t.Fatalf("aggregation %s: %+v", aggregation, res.Integration)
			}
			v := res.Integration.LaneVerdicts[0]
			if v.BaseGate.Status != gatecontract.ResultRejected || len(v.BranchGate.Claims) != 2 || len(v.BranchGate.Evidence) != 1 {
				t.Fatalf("artifact/claim evidence lost: %+v", v)
			}
			if !wantMerge && trunkHead(t, repo) != before {
				t.Fatal("rejected all-claims gate moved trunk")
			}
		})
	}
}

func TestMissionGateExceptionalOutcomesNeverCountAsBehavioralRed(t *testing.T) {
	cases := []struct {
		name                     string
		base, branch             gatecontract.CommandExecution
		baseStatus, branchStatus gatecontract.ResultStatus
	}{
		{"already-green", gatecontract.CommandExecution{}, gatecontract.CommandExecution{}, gatecontract.ResultVacuous, gatecontract.ResultPassed},
		{"baseline-timeout", gatecontract.CommandExecution{TimedOut: true, ExitCode: -1}, gatecontract.CommandExecution{}, gatecontract.ResultInfrastructureError, gatecontract.ResultPassed},
		{"baseline-start-error", gatecontract.CommandExecution{StartError: errors.New("fixture start failure"), ExitCode: -1}, gatecontract.CommandExecution{}, gatecontract.ResultInfrastructureError, gatecontract.ResultPassed},
		{"branch-timeout", gatecontract.CommandExecution{ExitCode: 1}, gatecontract.CommandExecution{TimedOut: true, ExitCode: -1}, gatecontract.ResultRejected, gatecontract.ResultInfrastructureError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := missionGateRepo(t)
			branch := missionGateLane(t, repo, "file-a.txt")
			before := trunkHead(t, repo)
			c := missionFrozenGate(t, "test -f file-a.txt")
			var dirs []string
			runner := func(_ context.Context, root string, check gatecontract.GateCheck, fixture, kind string) gatecontract.CommandExecution {
				dirs = append(dirs, root)
				if check.Command != c.Claims[0].Checks[0].Command || check.TimeoutSeconds != 2 || fixture != "" || kind != "execution" {
					t.Fatal("frozen check/runner arguments changed")
				}
				if err := os.WriteFile(filepath.Join(root, ".gate-cwd-marker"), []byte("scratch"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(root, "file-a.txt")); err == nil {
					return tc.branch
				}
				return tc.base
			}
			res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true", GateRunner: runner}, repo,
				[]Candidate{{LaneID: "exception", Branch: branch, GateContract: &c}})
			if err != nil {
				t.Fatal(err)
			}
			v := res.Integration.LaneVerdicts[0]
			if res.Merged || v.Eligible || v.BaseGate.Status != tc.baseStatus || v.BranchGate.Status != tc.branchStatus || v.BaseFailed != (tc.baseStatus == gatecontract.ResultRejected) {
				t.Fatalf("incorrect typed eligibility: %+v", v)
			}
			if len(dirs) != 2 || dirs[0] == dirs[1] {
				t.Fatalf("baseline and branch did not get distinct scratch checkouts: %v", dirs)
			}
			if trunkHead(t, repo) != before {
				t.Fatal("exceptional gate moved trunk")
			}
			if _, err := os.Stat(filepath.Join(repo, ".gate-cwd-marker")); !os.IsNotExist(err) {
				t.Fatal("Mission gate marker reached primary")
			}
			missionRequireCleanups(t, repo, dirs)
		})
	}
}

func TestMissionGateManualReviewIsInconclusive(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	c := missionFrozenGate(t, "test -f file-a.txt")
	c.Aggregation = gatecontract.AggregateManualReview
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo,
		[]Candidate{{LaneID: "manual", Branch: branch, GateContract: missionRefreeze(t, c)}})
	if err != nil {
		t.Fatal(err)
	}
	v := res.Integration.LaneVerdicts[0]
	if res.Merged || v.BaseFailed || v.Eligible || v.BaseGate.Status != gatecontract.ResultInconclusive || v.BranchGate.Status != gatecontract.ResultInconclusive {
		t.Fatalf("manual review promoted to behavioral result: %+v", v)
	}
}

func TestMissionGateProtectedInputTamperCannotAuthorizeMerge(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	w, err := worktree.Resume(repo, branch)
	if err != nil {
		t.Fatal(err)
	}
	missionCommitFile(t, w.Dir, "README", "tampered\n")
	if err := w.Remove(); err != nil {
		t.Fatal(err)
	}
	c := missionFrozenGate(t, "test -f file-a.txt")
	digest := sha256.Sum256([]byte("base\n"))
	c.ProtectedInputs = []gatecontract.ProtectedInput{{Kind: gatecontract.ProtectedVerifier, Path: "README", SHA256: hex.EncodeToString(digest[:])}}
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo,
		[]Candidate{{LaneID: "protected", Branch: branch, GateContract: missionRefreeze(t, c)}})
	if err != nil {
		t.Fatal(err)
	}
	v := res.Integration.LaneVerdicts[0]
	if res.Merged || !v.BaseFailed || v.BranchPassed || v.Eligible || v.BranchGate.Status != gatecontract.ResultTampered || len(v.BranchGate.ProtectedInputs) != 1 {
		t.Fatalf("tampered gate promoted: %+v", v)
	}
}

func TestMissionGateNoBranchEvaluatesButNeverAdvances(t *testing.T) {
	for _, command := range []string{"test -f file-a.txt", "true"} {
		t.Run(command, func(t *testing.T) {
			repo := missionGateRepo(t)
			before := trunkHead(t, repo)
			c := missionFrozenGate(t, command)
			res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo,
				[]Candidate{{LaneID: "no-op", GateContract: &c}})
			if err != nil {
				t.Fatal(err)
			}
			v := res.Integration.LaneVerdicts[0]
			if res.Merged || res.Integration.Status != "awaiting_review" || v.Eligible || v.BranchPassed || v.BaseGate == nil || v.BranchGate == nil {
				t.Fatalf("no-op bypassed Mission gate: %+v", res.Integration)
			}
			want := gatecontract.ResultRejected
			if command == "true" {
				want = gatecontract.ResultVacuous
			}
			if v.BaseGate.Status != want || v.BranchGate.Status != want {
				t.Fatalf("wrong no-op results: %+v", v)
			}
			if trunkHead(t, repo) != before {
				t.Fatal("no-op moved trunk")
			}
			missionRequireCleanups(t, repo, nil)
		})
	}
}

func TestMissionGateMovingTrunkRefusesMergeAndCleansScratch(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	c := missionFrozenGate(t, "test -f file-a.txt")
	var dirs []string
	advanced := false
	runner := func(_ context.Context, root string, _ gatecontract.GateCheck, _, _ string) gatecontract.CommandExecution {
		dirs = append(dirs, root)
		if _, err := os.Stat(filepath.Join(root, "file-a.txt")); err == nil {
			return gatecontract.CommandExecution{}
		}
		if trunkHead(t, root) != before {
			t.Fatal("baseline did not use captured trunk revision")
		}
		if !advanced {
			// This is the fixture's concurrent actor, not the gate's CWD.
			if _, err := runGit(repo, "commit", "--allow-empty", "-qm", "concurrent trunk advance"); err != nil {
				t.Fatal(err)
			}
			advanced = true
		}
		return gatecontract.CommandExecution{ExitCode: 1}
	}
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true", GateRunner: runner}, repo,
		[]Candidate{{LaneID: "drift", Branch: branch, GateContract: &c}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || res.Integration.Status != "awaiting_review" || !strings.Contains(strings.Join(res.Integration.Notes, " "), "pinned trunk changed") {
		t.Fatalf("moving trunk accepted: %+v", res.Integration)
	}
	if _, err := os.Stat(filepath.Join(repo, "file-a.txt")); !os.IsNotExist(err) {
		t.Fatal("lane landed over moving trunk")
	}
	missionRequireCleanups(t, repo, dirs)
}

func TestMissionGateLegacyStartFailureIsNotBehavioralRed(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	run := func(ctx context.Context, dir, command string) GateRun {
		if command == "true" {
			return GateRun{Command: command, Passed: true}
		}
		if _, err := os.Stat(filepath.Join(dir, "file-a.txt")); err != nil {
			return GateRun{Command: command, Err: "fixture start failure"}
		}
		return GateRun{Command: command, Passed: true}
	}
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true", RunGate: run}, repo,
		[]Candidate{{LaneID: "legacy-infra", Branch: branch, Verify: "test -f file-a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	v := res.Integration.LaneVerdicts[0]
	if res.Merged || v.Eligible || v.BaseFailed || !strings.Contains(v.Reason, "infrastructure-error") {
		t.Fatalf("legacy infrastructure error counted as RED: %+v", v)
	}
}

func TestMissionGateTamperedBaselineIsNotBehavioralRed(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	c := missionFrozenGate(t, "test -f file-a.txt")
	// This protected verifier is absent on BOTH revisions. The command's
	// baseline exit failure must not override the evaluator's tampered status.
	c.ProtectedInputs = []gatecontract.ProtectedInput{{Kind: gatecontract.ProtectedVerifier, Path: "missing-verifier"}}
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo,
		[]Candidate{{LaneID: "tampered-baseline", Branch: branch, GateContract: missionRefreeze(t, c)}})
	if err != nil {
		t.Fatal(err)
	}
	v := res.Integration.LaneVerdicts[0]
	if res.Merged || v.BaseFailed || v.Eligible || v.BaseGate.Status != gatecontract.ResultTampered {
		t.Fatalf("tampered baseline counted as RED: %+v", v)
	}
}

func TestMissionGateDiffCheckUsesCommittedDiffAgainstPinnedTrunk(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	c := missionFrozenGate(t, "test -f file-a.txt")
	c.Claims[0].Evidence[0].Kind = gatecontract.EvidenceDiff
	c.Claims[0].Checks[0] = gatecontract.GateCheck{ID: "diff", Kind: gatecontract.CheckDiff, EvidenceIDs: []string{"check"},
		Expected: gatecontract.CheckExpectation{DiffState: gatecontract.DiffChanged}}
	// Diff evidence stays required, alongside a real behavior that is RED
	// before this lane. A diff alone cannot establish Mission completion.
	behavior := missionFrozenGate(t, "test -f file-a.txt").Claims[0]
	behavior.ID = "behavior"
	c.Claims = append(c.Claims, behavior)

	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo,
		[]Candidate{{LaneID: "committed-diff", Branch: branch, GateContract: missionRefreeze(t, c)}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Merged {
		t.Fatalf("clean index hid committed lane diff: %+v", res.Integration)
	}
	v := res.Integration.LaneVerdicts[0]
	if v.BaseGate.Status != gatecontract.ResultRejected || v.BranchGate.Status != gatecontract.ResultPassed {
		t.Fatalf("wrong diff outcomes: %+v", v)
	}
}

func TestMissionGateStackSuiteBuildArtifactsDoNotBlockMerge(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	suiteRan := false
	run := func(ctx context.Context, dir, command string) GateRun {
		if command != "fixture-build-output" {
			return DefaultRunGate(ctx, dir, command)
		}
		suiteRan = true
		if err := os.WriteFile(filepath.Join(dir, ".suite-build-output"), []byte("ordinary generated artifact\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return GateRun{Command: command, Passed: true}
	}
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "fixture-build-output", RunGate: run}, repo,
		[]Candidate{{LaneID: "build-output", Branch: branch, Verify: "test -f file-a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if !suiteRan || !res.Merged || res.Integration.Status != "passed" {
		t.Fatalf("ordinary untracked build output blocked a pinned passing stack: %+v", res.Integration)
	}
	if trunkHead(t, repo) == before {
		t.Fatal("reported merge did not move primary HEAD")
	}
	if _, err := os.Stat(filepath.Join(repo, "file-a.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".suite-build-output")); !os.IsNotExist(err) {
		t.Fatal("untracked suite output leaked into primary")
	}
	missionRequireCleanups(t, repo, nil)
}

func TestMissionGateStackSuiteCannotRebindStackBranch(t *testing.T) {
	repo := missionGateRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	before := trunkHead(t, repo)
	run := func(ctx context.Context, dir, command string) GateRun {
		if command != "fixture-stack-rebind" {
			return DefaultRunGate(ctx, dir, command)
		}
		stackBranch, err := currentBranch(dir)
		if err != nil {
			t.Fatal(err)
		}
		// Keep the checkout HEAD at exactly the tested commit while moving
		// its former branch. HEAD comparison alone would miss this case.
		if _, err := runGit(dir, "checkout", "--detach", "HEAD"); err != nil {
			t.Fatal(err)
		}
		alternate, err := runGit(dir, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "fixture stack branch rebind")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(dir, "update-ref", "refs/heads/"+stackBranch, strings.TrimSpace(alternate)); err != nil {
			t.Fatal(err)
		}
		return GateRun{Command: command, Passed: true}
	}
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "fixture-stack-rebind", RunGate: run}, repo,
		[]Candidate{{LaneID: "stack-rebind", Branch: branch, Verify: "test -f file-a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || res.Integration.Status != "awaiting_review" || !strings.Contains(strings.Join(res.Integration.Notes, " "), "pinned stack checkout") {
		t.Fatalf("suite branch rebind was accepted: %+v", res.Integration)
	}
	if trunkHead(t, repo) != before {
		t.Fatal("suite rebind moved primary HEAD")
	}
	missionRequireCleanups(t, repo, nil)
}
