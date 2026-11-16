package announce

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func archiveFiles(t *testing.T, kind ArchiveKind) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(ArchiveDir(), string(kind)+"-*.jsonl"))
	return m
}

func TestPrunedReceiptIsArchivedAndLiveKeepsCap(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	base := time.Unix(1_700_000_000, 0).UTC()
	for i := 0; i < maxReceipts+3; i++ {
		if err := WriteReceipt(testReceipt(fmt.Sprintf("r%04d", i), base.Add(time.Duration(i)*time.Second))); err != nil {
			t.Fatal(err)
		}
	}
	live, _ := ListReceipts(0)
	if len(live) != maxReceipts {
		t.Fatalf("live receipts = %d, want cap %d", len(live), maxReceipts)
	}
	entries, skipped, err := ReadArchive(ArchiveReceipts)
	if err != nil || skipped != 0 || len(entries) != 3 {
		t.Fatalf("archive entries=%d skipped=%d err=%v", len(entries), skipped, err)
	}
	for _, e := range entries {
		if e.Reason != ArchivePruned || e.Kind != ArchiveReceipts || e.ArchivedAt.IsZero() {
			t.Fatalf("bad entry %+v", e)
		}
	}
	if !strings.Contains(string(entries[0].Record), `"id":"r0000"`) &&
		!strings.Contains(string(entries[0].Record), `"id": "r0000"`) {
		// order within one prune pass follows newest-first; accept any of the 3 oldest
		found := false
		for _, e := range entries {
			if strings.Contains(string(e.Record), "r0000") {
				found = true
			}
		}
		if !found {
			t.Fatalf("oldest receipt missing from archive: %+v", entries)
		}
	}
	// Content is identical to the stored bytes (spot-check one field set).
	if !strings.Contains(string(entries[0].Record), `"project":"Commandem"`) {
		t.Fatalf("record not preserved: %s", entries[0].Record)
	}
}

func TestStagedRemovalArchivesWithReason(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, c := range []struct {
		id     string
		reason ArchiveReason
	}{{"n-routed", ArchiveRouted}, {"n-expired", ArchiveExpired}} {
		if err := Write(Record{ID: c.id, Project: "p", Message: "secret note text " + c.id}); err != nil {
			t.Fatal(err)
		}
		if err := RemoveArchived(c.id, c.reason); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(recordPath(c.id)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still staged", c.id)
		}
	}
	entries, _, err := ReadArchive(ArchiveStaged)
	if err != nil || len(entries) != 2 {
		t.Fatalf("entries=%d err=%v", len(entries), err)
	}
	for _, e := range entries {
		want := ArchiveRouted
		if strings.Contains(string(e.Record), "n-expired") {
			want = ArchiveExpired
		}
		if e.Reason != want || !strings.Contains(string(e.Record), "secret note text") {
			t.Fatalf("entry %+v want reason %s", e, want)
		}
	}
	// Legacy Remove archives too.
	if err := Write(Record{ID: "n-legacy", Project: "p", Message: "m"}); err != nil {
		t.Fatal(err)
	}
	Remove("n-legacy")
	entries, _, _ = ReadArchive(ArchiveStaged)
	if len(entries) != 3 {
		t.Fatalf("Remove did not archive: %d", len(entries))
	}
}

func TestArchiveFailureKeepsRecordLiveWithNamedError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// A regular file where the archive directory belongs makes every append fail.
	if err := os.MkdirAll(filepath.Dir(ArchiveDir()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ArchiveDir(), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(Record{ID: "keep", Project: "p", Message: "m"}); err != nil {
		t.Fatal(err)
	}
	err := RemoveArchived("keep", ArchiveRouted)
	var ae *ArchiveError
	if !errors.As(err, &ae) || ae.Kind != ArchiveStaged || ae.ID != "keep" {
		t.Fatalf("want named ArchiveError, got %v", err)
	}
	if _, serr := os.Stat(recordPath("keep")); serr != nil {
		t.Fatalf("record must stay staged: %v", serr)
	}
	base := time.Unix(1_700_000_000, 0).UTC()
	var last error
	for i := 0; i < maxReceipts+2; i++ {
		last = WriteReceipt(testReceipt(fmt.Sprintf("r%04d", i), base.Add(time.Duration(i)*time.Second)))
	}
	if !errors.As(last, &ae) || ae.Kind != ArchiveReceipts {
		t.Fatalf("want receipt ArchiveError, got %v", last)
	}
	live, _ := ListReceipts(0)
	if len(live) != maxReceipts+2 {
		t.Fatalf("receipts must all stay live, got %d", len(live))
	}
}

func TestArchiveModesAndCorruptLineSkipped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := Write(Record{ID: "m1", Project: "p", Message: "m"}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveArchived("m1", ArchiveRouted); err != nil {
		t.Fatal(err)
	}
	di, err := os.Stat(ArchiveDir())
	if err != nil || di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v err %v", di, err)
	}
	files := archiveFiles(t, ArchiveStaged)
	if len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	if fi, _ := os.Stat(files[0]); fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", fi.Mode().Perm())
	}
	if !strings.Contains(filepath.Base(files[0]), time.Now().UTC().Format("2006-01-02")) {
		t.Fatalf("not dated by UTC day: %s", files[0])
	}
	f, _ := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString("{not json\n")
	_ = f.Close()
	before, _ := os.ReadFile(files[0])
	entries, skipped, err := ReadArchive()
	after, _ := os.ReadFile(files[0])
	if err != nil || len(entries) != 1 || skipped != 1 || string(before) != string(after) {
		t.Fatalf("entries=%d skipped=%d err=%v unchanged=%v", len(entries), skipped, err, string(before) == string(after))
	}
}
