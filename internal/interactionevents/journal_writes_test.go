package interactionevents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// rowEvent is validEvent padded to the ~514 B/row measured in the real journal.
func rowEvent(id string, at time.Time) Event {
	e := validEvent()
	e.ID = id
	e.ObservedAt = at
	e.Reason = strings.Repeat("r", 250)
	e.FailureClass = strings.Repeat("f", 130)
	return e
}

// seedJournal writes n distinct approval rows (oldest first) directly.
func seedJournal(t *testing.T, path string, n int, base time.Time) {
	t.Helper()
	var body strings.Builder
	for i := 0; i < n; i++ {
		e := rowEvent(fmt.Sprintf("seed-%06d", i), base.Add(time.Duration(i)*time.Millisecond))
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		body.Write(b)
		body.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func journalFileInfo(t *testing.T, path string) os.FileInfo {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	// Stat the handle so Windows records this file's identity before a rename.
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// An append to a journal exactly at its row cap must not rewrite the file
// every time. WriteAtomic replaces the inode, so rewrites are counted by
// file identity changes; bytes rewritten = rewrites x file size.
func TestAppendAtCapDoesNotRewriteEveryAppend(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "interaction_go.jsonl")
	seedJournal(t, path, DefaultMaxLines, now)
	before, _ := os.Stat(path)
	j := Journal{Path: path, MaxLines: DefaultMaxLines, Now: func() time.Time { return now.Add(time.Hour) }}

	const appends = 100
	rewrites := 0
	last := journalFileInfo(t, path)
	start := time.Now()
	for i := 0; i < appends; i++ {
		e := rowEvent(fmt.Sprintf("new-%06d", i), now.Add(time.Hour))
		if _, err := j.Append(e, false); err != nil {
			t.Fatal(err)
		}
		if info := journalFileInfo(t, path); !os.SameFile(last, info) {
			rewrites++
			last = info
		}
	}
	elapsed := time.Since(start)
	after, _ := os.Stat(path)
	t.Logf("at cap: rows=%d size=%d B; %d appends: %d rewrites (~%d MB rewritten), %.2f ms/append",
		DefaultMaxLines, before.Size(), appends, rewrites, int64(rewrites)*after.Size()/1e6,
		float64(elapsed.Microseconds())/1000/appends)
	if rewrites > appends/10 {
		t.Fatalf("%d of %d appends rewrote the whole journal", rewrites, appends)
	}
}

func TestJournalRetentionBoundedWithSlack(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "j.jsonl")
	j := Journal{Path: path, MaxLines: 1000, Now: func() time.Time { return now }}
	for i := 0; i < 2500; i++ {
		e := rowEvent(fmt.Sprintf("e-%05d", i), now.Add(time.Duration(i)*time.Millisecond))
		if _, err := j.Append(e, false); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	rows := strings.Count(string(data), "\n")
	if rows < 1000 || rows > 1000+1000*15/100 {
		t.Fatalf("on-disk rows=%d, want within [1000,1150]", rows)
	}
	events, stats := ReadBounded(path, ReadOptions{Now: now.Add(time.Hour), MaxAge: DefaultRetention, MaxBytes: DefaultMaxReadBytes, MaxEvents: 1000})
	if len(events) != 1000 || events[len(events)-1].ID != "e-02499" || events[0].ID != "e-01500" {
		t.Fatalf("first=%s last=%s n=%d stats=%+v", events[0].ID, events[len(events)-1].ID, len(events), stats)
	}
}

func TestConcurrentAppendersAtCapKeepEveryRowAndBound(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "j.jsonl")
	seedJournal(t, path, 200, now)
	j := Journal{Path: path, MaxLines: 200, Now: func() time.Time { return now.Add(time.Hour) }}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				e := rowEvent(fmt.Sprintf("w%d-%03d", w, i), now.Add(time.Hour))
				if _, err := j.Append(e, false); err != nil {
					t.Error(err)
				}
			}
		}(w)
	}
	wg.Wait()
	events, stats := Read(path)
	if stats.Invalid != 0 {
		t.Fatalf("invalid rows after concurrent appends: %+v", stats)
	}
	if stats.Rows < 200 || stats.Rows > 200+200*15/100 {
		t.Fatalf("rows=%d", stats.Rows)
	}
	// The newest 200-row window must be intact: the last row written by each
	// worker that was not evicted is unique and no row was torn.
	seen := map[string]bool{}
	for _, e := range events {
		seen[e.ID] = true
	}
	if len(seen) != len(events) {
		t.Fatal("duplicate ids")
	}
}

func TestAppendToleratesTornAndCorruptLinesAtCap(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "j.jsonl")
	seedJournal(t, path, 50, now)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("{broken\n{\"event_id\":\"torn")
	_ = f.Close()
	j := Journal{Path: path, MaxLines: 20, Now: func() time.Time { return now.Add(time.Hour) }}
	// The first append lands on the torn fragment (pre-existing behavior);
	// the next must be readable and nothing may error or panic.
	for _, id := range []string{"after-torn", "after"} {
		if _, err := j.Append(rowEvent(id, now.Add(time.Hour)), false); err != nil {
			t.Fatal(err)
		}
	}
	events, _ := Read(path)
	if len(events) == 0 || events[len(events)-1].ID != "after" {
		t.Fatalf("newest row lost: %d events", len(events))
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}

// The reader must see every row the writer is allowed to retain.
func TestRowCapAndReadByteCapAgree(t *testing.T) {
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "j.jsonl")
	seedJournal(t, path, DefaultMaxLines, now)
	_, stats := ReadBounded(path, DefaultReadOptions(now.Add(time.Hour)))
	if stats.TruncatedBytes != 0 || stats.Unique != DefaultMaxLines {
		t.Fatalf("reader hid rows of a cap-sized journal: %+v", stats)
	}
}

func TestMinRowBytesIsALowerBound(t *testing.T) {
	e := validEvent()
	e.normalize(time.Unix(10, 0))
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if len(b)+1 < minRowBytes {
		t.Fatalf("a valid row marshals to %d B, below minRowBytes=%d", len(b)+1, minRowBytes)
	}
}
