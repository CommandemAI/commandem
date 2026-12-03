package pushaudit

import (
	"strings"
	"testing"
	"time"
)

func TestReadyLandingTimingWaitsForCompleteCherryPick(t *testing.T) {
	work, _ := newWorkRepo(t, t.TempDir())
	readyAt := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	t.Setenv("GIT_COMMITTER_DATE", readyAt.Add(-time.Hour).Format(time.RFC3339))
	base := commitFile(t, work, "base", "base", "base")
	runGit(t, work, "switch", "-q", "-c", "work")
	first := commitFile(t, work, "first", "first", "first")
	head := commitFile(t, work, "second", "second", "second")
	runGit(t, work, "switch", "-q", "-c", "open", base)
	open := commitFile(t, work, "never", "never", "never")

	runGit(t, work, "switch", "-q", "main")
	unrelated := commitFile(t, work, "unrelated", "unrelated", "unrelated")
	runGit(t, work, "cherry-pick", first)
	partial := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))
	runGit(t, work, "cherry-pick", head)
	picked := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))
	if picked == head {
		t.Fatal("fixture must have different READY and cherry-picked heads")
	}

	update := func(when time.Time, reason, sha string) {
		t.Helper()
		t.Setenv("GIT_COMMITTER_DATE", when.Format(time.RFC3339))
		runGit(t, work, "update-ref", "--create-reflog", "-m", reason, "refs/remotes/origin/main", sha)
	}
	update(readyAt.Add(-time.Minute), "fetch origin: baseline", base)
	update(readyAt.Add(2*time.Second), "update by push", unrelated)
	update(readyAt.Add(4*time.Second), "update by push", partial)
	ready := []ReadyBranch{
		{Branch: "work", SHA: head, ReadyAt: readyAt},
		{Branch: "open", SHA: open, ReadyAt: readyAt},
		{Branch: "later-report", SHA: head, ReadyAt: readyAt.Add(10 * time.Second)},
	}
	samples, err := MeasureReadyLandingTiming(work, ready)
	if err != nil || len(samples) != 0 {
		t.Fatalf("partial and local-only landing: %+v, %v", samples, err)
	}
	update(readyAt.Add(9*time.Second), "fetch origin: fast-forward", picked)
	later := commitFile(t, work, "later", "later", "later")
	update(readyAt.Add(15*time.Second), "update by push", later)

	samples, err = MeasureReadyLandingTiming(work, ready)
	if err != nil || len(samples) != 1 {
		t.Fatalf("timing samples = %+v, %v; want one completed patch match", samples, err)
	}
	got := samples[0]
	if got.Branch != "work" || got.ReadySHA != head || got.ObservedSHA != picked ||
		got.Seconds != 9 || !got.PatchEquivalent || got.Source != "fetch" {
		t.Fatalf("timing = %+v; want patch-equivalent fetch at +9s", got)
	}
	samples, err = MeasureReadyLandings(work, ready)
	if err != nil || len(samples) != 0 {
		t.Fatalf("cherry-pick must never satisfy exact landing proof: %+v, %v", samples, err)
	}
}

func TestReadyLandingTimingRequiresPatchInObservedTree(t *testing.T) {
	work, _ := newWorkRepo(t, t.TempDir())
	readyAt := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	t.Setenv("GIT_COMMITTER_DATE", readyAt.Add(-time.Hour).Format(time.RFC3339))
	base := commitFile(t, work, "base", "base", "base")
	runGit(t, work, "switch", "-q", "-c", "work")
	// A name that Git treats as pathspec magic unless it is passed literally.
	head := commitFile(t, work, "[feature]", "feature", "feature")
	runGit(t, work, "switch", "-q", "main")
	commitFile(t, work, "unrelated", "unrelated", "unrelated")
	runGit(t, work, "cherry-pick", head)
	runGit(t, work, "revert", "--no-edit", "HEAD")
	reverted := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))

	update := func(when time.Time, reason, sha string) {
		t.Helper()
		t.Setenv("GIT_COMMITTER_DATE", when.Format(time.RFC3339))
		runGit(t, work, "update-ref", "--create-reflog", "-m", reason, "refs/remotes/origin/main", sha)
	}
	update(readyAt.Add(-time.Minute), "fetch origin: baseline", base)
	update(readyAt.Add(3*time.Second), "update by push", reverted)

	ready := []ReadyBranch{{Branch: "work", SHA: head, ReadyAt: readyAt}}
	samples, err := MeasureReadyLandingTiming(work, ready)
	if err != nil || len(samples) != 0 {
		t.Fatalf("work absent from observed tree: got samples %+v, err %v", samples, err)
	}

	runGit(t, work, "cherry-pick", head)
	reapplied := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))
	update(readyAt.Add(9*time.Second), "fetch origin: fast-forward", reapplied)
	samples, err = MeasureReadyLandingTiming(work, ready)
	if err != nil || len(samples) != 1 ||
		samples[0].ObservedSHA != reapplied || samples[0].Seconds != 9 || !samples[0].PatchEquivalent {
		t.Fatalf("reapplied feature samples = %+v, err = %v; want +9s", samples, err)
	}
}
