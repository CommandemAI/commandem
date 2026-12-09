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

// T19 no longer wakes: 41 of 100 wake records in one 24h history were done
// receipts the lead already held. The classifier stays for a future brief path.
func TestAdmiralReceiptsNeverWake(t *testing.T) {
	for _, r := range []AdmReport{
		{ID: "r1", At: admNow.Add(-time.Minute), Summary: "1 update(s): m1 is done"},
		{ID: "r2", At: admNow.Add(-time.Minute), Summary: "1 update(s): squadron closed: 2 member(s), 1 done"},
	} {
		for _, open := range []bool{true, false} {
			snap := admSq(func(q *AdmSquadron) { q.Open = open; q.RecentReports = []AdmReport{r} })
			if got := admFires(snap, "T19"); len(got) != 0 {
				t.Fatalf("receipt %s (open=%v) must not wake: %+v", r.ID, open, got)
			}
		}
	}
	if !admReportWakes(AdmReport{Summary: "m1 is done"}) || admReportWakes(AdmReport{Summary: "m1 is stale, silent 16m"}) {
		t.Fatalf("classifier must still tell done lines from stale lines")
	}
}

// Lookout noise 2026-12-08: of 100 wake records in 24h, 41 were T19 receipts
// (the lead already has them) and 16 were T3 never-beat wakes, nearly all for
// in-process sub-agents of a lead that was busy. Neither wakes the Admiral now.
func admNoiseFixture() AdmiralSnapshot {
	return admSq(func(q *AdmSquadron) {
		q.Coordinator = "lead"
		q.CoordinatorSilentSeconds = 60
		q.RecentReports = []AdmReport{
			{ID: "r1", At: admNow.Add(-time.Minute), Summary: "1 update(s): w1 is done", Lines: []string{"w1 is done"}},
			{ID: "r2", At: admNow.Add(-2 * time.Minute), Summary: "1 update(s): w2 is done", Lines: []string{"w2 is done"}},
		}
		q.Members = []AdmMember{
			{ID: "lead", Live: true, Status: "running", Staleness: "fresh"},
			{ID: "w1", Live: true, Status: "running", Staleness: "stale", NeverBeat: true, SubAgent: true, SilentSeconds: 50 * 60},
			{ID: "w2", Live: true, Status: "running", Staleness: "stale", NeverBeat: true, SubAgent: true, SilentSeconds: 30 * 60},
		}
	})
}

func TestAdmiralDropsDoneReceiptsAndBusyLeadSubagents(t *testing.T) {
	out := EvaluateAdmiral(admNoiseFixture())
	if len(out) != 0 {
		t.Fatalf("done receipts and busy-lead sub-agents must not wake the Admiral: %+v", out)
	}
}

func TestAdmiralStillWakesWhenLeadAndSubagentAreSilent(t *testing.T) {
	snap := admNoiseFixture()
	q := &snap.Squadrons[0]
	q.RecentReports = nil
	q.CoordinatorSilentSeconds = 60 * 60
	// Since 2026-12-09 sub-agents never fire never-beat T3 (see
	// TestSubagentNeverBeatNeverFiresT3); the silent lead is T7's job.
	if got := admFires(snap, "T3"); len(got) != 0 {
		t.Fatalf("sub-agents of a silent lead must not fire T3; got %d: %+v", len(got), got)
	}
	// A manual member of a busy lead keeps the old clock.
	snap = admNoiseFixture()
	snap.Squadrons[0].Members[1].SubAgent = false
	snap.Squadrons[0].Members[2].SubAgent = true
	if got := admFires(snap, "T3"); len(got) != 1 {
		t.Fatalf("a named (non sub-agent) never-beat member still wakes at twice the threshold: %d", len(got))
	}
}

// Admiral, 2026-12-09: in-process sub-agents cannot send beats, so "joined
// and never beat" says nothing about them, and they flooded the Lookout with
// one T3 per sub-agent whenever their parent was quiet or was not the
// coordinator. They never fire never-beat T3; the parent's own silence is
// T7's job (coordinator) or its own T3 (a named lane).
func TestSubagentNeverBeatNeverFiresT3(t *testing.T) {
	snap := admNoiseFixture()
	snap.Squadrons[0].RecentReports = nil
	snap.Squadrons[0].CoordinatorSilentSeconds = 60 * 60
	if got := admFires(snap, "T3"); len(got) != 0 {
		t.Fatalf("sub-agents of a silent lead fired T3: %+v", got)
	}
	// A sub-agent whose parent is not the coordinator: no lead at all.
	snap = admNoiseFixture()
	snap.Squadrons[0].Coordinator = ""
	if got := admFires(snap, "T3"); len(got) != 0 {
		t.Fatalf("sub-agents with no coordinator fired T3: %+v", got)
	}
	// Control: the same silent never-beat member, as a named lane, still wakes.
	snap.Squadrons[0].Members[1].SubAgent = false
	if got := admFires(snap, "T3"); len(got) != 1 {
		t.Fatalf("a named never-beat member must still fire T3 once, got %d", len(got))
	}
}
