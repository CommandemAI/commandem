package operationintegrate

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditStaleBranchCannotClaimTrunkRegressionAsItsRed(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "no_commits", true: "unrelated_commit"}[changed], func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			repo := testRepo(t)
			branch := "stale"
			if changed {
				branch = testLane(t, repo, "unrelated", "unrelated.txt")
			} else if _, err := runGit(repo, "branch", branch); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repo, "regression"), []byte("trunk regression"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := runGit(repo, "add", "regression"); err != nil {
				t.Fatal(err)
			}
			if _, err := runGit(repo, "commit", "-qm", "fixture regression"); err != nil {
				t.Fatal(err)
			}
			before := trunkHead(t, repo)
			result, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo, []Candidate{{LaneID: "stale", Branch: branch, Verify: "test ! -f regression"}})
			if err != nil {
				t.Fatal(err)
			}
			if result.Merged || result.Integration.LaneVerdicts[0].Eligible || len(result.Landed) > 0 {
				t.Fatalf("stale lane got credit for trunk regression: %+v verdict=%+v", result, result.Integration.LaneVerdicts)
			}
			if trunkHead(t, repo) != before {
				t.Fatal("ineligible stale lane changed trunk")
			}
		})
	}
}
