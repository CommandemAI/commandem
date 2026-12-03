package pushaudit

import (
	"testing"
	"time"
)

func TestReadyLandingUsesReflogTransitionTime(t *testing.T) {
	work, _ := newWorkRepo(t, t.TempDir())
	readyAt := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	t.Setenv("GIT_COMMITTER_DATE", readyAt.Add(-time.Hour).Format(time.RFC3339))
	base := commitFile(t, work, "base", "base", "base")
	runGit(t, work, "switch", "-q", "-c", "work")
	head := commitFile(t, work, "work", "work", "work")
	runGit(t, work, "switch", "-q", "main")
	unrelated := commitFile(t, work, "unrelated", "unrelated", "unrelated")
	runGit(t, work, "merge", "--no-ff", "-qm", "merge", "work")
	merged := commitFile(t, work, "later", "later", "later")
	update := func(when time.Time, reason, sha string) {
		t.Helper()
		t.Setenv("GIT_COMMITTER_DATE", when.Format(time.RFC3339))
		runGit(t, work, "update-ref", "--create-reflog", "-m", reason, "refs/remotes/origin/main", sha)
	}
	update(readyAt.Add(-time.Minute), "fetch origin: storing head", base)
	update(readyAt.Add(4*time.Second), "update by push", unrelated)

	samples, err := MeasureReadyLandings(work, []ReadyBranch{{Branch: "work", SHA: head, ReadyAt: readyAt}})
	if err != nil || len(samples) != 0 {
		t.Fatalf("local-only merge: samples = %+v, err = %v", samples, err)
	}

	landing := "HEAD^"
	update(readyAt.Add(9*time.Second), "fetch origin: fast-forward", landing)
	update(readyAt.Add(15*time.Second), "update by push", merged)

	samples, err = MeasureReadyLandings(work, []ReadyBranch{
		{Branch: "work", SHA: head, ReadyAt: readyAt},
		{Branch: "already-landed", SHA: base, ReadyAt: readyAt},
		{Branch: "not-yet-ready-at-landing", SHA: head, ReadyAt: readyAt.Add(10 * time.Second)},
	})
	if err != nil || len(samples) != 1 {
		t.Fatalf("samples = %+v, err = %v; want one sample", samples, err)
	}
	got := samples[0]
	if got.Branch != "work" || got.ReadySHA != head || got.Seconds != 9 ||
		!got.ObservedAt.Equal(readyAt.Add(9*time.Second)) || got.Source != "fetch" {
		t.Fatalf("sample = %+v; want first fetch observation at +9s", got)
	}
}
