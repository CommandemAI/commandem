package lanelive

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestLiveUsesOnlyVerifiedSessionActivity(t *testing.T) {
	now := time.Date(2026, 11, 26, 18, 9, 48, 0, time.UTC)
	exact, other, birth, reused := "parent-session", "child-session", "birth", "reused"
	pid := int64(101)
	recent := now.Add(-15 * time.Minute).Format(time.RFC3339)
	old := now.Add(-25 * time.Minute).Format(time.RFC3339)
	future := now.Add(time.Minute).Format(time.RFC3339)
	malformed := "invalid timestamp"
	for _, tc := range []struct {
		name           string
		session, start *string
		lastTurn       *string
		state          string
		live           bool
	}{
		{"recent parent", &exact, &birth, &recent, chatlanes.StateIdle, true},
		{"idle parent", &exact, &birth, &old, chatlanes.StateIdle, false},
		{"busy parent", &exact, &birth, nil, chatlanes.StateBusy, true},
		{"busy child cannot replace parent evidence", &other, &birth, &recent, chatlanes.StateBusy, false},
		{"busy reused pid", &exact, &reused, &recent, chatlanes.StateBusy, false},
		{"busy without process start", &exact, nil, &recent, chatlanes.StateBusy, false},
		{"future timestamp", &exact, &birth, &future, chatlanes.StateIdle, false},
		{"malformed timestamp", &exact, &birth, &malformed, chatlanes.StateIdle, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lanes := []chatlanes.Entry{{
				SessionID: tc.session, PID: &pid, Lstart: tc.start,
				LastTurnEnd: tc.lastTurn, State: tc.state,
			}}
			got := Observe(exact, lanes, func(id int, start string) bool {
				return id == int(pid) && start == birth
			})
			verified := tc.session != nil && *tc.session == exact && tc.start != nil && *tc.start == birth
			if got.Verified != verified {
				t.Fatalf("verified process = %t, want %t", got.Verified, verified)
			}
			if got.Live(now, Window(0)) != tc.live {
				t.Fatalf("Live for %+v = %t, want %t", got, !tc.live, tc.live)
			}
		})
	}
}

func TestProgressBeatAloneDoesNotEstablishChatLiveness(t *testing.T) {
	now := time.Date(2026, 11, 26, 18, 9, 48, 0, time.UTC)
	// Even at the instant of a progress beat there is no chat activity when
	// the caller has no verified row for the recorded parent session.
	if Observe("parent-session", nil, nil).Live(now, Window(0)) {
		t.Fatal("missing chat activity counted as live")
	}
}
