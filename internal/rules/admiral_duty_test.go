package rules

import (
	"testing"
	"time"
)

// Admiral's Guard token rule: a standby or parked member is never pinged or
// flagged by the Lookout. Each case has an on-duty control that must fire, so a
// rule that never fires cannot pass.
func TestAdmiralSkipsOffDutyMembers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trigger string
		build   func(offDuty bool) AdmiralSnapshot
	}{
		{"T3 never beat", "T3", func(off bool) AdmiralSnapshot {
			return admSq(func(q *AdmSquadron) {
				q.Members[0] = AdmMember{ID: "a", Live: true, Status: "running", Staleness: "stale",
					NeverBeat: true, SilentSeconds: 30 * 60, OffDuty: off}
			})
		}},
		{"T5 blocked", "T5", func(off bool) AdmiralSnapshot {
			return admSq(func(q *AdmSquadron) {
				q.Members[0] = AdmMember{ID: "a", Live: true, Status: "blocked", Staleness: "fresh",
					BlockedSince: admNow.Add(-2 * time.Hour), OffDuty: off}
			})
		}},
		{"T6 account at limit", "T6", func(off bool) AdmiralSnapshot {
			s := admSq(func(q *AdmSquadron) {
				q.Members[0] = AdmMember{ID: "a", Live: true, Status: "running", Staleness: "fresh",
					Agent: "claude", Account: "work", OffDuty: off}
			})
			s.LimitedAccounts = []AdmAccount{{Agent: "claude", Account: "work", UsedPct: 100}}
			return s
		}},
		{"T7 off-duty coordinator", "T7", func(off bool) AdmiralSnapshot {
			return admSq(func(q *AdmSquadron) {
				q.Coordinator, q.CoordinatorSilentSeconds = "a", 25*60
				q.Members[0].OffDuty = off
				q.Members = append(q.Members, AdmMember{ID: "b", Live: true, Status: "running",
					SessionVerified: true, Staleness: "stale", SilentSeconds: 40 * 60})
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := admFires(tc.build(false), tc.trigger); len(got) == 0 {
				t.Fatalf("control: an on-duty member must fire %s", tc.trigger)
			}
			if got := admFires(tc.build(true), tc.trigger); len(got) != 0 {
				t.Errorf("an off-duty member must not fire %s: %+v", tc.trigger, got)
			}
		})
	}
}

// An off-duty peer is not counted as a verified peer that could be working, so
// it cannot be the reason T7 fires for an on-duty coordinator.
func TestAdmiralOffDutyPeerDoesNotMakeCoordinatorEscalate(t *testing.T) {
	build := func(off bool) AdmiralSnapshot {
		return admSq(func(q *AdmSquadron) {
			q.Coordinator, q.CoordinatorSilentSeconds = "a", 25*60
			q.Members = append(q.Members, AdmMember{ID: "b", Live: true, Status: "running",
				SessionVerified: true, Staleness: "stale", SilentSeconds: 40 * 60, OffDuty: off})
		})
	}
	if len(admFires(build(false), "T7")) == 0 {
		t.Fatal("control: an idle on-duty peer must let T7 fire")
	}
	if got := admFires(build(true), "T7"); len(got) != 0 {
		t.Errorf("a standby peer must not make T7 fire: %+v", got)
	}
}
