package runhistory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type rec struct {
	ID string `json:"id"`
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func lines(prefix string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "{\"id\":\"%s%d\"}\n", prefix, i)
	}
	return b.String()
}

func TestLiveAndArchivesNewestFirst(t *testing.T) {
	d := t.TempDir()
	live := filepath.Join(d, "receipts.jsonl")
	write(t, live, lines("live", 2))
	write(t, live+".archive-20261101T000000.000000000-1", lines("old", 3))
	write(t, live+".archive-20261112T000000.000000000-2", lines("mid", 3))
	got, rep := Receipts[rec](live, Bounds{})
	if len(got) != 8 || got[0].ID != "live1" || got[2].ID != "mid2" || got[7].ID != "old0" {
		t.Fatalf("order wrong: %+v", got)
	}
	if rep.Segments != 3 || rep.Truncated {
		t.Fatalf("report: %+v", rep)
	}
}

func TestRecordBound(t *testing.T) {
	d := t.TempDir()
	live := filepath.Join(d, "receipts.jsonl")
	write(t, live, lines("live", 2))
	write(t, live+".archive-a-1", lines("old", 50))
	got, rep := Receipts[rec](live, Bounds{MaxRecords: 5})
	if len(got) != 5 || !rep.Truncated || got[0].ID != "live1" {
		t.Fatalf("bound: %d %+v", len(got), rep)
	}
}

func TestByteBoundReadsTailOnly(t *testing.T) {
	d := t.TempDir()
	live := filepath.Join(d, "receipts.jsonl")
	write(t, live, lines("live", 1))
	write(t, live+".archive-a-1", lines("old", 1000))
	got, rep := Receipts[rec](live, Bounds{MaxRecords: -1, MaxBytes: 2000})
	if rep.BytesRead > 2000 || !rep.Truncated || len(got) < 2 || got[1].ID != "old999" {
		t.Fatalf("bytes: %d %+v first=%+v", rep.BytesRead, rep, got[:2])
	}
}

func TestCorruptArchiveSkippedUnmodified(t *testing.T) {
	d := t.TempDir()
	live := filepath.Join(d, "receipts.jsonl")
	write(t, live, lines("live", 1))
	bad := live + ".archive-a-1"
	content := "not json at all\n{broken\n"
	write(t, bad, content)
	write(t, live+".archive-b-2", lines("ok", 2)+"torn{\n")
	got, rep := Receipts[rec](live, Bounds{})
	if len(got) != 3 {
		t.Fatalf("got %d", len(got))
	}
	if !strings.Contains(rep.Note(), "archive-a-1 is corrupt, skipped and left unmodified") || rep.Skipped != 3 {
		t.Fatalf("note: %q skipped %d", rep.Note(), rep.Skipped)
	}
	after, _ := os.ReadFile(bad)
	if string(after) != content {
		t.Fatal("corrupt archive was modified")
	}
	if _, err := os.Stat(bad + ".corrupt"); err == nil {
		t.Fatal("reader must not create files")
	}
}

func TestMissingIsEmpty(t *testing.T) {
	got, rep := Receipts[rec](filepath.Join(t.TempDir(), "receipts.jsonl"), Bounds{})
	if len(got) != 0 || rep.Note() != "" {
		t.Fatalf("%v %+v", got, rep)
	}
}
