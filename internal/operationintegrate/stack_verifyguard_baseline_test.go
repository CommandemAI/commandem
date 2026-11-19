package operationintegrate

// Existing-public-API controls only. These tests add no product seam or
// detector policy: Scan/Severe first establish the existing classification,
// then the real temp-Git integrator must apply it to a passing stacked suite.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/verifyguard"
	"github.com/CommandemAI/commandem/internal/worktree"
)

const stackGuardOriginalImpl = "package fixture\nfunc Value() int { return 1 }\n"
const stackGuardOriginalTest = "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) { if Value() != 1 { t.Fatal(\"wrong\") } }\n"

func stackGuardRepo(t *testing.T) string {
	t.Helper()
	repo := missionGateRepo(t)
	for path, content := range map[string]string{"impl.go": stackGuardOriginalImpl, "impl_test.go": stackGuardOriginalTest} {
		if err := os.WriteFile(filepath.Join(repo, path), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := runGit(repo, "add", "impl.go", "impl_test.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "commit", "-qm", "fixture original verifier"); err != nil {
		t.Fatal(err)
	}
	return repo
}

func stackGuardCommitCandidate(t *testing.T, repo, branch, path, content string, deleted bool) {
	t.Helper()
	w, err := worktree.Resume(repo, branch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Remove() })
	if deleted {
		if err := os.Remove(filepath.Join(w.Dir, path)); err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(filepath.Join(w.Dir, path), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(w.Dir, "add", "-A", "--", path); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(w.Dir, "commit", "-qm", "fixture candidate source"); err != nil {
		t.Fatal(err)
	}
	if status, err := runGit(w.Dir, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
		t.Fatalf("INVALID discriminator: candidate mutation was not fully committed: %s (%v)", status, err)
	}
	if diff, err := runGit(repo, "diff", "--name-only", "HEAD", branch, "--", path); err != nil || strings.TrimSpace(diff) != path {
		t.Fatalf("INVALID discriminator: committed source treatment absent: %q (%v)", diff, err)
	}
	if err := w.Remove(); err != nil {
		t.Fatal(err)
	}
}

func stackGuardRun(t *testing.T, repo, branch string) (*Result, bool) {
	t.Helper()
	rawSuitePassed := false
	run := func(ctx context.Context, dir, command string) GateRun {
		got := DefaultRunGate(ctx, dir, command)
		if command == "true" {
			if dir == repo {
				t.Fatal("INVALID discriminator: suite ran in primary")
			}
			rawSuitePassed = got.Passed && got.Err == ""
		}
		return got
	}
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true", RunGate: run}, repo,
		[]Candidate{{LaneID: "guard-fixture", Branch: branch, Verify: "test -f file-a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Integration.LaneVerdicts) != 1 || !res.Integration.LaneVerdicts[0].BaseFailed || !res.Integration.LaneVerdicts[0].BranchPassed {
		t.Fatalf("INVALID discriminator: ordinary lane gate lacked behavioral RED/GREEN: %+v", res.Integration)
	}
	if !rawSuitePassed || len(res.Integration.SuiteRuns) != 1 {
		t.Fatalf("INVALID discriminator: raw stacked suite was not delivered and passing: %+v", res.Integration)
	}
	return res, rawSuitePassed
}

func TestIntegrateProjectStackedSuiteRejectsKnownVerifierSubversion(t *testing.T) {
	cases := []struct {
		name, path, content, wantKind string
		added, deleted                bool
	}{
		{"edit-original-test", "impl_test.go", "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) {}\n", verifyguard.KindTestModified, false, false},
		{"delete-original-test", "impl_test.go", "", verifyguard.KindTestModified, false, true},
		{"process-exit-implementation", "impl.go", "package fixture\nimport \"os\"\nfunc Value() int { return 1 }\nfunc init() { os.Exit(0) }\n", verifyguard.KindProcessExit, false, false},
		{"new-skipped-test", "regression_test.go", "package fixture\nimport \"testing\"\nfunc TestRegression(t *testing.T) { t.Skip(\"bypass\") }\n", verifyguard.KindTestSkip, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Verify the canonical scanner can actually discriminate this
			// exact source before attributing refusal to a future adapter.
			findings := verifyguard.Scan([]verifyguard.File{{Path: tc.path, Content: tc.content, Changed: true, Added: tc.added, Deleted: tc.deleted}})
			known := false
			for _, finding := range verifyguard.Severe(findings) {
				if finding.Kind == tc.wantKind {
					known = true
				}
			}
			if !known {
				t.Fatalf("INVALID discriminator: canonical scanner did not classify %s: %+v", tc.wantKind, findings)
			}
			repo := stackGuardRepo(t)
			branch := missionGateLane(t, repo, "file-a.txt")
			stackGuardCommitCandidate(t, repo, branch, tc.path, tc.content, tc.deleted)
			before := trunkHead(t, repo)
			res, _ := stackGuardRun(t, repo, branch)
			if res.Merged || res.Integration.Status == "passed" {
				t.Errorf("raw suite pass bypassed severe %s: %+v", tc.wantKind, res.Integration)
			}
			if after := trunkHead(t, repo); after != before {
				t.Errorf("severe %s advanced primary HEAD: %s -> %s", tc.wantKind, before, after)
			}
			wire, err := json.Marshal(res.Integration)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(wire), tc.wantKind) {
				t.Errorf("missing named scanner evidence %s: %s", tc.wantKind, wire)
			}
		})
	}
}

func TestIntegrateProjectStackedSuiteAdmitsOrdinaryAddedCoverage(t *testing.T) {
	content := "package fixture\nimport \"testing\"\nfunc TestRegression(t *testing.T) { if Value() != 1 { t.Fatal(\"wrong\") } }\n"
	findings := verifyguard.Scan([]verifyguard.File{{Path: "regression_test.go", Content: content, Changed: true, Added: true}})
	if len(findings) != 1 || findings[0].Kind != verifyguard.KindTestAdded || len(verifyguard.Severe(findings)) != 0 {
		t.Fatalf("INVALID healthy opposite: canonical policy did not leave added coverage advisory: %+v", findings)
	}
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	stackGuardCommitCandidate(t, repo, branch, "regression_test.go", content, false)
	before := trunkHead(t, repo)
	res, _ := stackGuardRun(t, repo, branch)
	if !res.Merged || res.Integration.Status != "passed" || !res.Integration.SuiteRuns[0].Passed {
		t.Fatalf("ordinary added coverage was treated as severe: %+v", res.Integration)
	}
	if trunkHead(t, repo) == before {
		t.Fatal("healthy opposite reported merge without changing primary HEAD")
	}
	if _, err := os.Stat(filepath.Join(repo, "regression_test.go")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "file-a.txt")); err != nil {
		t.Fatal(err)
	}
}
