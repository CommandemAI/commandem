package admiral

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestParseOptions(t *testing.T) {
	cases := []struct {
		name, note string
		want       []string
	}{
		{"none", "Sign in to the console.", nil},
		{"fenced block", "Pick one.\n```options\nUse Postgres\nUse SQLite\n```\nthanks", []string{"Use Postgres", "Use SQLite"}},
		{"options heading bullets", "Which store?\nOptions:\n- Postgres\n- SQLite\n\nLater text", []string{"Postgres", "SQLite"}},
		{"numbered", "Options:\n1. Ship now\n2) Wait a day", []string{"Ship now", "Wait a day"}},
		{"bullets without heading are prose", "Notes:\n- the console is slow\n- it logs me out", nil},
		{"capped", "Options:\n- a\n- b\n- c\n- d\n- e\n- f\n- g\n- h\n- i", []string{"a", "b", "c", "d", "e", "f", "g", "h"}},
		{"dedup and blanks", "```options\nYes\n\nYes\nNo\n```", []string{"Yes", "No"}},
	}
	for _, c := range cases {
		if got := ParseOptions(c.note); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func step(project, task, asked, kind string) rules.OwnerStep {
	return rules.OwnerStep{Project: project, MissionID: "m-1", TaskID: task, Title: "T " + task, Asked: asked, StepKind: kind,
		Note: "Options:\n- Yes\n- No"}
}

func TestStepQueueOrderAgeKindProject(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	steps := []rules.OwnerStep{
		step("zeta", "t-5", "", rules.StepKindDecision),
		step("beta", "t-3", "2026-11-25T10:00:00Z", rules.StepKindTask),
		step("alpha", "t-4", "2026-11-25T10:00:00Z", rules.StepKindTask),
		step("beta", "t-2", "2026-11-25T10:00:00Z", rules.StepKindDecision),
		step("beta", "t-1", "2026-11-24T10:00:00Z", rules.StepKindTask),
	}
	q := BuildStepQueue(steps, now, "Admiral")
	var got []string
	for _, r := range q.Steps {
		got = append(got, r.TaskID)
	}
	// oldest first; same age: decision before task; then project; unknown age last
	want := []string{"t-1", "t-2", "t-4", "t-3", "t-5"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order %v want %v", got, want)
	}
	if q.NextID != steps[4].ID() || q.Awaiting != 0 || q.Count != 5 {
		t.Errorf("queue head: next %q awaiting %d count %d", q.NextID, q.Awaiting, q.Count)
	}
}

func TestStepQueueOneAtATime(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	a := step("a", "t-1", "2026-11-24T10:00:00Z", rules.StepKindDecision)
	a.AskedBy = rules.AskedByAdmiral
	a.OrigChatSession = "claude@abc"
	b := step("b", "t-2", "2026-11-25T10:00:00Z", rules.StepKindDecision)
	q := BuildStepQueue([]rules.OwnerStep{a, b}, now, "Admiral")
	if q.Awaiting != 1 || q.NextID != "" {
		t.Fatalf("one asked step must hold the next: awaiting %d next %q", q.Awaiting, q.NextID)
	}
	if q.Steps[0].Status != StepAsked || q.Steps[1].Status != StepPending {
		t.Errorf("statuses %s %s", q.Steps[0].Status, q.Steps[1].Status)
	}
	// An asked step whose chat cannot be read does not hold the queue forever.
	a.AnswerStatus = rules.AnswerStatusUnreadable
	q = BuildStepQueue([]rules.OwnerStep{a, b}, now, "Admiral")
	if q.Awaiting != 0 || q.NextID != b.ID() {
		t.Errorf("unreadable asked step blocks: awaiting %d next %q", q.Awaiting, q.NextID)
	}
	// An answered task step is listed as answered and never re-posted.
	a.AnswerStatus, a.AnsweredAt, a.StepKind = rules.AnswerStatusAnswered, "2026-11-26T11:00:00Z", rules.StepKindTask
	q = BuildStepQueue([]rules.OwnerStep{a, b}, now, "Admiral")
	if q.Steps[0].Status != StepAnswered || q.NextID != b.ID() {
		t.Errorf("answered: %s next %q", q.Steps[0].Status, q.NextID)
	}
}

func TestStepMessageCarriesIDOptionsAndOrigin(t *testing.T) {
	s := step("alpha", "t-9", "2026-11-25T10:00:00Z", rules.StepKindDecision)
	s.Note = "Which store?\nOptions:\n- Postgres\n- SQLite"
	s.MissionTitle = "Storage"
	s.ChatSession = "claude@lane1"
	q := BuildStepQueue([]rules.OwnerStep{s}, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC), "Admiral")
	m := q.Steps[0].Message
	for _, want := range []string{"[commandem owner step t-9]", "alpha", "T t-9", "```options\nPostgres\nSQLite\n```", "Do not answer"} {
		if !strings.Contains(m, want) {
			t.Errorf("message lacks %q:\n%s", want, m)
		}
	}
	if q.Steps[0].Origin != "claude@lane1" || q.Steps[0].Options[0] != "Postgres" {
		t.Errorf("row: %+v", q.Steps[0])
	}
}

// The post must never read as the owner's reply: the detector in the claude
// source package matches its marker, so the two cannot drift apart.
func TestStepMessageIsInjectedForAnswerDetection(t *testing.T) {
	r := StepRow{Project: "p", TaskID: "t-1", Title: "x", Kind: "decision"}
	msg := StepMessage(r, "Admiral")
	wire := "Use the admiral subagent to handle this request:\n\n" + msg
	// Transcripts written before the mention was dropped still carry it.
	legacy := "@Admiral " + msg // must be built from the new text, not doubled
	legacyWire := "Use the admiral subagent to handle this request:\n\n" + legacy
	for _, text := range []string{msg, wire, legacy, legacyWire} {
		if !claude.IsInjectedUserText(text) {
			t.Errorf("step post not excluded as injected: %q", text)
		}
	}
	if strings.Contains(msg, "—") {
		t.Errorf("em-dash in a user-facing string: %q", msg)
	}
}

// 2026-11-27: six long-running owner tasks (sign-ups, uploads) were asked and
// are days from done, and because every asked step counted as awaiting, no
// later decision could ever be asked. Only a decision holds the queue.
func askedBy(s rules.OwnerStep) rules.OwnerStep {
	s.AskedBy = rules.AskedByAdmiral
	s.OrigChatSession = "claude@abc"
	return s
}

func TestStepQueueAskedTasksNeverBlockAPendingDecision(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	var steps []rules.OwnerStep
	for i, id := range []string{"t-1", "t-2", "t-3", "t-4", "t-5", "t-6"} {
		steps = append(steps, askedBy(step("proj", id, "2026-11-2"+string(rune('0'+i%5))+"T10:00:00Z", rules.StepKindTask)))
	}
	decision := step("proj", "t-b4", "2026-11-27T09:00:00Z", rules.StepKindDecision)
	steps = append(steps, decision)
	q := BuildStepQueue(steps, now, "Admiral")
	if q.Awaiting != 0 {
		t.Errorf("asked tasks must not count as awaiting: %d", q.Awaiting)
	}
	if q.NextID != decision.ID() {
		t.Fatalf("the pending decision must be next, got %q", q.NextID)
	}
	if q.Count != 7 {
		t.Errorf("the asked tasks stay listed: %d", q.Count)
	}
	asked := 0
	for _, r := range q.Steps {
		if r.Kind == "task" && r.Status == StepAsked {
			asked++
		}
	}
	if asked != 6 {
		t.Errorf("the six asked tasks keep their status (and Done buttons): %d", asked)
	}
}

func TestStepQueueAnAskedDecisionStillBlocksAPendingTask(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	d := askedBy(step("proj", "t-d", "2026-11-25T10:00:00Z", rules.StepKindDecision))
	task := step("proj", "t-t", "2026-11-26T10:00:00Z", rules.StepKindTask)
	q := BuildStepQueue([]rules.OwnerStep{d, task}, now, "Admiral")
	if q.Awaiting != 1 || q.NextID != "" {
		t.Fatalf("an unanswered decision holds everything: awaiting %d next %q", q.Awaiting, q.NextID)
	}
}

func TestStepQueueAnAskedTaskDoesNotBlockAnotherPendingTask(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	asked := askedBy(step("proj", "t-a", "2026-11-25T10:00:00Z", rules.StepKindTask))
	pending := step("proj", "t-p", "2026-11-26T10:00:00Z", rules.StepKindTask)
	q := BuildStepQueue([]rules.OwnerStep{asked, pending}, now, "Admiral")
	if q.Awaiting != 0 || q.NextID != pending.ID() {
		t.Fatalf("with nothing awaiting the pending task may go next: awaiting %d next %q", q.Awaiting, q.NextID)
	}
}

func TestMatchOptionsReadsTheInlineFormAndLeavesParseOptionsAlone(t *testing.T) {
	note := "Found it. Options: (1) recommended: make the AppKit view the default; (2) port the pill to SwiftUI (two renderers); (3) leave it as is. What happens next: a lane does it."
	got := MatchOptions(note)
	want := []string{"make the AppKit view the default", "port the pill to SwiftUI (two renderers)", "leave it as is"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inline options: %q want %q", got, want)
	}
	if ParseOptions(note) != nil {
		t.Errorf("what is posted must not change: %q", ParseOptions(note))
	}
	if g := MatchOptions("Options:\n- A\n- B"); !reflect.DeepEqual(g, []string{"A", "B"}) {
		t.Errorf("bulleted options still win: %q", g)
	}
	if MatchOptions("No choices here.") != nil {
		t.Error("no options")
	}
}

func TestEmptyStepIsHeldBackNotAsked(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	empty := step("project3", "t-empty", "2026-11-25T10:00:00Z", rules.StepKindDecision)
	empty.Note = ""
	full := step("pathem", "t-full", "2026-11-26T10:00:00Z", rules.StepKindDecision)
	full.Note = "Which store?\nOptions:\n- Postgres\n- SQLite"
	q := BuildStepQueue([]rules.OwnerStep{empty, full}, now, "admiral")
	if q.NextID != full.ID() {
		t.Fatalf("an empty step must not hold or take the queue: next=%q", q.NextID)
	}
	for _, r := range q.Steps {
		if r.TaskID == "t-empty" && r.Incomplete == "" {
			t.Errorf("the empty step must say why it is held back: %+v", r)
		}
		if r.TaskID == "t-full" && r.Incomplete != "" {
			t.Errorf("a step with options is complete: %+v", r)
		}
	}
	if !strings.Contains(ReturnMessage(q.Steps[0]), "add options") && !strings.Contains(ReturnMessage(q.Steps[0]), "Add options") {
		t.Errorf("return message: %s", ReturnMessage(q.Steps[0]))
	}
	// A note without options is enough: the owner can read what is asked.
	note := step("project3", "t-note", "2026-11-25T10:00:00Z", rules.StepKindTask)
	note.Note = "Sign in to the console."
	if r := BuildStepQueue([]rules.OwnerStep{note}, now, "admiral").Steps[0]; r.Incomplete != "" {
		t.Errorf("a note is enough: %+v", r)
	}
}

func TestStaleStepsAreListedWithAReasonAndNeverNext(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	old := step("project3", "t-old", now.Add(-20*24*time.Hour).Format(time.RFC3339), rules.StepKindDecision)
	quiet := step("dormant", "t-quiet", now.Add(-2*24*time.Hour).Format(time.RFC3339), rules.StepKindDecision)
	unknown := step("newrepo", "t-unknown", "", rules.StepKindDecision)
	fresh := step("live", "t-fresh", now.Add(-1*time.Hour).Format(time.RFC3339), rules.StepKindDecision)
	activity := func(p string) time.Time {
		switch p {
		case "dormant":
			return now.Add(-30 * 24 * time.Hour)
		case "live":
			return now.Add(-time.Hour)
		}
		return time.Time{} // unknown never makes a step stale
	}
	q := BuildStepQueueActive([]rules.OwnerStep{old, quiet, unknown, fresh}, now, "admiral", nil, activity)
	got := map[string]string{}
	for _, r := range q.Steps {
		got[r.TaskID] = r.Stale
	}
	if !strings.Contains(got["t-old"], "older than 14 days") || !strings.Contains(got["t-quiet"], "inactive project") {
		t.Errorf("stale reasons must be visible: %v", got)
	}
	if got["t-unknown"] != "" || got["t-fresh"] != "" {
		t.Errorf("unknown activity and fresh steps are not stale: %v", got)
	}
	if q.Count != 4 {
		t.Errorf("a stale step is never dropped: %d", q.Count)
	}
	if q.NextID == old.ID() || q.NextID == quiet.ID() {
		t.Errorf("a stale step must never be next: %q", q.NextID)
	}
}

// Mission m-dba62cfd: the Admiral tab and sendToAdmiralChat address the agent
// themselves (AdmiralTab.addressed, CommanderSummon.parse(...) ?? text), so a
// step post needs no "@Admiral " mention to reach it, and must not start with
// "@": that would route it as a summon of whatever name followed.
func TestStepMessageNeedsNoMention(t *testing.T) {
	for _, handle := range []string{"Admiral", "Commander", "Pilot"} {
		r := StepRow{Project: "p", TaskID: "t-1", Title: "x", Kind: "decision"}
		msg := StepMessage(r, handle)
		if strings.HasPrefix(msg, "@") || strings.Contains(strings.SplitN(msg, "\n", 2)[0], "@") {
			t.Errorf("handle %q: step post opens with a mention: %q", handle, msg)
		}
		if !strings.HasPrefix(msg, StepMarkPrefix+"t-1] Owner step from p: x") {
			t.Errorf("handle %q: post must open with the answer-detection marker: %q", handle, msg)
		}
	}
}

// The Resolve with Admiral button posts the clicked step, so every row says
// whether it can be posted and, if not, why in plain words.
func TestStepRowsSayWhyTheyCannotBePosted(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	ok := step("p", "t-1", "2026-11-25T10:00:00Z", rules.StepKindDecision)
	ok.Note = "Options:\n- A\n- B"
	asked := step("p", "t-2", "2026-11-25T11:00:00Z", rules.StepKindDecision)
	asked.Note = "Options:\n- A\n- B"
	asked.AskedBy = rules.AskedByAdmiral
	empty := step("p", "t-3", "2026-11-25T12:00:00Z", rules.StepKindDecision)
	empty.Note = ""
	q := BuildStepQueue([]rules.OwnerStep{ok, asked, empty}, now, "Admiral")
	got := map[string]string{}
	for _, r := range q.Steps {
		got[r.TaskID] = r.Unpostable
	}
	if got["t-1"] != "" {
		t.Errorf("a complete pending step is postable, got %q", got["t-1"])
	}
	if !strings.HasPrefix(got["t-2"], "Step not postable: ") || !strings.Contains(got["t-2"], "already") {
		t.Errorf("asked step: %q", got["t-2"])
	}
	if !strings.HasPrefix(got["t-3"], "Step not postable: ") {
		t.Errorf("a step with nothing to show: %q", got["t-3"])
	}
}
