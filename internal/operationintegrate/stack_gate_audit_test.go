package operationintegrate

import (
	"context"
	"github.com/CommandemAI/commandem/internal/worktree"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditMergedStackMustRetainEveryLaneGate(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "mission"}[typed], func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			repo := testRepo(t)
			missionCommitFile(t, repo, "dependency", "required")
			a := testLane(t, repo, "a", "feature-a")
			b := testLane(t, repo, "b", "feature-b")
			lane, err := worktree.Resume(repo, b)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(lane.Dir, "dependency")); err != nil {
				t.Fatal(err)
			}
			if _, err := lane.Commit("fixture removes dependency"); err != nil {
				t.Fatal(err)
			}
			if err := lane.Remove(); err != nil {
				t.Fatal(err)
			}
			candidates := []Candidate{{LaneID: "a", Branch: a, Verify: "test -f feature-a && test -f dependency"}, {LaneID: "b", Branch: b, Verify: "test -f feature-b"}}
			if typed {
				for i := range candidates {
					c := missionFrozenGate(t, candidates[i].Verify)
					candidates[i].GateContract = &c
					candidates[i].Verify = ""
				}
			}
			before := trunkHead(t, repo)
			result, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "true"}, repo, candidates)
			if err != nil {
				t.Fatal(err)
			}
			if result.Merged || len(result.Landed) > 0 {
				t.Fatalf("stack landed despite broken lane a gate: %+v", result)
			}
			if trunkHead(t, repo) != before {
				t.Fatal("failed merged Mission gate moved trunk")
			}
		})
	}
}
