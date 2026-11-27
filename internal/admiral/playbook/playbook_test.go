package playbook

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/lanelive"
	"github.com/CommandemAI/commandem/internal/rules"
)

var now = time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)

func TestPlaybookT7(t *testing.T) {
	e := rules.AdmiralEscalation{
		ID: "T7:squadron:sq-fixture/coordinator", Trigger: "T7",
		Project: "Fixture", SourceRef: "squadron:sq-fixture/coordinator",
	}
	wantDismiss := Decision{Dismiss, "t7-coordinator-live", "coordinator live, turned 15m ago"}
	for _, provider := range []string{"claude", "codex", "antigravity"} {
		t.Run(provider, func(t *testing.T) {
			for _, tc := range []struct {
				name    string
				age     time.Duration
				state   string
				change  func(*Snapshot)
				dismiss bool
			}{
				{name: "recent turn", age: 15 * time.Minute, dismiss: true},
				{name: "busy with recent turn", age: 15 * time.Minute, state: chatlanes.StateBusy, dismiss: true},
				{name: "busy only", age: 25 * time.Minute, state: chatlanes.StateBusy},
				{name: "idle too long", age: 25 * time.Minute},
				{name: "future turn", age: -time.Minute},
				{name: "configured limit", age: 15 * time.Minute, change: func(s *Snapshot) { s.LaneLiveMinutes = 10 }},
				{name: "missing liveness", age: 15 * time.Minute, change: func(s *Snapshot) { s.Coordinator = nil }},
				{name: "missing session", age: 15 * time.Minute, change: func(s *Snapshot) { s.Coordinator.RecordedSession = "" }},
				{name: "wrong session", age: 15 * time.Minute, change: func(s *Snapshot) { s.Coordinator.RecordedSession = "other" }},
				{name: "wrong project", age: 15 * time.Minute, change: func(s *Snapshot) { s.Coordinator.Project = "Other" }},
				{name: "protected failure despite recent activity", age: 15 * time.Minute, change: func(s *Snapshot) { s.Class = Failure }},
				{name: "missing liveness despite exact acknowledged wake", age: 15 * time.Minute, change: func(s *Snapshot) {
					s.Coordinator = nil
					s.DeliveredSeq = 12
					s.PriorWake = &Wake{EscalationID: e.ID, Project: e.Project, Seq: 12, At: now.Add(-time.Minute)}
				}},
				{name: "wrong squadron", age: 15 * time.Minute, change: func(s *Snapshot) { s.Coordinator.SquadronID = "sq-other" }},
				{name: "waiting on owner", age: 15 * time.Minute, change: func(s *Snapshot) { s.Coordinator.WaitingOwner = true }},
				{name: "invalid process identity", age: 15 * time.Minute, change: func(s *Snapshot) {
					s.Coordinator.Activity = lanelive.Activity{LastTurnEnd: now.Add(-15 * time.Minute)}
				}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					session, started, pid := provider+"-fixture-session", "birth", int64(123)
					ended := now.Add(-tc.age).Format(time.RFC3339)
					activity := lanelive.Observe(session, []chatlanes.Entry{{
						Agent: &provider, SessionID: &session, PID: &pid, Lstart: &started,
						LastTurnEnd: &ended, State: tc.state,
					}}, func(p int, birth string) bool { return p == int(pid) && birth == started })
					s := Snapshot{Now: now, Class: Routine, Coordinator: &Coordinator{
						Project: e.Project, SquadronID: "sq-fixture", RecordedSession: session,
						ObservedSession: session, Activity: activity,
					}}
					if tc.change != nil {
						tc.change(&s)
					}
					got := Evaluate(e, s)
					if tc.dismiss && got != wantDismiss {
						t.Fatalf("Evaluate = %+v, want %+v", got, wantDismiss)
					}
					if !tc.dismiss && got.Verdict != Escalate {
						t.Fatalf("Evaluate = %+v, want escalate", got)
					}
				})
			}
		})
	}
}

func TestPlaybookT11(t *testing.T) {
	since := now.Add(-20 * time.Minute)
	e := rules.AdmiralEscalation{
		ID: "T11:step:fixture:m-1:t-1", Trigger: "T11", Project: "Fixture",
		SourceRef: "step:fixture:m-1:t-1", Since: since,
	}
	for _, tc := range []struct {
		name    string
		change  func(*Snapshot)
		dismiss bool
	}{
		{name: "confirmed within relay grace", dismiss: true},
		{name: "exact grace boundary", change: func(s *Snapshot) { s.Relay.DeliveredAt = now.Add(-s.RelayGrace) }, dismiss: true},
		{name: "missing receipt", change: func(s *Snapshot) { s.Relay = nil }},
		{name: "only staged", change: func(s *Snapshot) { s.Relay.DeliveredAt = time.Time{} }},
		{name: "expired delivery", change: func(s *Snapshot) { s.Relay.DeliveredAt = now.Add(-s.RelayGrace - time.Second) }},
		{name: "future delivery", change: func(s *Snapshot) { s.Relay.DeliveredAt = now.Add(time.Second) }},
		{name: "different full step key", change: func(s *Snapshot) { s.Relay.StepID = "fixture:m-2:t-1" }},
		{name: "different project", change: func(s *Snapshot) { s.Relay.Project = "Other" }},
		{name: "different answer for same key", change: func(s *Snapshot) { s.Relay.AnsweredAt = since.Add(-time.Minute) }},
		{name: "delivery predates its answer", change: func(s *Snapshot) {
			s.RelayGrace = time.Hour
			s.Relay.DeliveredAt = since.Add(-time.Minute)
		}},
		{name: "protected owner step despite delivery", change: func(s *Snapshot) { s.Class = OwnerStep }},
		{name: "missing grace", change: func(s *Snapshot) { s.RelayGrace = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Snapshot{Now: now, Class: Routine, RelayGrace: 10 * time.Minute, Relay: &Relay{
				Project: e.Project, StepID: "fixture:m-1:t-1", AnsweredAt: since, DeliveredAt: now.Add(-time.Minute),
			}}
			if tc.change != nil {
				tc.change(&s)
			}
			got := Evaluate(e, s)
			wantDismiss := Decision{Dismiss, "t11-relay-settled", "relay already delivered"}
			if tc.dismiss && got != wantDismiss {
				t.Fatalf("Evaluate = %+v, want %+v", got, wantDismiss)
			}
			if !tc.dismiss && got.Verdict != Escalate {
				t.Fatalf("Evaluate = %+v, want escalate", got)
			}
		})
	}
}

func TestPlaybookRepeat(t *testing.T) {
	e := rules.AdmiralEscalation{ID: "T9:landable:Fixture/lane/unit", Trigger: "T9", Project: "Fixture"}
	for _, tc := range []struct {
		name    string
		change  func(*rules.AdmiralEscalation, *Snapshot)
		dismiss bool
	}{
		{name: "exact acknowledged wake", dismiss: true},
		{name: "exact repeat boundary", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake.At = now.Add(-RepeatWindow) }, dismiss: true},
		{name: "novel", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake = nil }},
		{name: "not acknowledged", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.DeliveredSeq = 11 }},
		{name: "invalid wake sequence", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake.Seq = 0 }},
		{name: "missing project", change: func(e *rules.AdmiralEscalation, s *Snapshot) { e.Project, s.PriorWake.Project = "", "" }},
		{name: "malformed trigger identity", change: func(e *rules.AdmiralEscalation, s *Snapshot) { e.ID, s.PriorWake.EscalationID = "T9:", "T9:" }},
		{name: "different id", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake.EscalationID += "-new" }},
		{name: "different project", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake.Project = "Other" }},
		{name: "expired", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake.At = now.Add(-RepeatWindow - time.Second) }},
		{name: "future wake", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake.At = now.Add(time.Second) }},
		{name: "timestamp missing", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.PriorWake.At = time.Time{} }},
		{name: "zero clock", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.Now = time.Time{} }},
		{name: "owner step", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.Class = OwnerStep }},
		{name: "failure", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.Class = Failure }},
		{name: "security", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.Class = Security }},
		{name: "unknown sender or classification", change: func(_ *rules.AdmiralEscalation, s *Snapshot) { s.Class = Unknown }},
		{name: "intrinsic failure", change: func(e *rules.AdmiralEscalation, s *Snapshot) {
			e.Trigger, e.ID = "T8", "T8:main-check"
			s.PriorWake.EscalationID = e.ID
		}},
		{name: "unknown trigger", change: func(e *rules.AdmiralEscalation, s *Snapshot) {
			e.Trigger, e.ID = "T99", "T99:future-kind"
			s.PriorWake.EscalationID = e.ID
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := e
			s := Snapshot{Now: now, Class: Routine, DeliveredSeq: 13, PriorWake: &Wake{
				EscalationID: e.ID, Project: e.Project, Seq: 12, At: now.Add(-time.Minute),
			}}
			if tc.change != nil {
				tc.change(&event, &s)
			}
			got := Evaluate(event, s)
			wantDismiss := Decision{Dismiss, "escalation-repeat", "duplicate of wake #12"}
			if tc.dismiss && got != wantDismiss {
				t.Fatalf("Evaluate = %+v, want %+v", got, wantDismiss)
			}
			if !tc.dismiss && got.Verdict != Escalate {
				t.Fatalf("Evaluate = %+v, want escalate", got)
			}
		})
	}
}
