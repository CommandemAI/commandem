package donereceipt

import (
	"fmt"
	"testing"
	"time"
)

// supersededFixture builds n branches whose single commit was cherry-picked
// onto main (patch-equivalent, not an ancestor), plus one unlanded branch.
func supersededFixture(t *testing.T, n int) (repo string, cps []Row, open Row) {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	repo = t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	commitFile(t, repo, "base")
	for i := 0; i < n; i++ {
		b := fmt.Sprintf("cp%d", i)
		gitIn(t, repo, "checkout", "-q", "-b", b, "main")
		cps = append(cps, Row{Branch: b, Head: commitFile(t, repo, b)})
	}
	gitIn(t, repo, "checkout", "-q", "-b", "open", "main")
	open = Row{Branch: "open", Head: commitFile(t, repo, "open")}
	gitIn(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "advance") // so the first pick is not a fast-forward to the same sha
	for _, r := range cps {
		gitIn(t, repo, "cherry-pick", r.Head)
	}
	now := time.Now()
	for _, r := range append(append([]Row{}, cps...), open) {
		r.Worktree, r.At = repo, now
		if err := appendRow(r); err != nil {
			t.Fatal(err)
		}
	}
	return repo, cps, open
}

// More cherry-picked heads than the old 12-check bound: every one is
// superseded, none may read as ready (T14 false-fired on the tail).
func TestOpenHandoffsSkipsSupersededBeyondGapBound(t *testing.T) {
	_, _, open := supersededFixture(t, 15)
	got := OpenHandoffs(time.Now())
	if len(got) != 1 || got[0].Branch != open.Branch {
		t.Fatalf("only the unlanded head is ready; got %d rows: %+v", len(got), got)
	}
}

func TestSplitHandoffsReportsSuperseded(t *testing.T) {
	_, cps, open := supersededFixture(t, 3)
	ready, sup := SplitHandoffs(time.Now())
	if len(ready) != 1 || ready[0].Branch != open.Branch {
		t.Fatalf("control: the unlanded head must still count as ready: %+v", ready)
	}
	if len(sup) != len(cps) {
		t.Fatalf("superseded = %d, want %d: %+v", len(sup), len(cps), sup)
	}
}
