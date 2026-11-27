package announce

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLegacyRecordBytesRoundTrip(t *testing.T) {
	legacy := []byte(`{
  "id": "1000-legacy",
  "project": "fixture",
  "message": "An untagged operator note.",
  "created_at": "1970-01-01T00:16:40Z",
  "author_pid": 12,
  "options": [
    "Continue",
    "Pause"
  ]
}`)
	var record Record
	if err := json.Unmarshal(legacy, &record); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encoded, legacy) {
		t.Fatalf("legacy record bytes changed:\n%s", encoded)
	}
}

// TestWriteListRemoveRoundTrip proves a staged record survives the store
// round-trip with its fields intact, that List returns oldest-first (delivery
// order), and that Remove unlinks exactly one.
func TestWriteListRemoveRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	older := Record{ID: "1000-aaaa", Project: "repoA", Message: "hold the pushes", CreatedAt: time.Unix(1000, 0).UTC()}
	newer := Record{ID: "2000-bbbb", Project: "repoB", Message: "ship it", Draft: true, CreatedAt: time.Unix(2000, 0).UTC()}
	if err := Write(newer); err != nil { // write out of order on purpose
		t.Fatalf("write newer: %v", err)
	}
	if err := Write(older); err != nil {
		t.Fatalf("write older: %v", err)
	}

	list, err := List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("want 2 records, got %d", len(list))
	}
	// Oldest first (delivery order).
	if list[0].ID != "1000-aaaa" || list[1].ID != "2000-bbbb" {
		t.Fatalf("not oldest-first: %q then %q", list[0].ID, list[1].ID)
	}
	if list[0].Project != "repoA" || list[0].Message != "hold the pushes" || list[0].Draft {
		t.Errorf("older record fields wrong: %+v", list[0])
	}
	if !list[1].Draft {
		t.Errorf("newer record should carry Draft=true: %+v", list[1])
	}
	if list[1].AuthorPID == 0 {
		t.Errorf("AuthorPID should default to the caller pid, got 0")
	}

	Remove("1000-aaaa")
	list, err = List()
	if err != nil {
		t.Fatalf("list after remove: %v", err)
	}
	if len(list) != 1 || list[0].ID != "2000-bbbb" {
		t.Fatalf("after remove want just 2000-bbbb, got %+v", list)
	}
}

// TestWriteRejectsEmptyProject: a record with no project can never be
// delivered, so staging one is refused.
func TestWriteRejectsEmptyProject(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Write(Record{ID: "x", Message: "hi"}); err == nil {
		t.Fatal("expected an error staging a record with no project")
	}
}

// TestListQuarantinesCorrupt: a junk file in the store is quarantined aside
// (recoverable) and skipped, never returned as a record and never left to
// re-poison the next listing.
func TestListQuarantinesCorrupt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Write(Record{ID: "good-1", Project: "repoA", Message: "ok"}); err != nil {
		t.Fatalf("write good: %v", err)
	}
	// Drop a corrupt sibling .json next to the good one.
	bad := filepath.Join(Dir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write bad: %v", err)
	}

	list, err := List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].ID != "good-1" {
		t.Fatalf("corrupt file leaked into listing: %+v", list)
	}
	// The corrupt file is gone (quarantined), and a .corrupt copy exists.
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Error("corrupt file should have been renamed aside")
	}
	entries, _ := os.ReadDir(Dir())
	var quarantined bool
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".corrupt" || filepath.Base(e.Name()) == "bad.json.corrupt" ||
			(len(e.Name()) > 8 && e.Name()[:4] == "bad.") {
			quarantined = true
		}
	}
	if !quarantined {
		t.Errorf("expected a quarantined copy of the corrupt file in %s: %v", Dir(), listNames(entries))
	}
	// A second listing is still clean (quarantine didn't re-poison).
	list2, _ := List()
	if len(list2) != 1 {
		t.Fatalf("second list not clean: %+v", list2)
	}
}

func listNames(entries []os.DirEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}
