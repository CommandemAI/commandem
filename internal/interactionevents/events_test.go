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
	// A child overriding the broad root must not inherit this distinct narrow
	// root. Its existing first-use assertions must still observe home below.
	parentSupport := t.TempDir()
	parentSalt := []byte(strings.Repeat("p", 32))
	parentSaltPath := filepath.Join(parentSupport, "interaction_event_salt")
	if err := os.WriteFile(parentSaltPath, parentSalt, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", parentSupport)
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
		children[i].cmd.Env = append(os.Environ(), "COMMANDEM_HOME="+home, "COMMANDEM_SUPPORT_DIR="+home, "COMMANDEM_ACCOUNT_SALT_HELPER=1")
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
	if got, err := os.ReadFile(parentSaltPath); err != nil || string(got) != string(parentSalt) {
		t.Fatalf("parent narrow-root salt changed: %v", err)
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
	return Event{SchemaVersion: SchemaVersion, ID: "turn-1", Family: "chat", Stage: "submitted", Producer: "go-proxy", Redaction: "content-free", ObservedAt: time.Unix(10, 0).UTC()}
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
	j := Journal{Path: path, MaxLines: 2, Now: func() time.Time { return time.Unix(10, 0) }}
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
	j := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return time.Unix(10, 0) }}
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

func TestJournalPrunesExpiredRowsOnAppend(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "events.jsonl")
	old := validEvent()
	old.ID = "old"
	old.ObservedAt = now.Add(-31 * 24 * time.Hour)
	b, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	recent := validEvent()
	recent.ID = "recent"
	recent.ObservedAt = now
	j := Journal{Path: path, MaxLines: 20, MaxAge: 30 * 24 * time.Hour, Now: func() time.Time { return now }}
	if ok, err := j.Append(recent, false); err != nil || !ok {
		t.Fatalf("append=(%v,%v)", ok, err)
	}
	events, stats := Read(path)
	if stats.Unique != 1 || len(events) != 1 || events[0].ID != "recent" {
		t.Fatalf("retained events=%+v stats=%+v", events, stats)
	}
}

func TestLoadReportsRetentionCorruptionAndCrossProducerDuplicates(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	recent := validEvent()
	recent.ID = "shared"
	recent.ObservedAt = now
	old := recent
	old.ID = "old"
	old.ObservedAt = now.Add(-31 * 24 * time.Hour)
	write := func(path string, rows ...any) {
		var body strings.Builder
		for _, row := range rows {
			switch value := row.(type) {
			case Event:
				b, _ := json.Marshal(value)
				body.Write(b)
			case string:
				body.WriteString(value)
			}
			body.WriteByte('\n')
		}
		if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := filepath.Join(dir, "a.jsonl")
	b := filepath.Join(dir, "b.jsonl")
	write(a, recent, old, "{broken")
	write(b, recent)
	corpus := Load([]string{a, b}, DefaultReadOptions(now))
	if len(corpus.Events) != 1 || corpus.Events[0].ID != "shared" || corpus.Expired != 1 || corpus.Invalid != 1 || corpus.Duplicates != 1 {
		t.Fatalf("corpus=%+v", corpus)
	}
}

func TestReadBoundedVolumeSoakKeepsNewestRows(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "volume.jsonl")
	var body strings.Builder
	for i := 0; i < DefaultMaxLines+1000; i++ {
		event := validEvent()
		event.ID = fmt.Sprintf("event-%05d", i)
		event.ObservedAt = now.Add(time.Duration(i) * time.Millisecond)
		b, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		body.Write(b)
		body.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	events, stats := ReadBounded(path, ReadOptions{Now: now.Add(time.Hour), MaxAge: DefaultRetention, MaxBytes: DefaultMaxReadBytes, MaxEvents: DefaultMaxLines})
	if len(events) != DefaultMaxLines || stats.TruncatedRows != 1000 || events[0].ID != "event-01000" || events[len(events)-1].ID != "event-20999" {
		t.Fatalf("events=%d first=%q last=%q stats=%+v", len(events), events[0].ID, events[len(events)-1].ID, stats)
	}
}

func TestDiagnosticBundlePseudonymizesIdentityAndDropsContentCanaries(t *testing.T) {
	now := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "events.jsonl")
	secretCanary := strings.Join([]string{"sk", "ant", "abcdefghijklmnopqrstuvwxyz"}, "-")
	row := fmt.Sprintf(`{"schema_version":1,"event_id":"local-event","family":"chat","stage":"submitted","reason":%q,"observed_at":%q,"project_id":"private-project","session_id":"private-session","account_id":"private-profile","producer":"macos_app","redaction":"content-free","prompt":"CONTENT_CANARY"}`, secretCanary, now.Format(time.RFC3339Nano))
	body := row + "\n" + row + "\n{broken-CONTENT_CANARY\n"
	old := validEvent()
	old.ID = "old-event"
	old.ObservedAt = now.Add(-31 * 24 * time.Hour)
	oldJSON, _ := json.Marshal(old)
	body += string(oldJSON) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	bundle, err := BuildDiagnosticBundle([]string{path}, now, "chat", 10)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, forbidden := range []string{"CONTENT_CANARY", "private-project", "private-session", "private-profile", "local-event", secretCanary} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("diagnostic export leaked %q: %s", forbidden, text)
		}
	}
	if len(bundle.Events) != 1 || !strings.HasPrefix(bundle.Events[0].ID, "xid-") || bundle.Events[0].Reason != "redacted" || bundle.Events[0].AccountIDKind != "hmac-sha256-export-v1" {
		t.Fatalf("redacted event=%+v", bundle.Events)
	}
	wantLimits := map[string]int64{"retention": 1, "corruption": 1, "duplicates": 1}
	for _, limit := range bundle.Limits {
		if want, ok := wantLimits[limit.Code]; ok {
			if limit.Count != want {
				t.Fatalf("limit %s=%d want %d", limit.Code, limit.Count, want)
			}
			delete(wantLimits, limit.Code)
		}
	}
	if len(wantLimits) != 0 {
		t.Fatalf("missing limits: %+v", wantLimits)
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

func TestEventNoteIDIsOptionalAndContentFree(t *testing.T) {
	event := validEvent()
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "note_id") {
		t.Fatalf("empty note id must be omitted: %s", raw)
	}
	event.NoteID = "1796608526-39b7e2f41ed0"
	if err := event.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(event)
	if err != nil || !strings.Contains(string(raw), `"note_id":"1796608526-39b7e2f41ed0"`) {
		t.Fatalf("note id must round-trip: %s %v", raw, err)
	}
	event.NoteID = "not a token"
	if err := event.Validate(); err == nil {
		t.Fatal("a note id with spaces must be rejected")
	}
}
