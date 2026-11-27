package admiral

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral/triage"
	"github.com/CommandemAI/commandem/internal/lanelive"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/rules"
)

func TestWatchRechecksT7BeforeWaking(t *testing.T) {
	for _, fresh := range []bool{true, false} {
		name := "real escalation"
		if fresh {
			name = "fresh coordinator turn"
		}
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			view := rules.AdmSquadron{
				ID: "sq-fixture", Project: "fixture", Open: true, Coordinator: "chief", CoordinatorSession: "chief-session", CoordinatorSilentSeconds: 25 * 60,
				Members: []rules.AdmMember{{ID: "chief", Live: true, Status: "running"}, {ID: "worker", Live: true, SessionVerified: true, Status: "running"}},
			}
			reads := 0
			source := r.w.Sources
			r.w.Sources = func() Sources {
				s := source()
				s.Squadrons = func() ([]rules.AdmSquadron, error) {
					reads++
					q := view
					if fresh && reads%2 == 0 {
						q.CoordinatorActivity = lanelive.Activity{Verified: true, LastTurnEnd: r.clock.Add(-5 * time.Minute)}
					}
					return []rules.AdmSquadron{q}, nil
				}
				return s
			}
			result := r.tick()
			counts, err := triage.NewLedger(filepath.Dir(r.w.Dir)).CountsSince(time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if fresh {
				r.advance(time.Minute)
				second := r.tick()
				repeat, err := triage.NewLedger(filepath.Dir(r.w.Dir)).CountsSince(time.Time{})
				if err != nil || second.Wake != nil || repeat.Dismissed != 1 {
					t.Fatalf("repeat changed the dismissal count or woke: %#v, counts %+v, error %v", second.Wake, repeat, err)
				}
				if result.Wake != nil || counts.Dismissed != 1 || result.Firing != 1 {
					t.Fatalf("fresh beyond the first observation should write one dismissal and no wake: firing %d, wake %#v, counts %+v", result.Firing, result.Wake, counts)
				}
			} else if result.Wake == nil || len(result.Wake.Escalations) != 1 || result.Wake.Escalations[0].Trigger != "T7" || counts.Dismissed != 0 {
				t.Fatalf("real T7 should wake without a dismissal: %#v, counts %+v", result.Wake, counts)
			}
		})
	}
}

func TestWatchOnlyDismissesT11WithAnAuditableExactRelay(t *testing.T) {
	for _, name := range []string{"matched", "different project", "audit failed"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			answered := r.clock.Add(-11 * time.Minute)
			source := r.w.Sources
			r.w.Sources = func() Sources {
				s := source()
				s.AnsweredSteps = func() ([]rules.AdmAnsweredStep, error) {
					return []rules.AdmAnsweredStep{{Project: "fixture", StepID: "t-fixture", AnsweredAt: answered}}, nil
				}
				return s
			}
			project := "fixture"
			if name == "different project" {
				project = "another"
			}
			if err := ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
				f.Answers[project+":m-fixture:t-fixture"] = ownerask.AnswerEntry{Answered: true, Relay: &ownerask.RelayEntry{
					Project: project, TaskID: "t-fixture", AnsweredAt: answered.Format(time.RFC3339), DeliveredAt: r.clock.Format(time.RFC3339),
				}}
				return true
			}); err != nil {
				t.Fatal(err)
			}
			if name == "audit failed" {
				if err := os.MkdirAll(filepath.Join(r.w.Dir, "triage.jsonl"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			res := r.tick()
			if name == "matched" {
				counts, err := triage.NewLedger(filepath.Dir(r.w.Dir)).CountsSince(time.Time{})
				if err != nil || counts.Dismissed != 1 || res.Wake != nil {
					t.Fatalf("matched relay: counts %+v, wake %#v, error %v", counts, res.Wake, err)
				}
			} else if res.Wake == nil || len(res.Wake.Escalations) != 1 || res.Wake.Escalations[0].Trigger != "T11" {
				t.Fatalf("unverified dismissal must preserve T11: %#v", res.Wake)
			}
		})
	}
}
