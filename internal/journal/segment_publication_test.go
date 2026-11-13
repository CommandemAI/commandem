package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func integratedFixture(t *testing.T, when time.Time) *Journal {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	j := &Journal{Dir: filepath.Join(root, "journal"), now: func() time.Time { return when }, AdmitSubject: func(ctx context.Context, s Subject) (SubjectPrivacy, error) {
		if err := ctx.Err(); err != nil {
			return SubjectPrivacyUnknown, err
		}
		if s.Project != "Harbor Desk" {
			return SubjectPrivacyUnknown, nil
		}
		return SubjectPersistent, nil
	}}
	if _, err := j.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
	return j
}
func TestCommittedSegmentFutureOrphanCannotCaptureAppend(t *testing.T) {
	j := integratedFixture(t, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	before, err := os.ReadFile(j.checkpointPath())
	if err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(j.Dir, "2099-01.jsonl")
	if err = os.WriteFile(orphan, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = j.Append(context.Background(), event(t)); !errors.Is(err, ErrOrphanSegment) {
		t.Fatalf("future orphan not refused: %v", err)
	}
	after, _ := os.ReadFile(j.checkpointPath())
	if !bytes.Equal(before, after) {
		t.Fatal("future file advanced checkpoint")
	}
	if fi, err := os.Stat(orphan); err != nil || fi.Size() != 0 {
		t.Fatalf("future orphan was written: %v %v", fi, err)
	}
}
func TestCommittedSegmentRolloverPublishesNewHeaderAndPreservesOld(t *testing.T) {
	first := time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC)
	j := integratedFixture(t, first)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	old, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	j.now = func() time.Time { return first.Add(2 * time.Hour) }
	if _, err = j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	current, err := j.readCheckpoint()
	if err != nil || current.Segment != "2026-11.jsonl" {
		t.Fatalf("rollover checkpoint %+v %v", current, err)
	}
	seal, present, err := readSeal(j.Dir, "2026-10")
	if err != nil || !present || seal.Bytes != old.Bytes || seal.SHA256 != old.SHA256 || int64(seal.Lines) != old.Lines {
		t.Fatalf("wrong old seal %+v %v %v", seal, present, err)
	}
	if r := j.Verify(); r.HasSevere() {
		t.Fatalf("healthy committed rollover not intact: %+v", r)
	}
}
func TestCommittedSegmentHeaderOnlyRolloverCrashResumes(t *testing.T) {
	first := time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC)
	j := integratedFixture(t, first)
	old, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := j.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seal, err := j.sealCommittedSegment(old)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	j.now = func() time.Time { return first.Add(2 * time.Hour) }
	payload, _ := json.Marshal(struct {
		Prev *previousSeal `json:"prev"`
	}{&previousSeal{Segment: seal.Segment, SHA256: seal.SHA256, Bytes: seal.Bytes}})
	h, err := j.prepare(Event{Type: SegmentOpened, Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(h)
	path := filepath.Join(j.Dir, "2026-11.jsonl")
	if err = os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	// Simulated precise durable state: old sealed; new complete linked header;
	// checkpoint still points at old prefix; no business records were ACKed here.
	if _, err = j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	c, err := j.readCheckpoint()
	if err != nil || c.Segment != "2026-11.jsonl" {
		t.Fatalf("successor not published: %+v %v", c, err)
	}
	if r := j.Verify(); r.HasSevere() {
		t.Fatalf("recovered rollover not intact: %+v", r)
	}
}
