package rules

import (
	"encoding/json"
	"testing"
)

func TestAdmiralStandingBoardIgnoresIdleOnlyEscalation(t *testing.T) {
	for _, tc := range []struct {
		name          string
		standing      bool
		coordDead     bool
		coordLimited  bool
		wantEscalated bool
	}{
		{name: "ordinary idle", wantEscalated: true},
		{name: "standing idle", standing: true},
		{name: "standing coordinator dead", standing: true, coordDead: true, wantEscalated: true},
		{name: "standing coordinator limited", standing: true, coordLimited: true, wantEscalated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := admSq(func(q *AdmSquadron) {
				if tc.standing {
					if err := json.Unmarshal([]byte(`{"Standing":true}`), q); err != nil {
						t.Fatal(err)
					}
				}
				q.Coordinator, q.CoordinatorSilentSeconds = "a", 25*60
				q.Members[0].Agent, q.Members[0].Account = "codex", "fixture"
				if tc.coordDead {
					q.Members[0].Staleness = "dead"
				}
				q.Members = append(q.Members, AdmMember{ID: "b", Live: true, Status: "running", SessionVerified: true, Staleness: "stale", SilentSeconds: 40 * 60})
			})
			if tc.coordLimited {
				snapshot.LimitedAccounts = []AdmAccount{{Agent: "codex", Account: "fixture", UsedPct: 100}}
			}
			if got := len(admFires(snapshot, "T7")) != 0; got != tc.wantEscalated {
				t.Errorf("T7 fired = %t, want %t", got, tc.wantEscalated)
			}
		})
	}
}

func TestAdmiralStandingStaffWithoutClaimDoesNotEscalateSpentAccount(t *testing.T) {
	snapshot := admSq(func(q *AdmSquadron) {
		if err := json.Unmarshal([]byte(`{"Standing":true}`), q); err != nil {
			t.Fatal(err)
		}
		q.Coordinator = "a"
		q.Members = append(q.Members, AdmMember{ID: "staff", Agent: "codex", Account: "fixture", Live: true})
	})
	snapshot.LimitedAccounts = []AdmAccount{{Agent: "codex", Account: "fixture", UsedPct: 100}}
	if got := len(admFires(snapshot, "T6")); got != 0 {
		t.Fatalf("idle standing staff escalations = %d, want 0", got)
	}
	snapshot.Squadrons[0].Members[1].Claims = []string{"task"}
	if got := len(admFires(snapshot, "T6")); got != 1 {
		t.Fatalf("standing staff holding a task with a spent account = %d, want 1", got)
	}
}
