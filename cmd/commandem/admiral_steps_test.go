package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	origAddrOld = "claude@00000000-0000-4000-8000-0000000000a1"
	origAddrNew = "claude@00000000-0000-4000-8000-0000000000a2"
	admAddr     = "claude@00000000-0000-4000-8000-0000000000b1"
)

// writeLaneLedger writes the chat lane ledger the relay and the answer
// detector resolve addresses through.
func writeLaneLedger(t *testing.T, rows ...map[string]any) {
	t.Helper()
	p := support.Path("chat_processes.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rows)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func laneRow(addr, sid, project string) map[string]any {
	pid := os.Getpid()
	return map[string]any{"address": addr, "session_id": sid, "project": project, "agent": "claude", "state": "idle",
		"pid": pid, "lstart": agents.ProcLstart(pid)}
}

type admiralStepsWire struct {
	AdmiralSteps struct {
		Count    int    `json:"count"`
		Awaiting int    `json:"awaiting"`
		NextID   string `json:"next_id"`
		Steps    []struct {
			ID      string   `json:"id"`
			TaskID  string   `json:"task_id"`
			Project string   `json:"project"`
			Kind    string   `json:"kind"`
			Status  string   `json:"status"`
			Origin  string   `json:"origin"`
			AskedBy string   `json:"asked_by"`
			Options []string `json:"options"`
			Message string   `json:"message"`
		} `json:"steps"`
	} `json:"admiral_steps"`
}

func queueSteps(t *testing.T) admiralStepsWire {
	t.Helper()
	code, out, stderr := ownedReminderCLI(t, "admiral", "steps", "--json")
	if code != 0 {
		t.Fatalf("admiral steps: exit %d: %s", code, stderr)
	}
	var w admiralStepsWire
	if err := json.Unmarshal([]byte(out), &w); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	return w
}

func TestAdmiralStepsListsAcrossProjectsInAgeKindProjectOrder(t *testing.T) {
	alpha, beta := ownerStepFixture(t)
	addOwnerStep(t, "stepbeta", beta, "Buy the domain", "Options:\n- commandem.ai\n- commandem.app", "--step-kind", "decision")
	addOwnerStep(t, "stepalpha", alpha, "Sign in to the console", "", "--step-kind", "task")
	w := queueSteps(t)
	s := w.AdmiralSteps
	if s.Count != 2 || len(s.Steps) != 2 || s.Awaiting != 0 || s.NextID == "" {
		t.Fatalf("queue: %+v", s)
	}
	if s.Steps[0].Project != "stepbeta" || s.Steps[0].Kind != "decision" || len(s.Steps[0].Options) != 2 || s.Steps[0].Status != "pending" {
		t.Errorf("first row: %+v", s.Steps[0])
	}
	if s.NextID != s.Steps[0].ID {
		t.Errorf("next %q want %q", s.NextID, s.Steps[0].ID)
	}
	if !strings.HasPrefix(s.Steps[0].Message, "[commandem owner step "+s.Steps[0].TaskID+"]") ||
		!strings.Contains(s.Steps[0].Message, "```options\ncommandem.ai\ncommandem.app\n```") {
		t.Errorf("message: %q", s.Steps[0].Message)
	}
}

func TestAdmiralStepsEmptyIsAnEmptyList(t *testing.T) {
	ownerStepFixture(t)
	w := queueSteps(t)
	if w.AdmiralSteps.Count != 0 || w.AdmiralSteps.Steps == nil || w.AdmiralSteps.NextID != "" {
		t.Errorf("%+v", w)
	}
}

// admiralFlowFixture sets up one decision step raised by an original lane, an
// Admiral chat transcript holding the posted step, and the lane ledger.
func admiralFlowFixture(t *testing.T) (taskID, admDir, admSid string) {
	t.Helper()
	return admiralFlowFixtureKind(t, "decision")
}

func admiralFlowFixtureKind(t *testing.T, kind string) (taskID, admDir, admSid string) {
	t.Helper()
	alpha, _ := ownerStepFixture(t)
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	t.Setenv("COMMANDEM_ADMIRAL_STEP_PROJECT", "stepalpha")
	admDir = filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	// the original lane's transcript (session "orig-sess"), where the step was asked
	origSid := writeAskTranscript(t, filepath.Join(os.Getenv("HOME"), "projects", "stepbeta"), [][3]string{{"o-ask", "assistant", "Which store?"}})
	_ = origSid
	writeLaneLedger(t, laneRow(origAddrOld, "11111111-2222-3333-4444-555555555555", "stepbeta"), laneRow(admAddr, "adm-sess-0001", "stepalpha"))
	addOwnerStep(t, "stepalpha", alpha, "Pick the store", "Options:\n- Postgres\n- SQLite", "--step-kind", kind, "--from-chat", origAddrOld, "--anchor", "uuid:o-ask")
	w := queueSteps(t)
	taskID = w.AdmiralSteps.Steps[0].TaskID
	// the Admiral chat transcript: the app posted the step as a user turn
	pdir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claude.EncodePath(admDir))
	if err := os.MkdirAll(pdir, 0o700); err != nil {
		t.Fatal(err)
	}
	admSid = "adm-sess-0001"
	if err := os.WriteFile(filepath.Join(pdir, admSid+".jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	appendTranscript(t, admDir, admSid, "u-post", "user", "Use the admiral subagent to handle this request:\n\n[commandem owner step "+taskID+"] Owner step from stepalpha: Pick the store")
	appendTranscript(t, admDir, admSid, "a-echo", "assistant", "Pick the store?\n```options\nPostgres\nSQLite\n```")
	return taskID, admDir, admSid
}

func TestAdmiralAskedReanchorsAndKeepsOrigin(t *testing.T) {
	taskID, _, _ := admiralFlowFixture(t)
	code, out, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr, "--json")
	if code != 0 {
		t.Fatalf("asked: exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, `"admiral_asked"`) {
		t.Errorf("json key: %s", out)
	}
	w := queueSteps(t).AdmiralSteps
	if len(w.Steps) != 1 || w.Steps[0].Status != "asked" || w.Steps[0].AskedBy != "admiral" || w.Steps[0].Origin != origAddrOld || w.Awaiting != 1 || w.NextID != "" {
		t.Fatalf("after asked: %+v", w)
	}
	p := listOwnerSteps(t)
	if p.OwnerSteps[0].ChatSession != admAddr || p.OwnerSteps[0].Anchor != "uuid:u-post" {
		t.Errorf("step not re-anchored to the Admiral chat: %+v", p.OwnerSteps[0])
	}
	// asking twice is a no-op, and it still remembers the first chat as the origin
	if code, _, stderr = ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 0 {
		t.Fatalf("second asked: %d %s", code, stderr)
	}
	if w = queueSteps(t).AdmiralSteps; w.Steps[0].Origin != origAddrOld {
		t.Errorf("origin lost on re-ask: %+v", w.Steps[0])
	}
}

func TestAdmiralAskedLatestFindsThePostByMarker(t *testing.T) {
	taskID, _, _ := admiralFlowFixture(t)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "latest", "--chat", admAddr); code != 0 {
		t.Fatalf("asked latest: %d %s", code, stderr)
	}
	if p := listOwnerSteps(t); p.OwnerSteps[0].Anchor != "uuid:u-post" {
		t.Errorf("latest resolved to %q", p.OwnerSteps[0].Anchor)
	}
}

func TestAdmiralAskedRefusals(t *testing.T) {
	taskID, _, _ := admiralFlowFixture(t)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--chat", admAddr); code != 2 || !strings.Contains(stderr, "--anchor") {
		t.Errorf("missing anchor: %d %s", code, stderr)
	}
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", "t-nope", "--anchor", "u-post", "--chat", admAddr); code == 0 || !strings.Contains(stderr, "no open owner step") {
		t.Errorf("unknown step: %d %s", code, stderr)
	}
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "latest", "--chat", "claude@00000000-0000-4000-8000-0000000000ff"); code == 0 {
		t.Errorf("a chat that is not in the ledger must be refused: %s", stderr)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 1 || !strings.Contains(stderr, "refused") {
		t.Errorf("unattended: %d %s", code, stderr)
	}
}

// The wake line and the step post sit after the anchor but are not the owner.
func TestAdmiralStepIgnoresWakesAndPostsAfterAnchorThenClosesAndRelays(t *testing.T) {
	taskID, admDir, admSid := admiralFlowFixture(t)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 0 {
		t.Fatalf("asked: %d %s", code, stderr)
	}
	appendTranscript(t, admDir, admSid, "u-wake", "user", "Use the admiral subagent to handle this request:\n\nLookout wake #4: 1 open escalation. Propose an action for each.")
	appendTranscript(t, admDir, admSid, "u-post2", "user", "Use the admiral subagent to handle this request:\n\n[commandem owner step t-other] Owner step from stepbeta: x")
	if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
		t.Fatalf("a wake or a step post must not answer the step: %+v", p)
	}
	appendTranscript(t, admDir, admSid, "u-ans", "user", "SQLite")
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 0 || len(p.ClosedSteps) != 1 || p.ClosedSteps[0].AnswerExcerpt != "SQLite" {
		t.Fatalf("the owner's reply must close the decision: %+v", p)
	}
	// the app relaunched since the step was asked: the original lane has a new address
	writeLaneLedger(t, laneRow(origAddrNew, "11111111-2222-3333-4444-555555555555", "stepbeta"), laneRow(admAddr, admSid, "stepalpha"))
	code, out, stderr := ownedReminderCLI(t, "admiral", "relay", "--json")
	if code != 0 {
		t.Fatalf("relay: %d %s", code, stderr)
	}
	var rw struct {
		Relay struct {
			Relayed []struct {
				StepID   string `json:"step_id"`
				Status   string `json:"status"`
				Lane     string `json:"lane"`
				Attempts int    `json:"attempts"`
			} `json:"relayed"`
		} `json:"admiral_relay"`
	}
	if err := json.Unmarshal([]byte(out), &rw); err != nil || len(rw.Relay.Relayed) != 1 {
		t.Fatalf("relay json %q: %v", out, err)
	}
	r := rw.Relay.Relayed[0]
	if r.Status != "staged" || r.Lane != origAddrNew || r.Attempts != 1 {
		t.Fatalf("relay row: %+v", r)
	}
	recs, _ := announce.List()
	if len(recs) != 1 || recs[0].To != origAddrNew || !strings.Contains(recs[0].Message, "SQLite") || recs[0].Project != "stepbeta" {
		t.Fatalf("staged note: %+v", recs)
	}
	// T11 sees the answer as not delivered (the transcript timestamps are old)
	_, sOut, _ := ownedReminderCLI(t, "admiral", "status", "--json")
	if !strings.Contains(sOut, `"T11"`) {
		t.Errorf("T11 should fire while the note is staged but unconsumed: %s", sOut)
	}
	// the app consumes the note; the next relay run records the delivery
	if err := announce.RemoveArchived(recs[0].ID, announce.ArchiveRouted); err != nil {
		t.Fatal(err)
	}
	code, out, _ = ownedReminderCLI(t, "admiral", "relay", "--json")
	if code != 0 || !strings.Contains(out, `"delivered"`) {
		t.Fatalf("second relay: %d %s", code, out)
	}
	if again, _, _ := ownedReminderCLI(t, "admiral", "relay", "--json"); again != 0 {
		t.Fatal("third relay")
	}
	if recs, _ = announce.List(); len(recs) != 0 {
		t.Errorf("a delivered answer is sent only once: %+v", recs)
	}
	_, sOut, _ = ownedReminderCLI(t, "admiral", "status", "--json")
	if strings.Contains(sOut, `"T11"`) {
		t.Errorf("T11 must clear once delivered: %s", sOut)
	}
	// sync --apply must not drop an undelivered relay record before it is sent
	_ = fmt.Sprint()
}

func TestAdmiralRelayRefusesToSendToAStaleLane(t *testing.T) {
	taskID, admDir, admSid := admiralFlowFixture(t)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 0 {
		t.Fatalf("asked: %d %s", code, stderr)
	}
	appendTranscript(t, admDir, admSid, "u-ans", "user", "Postgres")
	// the original lane is gone from the ledger; its old address now belongs to another session
	writeLaneLedger(t, laneRow(origAddrOld, "99999999-0000-0000-0000-000000000000", "stepbeta"), laneRow(admAddr, admSid, "stepalpha"))
	code, out, stderr := ownedReminderCLI(t, "admiral", "relay", "--json")
	if code != 0 || !strings.Contains(out, `"failed"`) {
		t.Fatalf("relay: %d %s %s", code, out, stderr)
	}
	if recs, _ := announce.List(); len(recs) != 0 {
		t.Fatalf("nothing may be staged for a stale lane: %+v", recs)
	}
}

func TestAdmiralSyncApplyKeepsUndeliveredRelay(t *testing.T) {
	taskID, admDir, admSid := admiralFlowFixture(t)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 0 {
		t.Fatalf("asked: %d %s", code, stderr)
	}
	appendTranscript(t, admDir, admSid, "u-ans", "user", "Postgres")
	stepAnswers(t) // detection records the answer and the relay record
	if code, _, stderr := ownedReminderCLI(t, "owner-steps", "--sync", "--apply"); code != 0 {
		t.Fatalf("sync: %d %s", code, stderr)
	}
	b, _ := os.ReadFile(support.Path("owner_step_answers.json"))
	if !strings.Contains(string(b), `"relay"`) {
		t.Fatalf("sync dropped the undelivered relay record: %s", b)
	}
}

// Convicted live (t-eff5544a): the asking lane's address went stale when the app
// relaunched BEFORE the Admiral asked, so the session id was never recorded and
// the relay gave up. The session is now recorded when the step is created.
func TestAdmiralRelayReachesAskerAfterRelaunchBetweenCreateAndAsk(t *testing.T) {
	taskID, admDir, admSid := admiralFlowFixture(t)
	// relaunch: the original lane's address changes before `asked` runs
	writeLaneLedger(t, laneRow(origAddrNew, "11111111-2222-3333-4444-555555555555", "stepbeta"), laneRow(admAddr, admSid, "stepalpha"))
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 0 {
		t.Fatalf("asked: %d %s", code, stderr)
	}
	appendTranscript(t, admDir, admSid, "u-ans", "user", "SQLite")
	stepAnswers(t)
	code, out, stderr := ownedReminderCLI(t, "admiral", "relay", "--json")
	if code != 0 || !strings.Contains(out, `"staged"`) {
		t.Fatalf("relay must reach the session's new address: %d %s %s", code, out, stderr)
	}
	if recs, _ := announce.List(); len(recs) != 1 || recs[0].To != origAddrNew {
		t.Fatalf("staged: %+v", recs)
	}
}

func TestAdmiralRelayGiveUpNamesTheMissingSession(t *testing.T) {
	taskID, admDir, admSid := admiralFlowFixture(t)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 0 {
		t.Fatalf("asked: %d %s", code, stderr)
	}
	appendTranscript(t, admDir, admSid, "u-ans", "user", "Postgres")
	// the session has no live row at all
	writeLaneLedger(t, laneRow(admAddr, admSid, "stepalpha"))
	_, out, _ := ownedReminderCLI(t, "admiral", "relay", "--json")
	if !strings.Contains(out, `"failed"`) || !strings.Contains(out, "session 11111111-2222-3333-4444-555555555555 has no live lane") {
		t.Fatalf("give-up reason must name the session: %s", out)
	}
}

func seedUndeliveredRelays(t *testing.T, ids ...string) {
	t.Helper()
	err := ownerask.MutateAnswers(func(f *ownerask.AnswersFile) bool {
		for _, id := range ids {
			f.Answers[id] = ownerask.AnswerEntry{Answered: true, AnsweredAt: "2026-11-25T11:00:00Z",
				Relay: &ownerask.RelayEntry{Project: "alpha", TaskID: id[strings.LastIndex(id, ":")+1:], Title: "Step " + id,
					Lane: origAddrOld, AnsweredAt: "2026-11-25T11:00:00Z", Attempts: 6}}
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
}

func t11Refs(t *testing.T) string {
	t.Helper()
	_, out, _ := ownedReminderCLI(t, "admiral", "status", "--json")
	return out
}

func TestAdmiralRelayHandledClearsOnlyThatStepsT11(t *testing.T) {
	ownerStepFixture(t)
	seedUndeliveredRelays(t, "alpha:m-1:t-aaaa1111", "alpha:m-1:t-bbbb2222")
	if out := t11Refs(t); !strings.Contains(out, "t-aaaa1111") || !strings.Contains(out, "t-bbbb2222") {
		t.Fatalf("both undelivered steps must fire T11: %s", out)
	}
	code, out, stderr := ownedReminderCLI(t, "admiral", "relay", "--handled", "t-aaaa1111", "--note", "told the lane in chat", "--json")
	if code != 0 {
		t.Fatalf("handled: %d %s", code, stderr)
	}
	var w struct {
		H struct {
			StepID    string `json:"step_id"`
			HandledBy string `json:"handled_by"`
			HandledAt string `json:"handled_at"`
			Note      string `json:"note"`
		} `json:"admiral_relay_handled"`
	}
	if err := json.Unmarshal([]byte(out), &w); err != nil || w.H.StepID != "alpha:m-1:t-aaaa1111" || w.H.HandledBy == "" || w.H.HandledAt == "" || w.H.Note != "told the lane in chat" {
		t.Fatalf("record: %v %s", err, out)
	}
	st := t11Refs(t)
	if strings.Contains(st, "t-aaaa1111") || !strings.Contains(st, "t-bbbb2222") {
		t.Fatalf("handled must clear only its own T11: %s", st)
	}
	// a later relay run never sends a handled step
	if code, _, _ := ownedReminderCLI(t, "admiral", "relay", "--json"); code != 0 {
		t.Fatal("relay run")
	}
	if recs, _ := announce.List(); len(recs) != 0 {
		for _, r := range recs {
			if strings.Contains(r.Message, "t-aaaa1111") {
				t.Errorf("a handled step was sent: %+v", r)
			}
		}
	}
}

func TestAdmiralRelayHandledRefusals(t *testing.T) {
	ownerStepFixture(t)
	seedUndeliveredRelays(t, "alpha:m-1:t-aaaa1111")
	if code, _, stderr := ownedReminderCLI(t, "admiral", "relay", "--handled", "t-never000", "--note", "x"); code == 0 || !strings.Contains(stderr, "never answered") {
		t.Errorf("never-answered step: %d %s", code, stderr)
	}
	if code, _, stderr := ownedReminderCLI(t, "admiral", "relay", "--handled", "t-aaaa1111"); code != 2 || !strings.Contains(stderr, "--note") {
		t.Errorf("a note is required: %d %s", code, stderr)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code, _, stderr := ownedReminderCLI(t, "admiral", "relay", "--handled", "t-aaaa1111", "--note", "x"); code != 1 || !strings.Contains(stderr, "refused") {
		t.Errorf("unattended: %d %s", code, stderr)
	}
	if !strings.Contains(t11Refs(t), "t-aaaa1111") {
		t.Error("a refused call must not clear T11")
	}
}

// strandedPostFixture posts the step the way the 2026-11-27 incident did: the
// Admiral was mid-turn, so Claude Code embedded the message in a tool result
// and no user turn carries the marker. at stamps the transcript line.
func strandedPostFixture(t *testing.T, at string) (taskID string) {
	t.Helper()
	taskID, admDir, admSid := admiralFlowFixture(t)
	// the app registers @admiral for the Admiral chat's tab; the watch finds
	// the chat through that name
	adm := laneRow(admAddr, admSid, "stepalpha")
	adm["preferenceKey"] = "stepalpha\u0001admiral"
	writeLaneLedger(t, laneRow(origAddrOld, "11111111-2222-3333-4444-555555555555", "stepbeta"), adm)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "register", "--chat", admAddr); code != 0 {
		t.Fatalf("register: %d %s", code, stderr)
	}
	pdir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claude.EncodePath(admDir))
	// replace the fixture's user-turn post with the embedded one
	line, _ := json.Marshal(map[string]any{
		"type": "user", "uuid": "u-toolresult", "timestamp": at,
		"message": map[string]any{"role": "user", "content": []any{map[string]any{
			"type": "tool_result", "tool_use_id": "toolu_1",
			"content": "[commandem owner step " + taskID + "] Owner step from stepalpha: Pick the store"}}},
	})
	if err := os.WriteFile(filepath.Join(pdir, admSid+".jsonl"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	return taskID
}

// A post that only exists inside a tool result is not a user turn. It used to
// exit 1 on every retry, so the step was never recorded and the queue kept
// naming it (Project3 t-22966361, 2026-11-28). It records from the mention.
func TestAdmiralAskedRecordsAPostEmbeddedInAToolResult(t *testing.T) {
	taskID := strandedPostFixture(t, "2026-11-25T11:00:00Z")
	code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "latest", "--chat", admAddr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if w := queueSteps(t).AdmiralSteps; len(w.Steps) != 1 || w.Steps[0].Status != "asked" {
		t.Fatalf("step not recorded as asked: %+v", w)
	}
	if p := listOwnerSteps(t); p.OwnerSteps[0].Anchor != "uuid:u-toolresult" {
		t.Errorf("anchor %q", p.OwnerSteps[0].Anchor)
	}
}

func t12Fires(t *testing.T) bool {
	t.Helper()
	_, out, _ := ownedReminderCLI(t, "admiral", "status", "--json")
	return strings.Contains(out, `"trigger": "T12"`) || strings.Contains(out, `"trigger":"T12"`)
}

func TestAdmiralStrandedAskTriggerFiresPastGraceAndIsQuietInside(t *testing.T) {
	// posted long ago, never recorded: the queue is blocked behind it
	strandedPostFixture(t, "2026-11-25T11:00:00Z")
	if !t12Fires(t) {
		t.Fatal("a post older than the grace that was never recorded must raise T12")
	}
}

func TestAdmiralStrandedAskTriggerQuietInsideTheGraceWindow(t *testing.T) {
	strandedPostFixture(t, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
	if t12Fires(t) {
		t.Fatal("a fresh post is still inside the record window and must stay quiet")
	}
}

func TestAdmiralStrandedAskTriggerClearsOnceTheAskIsRecorded(t *testing.T) {
	taskID, _, _ := admiralFlowFixture(t) // a normal user-turn post
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "latest", "--chat", admAddr); code != 0 {
		t.Fatalf("asked: %d %s", code, stderr)
	}
	if t12Fires(t) {
		t.Fatal("a recorded ask is not stranded")
	}
}

// A task the Admiral asked is days from done and must not keep a later
// decision from being asked; a decision asked and unanswered still holds.
func TestAdmiralAskedTaskDoesNotBlockAPendingDecision(t *testing.T) {
	taskID, _, _ := admiralFlowFixtureKind(t, "task")
	beta := "m-0000000b" // created by the fixture
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "u-post", "--chat", admAddr); code != 0 {
		t.Fatalf("asked: %d %s", code, stderr)
	}
	addOwnerStep(t, "stepbeta", beta, "Buy the domain", "Options:\n- commandem.ai\n- commandem.app", "--step-kind", "decision")
	w := queueSteps(t).AdmiralSteps
	if w.Awaiting != 0 || w.NextID == "" || len(w.Steps) != 2 {
		t.Fatalf("an asked task must not hold the queue: %+v", w)
	}
	for _, r := range w.Steps {
		if r.TaskID == taskID && (r.Status != "asked" || r.Kind != "task") {
			t.Errorf("the task stays listed as asked: %+v", r)
		}
		if r.ID == w.NextID && r.Kind != "decision" {
			t.Errorf("the pending decision is next: %+v", r)
		}
	}
}

// A post that can never be recorded (embedded in a tool result) used to hold
// the whole owner-step queue: next_id kept naming it, the app re-posted it, and
// every other step waited (2026-11-28, Project3 t-22966361). Past the grace the
// queue now moves on and the row says why.
func TestAdmiralQueueSkipsAStrandedPostPastTheGraceWithANote(t *testing.T) {
	taskID := strandedPostFixture(t, "2026-11-25T11:00:00Z")
	w := queueSteps(t).AdmiralSteps
	if w.NextID != "" {
		t.Fatalf("a post stranded past the grace must not stay next_id: %q", w.NextID)
	}
	_, out, _ := ownedReminderCLI(t, "admiral", "steps", "--json")
	if !strings.Contains(out, `"stranded"`) || !strings.Contains(out, "never recorded as asked") {
		t.Fatalf("the skipped step must carry a visible note: %s", out)
	}
	// another step is asked instead of waiting behind it
	addOwnerStep(t, "stepalpha", "m-0000000a", "Second question", "Options:\n- A\n- B", "--step-kind", "decision")
	w = queueSteps(t).AdmiralSteps
	if w.NextID == "" || strings.Contains(w.NextID, taskID) {
		t.Fatalf("the queue must move on to the other step, got %q (stranded %s)", w.NextID, taskID)
	}
}

func TestAdmiralQueueKeepsAFreshPostNextInsideTheGrace(t *testing.T) {
	taskID := strandedPostFixture(t, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
	w := queueSteps(t).AdmiralSteps
	if !strings.Contains(w.NextID, taskID) {
		t.Fatalf("a fresh post is still inside the record window and stays next: %q", w.NextID)
	}
}

// The stale-address half: the app passes the chat's address from before a
// relaunch, which the ledger no longer lists. The registered @admiral name
// still names the chat, so the ask is recorded instead of failing forever.
func TestAdmiralAskedFallsBackToTheRegisteredNameWhenTheAddressIsStale(t *testing.T) {
	taskID, _, admSid := admiralFlowFixture(t)
	adm := laneRow(admAddr, admSid, "stepalpha")
	adm["preferenceKey"] = "stepalpha\u0001admiral"
	writeLaneLedger(t, laneRow(origAddrOld, "11111111-2222-3333-4444-555555555555", "stepbeta"), adm)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "register", "--chat", admAddr); code != 0 {
		t.Fatalf("register: %d %s", code, stderr)
	}
	stale := "claude@00000000-0000-4000-8000-0000000000ff"
	if code, _, stderr := ownedReminderCLI(t, "admiral", "asked", taskID, "--anchor", "latest", "--chat", stale); code != 0 {
		t.Fatalf("a stale address must fall back to the registered chat: %d %s", code, stderr)
	}
}

// Project3 t-22966361 had no options and no note: the owner saw a bare title.
// The queue holds it back, the raising lane gets a bounded request to add one,
// and the queue says so. Real roadmap state is never read (private HOME).
func TestAdmiralEmptyStepIsHeldBackAndReturnedToItsLaneBounded(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	t.Setenv("COMMANDEM_ADMIRAL_STEP_PROJECT", "stepalpha")
	writeLaneLedger(t, laneRow(origAddrOld, "11111111-2222-3333-4444-555555555555", "stepbeta"), laneRow(admAddr, "adm-sess-0001", "stepalpha"))
	addOwnerStep(t, "stepalpha", alpha, "Bare title", "", "--from-chat", origAddrOld)
	w := queueSteps(t).AdmiralSteps
	if len(w.Steps) != 1 || w.NextID != "" {
		t.Fatalf("an empty step must not be next: %+v", w)
	}
	if _, out, _ := ownedReminderCLI(t, "admiral", "steps", "--json"); !strings.Contains(out, `"incomplete"`) {
		t.Fatalf("the queue must say why the step is held back: %s", out)
	}
	if code, _, stderr := ownedReminderCLI(t, "admiral", "relay"); code != 0 {
		t.Fatalf("relay: %d %s", code, stderr)
	}
	recs, _ := announce.List()
	if len(recs) != 1 || recs[0].To != origAddrOld || !strings.Contains(recs[0].Message, "no options and no note") {
		t.Fatalf("the raising lane must be asked to add options or a note: %+v", recs)
	}
	// Spaced and bounded: an immediate rerun sends nothing more.
	ownedReminderCLI(t, "admiral", "relay")
	if recs, _ = announce.List(); len(recs) != 1 {
		t.Fatalf("returns are spaced apart: %d staged", len(recs))
	}
	if _, out, _ := ownedReminderCLI(t, "admiral", "steps", "--json"); !strings.Contains(out, "returned 1 of 2 times") {
		t.Errorf("the return must be visible: %s", out)
	}
}

// Convicted by the 2026-11-28 audit: the stale-activity signal read only the
// default Claude home and a directory mtime, so a project chatted in under a
// named account (and any append to an existing transcript) looked dormant.
func TestProjectLastActivityReadsNamedAccountTranscriptMTime(t *testing.T) {
	ownerStepFixture(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	cfgs, err := registry.Load()
	if err != nil || len(cfgs) == 0 {
		t.Fatalf("registry: %v", err)
	}
	var wd, name string
	for _, c := range cfgs {
		if c.Name == "stepalpha" {
			wd, name = c.WorkingDir, c.Name
		}
	}
	acct := filepath.Join(t.TempDir(), "named")
	reg := fmt.Sprintf(`{"profiles":[{"name":"work","home":%q}]}`, acct)
	if err := os.MkdirAll(support.Path("agent-accounts", "claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(support.Path("agent-accounts", "claude", "accounts.json"), []byte(reg), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(acct, "projects", claude.EncodePath(wd))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	tr := filepath.Join(dir, "s1.jsonl")
	if err := os.WriteFile(tr, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The directory is old; only the transcript append is recent.
	old := time.Now().Add(-40 * 24 * time.Hour)
	recent := time.Now().Add(-time.Hour)
	if err := os.Chtimes(tr, recent, recent); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	got := projectLastActivity()(name)
	if got.Before(recent.Add(-time.Minute)) {
		t.Fatalf("named-account transcript append must count as activity, got %v", got)
	}
}

// An empty step returned twice used to stay held with nothing visible.
func TestAdmiralEmptyStepReturnedTwiceRaisesT13(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	t.Setenv("COMMANDEM_ADMIRAL_STEP_PROJECT", "stepalpha")
	addOwnerStep(t, "stepalpha", alpha, "Bare title", "")
	w := queueSteps(t).AdmiralSteps
	if len(w.Steps) != 1 {
		t.Fatalf("steps: %+v", w)
	}
	t13 := func() bool {
		_, out, _ := ownedReminderCLI(t, "admiral", "status", "--json")
		return strings.Contains(out, `"trigger": "T13"`) || strings.Contains(out, `"trigger":"T13"`)
	}
	write := func(count int, at time.Time) {
		f := admiralReturnsFile{SchemaVersion: admiralReturnsSchema, Returns: map[string]admiralReturnEntry{
			w.Steps[0].ID: {Count: count, LastAt: at.UTC().Format(time.RFC3339)}}}
		b, _ := json.Marshal(f)
		if err := os.WriteFile(admiralReturnsPath(), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(1, time.Now().Add(-3*time.Hour))
	if t13() {
		t.Fatal("one return is still inside the bounded retries")
	}
	write(2, time.Now().Add(-3*time.Hour))
	if !t13() {
		t.Fatal("an empty step returned twice must escalate visibly")
	}
}

// An owner step whose post reached the Admiral chat but was never recorded as
// asked still gets the owner's typed answer matched and relayed to its lane.
// Before: detection read only the asking lane's chat (transcript_missing or
// never answered), so t-0c946a2d, t-4ffdc66d and t-861d6b03 were hand-relayed.
func TestAdmiralAnswerToAnUnrecordedPostIsMatchedAndRelayed(t *testing.T) {
	taskID, admDir, admSid := admiralFlowFixture(t)
	adm := laneRow(admAddr, admSid, "stepalpha")
	adm["preferenceKey"] = "stepalpha\u0001admiral"
	writeLaneLedger(t, laneRow(origAddrOld, "11111111-2222-3333-4444-555555555555", "stepbeta"), adm)
	if code, _, stderr := ownedReminderCLI(t, "admiral", "register", "--chat", admAddr); code != 0 {
		t.Fatalf("register: %d %s", code, stderr)
	}
	// no `admiral asked` here: the post was never recorded
	if p := stepAnswers(t); len(p.OwnerSteps) != 1 || len(p.ClosedSteps) != 0 {
		t.Fatalf("no reply yet, the step must stay open: %+v", p)
	}
	appendTranscript(t, admDir, admSid, "u-ans", "user", "SQLite")
	p := stepAnswers(t)
	if len(p.OwnerSteps) != 0 || len(p.ClosedSteps) != 1 || p.ClosedSteps[0].AnswerExcerpt != "SQLite" {
		t.Fatalf("a reply to an unrecorded post must close the decision: %+v", p)
	}
	code, out, stderr := ownedReminderCLI(t, "admiral", "relay", "--json")
	if code != 0 || !strings.Contains(out, `"staged"`) {
		t.Fatalf("relay: %d %s %s", code, out, stderr)
	}
	recs, _ := announce.List()
	if len(recs) != 1 || recs[0].To != origAddrOld || !strings.Contains(recs[0].Message, "SQLite") || !strings.Contains(recs[0].Message, taskID) {
		t.Fatalf("staged note: %+v", recs)
	}
}
