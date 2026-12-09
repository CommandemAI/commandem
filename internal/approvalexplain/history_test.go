package approvalexplain

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func stageEvent(id, stage, outcome string, at time.Time) interactionevents.Event {
	e := fixtureEvent(id, outcome, "")
	e.Stage, e.ObservedAt, e.Scope = stage, at, ""
	e.ProjectID, e.SessionID = "Commandem", "abcdef123456"
	return e
}

func TestHistoryJoinsStagesNewestFirst(t *testing.T) {
	old := fixtureNow.Add(-3 * time.Hour)
	a := stageEvent("a", "requested", "", fixtureNow.Add(-10*time.Minute))
	a.CommandHead, a.Surface = "git rebase", "provider"
	ap := stageEvent("a", "presented", "", fixtureNow.Add(-9*time.Minute))
	ap.Reason, ap.Surface = "mode_default", "chat"
	ar := stageEvent("a", "resolved", "allow", fixtureNow.Add(-8*time.Minute))
	ar.Source = "desktop_chat"
	b := stageEvent("b", "requested", "", fixtureNow.Add(-5*time.Minute))
	b.CommandHead = "ls"
	br := stageEvent("b", "resolved", "allow", fixtureNow.Add(-5*time.Minute))
	br.Source = "policy"
	c := stageEvent("c", "requested", "", old)
	cx := stageEvent("c", "presented", "", old)
	cx2 := stageEvent("c", "expired", "timeout", old.Add(time.Minute))

	in := []ReadResult{fixtureResult(a, ap, ar, b, br, c, cx, cx2)}
	rows := History(in, fixtureNow.Add(-2*time.Hour), false)
	if len(rows) != 2 || rows[0].ApprovalID != "b" || rows[1].ApprovalID != "a" {
		t.Fatalf("want b then a (c too old), got %+v", rows)
	}
	if rows[0].Presented || !rows[1].Presented {
		t.Fatalf("presented flags wrong: %+v", rows)
	}
	got := rows[1]
	if got.CommandHead != "git rebase" || got.Reason != "mode_default" || got.Outcome != "allow" ||
		got.Source != "desktop_chat" || got.Session != "abcdef12" || got.Surface != "chat" || got.Provider != "claude" {
		t.Fatalf("bad join: %+v", got)
	}
	if only := History(in, fixtureNow.Add(-2*time.Hour), true); len(only) != 1 || only[0].ApprovalID != "a" {
		t.Fatalf("presented filter: %+v", only)
	}
	all := History(in, fixtureNow.Add(-5*time.Hour), false)
	if len(all) != 3 || all[2].Outcome != "timeout" {
		t.Fatalf("expired outcome: %+v", all)
	}
}

func TestHistoryPendingWhenUnresolved(t *testing.T) {
	r := stageEvent("p", "requested", "", fixtureNow)
	rows := History([]ReadResult{fixtureResult(r)}, fixtureNow.Add(-time.Hour), false)
	if len(rows) != 1 || rows[0].Outcome != "pending" {
		t.Fatalf("%+v", rows)
	}
}
