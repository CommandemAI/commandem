package squadron

import (
	"strings"
	"testing"
	"time"
)

func truthSquad(t *testing.T) *Squadron {
	t.Helper()
	s := New("t", "Proj", t0)
	if _, err := s.Join(JoinInput{ID: "claude-1", Task: "port the helper", Dir: "/wb/claude-1", Branch: "agent/claude-1"}, t0); err != nil {
		t.Fatal(err)
	}
	return s
}

func gitDeps(commitAt time.Time, ahead int, dirty bool, sha string) Deps {
	return Deps{Git: func(string) (GitState, bool) {
		return GitState{Branch: "agent/claude-1", Ahead: ahead, Dirty: dirty, Commit: &Commit{SHA: sha, Subject: "x", At: commitAt}}, true
	}}
}

// Trigger 2026-11-28: claude-1 read STALE beside a 25-minute-old commit.
func TestCommitCountsAsLife(t *testing.T) {
	s := truthSquad(t)
	now := t0.Add(40 * time.Minute) // beat is 40m old, commit 4m old
	v := Derive(s, now, gitDeps(now.Add(-4*time.Minute), 1, false, "abc1234"))
	m := v.Members[0]
	if m.Staleness != StalenessFresh || m.LivenessSource != LivenessCommit {
		t.Fatalf("staleness=%q source=%q, want fresh via commit", m.Staleness, m.LivenessSource)
	}
	if !strings.Contains(m.Why, "commit 4m ago") {
		t.Errorf("why = %q", m.Why)
	}
	if m.LastSignalAt == nil || !m.LastSignalAt.Equal(now.Add(-4*time.Minute)) {
		t.Errorf("last_signal_at = %v", m.LastSignalAt)
	}
	if m.Unlanded != 1 || m.Landed {
		t.Errorf("unlanded=%d landed=%v", m.Unlanded, m.Landed)
	}
}

func TestOldCommitAndOldBeatStaysStale(t *testing.T) {
	s := truthSquad(t)
	now := t0.Add(60 * time.Minute)
	m := Derive(s, now, gitDeps(t0.Add(5*time.Minute), 1, false, "abc1234")).Members[0]
	if m.Staleness != StalenessStale || m.LivenessSource != "" {
		t.Fatalf("staleness=%q source=%q, want stale with no source", m.Staleness, m.LivenessSource)
	}
}

func TestLivenessSourceBeatAndPID(t *testing.T) {
	s := truthSquad(t)
	if got := Derive(s, t0.Add(2*time.Minute), Deps{}).Members[0].LivenessSource; got != LivenessBeat {
		t.Errorf("fresh beat source = %q", got)
	}
	s.Members[0].PID = 7
	d := Deps{PIDAlive: func(int, string) bool { return true }}
	if got := Derive(s, t0.Add(30*time.Minute), d).Members[0].LivenessSource; got != LivenessPID {
		t.Errorf("live pid source = %q", got)
	}
}

func TestTaskOutdatedWhenHeadOutrunsBeat(t *testing.T) {
	s := truthSquad(t)
	now := t0.Add(40 * time.Minute)
	if !Derive(s, now, gitDeps(now.Add(-time.Minute), 2, false, "abc1234")).Members[0].TaskOutdated {
		t.Error("task text should read outdated when commits are well past the beat")
	}
	if Derive(s, t0.Add(3*time.Minute), gitDeps(t0.Add(2*time.Minute), 1, false, "abc1234")).Members[0].TaskOutdated {
		t.Error("a commit just after the beat is not outdated")
	}
}

func TestLandedWhenNothingAhead(t *testing.T) {
	s := truthSquad(t)
	m := Derive(s, t0.Add(time.Minute), gitDeps(t0, 0, false, "abc1234")).Members[0]
	if !m.Landed || m.Unlanded != 0 {
		t.Errorf("landed=%v unlanded=%d", m.Landed, m.Unlanded)
	}
}

func TestJobIDPerRow(t *testing.T) {
	s := truthSquad(t)
	if got := Derive(s, t0, Deps{}).Members[0].JobID; got != "claude-1@agent/claude-1" {
		t.Errorf("job_id = %q", got)
	}
	s.Members[0].TaskRef = "t-9"
	if got := Derive(s, t0, Deps{}).Members[0].JobID; got != "t-9" {
		t.Errorf("job_id = %q", got)
	}
}

// READY as a state (Mission m-53dd5809): free-text READY did not count because
// readiness needed status done.
func TestReadyIsAStateAndHeadline(t *testing.T) {
	s := truthSquad(t)
	rd := "abc1234def"
	if _, _, err := s.Beat(BeatInput{ID: "claude-1", ReadyHead: &rd}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	now := t0.Add(2 * time.Minute)
	v := Derive(s, now, gitDeps(t0, 1, false, "abc1234def5678"))
	m := v.Members[0]
	if !m.Ready || m.Status == StatusDone {
		t.Fatalf("ready=%v status=%q: READY must not need done", m.Ready, m.Status)
	}
	if len(v.Ready) != 1 || v.Ready[0].Member != "claude-1" || v.Ready[0].SHA != "abc1234de" {
		t.Fatalf("ready list = %+v", v.Ready)
	}
	if v.Headline != "1 ready to land: claude-1 abc1234de" {
		t.Errorf("headline = %q", v.Headline)
	}
	if len(v.LandingOrder) != 1 || !v.LandingOrder[0].Ready {
		t.Errorf("landing order should call the READY lane ready: %+v", v.LandingOrder)
	}
}

func TestReadyGoesOutdatedWhenHeadMoves(t *testing.T) {
	s := truthSquad(t)
	rd := "abc1234"
	_, _, _ = s.Beat(BeatInput{ID: "claude-1", ReadyHead: &rd}, t0.Add(time.Minute))
	v := Derive(s, t0.Add(2*time.Minute), gitDeps(t0, 2, false, "ffff999"))
	if v.Members[0].Ready || !v.Members[0].ReadyOutdated || len(v.Ready) != 0 || v.Headline != "" {
		t.Errorf("moved head must drop READY: %+v headline=%q", v.Members[0].Ready, v.Headline)
	}
}

func TestHeadlineUnassignedAndSilent(t *testing.T) {
	s := truthSquad(t)
	s.PlannedTasks = []PlannedTask{{Ref: "1", Title: "a"}, {Ref: "2", Title: "b"}}
	s.Queue = &TaskQueue{}
	s.Coordinator = "claude-1"
	v := Derive(s, t0.Add(5*time.Hour), Deps{})
	if v.Headline != "2 unassigned, coordinator silent 5h" {
		t.Errorf("headline = %q", v.Headline)
	}
}
