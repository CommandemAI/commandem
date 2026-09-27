package interactionevents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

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
