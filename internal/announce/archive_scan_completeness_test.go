package announce

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeArchiveScanFixture(t *testing.T, middle string) (string, []byte) {
	t.Helper()
	isolateArchiveSafety(t)
	if err := os.MkdirAll(ArchiveDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	path := archivePath(ArchiveStaged, time.Unix(1800000000, 0))
	first := `{"archived_at":"2027-01-15T08:00:00Z","reason":"routed","kind":"staged","record":{"id":"before"}}`
	last := `{"archived_at":"2027-01-15T08:00:01Z","reason":"routed","kind":"staged","record":{"id":"after"}}`
	body := []byte(first + "\n" + middle + "\n" + last + "\n")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, body
}

func TestArchiveOversizedLineNeverReturnsSilentCompleteSuccess(t *testing.T) {
	path, before := writeArchiveScanFixture(t, strings.Repeat("x", 4*1024*1024+1))
	entries, skipped, err := ReadArchive(ArchiveStaged)
	if err == nil {
		t.Errorf("oversized archive scan returned silent success: entries=%d skipped=%d", len(entries), skipped)
	} else if !strings.Contains(err.Error(), filepath.Base(path)) {
		t.Errorf("archive scan failure does not name its file: %v", err)
	}
	if len(entries) != 2 || skipped != 1 || !strings.Contains(string(entries[0].Record), `"id":"before"`) || !strings.Contains(string(entries[1].Record), `"id":"after"`) {
		t.Errorf("prefix evidence before refused oversized line changed: entries=%v", entries)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(after, before) {
		t.Errorf("read path changed owned archive bytes: read error=%v", readErr)
	}
}

func TestArchiveOrdinaryCorruptLineKeepsBothValidSiblingsAndReportsIt(t *testing.T) {
	path, before := writeArchiveScanFixture(t, "owned invalid JSON")
	entries, skipped, err := ReadArchive(ArchiveStaged)
	if err != nil || skipped != 1 || len(entries) != 2 {
		t.Fatalf("ordinary archive read entries=%d skipped=%d err=%v", len(entries), skipped, err)
	}
	if !strings.Contains(string(entries[0].Record), `"id":"before"`) ||
		!strings.Contains(string(entries[1].Record), `"id":"after"`) {
		t.Errorf("healthy archive siblings changed: entries=%v", entries)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(after, before) {
		t.Errorf("ordinary read changed archive bytes: read error=%v", readErr)
	}
}
