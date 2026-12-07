package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

type stepAnswerRow struct {
	ID            string `json:"id"`
	TaskID        string `json:"task_id"`
	StepKind      string `json:"step_kind"`
	AnsweredAt    string `json:"answered_at"`
	AnswerExcerpt string `json:"answer_excerpt"`
	ClosedBy      string `json:"closed_by"`
}

type stepAnswerPayload struct {
	OwnerSteps  []stepAnswerRow `json:"owner_steps"`
	ClosedSteps []stepAnswerRow `json:"closed_steps"`
}

func stepAnswers(t *testing.T) stepAnswerPayload {
	t.Helper()
	code, out, stderr := ownedReminderCLI(t, "owner-steps", "--json")
	if code != 0 {
		t.Fatalf("owner-steps: exit %d: %s", code, stderr)
	}
	var p stepAnswerPayload
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	return p
}

func appendTranscript(t *testing.T, dir, sid, uuid, role, text string) {
	t.Helper()
	pdir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claude.EncodePath(dir))
	line, _ := json.Marshal(map[string]any{
		"type": role, "uuid": uuid, "timestamp": "2026-11-25T11:00:00Z",
		"message": map[string]any{"role": role, "content": text},
	})
	f, err := os.OpenFile(filepath.Join(pdir, sid+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\n", line)
}

func answerFixture(t *testing.T, kind string, recs [][3]string) (sid, dir string) {
	t.Helper()
	return answerFixtureNote(t, kind, "", recs)
}

func answerFixtureNote(t *testing.T, kind, note string, recs [][3]string) (sid, dir string) {
	t.Helper()
	alpha, _ := ownerStepFixture(t)
	dir = filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	sid = writeAskTranscript(t, dir, recs)
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	addOwnerStep(t, "stepalpha", alpha, "Approve the plan", note, "--from-chat", sid, "--anchor", "uuid:a-ask", "--step-kind", kind)
	return sid, dir
}

func TestOwnerStepDecisionClosesOnAnswerAfterAnchor(t *testing.T) {
	answerFixtureNote(t, "decision", "Options:\n- Yes, approve it\n- Not now", [][3]string{
		{"u-0", "user", "early chatter before the ask"},
		{"a-ask", "assistant", "Approve the plan?"},
		{"u-1", "user", "Yes, approve it. Authorization: Bearer abcdefghijklmnopqrstuvwxyz0123456789ABCD"},
	})
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 0 || len(p.ClosedSteps) != 1 {
		t.Fatalf("want decision closed: open=%+v closed=%+v", p.OwnerSteps, p.ClosedSteps)
	}
	c := p.ClosedSteps[0]
	if c.ClosedBy != "answer" || c.StepKind != "decision" || c.AnsweredAt == "" || !strings.Contains(c.AnswerExcerpt, "Yes, approve it") {
		t.Errorf("closed row: %+v", c)
	}
	if strings.Contains(c.AnswerExcerpt, "abcdefghijklmnopqrstuvwxyz") {
		t.Errorf("bearer token not masked: %q", c.AnswerExcerpt)
	}
}

func TestOwnerStepDecisionIgnoresReplyBeforeAnchorThenClosesOnLaterReply(t *testing.T) {
	sid, dir := answerFixtureNote(t, "decision", "Options:\n- Go ahead\n- Wait", [][3]string{
		{"u-0", "user", "a reply that predates the ask"},
		{"a-ask", "assistant", "Approve the plan?"},
	})
	if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
		t.Fatalf("a reply before the anchor must not close: %+v", p)
	}
	// Unchanged transcript: the second read is a stat-only skip and stays open.
	if p := stepAnswers(t); len(p.OwnerSteps) != 1 {
		t.Fatalf("second read: %+v", p)
	}
	appendTranscript(t, dir, sid, "u-1", "user", "go ahead")
	if p := stepAnswers(t); len(p.OwnerSteps) != 0 || len(p.ClosedSteps) != 1 {
		t.Fatalf("a reply after the anchor must close: %+v", p)
	}
}

func TestOwnerStepTaskAnsweredStaysOpen(t *testing.T) {
	answerFixture(t, "task", [][3]string{
		{"a-ask", "assistant", "Sign in to App Store Connect and tell me when done"},
		{"u-1", "user", "signed in, done"},
	})
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
		t.Fatalf("a task step must stay open: %+v", p)
	}
	s := p.OwnerSteps[0]
	if s.StepKind != "task" || s.AnsweredAt == "" || s.AnswerExcerpt != "signed in, done" || s.ClosedBy != "" {
		t.Errorf("task row: %+v", s)
	}
}

// Owner report 2026-11-27: five task steps read "Answered, confirm done?"
// because the owner's later, unrelated messages in the chat counted as replies.
func TestOwnerStepTaskIsNotAnsweredByAnUnrelatedReply(t *testing.T) {
	answerFixture(t, "task", [][3]string{
		{"a-ask", "assistant", "Upload the Android bundle to Play internal testing"},
		{"u-1", "user", "Which form does the Play Console want for the data safety section?"},
		{"a-2", "assistant", "It wants the data safety form."},
		{"u-2", "user", "ok, and the content rating?"},
	})
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || p.OwnerSteps[0].AnsweredAt != "" {
		t.Fatalf("an unrelated reply must not mark a task step answered: %+v", p.OwnerSteps)
	}
}

func TestOwnerStepTaskIsAnsweredByADonePhraseAfterUnrelatedChatter(t *testing.T) {
	sid, dir := answerFixture(t, "task", [][3]string{
		{"a-ask", "assistant", "Upload the Android bundle"},
		{"u-1", "user", "what is the content rating form?"},
	})
	if p := stepAnswers(t); p.OwnerSteps[0].AnsweredAt != "" {
		t.Fatalf("unrelated chatter: %+v", p.OwnerSteps[0])
	}
	appendTranscript(t, dir, sid, "u-2", "user", "uploaded it, done")
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || p.OwnerSteps[0].AnsweredAt == "" || p.OwnerSteps[0].AnswerExcerpt != "uploaded it, done" {
		t.Fatalf("a done phrase answers: %+v", p.OwnerSteps)
	}
}

func TestOwnerStepTaskIsAnsweredByOneOfItsOptions(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	sid := writeAskTranscript(t, dir, [][3]string{
		{"a-ask", "assistant", "Back up the keystore"},
		{"u-1", "user", "backed up to the vault"},
	})
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	addOwnerStep(t, "stepalpha", alpha, "Back up the keystore", "Options:\n- Backed up to the vault\n- Not now",
		"--from-chat", sid, "--anchor", "uuid:a-ask", "--step-kind", "task")
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || p.OwnerSteps[0].AnsweredAt == "" {
		t.Fatalf("an option answers a task step: %+v", p.OwnerSteps)
	}
}

// A false answer recorded under the old rule (no rule stamp) is checked again
// on the next read and withdrawn, with the reason and time on the record; a
// relay that already reached its lane stays as history.
func TestOwnerStepFalseTaskAnswerFromTheOldRuleIsRevoked(t *testing.T) {
	answerFixture(t, "task", [][3]string{
		{"a-ask", "assistant", "Upload the Android bundle"},
		{"u-1", "user", "what is the content rating form?"},
	})
	first := stepAnswers(t) // learns the step id; the new rule leaves it unanswered
	id := first.OwnerSteps[0].ID
	if err := ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
		f.Answers[id] = ownerask.AnswerEntry{Answered: true, AnsweredAt: "2026-11-25T10:00:01Z", Anchor: "uuid:a-ask",
			Excerpt: "what is the content rating form?",
			Relay:   &ownerask.RelayEntry{TaskID: first.OwnerSteps[0].TaskID, DeliveredAt: "2026-11-25T10:05:00Z", Lane: "claude@x"}}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || p.OwnerSteps[0].AnsweredAt != "" {
		t.Fatalf("the stale answer must be withdrawn: %+v", p.OwnerSteps)
	}
	e := ownerask.ReadAnswers().Answers[id]
	if e.Answered || e.Revoked == "" || e.RevokedAt == "" || e.Rule != ownerask.AnswerRuleDecisionStrict {
		t.Errorf("revocation must be recorded: %+v", e)
	}
	if e.Relay == nil || e.Relay.DeliveredAt == "" {
		t.Errorf("a delivered relay stays as history: %+v", e.Relay)
	}
}

func TestOwnerStepStaleTaskAnswerThatIsADonePhraseSurvivesTheRecheck(t *testing.T) {
	answerFixture(t, "task", [][3]string{
		{"a-ask", "assistant", "Upload the Android bundle"},
		{"u-1", "user", "done, uploaded"},
	})
	id := stepAnswers(t).OwnerSteps[0].ID
	if err := ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
		f.Answers[id] = ownerask.AnswerEntry{Answered: true, AnsweredAt: "2026-11-25T10:00:01Z", Anchor: "uuid:a-ask", Excerpt: "done, uploaded",
			Relay: &ownerask.RelayEntry{TaskID: "t-x", DeliveredAt: "2026-11-25T10:05:00Z", Lane: "claude@x"}}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || p.OwnerSteps[0].AnsweredAt == "" {
		t.Fatalf("a valid answer survives: %+v", p.OwnerSteps)
	}
	if e := ownerask.ReadAnswers().Answers[id]; e.Revoked != "" || e.Rule != ownerask.AnswerRuleDecisionStrict {
		t.Errorf("restamped under the new rule, not revoked: %+v", e)
	} else if e.Relay == nil || e.Relay.DeliveredAt != "2026-11-25T10:05:00Z" {
		t.Errorf("the relay record must survive the recheck so the answer is not sent twice: %+v", e.Relay)
	}
}

// A decision whose note lists no options has nothing to choose, so no reply
// auto-closes it. A decision that lists options still closes when the reply
// picks one.
func TestOwnerStepDecisionWithoutOptionsDoesNotAutoClose(t *testing.T) {
	t.Run("no options", func(t *testing.T) {
		sid, dir := answerFixture(t, "decision", [][3]string{
			{"a-ask", "assistant", "Approve the plan?"},
			{"u-1", "user", "let me think about the rollout order first"},
		})
		if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 || p.OwnerSteps[0].AnsweredAt != "" {
			t.Fatalf("an unrelated reply must not close a decision with no options: %+v", p)
		}
		appendTranscript(t, dir, sid, "u-2", "user", "yes")
		if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
			t.Fatalf("a bare yes must not close a decision with no options: %+v", p)
		}
		appendTranscript(t, dir, sid, "u-3", "user", "done")
		if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
			t.Fatalf("a done phrase must not close a decision with no options: %+v", p)
		}
		id := stepAnswers(t).OwnerSteps[0].TaskID
		appendTranscript(t, dir, sid, "u-4", "user", "for "+id+" ship the smaller one")
		if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
			t.Fatalf("naming the step must not close a decision with no options: %+v", p)
		}
	})
	t.Run("chosen option", func(t *testing.T) {
		sid, dir := answerFixtureNote(t, "decision", "Options:\n- Ship the smaller one\n- Wait", [][3]string{
			{"a-ask", "assistant", "Approve the plan?"},
			{"u-1", "user", "let me think about the rollout order first"},
		})
		if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
			t.Fatalf("unrelated text must not close a decision that lists options: %+v", p)
		}
		appendTranscript(t, dir, sid, "u-2", "user", "ship the smaller one")
		if p := stepAnswers(t); len(p.OwnerSteps) != 0 || len(p.ClosedSteps) != 1 {
			t.Fatalf("a chosen option must close the decision: %+v", p)
		}
	})
}

// Admiral 2026-11-27: a decision with options closes only on a reply that
// picks one or names the step.
func decisionWithOptions(t *testing.T, recs [][3]string) (sid, dir string) {
	t.Helper()
	alpha, _ := ownerStepFixture(t)
	dir = filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	sid = writeAskTranscript(t, dir, recs)
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	addOwnerStep(t, "stepalpha", alpha, "Pill: AppKit or SwiftUI?",
		"Options:\n- AppKit pill\n- SwiftUI pill\n- Drop the brand when cramped, full name on hover",
		"--from-chat", sid, "--anchor", "uuid:a-ask", "--step-kind", "decision")
	return sid, dir
}

func TestOwnerStepDecisionWithOptionsIsNotClosedByUnrelatedText(t *testing.T) {
	sid, dir := decisionWithOptions(t, [][3]string{
		{"a-ask", "assistant", "AppKit or SwiftUI for the pill?"},
		{"u-1", "user", "make the panel a little wider on the right"},
	})
	if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
		t.Fatalf("unrelated text must not close a decision with options: %+v", p)
	}
	appendTranscript(t, dir, sid, "u-2", "user", "go with the SwiftUI pill")
	if p := stepAnswers(t); len(p.OwnerSteps) != 0 || len(p.ClosedSteps) != 1 {
		t.Fatalf("an option-matching reply closes it: %+v", p)
	}
}

func TestOwnerStepDecisionIsClosedByAReplyNamingTheStep(t *testing.T) {
	sid, dir := decisionWithOptions(t, [][3]string{{"a-ask", "assistant", "AppKit or SwiftUI for the pill?"}})
	id := stepAnswers(t).OwnerSteps[0].TaskID
	appendTranscript(t, dir, sid, "u-1", "user", id+": whichever is faster to ship")
	if p := stepAnswers(t); len(p.ClosedSteps) != 1 {
		t.Fatalf("a reply that names the step answers it: %+v", p)
	}
}

// Old-rule decision entries (no stamp) are checked again: the false close is
// revoked, the genuine answer survives.
func TestOwnerStepOldRuleDecisionAnswerRevokesWhenUnrelatedAndSurvivesWhenReal(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		survives    bool
	}{
		{"unrelated", "make the panel a little wider on the right", false},
		{"real answer typed as the start of the option", "Drop the brand when cramped", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decisionWithOptions(t, [][3]string{
				{"a-ask", "assistant", "AppKit or SwiftUI for the pill?"},
				{"u-1", "user", tc.reply},
			})
			first := stepAnswers(t)
			var id string
			if len(first.OwnerSteps) == 1 {
				id = first.OwnerSteps[0].ID
			} else {
				id = first.ClosedSteps[0].ID
			}
			if err := ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
				f.Answers[id] = ownerask.AnswerEntry{Answered: true, AnsweredAt: "2026-11-25T10:00:01Z", Anchor: "uuid:a-ask",
					Rule:  ownerask.AnswerRuleTaskStrict, // recorded before decisions were strict
					Relay: &ownerask.RelayEntry{TaskID: "t-x", DeliveredAt: "2026-11-25T10:05:00Z", Lane: "claude@x"}}
				return true
			}); err != nil {
				t.Fatal(err)
			}
			p := stepAnswers(t)
			e := ownerask.ReadAnswers().Answers[id]
			if tc.survives {
				if len(p.ClosedSteps) != 1 || !e.Answered || e.Revoked != "" || e.Rule != ownerask.AnswerRuleDecisionStrict {
					t.Fatalf("the real answer survives the recheck: closed=%d entry=%+v", len(p.ClosedSteps), e)
				}
				return
			}
			if len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 || e.Answered || e.Revoked == "" || e.RevokedAt == "" {
				t.Fatalf("the false close is revoked and the step re-opens: open=%d closed=%d entry=%+v", len(p.OwnerSteps), len(p.ClosedSteps), e)
			}
			if e.Relay == nil || e.Relay.DeliveredAt == "" {
				t.Errorf("a delivered relay stays as history: %+v", e.Relay)
			}
		})
	}
}

func TestOwnerStepMissingKindReadsAsTask(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	addOwnerStep(t, "stepalpha", alpha, "Old step", "")
	if p := stepAnswers(t); len(p.OwnerSteps) != 1 || p.OwnerSteps[0].StepKind != "task" {
		t.Fatalf("%+v", p)
	}
}

func TestOwnerStepAnswerKeepsNoTextOutsideStandardPrivacy(t *testing.T) {
	sid, dir := answerFixture(t, "task", [][3]string{{"a-ask", "assistant", "Sign in?"}})
	t.Setenv("COMMANDEM_PRIVACY_MODE", "incognito")
	appendTranscript(t, dir, sid, "u-1", "user", "done, private reply text")
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || p.OwnerSteps[0].AnsweredAt == "" || p.OwnerSteps[0].AnswerExcerpt != "" {
		t.Fatalf("incognito must record the fact but no text: %+v", p.OwnerSteps)
	}
	b, _ := os.ReadFile(ownerask.AnswersPath())
	if strings.Contains(string(b), "private reply text") {
		t.Errorf("sidecar holds the reply text: %s", b)
	}
}

func TestOwnerStepAnswersSidecarCorruptIsQuarantined(t *testing.T) {
	answerFixture(t, "decision", [][3]string{{"a-ask", "assistant", "Approve?"}})
	p := ownerask.AnswersPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := stepAnswers(t); len(got.OwnerSteps) != 1 {
		t.Fatalf("corrupt sidecar must read as empty: %+v", got)
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Errorf("corrupt bytes not preserved: %v %q", err, b)
	}
}

func TestOwnerStepAnswersSidecarNewerSchemaIsNotRewritten(t *testing.T) {
	sid, dir := answerFixture(t, "task", [][3]string{{"a-ask", "assistant", "Sign in?"}})
	p := ownerask.AnswersPath()
	os.MkdirAll(filepath.Dir(p), 0o700)
	future := `{"schema_version": 99, "answers": {}, "future": 1}`
	os.WriteFile(p, []byte(future), 0o600)
	appendTranscript(t, dir, sid, "u-1", "user", "done")
	stepAnswers(t)
	if b, _ := os.ReadFile(p); string(b) != future {
		t.Errorf("newer-schema sidecar was rewritten: %s", b)
	}
}

func roadmapTask(t *testing.T) registry.MissionTask {
	t.Helper()
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	cfg, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Missions[0].Tasks[0]
}

func TestOwnerStepsSyncDryRunThenApply(t *testing.T) {
	answerFixtureNote(t, "decision", "Options:\n- Approved\n- Not now", [][3]string{
		{"a-ask", "assistant", "Approve the plan?"},
		{"u-1", "user", "approved"},
	})
	stepAnswers(t) // detection writes the sidecar only
	if tk := roadmapTask(t); tk.TaskState() != registry.TaskStateAsk || tk.AnsweredAt != "" {
		t.Fatalf("detection must not touch the roadmap: %+v", tk)
	}
	code, out, stderr := ownedReminderCLI(t, "owner-steps", "--sync", "--json")
	if code != 0 || !strings.Contains(out, `"applied": false`) && !strings.Contains(out, `"applied":false`) || !strings.Contains(out, "close_decision") {
		t.Fatalf("dry run: %d %s %s", code, out, stderr)
	}
	if tk := roadmapTask(t); tk.TaskState() != registry.TaskStateAsk {
		t.Fatalf("dry run wrote the roadmap: %+v", tk)
	}
	if code, _, stderr := ownedReminderCLI(t, "owner-steps", "--sync", "--apply"); code != 0 {
		t.Fatalf("apply: %d %s", code, stderr)
	}
	tk := roadmapTask(t)
	if tk.TaskState() != registry.TaskStateDone || tk.ClosedBy != "answer" || tk.AnsweredAt == "" || tk.AnswerExcerpt != "approved" {
		t.Errorf("applied task: %+v", tk)
	}
}

func TestOwnerStepsSyncTaskRecordsAnswerOnly(t *testing.T) {
	answerFixture(t, "task", [][3]string{
		{"a-ask", "assistant", "Sign in?"},
		{"u-1", "user", "done"},
	})
	stepAnswers(t)
	if code, _, stderr := ownedReminderCLI(t, "owner-steps", "--sync", "--apply"); code != 0 {
		t.Fatalf("apply: %d %s", code, stderr)
	}
	tk := roadmapTask(t)
	if tk.TaskState() != registry.TaskStateAsk || tk.AnsweredAt == "" || tk.ClosedBy != "" {
		t.Errorf("a task step must stay open with answered fields: %+v", tk)
	}
}

func TestOwnerStepsSyncApplySucceedsWhilePushHoldsSlot(t *testing.T) {
	answerFixtureNote(t, "decision", "Options:\n- Yes\n- No", [][3]string{
		{"a-ask", "assistant", "Approve?"},
		{"u-1", "user", "yes"},
	})
	stepAnswers(t)
	t.Setenv("COMMANDEM_BUILD_SLOTS", "1")
	held, err := buildslot.Acquire(context.Background(), 1, "push-main", "git push", nil)
	if err != nil {
		t.Fatal(err)
	}
	code, _, stderr := ownedReminderCLI(t, "owner-steps", "--sync", "--apply")
	held.Release()
	// The pre-push suite runs in an exported clone, so a held push slot no
	// longer blocks a live-checkout roadmap write.
	if code != 0 {
		t.Fatalf("apply must succeed while a push holds the slot: %d %q", code, stderr)
	}
	if tk := roadmapTask(t); tk.TaskState() == registry.TaskStateAsk {
		t.Errorf("apply did not write the roadmap: %+v", tk)
	}
}

func TestOwnerStepsSyncApplyRefusedInUnattendedRun(t *testing.T) {
	answerFixture(t, "decision", [][3]string{{"a-ask", "assistant", "Approve?"}, {"u-1", "user", "yes"}})
	stepAnswers(t)
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, _, _ := ownedReminderCLI(t, "owner-steps", "--sync", "--apply"); code == 0 {
		t.Fatal("unattended --sync --apply must be refused")
	}
}

func TestRoadmapStepKindValidation(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	if code, _, _ := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha, "--add-task", "x", "--task-state", "ask", "--step-kind", "bogus"); code != 2 {
		t.Errorf("bogus kind: exit %d, want 2", code)
	}
	if code, _, _ := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha, "--add-task", "x", "--step-kind", "decision"); code != 2 {
		t.Errorf("kind without ask state: exit %d, want 2", code)
	}
}

func appendRawTranscript(t *testing.T, dir, sid string, rec map[string]any) {
	t.Helper()
	pdir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claude.EncodePath(dir))
	line, _ := json.Marshal(rec)
	f, err := os.OpenFile(filepath.Join(pdir, sid+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\n", line)
}

// Real shapes seen in a Claude transcript: a lane note arrives as an ordinary
// user line (promptSource "sdk", same as typed) led by the automatic marker; a
// task notification is promptSource "system"; an image companion is isMeta.
func TestOwnerStepIgnoresInjectedTurnsAndClosesOnOwnerTurn(t *testing.T) {
	sid, dir := answerFixtureNote(t, "decision", "Options:\n- Yes, go ahead\n- Not now", [][3]string{{"a-ask", "assistant", "Approve the plan?"}})
	user := func(uuid, text string, extra map[string]any) {
		rec := map[string]any{"type": "user", "uuid": uuid, "timestamp": "2026-11-25T11:00:00Z",
			"promptSource": "sdk", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": text}}}}
		for k, v := range extra {
			rec[k] = v
		}
		appendRawTranscript(t, dir, sid, rec)
	}
	user("n-1", "⟳ commandem automatic v1: operator_note\n\n[operator from @commandem-side] Slice G is committed.", nil)
	user("n-2", "[operator from @side] flattened note without the lead", nil)
	user("n-3", "<task-notification>done</task-notification> background job finished", map[string]any{"promptSource": "system"})
	user("n-4", "[Image: original 1004x2024]", map[string]any{"isMeta": true})
	user("n-5", "This session is being continued from a previous conversation that ran out of context.", nil)
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
		t.Fatalf("injected turns must not close the step: open=%+v closed=%+v", p.OwnerSteps, p.ClosedSteps)
	}
	user("u-real", "yes, go ahead", nil)
	p = stepAnswers(t)
	if len(p.ClosedSteps) != 1 || p.ClosedSteps[0].AnswerExcerpt != "yes, go ahead" {
		t.Fatalf("the owner's own turn must close: %+v", p)
	}
}

func TestOwnerStepReplyAnswersOnlyNewestOpenStepInChat(t *testing.T) {
	sid, dir := answerFixtureNote(t, "decision", "Options:\n- Yes ship\n- Hold", [][3]string{{"a-ask", "assistant", "Approve the plan?"}})
	appendTranscript(t, dir, sid, "a-ask2", "assistant", "Ship it too?")
	addOwnerStep(t, "stepalpha", "m-0000000a", "Ship it", "Options:\n- Yes ship\n- Hold", "--from-chat", sid, "--anchor", "uuid:a-ask2", "--step-kind", "decision")
	appendTranscript(t, dir, sid, "u-1", "user", "yes ship")
	p := stepAnswers(t)
	if len(p.ClosedSteps) != 1 || len(p.OwnerSteps) != 1 {
		t.Fatalf("one reply must close only the newest step: open=%+v closed=%+v", p.OwnerSteps, p.ClosedSteps)
	}
	earlier := p.OwnerSteps[0]
	// Naming the earlier step explicitly answers it.
	appendTranscript(t, dir, sid, "u-2", "user", "and for "+earlier.TaskID+" also yes")
	p = stepAnswers(t)
	if len(p.OwnerSteps) != 0 || len(p.ClosedSteps) != 2 {
		t.Fatalf("an explicit task id must answer the earlier step: open=%+v closed=%+v", p.OwnerSteps, p.ClosedSteps)
	}
}

func TestOwnerStepUnreadableAnchorSurfacesReason(t *testing.T) {
	answerFixture(t, "decision", [][3]string{
		{"u-0", "user", "chatter"},
		{"other", "assistant", "not the anchor"},
		{"u-1", "user", "yes"},
	})
	code, out, stderr := ownedReminderCLI(t, "owner-steps", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var p struct {
		OwnerSteps []struct {
			AnswerStatus string `json:"answer_status"`
			AnswerNote   string `json:"answer_note"`
		} `json:"owner_steps"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil || len(p.OwnerSteps) != 1 {
		t.Fatalf("payload %q: %v", out, err)
	}
	if s := p.OwnerSteps[0]; s.AnswerStatus != "unreadable" || s.AnswerNote != "anchor_not_found" {
		t.Errorf("want unreadable/anchor_not_found, got %+v", s)
	}
	// An unchanged file must keep the verdict (stat-only skip).
	_, out, _ = ownedReminderCLI(t, "owner-steps", "--json")
	if !strings.Contains(out, `"answer_note": "anchor_not_found"`) && !strings.Contains(out, `"answer_note":"anchor_not_found"`) {
		t.Errorf("second read lost the reason: %s", out)
	}
}

func TestOwnerStepWritesSucceedWhilePushHoldsSlot(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	addOwnerStep(t, "stepalpha", alpha, "Sign in", "")
	t.Setenv("COMMANDEM_BUILD_SLOTS", "1")
	held, err := buildslot.Acquire(context.Background(), 1, "push-main", "git push", nil)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	defer func() {
		if !released {
			held.Release()
		}
	}()
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 1 {
		t.Fatalf("want one step: %+v", p)
	}
	id := p.OwnerSteps[0].TaskID
	if code, _, stderr := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha, "--add-task", "more"); code != 0 {
		t.Fatalf("--add-task must succeed during a push: %d %q", code, stderr)
	}
	if code, _, stderr := ownedReminderCLI(t, "owner-steps", "--done", id); code != 0 {
		t.Fatalf("--done must succeed during a push: %d %q", code, stderr)
	}
	// The retired override stays accepted as a no-op.
	t.Setenv("COMMANDEM_ALLOW_DURING_PUSH", "1")
	if code, _, stderr := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha, "--add-task", "again"); code != 0 {
		t.Fatalf("the no-op override must not break: %d %s", code, stderr)
	}
	held.Release()
	released = true
}
