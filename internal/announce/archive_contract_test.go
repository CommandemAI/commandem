package announce

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

// The app (Swift) writes named, receipts and trace archive lines. These pin
// the shared vocabulary and one golden line so the two writers cannot drift
// from this reader (menubar/Tests AnnounceArchiveTests asserts the same).
func TestArchiveVocabularyMatchesSharedContract(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]json.RawMessage
	if err := json.Unmarshal(body, &fixture); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]string{
		"announce_archive_kinds":   {string(ArchiveStaged), string(ArchiveNamed), string(ArchiveReceipts), string(ArchiveTrace)},
		"announce_archive_reasons": {string(ArchiveRouted), string(ArchiveExpired), string(ArchivePruned), string(ArchiveRotated)},
	}
	for key, actual := range cases {
		var want []string
		if err := json.Unmarshal(fixture[key], &want); err != nil {
			t.Fatalf("%s missing: %v", key, err)
		}
		sort.Strings(actual)
		sort.Strings(want)
		if !reflect.DeepEqual(actual, want) {
			t.Fatalf("%s drift: got=%v want=%v", key, actual, want)
		}
	}
}

func TestSwiftGoldenArchiveLineDecodesWithGoEnvelope(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "contract", "announce-archive-golden.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	ad := ArchiveDir()
	if err := os.MkdirAll(ad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ad, "receipts-2026-11-01.jsonl"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	entries, skipped, err := ReadArchive()
	if err != nil || skipped != 0 || len(entries) != 1 {
		t.Fatalf("entries=%d skipped=%d err=%v", len(entries), skipped, err)
	}
	e := entries[0]
	if e.Kind != ArchiveReceipts || e.Reason != ArchivePruned ||
		!e.ArchivedAt.Equal(time.Date(2026, 11, 1, 0, 0, 0, 500_000_000, time.UTC)) {
		t.Fatalf("envelope mismatch: %+v", e)
	}
	var rec struct {
		ID      string `json:"id"`
		Project string `json:"project"`
	}
	if err := json.Unmarshal(e.Record, &rec); err != nil || rec.ID != "golden-1" || rec.Project != "Fixture" {
		t.Fatalf("record mismatch: %+v err=%v", rec, err)
	}
}
