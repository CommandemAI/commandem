package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func appendRaw(t *testing.T, path string, b []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("fixture append: %v %v", err, closeErr)
	}
}
func TestScanSkipsUnterminatedTail(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	b, _ := json.Marshal(event(t))
	appendRaw(t, j.segmentPath(), b)
	before := contents(t, j.segmentPath())
	business := 0
	_, st, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			business++
		}
		return true
	})
	if !errors.Is(err, ErrUnpublishedBatch) || business != 1 || st.UnpublishedBytes != int64(len(b)) {
		t.Fatalf("unterminated record exposed or acknowledged data absent: business=%d stats=%+v err=%v", business, st, err)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("Scan rewrote an unterminated tail")
	}
}
func TestScanKeepsNewerVersionRaw(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	raw := []byte(`{"v":2,"id":"future-id","type":"future.fact","new":{"keep":"bytes"}}`)
	appendFixturePublished(t, j, append(raw, '\n'))
	before := contents(t, j.segmentPath())
	var got json.RawMessage
	_, st, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.V == 2 {
			got = e.Raw
		}
		return true
	})
	if err != nil || st.Newer != 1 || !bytes.Equal(got, raw) {
		t.Fatalf("future event raw lost: %s %+v err=%v", got, st, err)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("future record rewritten")
	}
}
func TestScanUnpublishedValidJSONRequiresExplicitRepair(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	e, err := j.prepare(event(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(e)
	appendRaw(t, j.segmentPath(), raw)
	if _, err = j.Append(context.Background(), event(t)); !errors.Is(err, ErrUnpublishedBatch) {
		t.Fatalf("valid unacknowledged JSON implicitly accepted: %v", err)
	}
	business := 0
	_, st, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			business++
		}
		return true
	})
	if !errors.Is(err, ErrUnpublishedBatch) || business != 1 {
		t.Fatalf("unpublished valid JSON leaked: business=%d stats=%+v err=%v", business, st, err)
	}
	checkpoint, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	repairFixtureSuffix(t, j, checkpoint.Bytes, raw)
	addEvent(t, j)
	business = 0
	_, _, err = j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			business++
		}
		return true
	})
	if err != nil || business != 2 {
		t.Fatalf("repair/published successor: business=%d err=%v", business, err)
	}
	if r := j.Verify(); r.HasSevere() || r.Count("invalid_unexplained") != 0 {
		t.Fatalf("post-repair source not intact: %+v", r)
	}
}

func TestScanCursorIsNextUnreadByte(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	first := addEvent(t, j)
	second := addEvent(t, j)
	cursor, _, err := j.Scan(first, func(_ Ref, e Event) bool { return e.Type != OwnerSeen })
	if err != nil {
		t.Fatal(err)
	}
	if cursor != second {
		t.Fatalf("cursor=%+v want next record at %+v", cursor, second)
	}
	seen := 0
	_, _, err = j.Scan(cursor, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			seen++
		}
		return true
	})
	if err != nil || seen != 1 {
		t.Fatalf("resume reread consumed event or missed next: seen=%d err=%v", seen, err)
	}
}
func TestMissingDirIsEmptyNotError(t *testing.T) {
	j := fixture(t)
	_, st, err := j.Scan(Cursor{}, func(Ref, Event) bool { t.Fatal("missing directory produced event"); return true })
	if err != nil || st.Events != 0 || st.Segments != 0 {
		t.Fatalf("empty scan=%+v err=%v", st, err)
	}
	r := j.Verify()
	if !r.NeverWritten || r.HasSevere() {
		t.Fatalf("missing dir verify=%+v", r)
	}
	if _, err = os.Stat(j.Dir); !os.IsNotExist(err) {
		t.Error("read created journal")
	}
}
func TestScanReturnsReadableSegmentsAlongsideBadSource(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	bad := filepath.Join(j.Dir, "2001-01.jsonl")
	if err := os.Mkdir(bad, 0700); err != nil {
		t.Fatal(err)
	}
	seen := 0
	_, st, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			seen++
		}
		return true
	})
	if err == nil || seen != 1 {
		t.Fatalf("bad source hid good source or error: seen=%d stats=%+v err=%v", seen, st, err)
	}
	named := false
	for _, s := range st.Sources {
		if s.Name == "2001-01.jsonl" && !s.OK && s.Error != "" {
			named = true
		}
	}
	if !named {
		t.Fatalf("bad source unnamed: %+v", st.Sources)
	}
}
func TestScanDuplicateIdempotencyKeepsFirstAcrossCursor(t *testing.T) {
	j := fixture(t)
	e := event(t)
	enableFixture(t, j)
	first := addEvent(t, j)
	e.Idem = "same"
	r, err := j.Append(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	e.ID = ""
	if _, err = j.Append(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	seen := 0
	_, st, err := j.Scan(first, func(_ Ref, e Event) bool {
		if e.Idem == "same" {
			seen++
		}
		return true
	})
	if err != nil || seen != 1 || st.Duplicates != 1 {
		t.Fatalf("duplicate first-wins: seen=%d stats=%+v err=%v", seen, st, err)
	}
	seen = 0
	_, st, err = j.Scan(Ref{Segment: r.Segment, Offset: r.Offset + 1}, func(_ Ref, e Event) bool {
		if e.Idem == "same" {
			seen++
		}
		return true
	})
	if err != nil || seen != 0 || st.Duplicates != 1 {
		t.Fatalf("cursor re-admitted later duplicate: seen=%d stats=%+v err=%v", seen, st, err)
	}
}
