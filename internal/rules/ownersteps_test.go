package rules

import (
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestOwnerStepsSelectsOnlyOpenAskTasksOnOpenMissions(t *testing.T) {
	missions := []registry.Mission{
		{Id: "m-1", Title: "Ship", Status: "now", Tasks: []registry.MissionTask{
			{Id: "t-1", Title: "pending work"},
			{Id: "t-2", Title: "Create the record", State: registry.TaskStateAsk, Note: "link", Asked: "2026-11-24T10:00:00Z"},
			{Id: "t-3", Title: "already done", State: registry.TaskStateAsk, Done: true},
			{Id: "t-4", Title: "skipped", State: registry.TaskStateSkip},
			{Id: "t-5", Title: "  ", State: registry.TaskStateAsk},
		}},
		{Id: "m-2", Title: "Old", Status: "done", Tasks: []registry.MissionTask{{Id: "t-6", Title: "stale ask", State: registry.TaskStateAsk}}},
	}
	got := OwnerSteps("p", missions)
	if len(got) != 1 || got[0].TaskID != "t-2" || got[0].MissionID != "m-1" || got[0].Note != "link" || got[0].TaskIndex != 2 {
		t.Fatalf("OwnerSteps = %+v", got)
	}
}

func TestOwnerStepSnoozeAndOrder(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	a := OwnerStep{Project: "a", MissionID: "m", TaskID: "t-a", Asked: "2026-11-25T08:00:00Z"}
	b := OwnerStep{Project: "b", MissionID: "m", TaskID: "t-b", Asked: "2026-11-20T08:00:00Z"}
	c := OwnerStep{Project: "c", MissionID: "m", TaskID: "t-c"} // age unknown
	snz := map[string]time.Time{c.ID(): now.Add(time.Hour), a.ID(): now.Add(-time.Minute)}
	got := VisibleOwnerSteps([]OwnerStep{c, a, b}, snz, now)
	ids := []string{}
	for _, s := range got {
		ids = append(ids, s.TaskID)
	}
	// c is snoozed; a's snooze expired so it is back; oldest first.
	if !reflect.DeepEqual(ids, []string{"t-b", "t-a"}) {
		t.Fatalf("order/snooze = %v", ids)
	}
	if a.Age(now) != "4h" || b.Age(now) != "5d" || c.Age(now) != "" {
		t.Errorf("ages: %q %q %q", a.Age(now), b.Age(now), c.Age(now))
	}
}

func TestAskedQuestion(t *testing.T) {
	cases := []struct {
		name, tail, q string
		opts          []string
	}{
		{"plain question", "I checked the config.\nWhich region should I use?", "Which region should I use?", nil},
		{"options block", "Notes above.\nPick a path forward?\n\n```options\nAdd tests now\nRefactor first\n```\n", "Pick a path forward?", []string{"Add tests now", "Refactor first"}},
		{"options-multi", "What should I include?\n```options-multi\nDocs\nTests\n```", "What should I include?", []string{"Docs", "Tests"}},
		{"options without a question mark", "Choose one of these\n```options\nA\nB\n```", "Choose one of these", []string{"A", "B"}},
		{"no question falls back to last line", "Done with step one.\nWaiting for you.", "Waiting for you.", nil},
	}
	for _, c := range cases {
		q, opts := AskedQuestion(c.tail)
		if q != c.q || !reflect.DeepEqual(opts, c.opts) {
			t.Errorf("%s: got %q %v want %q %v", c.name, q, opts, c.q, c.opts)
		}
	}
}

func TestOwnerStepUrgency(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		step OwnerStep
		want string
	}{
		{"due in 3 days", OwnerStep{Due: "2026-12-13", MissionState: "later", StepKind: StepKindTask}, UrgencyWeek},
		{"due in 30 days", OwnerStep{Due: "2027-01-09", MissionState: "now", StepKind: StepKindDecision}, UrgencyLater},
		{"overdue, mission open", OwnerStep{Due: "2026-12-01", MissionState: "now", StepKind: StepKindTask}, UrgencyWeek},
		{"overdue, mission done", OwnerStep{Due: "2026-12-01", MissionState: "done", StepKind: StepKindDecision}, UrgencyStale},
		{"decision no due, now mission", OwnerStep{MissionState: "now", StepKind: StepKindDecision}, UrgencyWeek},
		{"decision no due, next mission", OwnerStep{MissionState: "next", StepKind: StepKindDecision}, UrgencyWeek},
		{"decision no due, later mission", OwnerStep{MissionState: "later", StepKind: StepKindDecision}, UrgencyLater},
		{"task no due, now mission", OwnerStep{MissionState: "now", StepKind: StepKindTask}, UrgencyLater},
		{"bad due date", OwnerStep{Due: "soon", MissionState: "now", StepKind: StepKindTask}, UrgencyLater},
	}
	for _, c := range cases {
		if got := OwnerStepUrgency(c.step, now); got != c.want {
			t.Errorf("%s: urgency = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestOwnerStepsCarryDueAndMissionState(t *testing.T) {
	got := OwnerSteps("p", []registry.Mission{{Id: "m-1", Title: "Ship", Status: "next", Tasks: []registry.MissionTask{
		{Id: "t-1", Title: "decide", State: registry.TaskStateAsk, Due: "2026-12-12"},
	}}})
	if len(got) != 1 || got[0].Due != "2026-12-12" || got[0].MissionState != "next" {
		t.Fatalf("OwnerSteps = %+v", got)
	}
}

func TestVisibleOwnerStepsSetsUrgencyAndDropsStale(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	in := []OwnerStep{
		{Project: "p", TaskID: "a", Due: "2026-12-11", MissionState: "now", StepKind: StepKindTask},
		{Project: "p", TaskID: "b", Due: "2026-11-01", MissionState: "done", StepKind: StepKindTask},
		{Project: "p", TaskID: "c", MissionState: "later", StepKind: StepKindTask},
	}
	out := VisibleOwnerSteps(in, nil, now)
	if len(out) != 2 || out[0].Urgency == "" || out[1].Urgency != UrgencyLater {
		t.Fatalf("VisibleOwnerSteps = %+v", out)
	}
	for _, s := range out {
		if s.TaskID == "b" {
			t.Fatalf("stale step kept: %+v", s)
		}
	}
}
