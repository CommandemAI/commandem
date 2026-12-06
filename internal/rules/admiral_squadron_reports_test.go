package rules

import (
	"testing"
	"time"
)

// Trigger 2026-12-06: a member that joined and never beat stayed invisible to
// the lead. It must wake like a stale claim holder does.
func TestAdmiralWakesForMemberThatNeverBeat(t *testing.T) {
	snapshot := admSq(func(q *AdmSquadron) {
		m := &q.Members[0]
		m.NeverBeat, m.Staleness, m.SilentSeconds = true, "stale", 21*60
	})
	if got := admFires(snapshot, "T3"); len(got) != 1 {
		t.Fatalf("never-beat member past twice the threshold: got %d T3 wakes, want 1", len(got))
	}
}

func TestAdmiralQuietForNeverBeatMemberInsideThreshold(t *testing.T) {
	snapshot := admSq(func(q *AdmSquadron) {
		m := &q.Members[0]
		m.NeverBeat, m.Staleness, m.SilentSeconds = true, "fresh", 5*60
	})
	if got := admFires(snapshot, "T3"); len(got) != 0 {
		t.Fatalf("a member inside the threshold must not wake: %d", len(got))
	}
}

func TestAdmiralQuietForSilentMemberThatDidBeat(t *testing.T) {
	// Control: silent and unclaimed but it beat once, so T3 stays quiet.
	snapshot := admSq(func(q *AdmSquadron) {
		m := &q.Members[0]
		m.Staleness, m.SilentSeconds = "stale", 21*60
	})
	if got := admFires(snapshot, "T3"); len(got) != 0 {
		t.Fatalf("an unclaimed member that beat must not fire T3: %d", len(got))
	}
}

func TestAdmiralOneWakePerReportBatch(t *testing.T) {
	snapshot := admSq(func(q *AdmSquadron) {
		q.RecentReports = []AdmReport{{ID: "r1", At: admNow.Add(-time.Minute), Summary: "2 done, 1 stale"}}
	})
	if got := admFires(snapshot, "T19"); len(got) != 1 {
		t.Fatalf("one batch, one wake: got %d", len(got))
	}
	old := admSq(func(q *AdmSquadron) {
		q.RecentReports = []AdmReport{{ID: "r1", At: admNow.Add(-3 * time.Hour)}}
	})
	if got := admFires(old, "T19"); len(got) != 0 {
		t.Fatalf("an old batch no longer wakes: %d", len(got))
	}
	closed := admSq(func(q *AdmSquadron) {
		q.Open = false
		q.RecentReports = []AdmReport{{ID: "r2", At: admNow.Add(-time.Minute), Summary: "closed"}}
	})
	if got := admFires(closed, "T19"); len(got) != 1 {
		t.Fatalf("a close receipt wakes even though the board is closed: %d", len(got))
	}
}
