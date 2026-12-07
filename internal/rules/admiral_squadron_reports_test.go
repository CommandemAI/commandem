package rules

import (
	"strings"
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
		q.RecentReports = []AdmReport{{ID: "r1", At: admNow.Add(-time.Minute), Summary: "2 update(s): m1 is done"}}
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
		q.RecentReports = []AdmReport{{ID: "r2", At: admNow.Add(-time.Minute), Summary: "1 update(s): squadron closed: 2 member(s), 1 done, 0 stale, 1 stopped"}}
	})
	if got := admFires(closed, "T19"); len(got) != 1 {
		t.Fatalf("a close receipt wakes even though the board is closed: %d", len(got))
	}
}

// 67 of 97 T19 wakes in one 24h history were stale-only batches; T3 owns stale
// members, so a batch wakes only when it holds a done or closed line.
func TestAdmiralReportWakeNeedsADoneOrClosedLine(t *testing.T) {
	fire := func(r AdmReport) []AdmiralEscalation {
		r.At = admNow.Add(-time.Minute)
		return admFires(admSq(func(q *AdmSquadron) { q.RecentReports = []AdmReport{r} }), "T19")
	}
	staleOnly := AdmReport{ID: "s", Summary: "2 update(s): ec2-go joined 21m0s ago and never beat (EC2 Go test runner)",
		Lines: []string{"ec2-go joined 21m0s ago and never beat", "beta-docs is stale, silent 16m"}}
	if got := fire(staleOnly); len(got) != 0 {
		t.Fatalf("a stale-only batch must not wake: %+v", got)
	}
	staleSummaryOnly := AdmReport{ID: "s2", Summary: "1 update(s): beta-docs is stale, silent 16m"}
	if got := fire(staleSummaryOnly); len(got) != 0 {
		t.Fatalf("a stale-only summary must not wake: %+v", got)
	}
	done := AdmReport{ID: "d", Summary: "1 update(s): ec2-go is done (runner found)", Lines: []string{"ec2-go is done (runner found)"}}
	if got := fire(done); len(got) != 1 {
		t.Fatalf("a done batch wakes once: %d", len(got))
	}
	mixed := AdmReport{ID: "m", Summary: "2 update(s): beta-docs is stale, silent 16m",
		Lines: []string{"beta-docs is stale, silent 16m", "ec2-go is done (runner found)"}}
	got := fire(mixed)
	if len(got) != 1 {
		t.Fatalf("a mixed batch wakes once: %d", len(got))
	}
	if !strings.Contains(got[0].Evidence, "beta-docs is stale, silent 16m") || !strings.Contains(got[0].Evidence, "ec2-go is done") {
		t.Fatalf("the wake must carry the stale line as context: %q", got[0].Evidence)
	}
}
