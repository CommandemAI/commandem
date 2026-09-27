package interactionevents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAccountSaltProcessHelper(t *testing.T) {
	if os.Getenv("COMMANDEM_ACCOUNT_SALT_HELPER") != "1" {
		return
	}
	id, err := PseudonymizeAccount("profile-a")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Fprint(os.Stdout, id)
}

func TestAccountSaltFirstUseIsCrossProcessCreateOnce(t *testing.T) {
	home := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	type child struct {
		cmd *exec.Cmd
		out strings.Builder
	}
	children := make([]child, 12)
	for i := range children {
		children[i].cmd = exec.Command(exe, "-test.run=^TestAccountSaltProcessHelper$")
		children[i].cmd.Env = append(os.Environ(), "COMMANDEM_HOME="+home, "COMMANDEM_ACCOUNT_SALT_HELPER=1")
		children[i].cmd.Stdout = &children[i].out
		children[i].cmd.Stderr = &children[i].out
		if err := children[i].cmd.Start(); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]int{}
	for i := range children {
		if err := children[i].cmd.Wait(); err != nil {
			t.Fatalf("child %d: %v: %s", i, err, children[i].out.String())
		}
		ids[children[i].out.String()]++
	}
	if len(ids) != 1 {
		t.Fatalf("first-use processes derived different account IDs: %+v", ids)
	}
	saltPath := filepath.Join(home, "interaction_event_salt")
	salt, err := os.ReadFile(saltPath)
	if err != nil || len(salt) != 32 {
		t.Fatalf("salt len=%d err=%v", len(salt), err)
	}
	info, err := os.Stat(saltPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("salt mode=%v", info.Mode().Perm())
	}
}

func TestMacOSChatEnvelopeRoundTrips(t *testing.T) {
	const line = `{"schema_version":1,"event_id":"evt-1","family":"chat","stage":"retried","reason":"quota_resume","observed_at":"2026-09-27T18:00:00.000Z","elapsed_ms":42,"attempt":2,"parent_event_id":"evt-0","run_id":"run-1","project_id":"commandem","session_id":"session-1","turn_id":"turn-1","transition_id":"generation-2","provider":"codex","account_id":"profile-a","model":"gpt-6-sol","requested_model":"gpt-6-sol","requested_effort":"high","surface":"chat","source":"restored","producer":"macos_app","output_bucket":"medium","turns":3,"preload_count":10,"replay_count":2,"kept_count":10,"redaction":"content-free"}`
	var event Event
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatal(err)
	}
	if err := event.Validate(); err != nil {
		t.Fatal(err)
	}
	if event.ID != "evt-1" || event.ParentID != "evt-0" || event.RunID != "run-1" || event.RequestedEffort != "high" || event.PreloadCount != 10 {
		t.Fatalf("macOS envelope lost fields: %+v", event)
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"event_id":"evt-1"`, `"parent_event_id":"evt-0"`, `"requested_effort":"high"`} {
		if !strings.Contains(string(encoded), field) {
			t.Fatalf("encoded envelope missing %s: %s", field, encoded)
		}
	}
}

func validEvent() Event {
	return Event{ID: "turn-1", Family: "chat", Stage: "submitted", Producer: "go-proxy", Redaction: "content-free", ObservedAt: time.Unix(10, 0).UTC()}
}

func TestJournalPrivacyDedupAndCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	j := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(10, 0) }}
	if ok, err := j.Append(validEvent(), true); err != nil || ok {
		t.Fatalf("incognito append=(%v,%v)", ok, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("incognito created journal: %v", err)
	}
	for i := 0; i < 2; i++ {
		if ok, err := j.Append(validEvent(), false); err != nil || !ok {
			t.Fatalf("append=(%v,%v)", ok, err)
		}
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("{broken\n")
	_ = f.Close()
	events, stats := Read(path)
	if len(events) != 1 || stats.Rows != 3 || stats.Unique != 1 || stats.Duplicates != 1 || stats.Invalid != 1 {
		t.Fatalf("events=%d stats=%+v", len(events), stats)
	}
	if mode := func() os.FileMode { s, _ := os.Stat(path); return s.Mode().Perm() }(); mode != 0o600 {
		t.Fatalf("mode=%o", mode)
	}
}

func TestEventSchemaHasNoContentFields(t *testing.T) {
	forbidden := map[string]bool{"text": true, "prompt": true, "response": true, "transcript": true, "audio": true, "path": true, "arguments": true, "diff": true, "body": true, "email": true, "ip": true}
	typ := reflect.TypeOf(Event{})
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Tag.Get("json")
		if p := len(name); p > 0 {
			for j, c := range name {
				if c == ',' {
					name = name[:j]
					break
				}
			}
		}
		if forbidden[name] {
			t.Fatalf("content field %q is forbidden", name)
		}
	}
}

func TestApprovalLifecycleIsContentFreeMonotonicAndIncognitoSafe(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "interaction_event_salt"), []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31}, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "approval.jsonl")
	now := time.Now()
	journal := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return now }}
	lifecycle := NewApprovalLifecycle(ApprovalContext{
		ID: "approval-1", ProjectID: "commandem", SessionID: "session-1",
		Provider: "codex", AccountID: "profile-a", ActionClass: "command",
		StartedAt: now.Add(-25 * time.Millisecond), Journal: &journal,
	})
	if err := lifecycle.Record("requested", "", "provider", "", "provider"); err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.Record("resolved", "allow", "mobile", "project", "shared_registry"); err != nil {
		t.Fatal(err)
	}
	events, stats := Read(path)
	if stats.Unique != 2 || len(events) != 2 {
		t.Fatalf("events=%+v stats=%+v", events, stats)
	}
	resolved := events[1]
	if resolved.ApprovalID != "approval-1" || resolved.Outcome != "allow" || resolved.Source != "mobile" || resolved.Scope != "project" || resolved.ActionClass != "command" || resolved.ElapsedMS < 20 {
		t.Fatalf("resolved event lost lifecycle fields: %+v", resolved)
	}
	if resolved.AccountID != "acct-e07f7458c6162389e363d9d4" || resolved.AccountIDKind != "hmac-sha256-v1" {
		t.Fatalf("account profile was not pseudonymized: %+v", resolved)
	}
	data, _ := os.ReadFile(path)
	for _, forbidden := range []string{"arguments", "diff", "reason text", "permission pattern"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("approval journal retained %q: %s", forbidden, data)
		}
	}

	privatePath := filepath.Join(t.TempDir(), "private.jsonl")
	privateJournal := Journal{Path: privatePath}
	private := NewApprovalLifecycle(ApprovalContext{ID: "private-1", Incognito: true, Journal: &privateJournal})
	if err := private.Record("requested", "", "provider", "", "provider"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(privatePath); !os.IsNotExist(err) {
		t.Fatalf("Incognito approval created a journal: %v", err)
	}
}

func TestJournalCapsAndRejectsFreeFormValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	j := Journal{Path: path, MaxLines: 2}
	for i, stage := range []string{"eligible", "submitted", "completed"} {
		e := validEvent()
		e.Stage = stage
		e.Attempt = i
		if _, err := j.Append(e, false); err != nil {
			t.Fatal(err)
		}
	}
	_, stats := Read(path)
	if stats.Rows != 2 {
		t.Fatalf("capped rows=%d, want 2", stats.Rows)
	}
	e := validEvent()
	e.Outcome = "raw secret phrase"
	if _, err := j.Append(e, false); err == nil {
		t.Fatal("free-form outcome was accepted")
	}
}

func TestBuildReportExposesMissingCoverage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	j := Journal{Path: path, MaxLines: 20}
	_, _ = j.Append(validEvent(), false)
	r := BuildReport([]string{path}, time.Unix(20, 0), "")
	if len(r.Coverage) != len(Families) || r.UniqueEvents != 1 {
		t.Fatalf("report=%+v", r)
	}
	foundMissing := false
	for _, c := range r.Coverage {
		if c.Family == "chat" && c.Status != "observed" {
			t.Fatal("chat not observed")
		}
		if c.Family == "mobile" && c.Status == "no_data" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatal("missing producer not disclosed")
	}
}

func TestBuildReportProjectsApprovalLatencyTimeoutReuseAndRepeats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	j := Journal{Path: path, MaxLines: 30}
	appendEvent := func(id, stage, outcome, source, scope string, elapsed int64) {
		e := Event{ID: id, Family: "approval", Stage: stage, Outcome: outcome,
			Source: source, Scope: scope, ActionClass: "command", ProjectID: "p",
			Provider: "codex", Producer: "go_proxy", Redaction: "content-free",
			ObservedAt: time.Now().UTC(), ApprovalID: id, ElapsedMS: elapsed}
		if _, err := j.Append(e, false); err != nil {
			t.Fatal(err)
		}
	}
	appendEvent("a1", "requested", "", "provider", "", 0)
	appendEvent("a1", "presented", "", "provider", "", 1)
	appendEvent("a1", "resolved", "allow", "mobile", "project", 20)
	appendEvent("a2", "requested", "", "provider", "", 0)
	appendEvent("a2", "expired", "timeout", "timeout", "once", 100)
	appendEvent("a3", "requested", "", "provider", "", 0)
	appendEvent("a3", "grant_reused", "allow", "policy", "project", 2)
	dropped := Event{ID: "capture-1", Family: "approval", Stage: "capture_error", Outcome: "queue_full",
		DroppedCount: 4, Provider: "other", Producer: "go_proxy", Redaction: "content-free", ObservedAt: time.Now().UTC()}
	if _, err := j.Append(dropped, false); err != nil {
		t.Fatal(err)
	}
	report := BuildReport([]string{path}, time.Now(), "approval")
	m := report.Approvals
	if m == nil || m.Requests != 3 || m.Presented != 1 || m.Decisions != 2 || m.Timeouts != 1 || m.TimeoutRate != 0.5 || m.DecisionLatencyP50MS != 20 || m.DecisionLatencyP95MS != 100 {
		t.Fatalf("approval metrics=%+v", m)
	}
	if m.ActionClassRecurrences != 2 || m.GrantReuseByScope["project"] != 1 || m.DecisionSources["mobile"] != 1 || m.DroppedEvents != 4 {
		t.Fatalf("approval grouping=%+v", m)
	}
}

func TestApprovalQueueSaturationPersistsDropCountBeforeFlushReturns(t *testing.T) {
	approvalDropped.Store(0)
	approvalWriteFail.Store(0)
	t.Cleanup(func() {
		approvalDropped.Store(0)
		approvalWriteFail.Store(0)
	})
	journal := Journal{Path: filepath.Join(t.TempDir(), "approval.jsonl"), MaxLines: 20}
	queue := make(chan approvalAppend, 1)
	event := Event{ID: "approval-queued", Family: "approval", Stage: "requested",
		ObservedAt: time.Now().UTC(), Producer: "go_proxy", Redaction: "content-free"}
	if err := enqueueApproval(queue, approvalAppend{journal: journal, event: event}); err != nil {
		t.Fatal(err)
	}
	if err := enqueueApproval(queue, approvalAppend{journal: journal, event: event}); !errors.Is(err, errApprovalQueueFull) {
		t.Fatalf("second append error=%v, want queue full", err)
	}
	go runApprovalWriter(queue)
	done := make(chan struct{})
	queue <- approvalAppend{journal: journal, flush: done}
	<-done
	close(queue)
	events, stats := Read(journal.Path)
	if stats.Unique != 2 {
		t.Fatalf("saturation evidence=%+v stats=%+v", events, stats)
	}
	var capture *Event
	for i := range events {
		if events[i].Stage == "capture_error" {
			capture = &events[i]
		}
	}
	if capture == nil || capture.Outcome != "queue_full" || capture.DroppedCount != 1 {
		t.Fatalf("capture error=%+v events=%+v", capture, events)
	}
}

func TestApprovalWriterReportsPriorWriteFailureAfterRecovery(t *testing.T) {
	approvalDropped.Store(0)
	approvalWriteFail.Store(0)
	t.Cleanup(func() {
		approvalDropped.Store(0)
		approvalWriteFail.Store(0)
	})
	root := t.TempDir()
	blockedParent := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(blockedParent, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := Journal{Path: filepath.Join(blockedParent, "events.jsonl")}
	good := Journal{Path: filepath.Join(root, "recovered.jsonl"), MaxLines: 20}
	event := Event{ID: "approval-write", Family: "approval", Stage: "requested",
		ObservedAt: time.Now().UTC(), Producer: "go_proxy", Redaction: "content-free"}
	queue := make(chan approvalAppend, 3)
	go runApprovalWriter(queue)
	queue <- approvalAppend{journal: bad, event: event}
	queue <- approvalAppend{journal: good, event: event}
	done := make(chan struct{})
	queue <- approvalAppend{journal: good, flush: done}
	<-done
	close(queue)
	events, _ := Read(good.Path)
	var recovered *Event
	for i := range events {
		if events[i].Stage == "capture_error" {
			recovered = &events[i]
		}
	}
	if recovered == nil || recovered.Outcome != "write_failed" || recovered.DroppedCount != 1 {
		t.Fatalf("write recovery evidence=%+v events=%+v", recovered, events)
	}
}
