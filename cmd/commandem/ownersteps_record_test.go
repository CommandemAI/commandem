package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/ownerask"
)

const recordStepNote = "Pick one.\n\nOptions:\n- Ship it now\n- Wait a day\n- Drop it"

type recordRig struct {
	staged []announce.Record
	deps   ownerask.RelayDeps
	taskID string
	stepID string
}

// recordFixture adds an owner step that was never asked in the Admiral chat
// (no uuid anchor) raised from a chat lane, with a fake lane ledger and an
// announce stage that only counts.
func recordFixture(t *testing.T, kind string) *recordRig {
	t.Helper()
	alpha, _ := ownerStepFixture(t)
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	sid := writeAskTranscript(t, dir, [][3]string{{"u-0", "user", "no asking message in this chat"}})
	addOwnerStep(t, "stepalpha", alpha, "Ship the build", recordStepNote, "--from-chat", sid, "--step-kind", kind)
	var row struct {
		ID, TaskID, ChatSession, SessionID string
	}
	steps := listOwnerSteps(t, "--json")
	if len(steps.OwnerSteps) != 1 {
		t.Fatalf("fixture steps: %+v", steps)
	}
	row.ID, row.TaskID, row.ChatSession = steps.OwnerSteps[0].ID, steps.OwnerSteps[0].TaskID, steps.OwnerSteps[0].ChatSession
	rig := &recordRig{taskID: row.TaskID, stepID: row.ID}
	addr := "claude@00000000-0000-4000-8000-00000000000a"
	pid := int64(23)
	birth := "fixture start"
	proj := "stepalpha"
	agent := "claude"
	laneSession := row.ChatSession
	if id := stepSessionID(t, row.ID); id != "" {
		laneSession = id
	}
	rig.deps = ownerask.RelayDeps{
		Now:            func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC) },
		ProcessMatches: func(p int, b string) bool { return p == 23 && b == birth },
		Lanes: func() chatlanes.Snapshot {
			return chatlanes.Snapshot{Lanes: []chatlanes.Entry{{Address: &addr, SessionID: &laneSession, Project: &proj, Agent: &agent, PID: &pid, Lstart: &birth}}}
		},
		Stage:   func(r announce.Record) error { rig.staged = append(rig.staged, r); return nil },
		Routed:  func(string) bool { return false },
		Staged:  func(id string) bool { return len(rig.staged) > 0 && rig.staged[len(rig.staged)-1].ID == id },
		Unstage: func(string) {},
		NewID:   func() string { return "ann-" + time.Now().Format("150405.000000000") },
	}
	return rig
}

// stepSessionID reads the provider session id recorded for the step.
func stepSessionID(t *testing.T, id string) string {
	t.Helper()
	code, out, stderr := ownedReminderCLI(t, "owner-steps", "--json")
	if code != 0 {
		t.Fatalf("owner-steps: %d %s", code, stderr)
	}
	var p struct {
		OwnerSteps []struct {
			ID            string `json:"id"`
			ChatSessionID string `json:"chat_session_id"`
		} `json:"owner_steps"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	for _, s := range p.OwnerSteps {
		if s.ID == id {
			return s.ChatSessionID
		}
	}
	return ""
}

func TestRecordAnswerClosesDecisionAndStagesOneRelay(t *testing.T) {
	rig := recordFixture(t, "decision")
	out, err := recordOwnerStepAnswer(rig.taskID, 2, "cli", time.Now(), rig.deps)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Recorded || !out.Closed || out.Relay != "staged" {
		t.Fatalf("outcome: %+v", out)
	}
	if p := stepAnswers(t); len(p.OwnerSteps) != 0 {
		t.Fatalf("decision must leave the open list: %+v", p.OwnerSteps)
	}
	e := ownerask.ReadAnswers().Answers[rig.stepID]
	if !e.Answered || e.Rule != ownerask.AnswerRuleDecisionStrict || e.Excerpt != "Wait a day" || e.Source != "cli" || e.OptionIndex != 2 {
		t.Fatalf("sidecar entry: %+v", e)
	}
	if len(rig.staged) != 1 || !strings.Contains(rig.staged[0].Message, "Wait a day") {
		t.Fatalf("want one relay carrying the option, got %+v", rig.staged)
	}
}

func TestRecordAnswerRepeatStagesNoSecondRelay(t *testing.T) {
	rig := recordFixture(t, "decision")
	if _, err := recordOwnerStepAnswer(rig.taskID, 1, "cli", time.Now(), rig.deps); err != nil {
		t.Fatal(err)
	}
	out, err := recordOwnerStepAnswer(rig.taskID, 3, "web", time.Now(), rig.deps)
	if err != nil {
		t.Fatalf("repeat: %v", err)
	}
	if out.Recorded || len(rig.staged) != 1 {
		t.Fatalf("repeat must record nothing and stage nothing: %+v staged=%d", out, len(rig.staged))
	}
	if e := ownerask.ReadAnswers().Answers[rig.stepID]; e.Excerpt != "Ship it now" || e.Source != "cli" {
		t.Fatalf("first answer must stand: %+v", e)
	}
}

func TestRecordAnswerClosesAnUnaskedPendingStep(t *testing.T) {
	rig := recordFixture(t, "decision")
	steps := listOwnerSteps(t, "--json")
	if strings.HasPrefix(steps.OwnerSteps[0].Anchor, ownerask.AnchorPrefix) {
		t.Fatalf("fixture must have no anchor: %q", steps.OwnerSteps[0].Anchor)
	}
	if _, err := recordOwnerStepAnswer(rig.stepID, 1, "cli", time.Now(), rig.deps); err != nil {
		t.Fatal(err)
	}
	if p := stepAnswers(t); len(p.OwnerSteps) != 0 {
		t.Fatalf("an un-asked step must close: %+v", p.OwnerSteps)
	}
}

func TestRecordAnswerRefusesOutOfRangeOption(t *testing.T) {
	rig := recordFixture(t, "decision")
	for _, n := range []int{0, 4, -1} {
		_, err := recordOwnerStepAnswer(rig.taskID, n, "cli", time.Now(), rig.deps)
		if !errors.Is(err, errAnswerRange) {
			t.Fatalf("option %d: %v", n, err)
		}
	}
	if len(rig.staged) != 0 || ownerask.ReadAnswers().Answers[rig.stepID].Answered {
		t.Fatal("a refused option must write nothing")
	}
	if p := stepAnswers(t); len(p.OwnerSteps) != 1 {
		t.Fatalf("step must stay open: %+v", p)
	}
}

func TestOwnerStepsAnswerRefusedInAgentRun(t *testing.T) {
	rig := recordFixture(t, "decision")
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(env, "1")
		code, out, stderr := ownedReminderCLI(t, "owner-steps", "--answer", rig.taskID, "--option", "1", "--json")
		t.Setenv(env, "")
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("%s: code=%d stdout=%q stderr=%q", env, code, out, stderr)
		}
	}
	if ownerask.ReadAnswers().Answers[rig.stepID].Answered {
		t.Fatal("a refused answer must record nothing")
	}
}
