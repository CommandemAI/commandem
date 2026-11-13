package journal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func at(t *testing.T, j *Journal, date string) {
	t.Helper()
	v, err := time.Parse(time.RFC3339, date)
	if err != nil {
		t.Fatal(err)
	}
	j.now = func() time.Time { return v }
}
func addEvent(t *testing.T, j *Journal) Ref {
	t.Helper()
	r, err := j.Append(context.Background(), event(t))
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func segmentBytes(t *testing.T, j *Journal, month string) []byte {
	t.Helper()
	return contents(t, filepath.Join(j.Dir, month+".jsonl"))
}
func TestMonthRolloverSealsAndLinks(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	old := segmentBytes(t, j, "2026-10")
	at(t, j, "2026-11-01T01:00:00Z")
	ref := addEvent(t, j)
	if ref.Segment != "2026-11.jsonl" {
		t.Fatalf("new month selected %s", ref.Segment)
	}
	seal, ok, err := readSeal(j.Dir, "2026-10")
	if err != nil || !ok {
		t.Fatalf("October not sealed: exists=%v err=%v", ok, err)
	}
	if seal.Bytes != int64(len(old)) || seal.Lines != 2 {
		t.Errorf("seal size/count=%+v", seal)
	}
	if fi, err := os.Stat(filepath.Join(j.Dir, "2026-10.jsonl")); err != nil || fi.Mode().Perm() != 0400 {
		t.Errorf("sealed mode=%v err=%v", fi, err)
	}
	var h Event
	if json.Unmarshal(splitComplete(segmentBytes(t, j, "2026-11"))[0], &h) != nil {
		t.Fatal("new segment header unreadable")
	}
	var p struct {
		Prev *previousSeal `json:"prev"`
	}
	if err = json.Unmarshal(h.Payload, &p); err != nil || p.Prev == nil || p.Prev.Segment != "2026-10" || p.Prev.SHA256 != seal.SHA256 || p.Prev.Bytes != seal.Bytes {
		t.Fatalf("missing previous seal link: %s err=%v", h.Payload, err)
	}
	if r := j.Verify(); r.HasSevere() {
		t.Fatalf("healthy rollover verify=%+v", r)
	}
}
func TestCrashBetweenSealAndHeader(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	old, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	before := contents(t, j.checkpointPath())
	unlock, err := j.lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = j.sealCommittedSegment(old)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	// Exact crash state before the successor-header write: the old committed
	// pointer is unchanged and sealed; no successor bytes were acknowledged.
	if !bytes.Equal(before, contents(t, j.checkpointPath())) {
		t.Fatal("sealing advanced publication")
	}
	if _, ok, err := readSeal(j.Dir, "2026-10"); err != nil || !ok {
		t.Fatalf("seal phase missing: %v %v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(j.Dir, "2026-11.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("fixture already created successor: %v", err)
	}
	oldBytes := contents(t, filepath.Join(j.Dir, old.Segment))
	at(t, j, "2026-11-01T01:00:00Z")
	ref := addEvent(t, j)
	if ref.Segment != "2026-11.jsonl" {
		t.Fatalf("wrong resumed successor: %+v", ref)
	}
	if !bytes.Equal(oldBytes, contents(t, filepath.Join(j.Dir, old.Segment))) {
		t.Fatal("resumption rewrote old committed data")
	}
	if rows := splitComplete(segmentBytes(t, j, "2026-11")); len(rows) != 2 {
		t.Fatalf("successor requires exactly one header and one new event: %d", len(rows))
	}
	if r := j.Verify(); r.HasSevere() {
		t.Fatalf("seal/header crash not recovered: %+v", r)
	}
}

func TestSealedSegmentIsNeverAppended(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	at(t, j, "2026-11-01T01:00:00Z")
	addEvent(t, j)
	old := segmentBytes(t, j, "2026-10")
	at(t, j, "2026-10-20T00:00:00Z")
	ref := addEvent(t, j)
	if ref.Segment != "2026-11.jsonl" {
		t.Errorf("backward clock wrote %s instead of newest unsealed", ref.Segment)
	}
	if !bytes.Equal(old, segmentBytes(t, j, "2026-10")) {
		t.Error("sealed October segment changed")
	}
}
func TestClockBehindSealFailsClosed(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-11-12T01:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	// A sealed newest segment is a legitimate restored fixture. Never infer a
	// new earlier month or append to that sealed file when the clock is behind.
	seg := segmentFile{Name: "2026-11.jsonl", Month: "2026-11", Path: filepath.Join(j.Dir, "2026-11.jsonl")}
	if _, err := j.sealSegment(seg, json.RawMessage(`{"prev":null}`)); err != nil {
		t.Fatal(err)
	}
	before := segmentBytes(t, j, "2026-11")
	at(t, j, "2026-10-12T01:00:00Z")
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrClockBehindSeal) {
		t.Errorf("backward sealed clock accepted: %v", err)
	}
	if !bytes.Equal(before, segmentBytes(t, j, "2026-11")) {
		t.Error("sealed newest segment changed")
	}
	if _, err = os.Stat(filepath.Join(j.Dir, "2026-10.jsonl")); !os.IsNotExist(err) {
		t.Error("created a segment behind existing seal")
	}
}
func TestRolloverRequiresExplicitRepairBeforeSealing(t *testing.T) {
	// An unpublished suffix must be explicitly preserved and repaired before rollover.
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	path := filepath.Join(j.Dir, "2026-10.jsonl")
	prefix := contents(t, path)
	checkpoint := contents(t, j.checkpointPath())
	fragment := []byte(`{"v":1,"unacknowledged":`)
	appendRaw(t, path, fragment)
	before := contents(t, path)
	at(t, j, "2026-11-01T01:00:00Z")
	if _, err := j.Append(context.Background(), event(t)); !errors.Is(err, ErrUnpublishedBatch) {
		t.Fatalf("rollover implicitly repaired suffix: %v", err)
	}
	if !bytes.Equal(before, contents(t, path)) || !bytes.Equal(checkpoint, contents(t, j.checkpointPath())) {
		t.Fatal("refused rollover changed bytes/publication")
	}
	if _, ok, err := readSeal(j.Dir, "2026-10"); err != nil || ok {
		t.Fatalf("refused suffix acquired seal: %v %v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(j.Dir, "2026-11.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("refused suffix created successor: %v", err)
	}
	result := repairFixtureSuffix(t, j, int64(len(prefix)), fragment)
	if len(result.Actions) != 1 {
		t.Fatalf("wrong repair actions: %+v", result)
	}
	if !bytes.Equal(prefix, contents(t, path)) {
		t.Fatal("repair rewrote committed prefix")
	}
	addEvent(t, j)
	seal, ok, err := readSeal(j.Dir, "2026-10")
	digest := sha256.Sum256(prefix)
	if err != nil || !ok || seal.Bytes != int64(len(prefix)) || seal.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("old seal froze wrong prefix: %+v %v %v", seal, ok, err)
	}
	if r := j.Verify(); r.HasSevere() || r.Count("invalid_unexplained") != 0 || r.Count("unpublished_batch") != 0 {
		t.Fatalf("explicitly repaired rollover not intact: %+v", r)
	}
}

func TestExistingSealSegmentSymlinkCannotChmodTarget(t *testing.T) {
	j := fixture(t)
	at(t, j, "2026-10-31T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	at(t, j, "2026-11-01T01:00:00Z")
	addEvent(t, j)
	oldPath := filepath.Join(j.Dir, "2026-10.jsonl")
	target := filepath.Join(t.TempDir(), "owned-target")
	before := contents(t, oldPath)
	if err := os.WriteFile(target, before, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(oldPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, oldPath); err != nil {
		t.Fatal(err)
	}
	_, err := j.Append(context.Background(), event(t))
	if err == nil {
		t.Error("append accepted a symlink in place of a sealed segment")
	}
	fi, statErr := os.Stat(target)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if fi.Mode().Perm() != 0600 {
		t.Errorf("sealed recovery chmod followed symlink: target mode %v, want0600", fi.Mode().Perm())
	}
	if !bytes.Equal(before, contents(t, target)) {
		t.Error("sealed recovery changed symlink target bytes")
	}
	r := j.Verify()
	if !r.HasSevere() || r.Count("source_error") == 0 {
		t.Fatalf("symlink source was reported intact: %+v", r)
	}
	fi, statErr = os.Stat(target)
	if statErr != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("Verify changed symlink target mode: %v %v", fi, statErr)
	}
}

func TestRolloverRefusesTornInitialHeaderBeforeSealing(t *testing.T) {
	for _, shape := range []string{"one-byte", "header-without-newline"} {
		t.Run(shape, func(t *testing.T) {
			j := fixture(t)
			at(t, j, "2026-10-31T23:00:00Z")
			enableFixture(t, j)
			path := filepath.Join(j.Dir, "2026-10.jsonl")
			full := contents(t, path)
			raw := full[:len(full)-1]
			if shape == "one-byte" {
				raw = raw[:1]
			}
			checkpoint := contents(t, j.checkpointPath())
			birth := contents(t, j.birthPath())
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			at(t, j, "2026-11-01T01:00:00Z")
			if _, err := j.Append(context.Background(), event(t)); !errors.Is(err, ErrBirthIntegrity) {
				t.Fatalf("rollover admitted damaged acknowledged first header: %v", err)
			}
			if !bytes.Equal(raw, contents(t, path)) || !bytes.Equal(checkpoint, contents(t, j.checkpointPath())) || !bytes.Equal(birth, contents(t, j.birthPath())) {
				t.Fatal("rollover changed damaged history or its original publication")
			}
			if _, ok, err := readSeal(j.Dir, "2026-10"); err != nil || ok {
				t.Fatalf("torn old header acquired seal: %v %v", ok, err)
			}
			if _, err := os.Stat(filepath.Join(j.Dir, "2026-11.jsonl")); !os.IsNotExist(err) {
				t.Fatalf("refusal created successor: %v", err)
			}
		})
	}
}

func TestEmptyOldMonthRequiresExplicitOrphanQuarantine(t *testing.T) {
	// Unknown placeholders are not an initialization intent; refuse them
	// rather than inventing acknowledged history.
	j := fixture(t)
	at(t, j, "2026-09-30T23:00:00Z")
	enableFixture(t, j)
	addEvent(t, j)
	before := segmentBytes(t, j, "2026-09")
	checkpoint := contents(t, j.checkpointPath())
	empty := filepath.Join(j.Dir, "2026-10.jsonl")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	at(t, j, "2026-11-01T01:00:00Z")
	if _, err := j.Append(context.Background(), event(t)); !errors.Is(err, ErrOrphanSegment) {
		t.Fatalf("unknown empty month was manufactured into history: %v", err)
	}
	if len(contents(t, empty)) != 0 || !bytes.Equal(before, segmentBytes(t, j, "2026-09")) || !bytes.Equal(checkpoint, contents(t, j.checkpointPath())) {
		t.Fatal("orphan refusal rewrote existing bytes/publication")
	}
	for _, month := range []string{"2026-09", "2026-10"} {
		if _, ok, err := readSeal(j.Dir, month); err != nil || ok {
			t.Fatalf("orphan refusal acquired %s seal: %v %v", month, ok, err)
		}
	}
	if _, err := os.Stat(filepath.Join(j.Dir, "2026-11.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("orphan refusal created successor: %v", err)
	}
	// Separate explicit treatment must preserve the unknown empty file before
	// removing it. The healthy append then skips October instead of inventing it.
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	result, err := j.Repair(context.Background(), false)
	if err != nil || !result.Changed || len(result.Actions) != 1 || !result.Actions[0].Applied {
		t.Fatalf("explicit orphan quarantine: %+v %v", result, err)
	}
	a := result.Actions[0]
	digest := sha256.Sum256(nil)
	artifact := filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".quarantine", a.Artifact)
	if a.Start != 0 || a.End != 0 || a.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("empty orphan receipt wrong: %+v", a)
	}
	if fi, err := os.Stat(artifact); err != nil || fi.Size() != 0 || fi.Mode().Perm() != 0600 {
		t.Fatalf("empty orphan not privately preserved: %v %v", fi, err)
	}
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Fatalf("quarantined orphan remains active: %v", err)
	}
	if ref := addEvent(t, j); ref.Segment != "2026-11.jsonl" {
		t.Fatalf("wrong healthy successor: %+v", ref)
	}
	if _, ok, err := readSeal(j.Dir, "2026-10"); err != nil || ok {
		t.Fatalf("repair invented an October seal: %v %v", ok, err)
	}
	if r := j.Verify(); r.HasSevere() {
		t.Fatalf("explicit orphan repair then rollover: %+v", r)
	}
}

func TestUncommittedEmptyMonthCannotAcquireSealOrWrites(t *testing.T) {
	// Old automatic-header manufacturing is intentionally forbidden. Retain both
	// short-write arms as a strict zero-write/zero-sync opposite.
	for _, short := range []bool{false, true} {
		t.Run(fmt.Sprintf("short=%v", short), func(t *testing.T) {
			j := fixture(t)
			at(t, j, "2026-09-30T23:00:00Z")
			enableFixture(t, j)
			addEvent(t, j)
			path := filepath.Join(j.Dir, "2026-10.jsonl")
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			checkpoint := contents(t, j.checkpointPath())
			before := segmentBytes(t, j, "2026-09")
			ops := j.fs()
			open := ops.openFile
			writes, syncs := 0, 0
			ops.openFile = func(p string, flags int, mode os.FileMode) (appendFile, error) {
				f, err := open(p, flags, mode)
				if err != nil {
					return nil, err
				}
				return &countingFile{appendFile: f, writes: &writes, syncs: &syncs, short: short}, nil
			}
			j.ops = &ops
			unlock, err := j.lock(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			_, err = j.sealSegment(segmentFile{Name: "2026-10.jsonl", Month: "2026-10", Path: path}, json.RawMessage(`{"prev":null}`))
			unlock()
			if err == nil {
				t.Fatal("unknown empty segment was sealed")
			}
			if writes != 0 || syncs != 0 {
				t.Fatalf("uncommitted header writes=%d syncs=%d, want zero", writes, syncs)
			}
			if len(contents(t, path)) != 0 || !bytes.Equal(before, segmentBytes(t, j, "2026-09")) || !bytes.Equal(checkpoint, contents(t, j.checkpointPath())) {
				t.Fatal("refused manufacturing changed source/publication")
			}
			if _, ok, err := readSeal(j.Dir, "2026-10"); err != nil || ok {
				t.Fatalf("refused manufacturing acquired seal: %v %v", ok, err)
			}
		})
	}
}
