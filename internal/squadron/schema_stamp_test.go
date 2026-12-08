package squadron

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const legacyUnknownSquadron = `{
  "schema_version": 3,
  "id": "sq-0000ab12",
  "title": "Legacy board",
  "handle": "legacy-board",
  "project": "Fixture",
  "future_board": {"count": 9007199254740993},
  "members": [
    {"id": "first", "status": "working", "ready_head": "abc123", "enrolled_by": "dispatch", "prior_status": "working", "future_member": "first-only"},
    {"id": "second", "status": "working", "future_member": "second-only"}
  ],
  "queue": {"enabled": true, "future_queue": ["pending", 3]},
  "events": [
    {"seq": 1, "at": "2026-12-01T00:00:00Z", "kind": "created", "future_event": "pruned"},
    {"seq": 2, "at": "2026-12-01T00:01:00Z", "kind": "joined", "future_event": "retained"}
  ]
}`

func unknownSquadronFixture(t *testing.T) (*Store, string) {
	t.Helper()
	st := OpenAt(t.TempDir())
	path := filepath.Join(st.Dir(), "sq-0000ab12.json")
	if err := os.WriteFile(path, []byte(legacyUnknownSquadron), 0o600); err != nil {
		t.Fatal(err)
	}
	return st, path
}

func TestSchemaStampRestampsWritableRead(t *testing.T) {
	st, path := unknownSquadronFixture(t)
	if _, skipped, err := st.ListReadOnly(); err != nil || skipped != 0 {
		t.Fatalf("read-only list skipped=%d, err=%v", skipped, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, []byte(legacyUnknownSquadron)) {
		t.Fatalf("read-only list changed bytes: %s, %v", raw, err)
	}
	got, err := st.Load("sq-0000ab12")
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != CurrentSchemaVersion || !errors.Is(legacyRewrite(t, path, 4), ErrNewerSchema) {
		t.Fatalf("writable read did not fence pre-stamp writers: schema %d", got.SchemaVersion)
	}
	raw, err = os.ReadFile(path)
	if err != nil || !bytes.Contains(raw, []byte("9007199254740993")) {
		t.Fatalf("restamp changed an unknown number: %s, %v", raw, err)
	}
}

func TestSchemaStampUpdatePreservesUnknownsByMemberIdentity(t *testing.T) {
	st, path := unknownSquadronFixture(t)
	if err := st.Update("sq-0000ab12", func(s *Squadron) error {
		s.Title = "Updated board"
		s.Members[0].ReadyHead = ""
		s.Members[0], s.Members[1] = s.Members[1], s.Members[0]
		s.Events = s.Events[1:]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored struct {
		SchemaVersion int             `json:"schema_version"`
		Title         string          `json:"title"`
		FutureBoard   json.RawMessage `json:"future_board"`
		Queue         struct {
			FutureQueue []json.RawMessage `json:"future_queue"`
		}
		Events []struct {
			Seq         uint64
			FutureEvent string `json:"future_event"`
		}
		Members []struct {
			ID           string `json:"id"`
			ReadyHead    string `json:"ready_head"`
			EnrolledBy   string `json:"enrolled_by"`
			PriorStatus  string `json:"prior_status"`
			FutureMember string `json:"future_member"`
		}
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.SchemaVersion != CurrentSchemaVersion || stored.Title != "Updated board" || !bytes.Contains(stored.FutureBoard, []byte("9007199254740993")) || len(stored.Queue.FutureQueue) != 2 {
		t.Fatalf("update dropped unknown board/queue data or stamp: %s", raw)
	}
	if len(stored.Events) != 1 || stored.Events[0].Seq != 2 || stored.Events[0].FutureEvent != "retained" {
		t.Fatalf("update lost or misassigned event metadata after pruning: %s", raw)
	}
	if len(stored.Members) != 2 || stored.Members[0].ID != "second" || stored.Members[0].FutureMember != "second-only" ||
		stored.Members[1].ID != "first" || stored.Members[1].FutureMember != "first-only" || stored.Members[1].ReadyHead != "" ||
		stored.Members[1].EnrolledBy != "dispatch" || stored.Members[1].PriorStatus != "working" {
		t.Fatalf("update lost or misassigned member metadata: %s", raw)
	}
}

func TestSchemaStampAmbiguousLegacyEventsKeepBytesAndHideDetail(t *testing.T) {
	st, path := unknownSquadronFixture(t)
	const detail = "fixture-detail-not-for-logs"
	raw := []byte(`{"schema_version":3,"id":"sq-0000ab12","title":"Legacy","handle":"legacy","members":[],"events":[
		{"at":"2026-12-01T00:00:00Z","kind":"joined","detail":"` + detail + `","future_event":"a"},
		{"at":"2026-12-01T00:00:00Z","kind":"joined","detail":"` + detail + `","future_event":"b"}
	]}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	err := st.Update("sq-0000ab12", func(s *Squadron) error {
		s.Events = s.Events[1:]
		return nil
	})
	if err == nil {
		t.Fatal("ambiguous legacy identities with future data must refuse the write")
	}
	if strings.Contains(err.Error(), detail) {
		t.Fatal("ambiguous identity diagnostic disclosed private event detail")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, got) {
		t.Fatalf("ambiguous update changed record bytes, read err=%v", err)
	}
}

func TestSchemaStampPendingReportPreservesItemsByKey(t *testing.T) {
	st, path := unknownSquadronFixture(t)
	const id = "sq-0000ab12"
	raw := []byte(`{"schema_version":11,"id":"sq-0000ab12","title":"Board","handle":"board","members":[],
		"pending_report":{"note_id":"pending-note","address":"lane","project":"p","text":"receipt",
		"items":[{"key":"removed","kind":"done","text":"old","future_item":"old-only"},
		         {"key":"retained","kind":"stale","text":"current","future_item":"keep-only"}]}}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != CurrentSchemaVersion || got.PendingReport == nil || got.PendingReport.NoteID != "pending-note" {
		t.Fatalf("v11 restamp lost the pending receipt or did not advance the schema: %+v", got)
	}
	if !errors.Is(legacyRewrite(t, path, 11), ErrNewerSchema) {
		t.Fatal("v11 writer was not fenced after restamp")
	}
	if err := st.Update(id, func(s *Squadron) error {
		s.PendingReport.Items = s.PendingReport.Items[1:]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk struct {
		PendingReport struct {
			NoteID string `json:"note_id"`
			Items  []struct {
				Key        string `json:"key"`
				FutureItem string `json:"future_item"`
			} `json:"items"`
		} `json:"pending_report"`
	}
	if err := json.Unmarshal(after, &disk); err != nil {
		t.Fatal(err)
	}
	items := disk.PendingReport.Items
	if disk.PendingReport.NoteID != "pending-note" || len(items) != 1 ||
		items[0].Key != "retained" || items[0].FutureItem != "keep-only" {
		t.Fatalf("lost or moved future report item data: %s", after)
	}
}
