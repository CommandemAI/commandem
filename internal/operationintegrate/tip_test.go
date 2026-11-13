package operationintegrate

import (
	"context"
	"strings"
	"testing"
)

// H1: a lane whose branch ref moved after its run returned (a run repointing
// it) must not be integrated from the ref; the recorded tip is the authority.
func TestLaneVerdictRefusesBranchMovedAfterRecordedTip(t *testing.T) {
	repo := testRepo(t)
	branch := testLane(t, repo, "tip", "a.txt")
	tip := strings.TrimSpace(mustGit(t, repo, "rev-parse", "refs/heads/"+branch))
	other := testLane(t, repo, "tip2", "b.txt")
	mustGit(t, repo, "update-ref", "refs/heads/"+branch, strings.TrimSpace(mustGit(t, repo, "rev-parse", "refs/heads/"+other)))
	head := trunkHead(t, repo)
	trunk := strings.TrimSpace(mustGit(t, repo, "symbolic-ref", "--short", "HEAD"))
	v, pinned := laneVerdict(context.Background(), Config{}, repo, trunk, head, Candidate{LaneID: "L1", Branch: branch, Tip: tip, Verify: "true"})
	if pinned != "" || !strings.Contains(v.Reason, "moved after its run returned") {
		t.Fatalf("a moved branch must be refused, got pinned=%q reason=%q", pinned, v.Reason)
	}
	// Control: an unmoved ref with the recorded tip is not refused for that reason.
	mustGit(t, repo, "update-ref", "refs/heads/"+branch, tip)
	v, _ = laneVerdict(context.Background(), Config{}, repo, trunk, head, Candidate{LaneID: "L1", Branch: branch, Tip: tip, Verify: "true"})
	if strings.Contains(v.Reason, "moved after") {
		t.Fatalf("unmoved ref wrongly refused: %s", v.Reason)
	}
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}
