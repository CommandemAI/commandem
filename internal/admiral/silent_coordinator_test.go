package admiral

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// Lookout wake 32 (2026-11-29, sq-e1b1de3b): every in-process member carried
// the coordinator's own session, so the coordinator's own verified lane made
// each member a "live peer" and T7 called a quiet coordinator silent. The
// fixture keeps only the squadron's shape (ids, statuses, beats, sessions).
func TestT7WakeThirtyTwoSharedSessionIsNotAPeer(t *testing.T) {
	raw, err := os.ReadFile("testdata/wake32-squadron.json")
	if err != nil {
		t.Fatal(err)
	}
	var s squadron.Squadron
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 29, 18, 4, 46, 0, time.UTC)
	session, birth, pid := "coord-session", "coord-start", int64(301)
	turn := at.Add(-40 * time.Minute).Format(time.RFC3339)
	lanes := []chatlanes.Entry{{SessionID: &session, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle, LastTurnEnd: &turn}}
	q := FromView(squadron.Derive(&s, at, squadron.Deps{}), lanes, func(p int, b string) bool { return p == 301 && b == birth })
	q.CoordinatorSilentSeconds = 29 * 60
	var got []rules.AdmiralEscalation
	for _, e := range rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: at, Squadrons: []rules.AdmSquadron{q}}) {
		if e.Trigger == "T7" {
			got = append(got, e)
		}
	}
	if len(got) != 0 {
		t.Fatalf("members sharing the coordinator's session are not peers; T7 fired: %+v", got)
	}
}

// Lookout flagged sq-0b11c6d5 "coordinator (admiral) silent" while another
// lane did the landing; only the creation-time coordinator was ever read. After
// a hand-off the escalation must name the current coordinator.
func TestT7NamesCoordinatorAfterHandoff(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	mk := func() *squadron.Squadron {
		return &squadron.Squadron{ID: "sq-1", Title: "job", Project: "P", Coordinator: "admiral", Members: []squadron.Member{
			{ID: "admiral", PID: 100, SessionID: "s-admiral", Status: squadron.StatusRunning, JoinedAt: at.Add(-3 * time.Hour), HeartbeatAt: at.Add(-25 * time.Minute)},
			{ID: "lander", PID: 101, SessionID: "s-lander", Status: squadron.StatusRunning, JoinedAt: at.Add(-3 * time.Hour), HeartbeatAt: at.Add(-40 * time.Minute)},
		}}
	}
	rows := func() []chatlanes.Entry {
		mkRow := func(sess, birth string, pid int64) chatlanes.Entry {
			return chatlanes.Entry{SessionID: &sess, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle}
		}
		return []chatlanes.Entry{mkRow("s-admiral", "b1", 100), mkRow("s-lander", "b2", 101)}
	}
	alive := func(p int, b string) bool { return (p == 100 && b == "b1") || (p == 101 && b == "b2") }
	evidence := func(s *squadron.Squadron) string {
		v := squadron.Derive(s, at, squadron.Deps{PIDAlive: func(int, string) bool { return true }})
		for _, e := range rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: at, Squadrons: []rules.AdmSquadron{FromView(v, rows(), alive)}}) {
			if e.Trigger == "T7" {
				return e.Evidence
			}
		}
		return ""
	}
	if ev := evidence(mk()); !strings.Contains(ev, "coordinator (admiral) silent") {
		t.Fatalf("control: before a hand-off T7 must name the creator, got %q", ev)
	}
	s := mk()
	if err := s.HandOff("lander", at.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ev := evidence(s); !strings.Contains(ev, "coordinator (lander) silent") {
		t.Fatalf("after hand-off T7 must name the new coordinator, got %q", ev)
	}
}
