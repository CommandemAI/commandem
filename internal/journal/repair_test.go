package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func repairFixture(t *testing.T) *Journal {
	t.Helper()
	j := fixture(t)
	j.AdmitSubject = ownedSubjectAdmission
	j.RefusalSink = func(Refusal) {}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	j.now = func() time.Time { return time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC) }
	if _, err := j.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	return j
}
func repairSeedUnpublished(t *testing.T, j *Journal) (CommitCheckpoint, []byte, []string) {
	t.Helper()
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	var suffix []byte
	var ids []string
	for i := 0; i < 2; i++ {
		e, err := j.prepare(event(t))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(e)
		suffix = append(suffix, append(raw, '\n')...)
		ids = append(ids, e.ID)
	}
	suffix = append(suffix, []byte(`{"v":1,"id":"unpublished-partial`)...)
	f, err := os.OpenFile(filepath.Join(j.Dir, c.Segment), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(suffix); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return c, suffix, ids
}
func repairBusiness(t *testing.T, j *Journal, wantUnpublished bool) []Event {
	t.Helper()
	var events []Event
	_, stats, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			events = append(events, e)
		}
		return true
	})
	if wantUnpublished {
		if !errors.Is(err, ErrUnpublishedBatch) || stats.UnpublishedBytes <= 0 {
			t.Fatalf("unpublished source must be named while committed data remains readable: stats=%+v err=%v", stats, err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	return events
}

type repairSnapshotItem struct {
	Data     string
	Mode     fs.FileMode
	Size     int64
	Modified int64
}

func repairSnapshot(t *testing.T, root string) map[string]repairSnapshotItem {
	t.Helper()
	out := map[string]repairSnapshotItem{}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := e.Info()
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = repairSnapshotItem{string(raw), fi.Mode(), fi.Size(), fi.ModTime().UnixNano()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestRepairUnpublishedWholeBatchStaysInvisibleUntilExplicitRepair(t *testing.T) {
	j := repairFixture(t)
	c, suffix, ids := repairSeedUnpublished(t, j)
	prefixBefore := append([]byte(nil), contents(t, filepath.Join(j.Dir, c.Segment))[:c.Bytes]...)
	before := repairBusiness(t, j, true)
	if len(before) != 1 {
		t.Fatalf("unpublished complete lines became events: %d", len(before))
	}
	if _, err := j.Append(context.Background(), event(t)); !errors.Is(err, ErrUnpublishedBatch) {
		t.Fatalf("append did not refuse unpublished batch: %v", err)
	}
	result, err := j.Repair(context.Background(), false)
	if err != nil || !result.Changed || len(result.Actions) != 1 || !result.Actions[0].Applied {
		t.Fatalf("explicit repair failed: %+v err=%v", result, err)
	}
	if !bytes.Equal(contents(t, filepath.Join(j.Dir, c.Segment)), prefixBefore) {
		t.Fatal("repair did not retain exact committed range")
	}
	if got := int64(len(contents(t, filepath.Join(j.Dir, c.Segment)))); got != c.Bytes {
		t.Fatalf("remaining source size=%d want=%d", got, c.Bytes)
	}
	qdir := filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".quarantine")
	preserved := contents(t, filepath.Join(qdir, result.Actions[0].Artifact))
	if !bytes.Equal(preserved, suffix) {
		t.Fatal("quarantine did not preserve ENTIRE unpublished suffix")
	}
	for _, name := range []string{result.Actions[0].Artifact, result.Actions[0].Manifest, result.Actions[0].Manifest + ".result.json"} {
		fi, err := os.Lstat(filepath.Join(qdir, name))
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 {
			t.Fatalf("artifact unsafe: %s %v", name, err)
		}
	}
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	after := repairBusiness(t, j, false)
	if len(after) != 2 {
		t.Fatalf("post-repair events=%d want2", len(after))
	}
	for _, e := range after {
		for _, id := range ids {
			if e.ID == id {
				t.Fatal("unacknowledged complete event was later published")
			}
		}
	}
}

type repairFailWrite struct{ appendFile }

func (f *repairFailWrite) Write([]byte) (int, error) {
	return 0, errors.New("synthetic preservation failure")
}
func TestRepairCopyFailureLeavesEverySourceByteUnchanged(t *testing.T) {
	j := repairFixture(t)
	c, _, _ := repairSeedUnpublished(t, j)
	path := filepath.Join(j.Dir, c.Segment)
	before := append([]byte(nil), contents(t, path)...)
	ops := j.fs()
	open := ops.openFile
	delivered := 0
	ops.openFile = func(path string, flags int, mode os.FileMode) (appendFile, error) {
		f, err := open(path, flags, mode)
		if err == nil && strings.HasPrefix(filepath.Base(path), ".repair-") {
			delivered++
			return &repairFailWrite{f}, nil
		}
		return f, err
	}
	j.ops = &ops
	if _, err := j.Repair(context.Background(), false); err == nil {
		t.Fatal("copy failure was ignored")
	}
	if delivered == 0 {
		t.Fatal("copy failure seam not delivered")
	}
	if !bytes.Equal(before, contents(t, path)) {
		t.Fatal("preservation failure changed source bytes")
	}
}
func TestRepairPreviewIsReadOnlyAndRepeatIsNoOp(t *testing.T) {
	j := repairFixture(t)
	_, _, _ = repairSeedUnpublished(t, j)
	root := filepath.Dir(j.Dir)
	before := repairSnapshot(t, root)
	result, err := j.Repair(context.Background(), true)
	if err != nil || result.Changed || len(result.Actions) != 1 {
		t.Fatalf("preview result=%+v err=%v", result, err)
	}
	if !reflect.DeepEqual(before, repairSnapshot(t, root)) {
		t.Fatal("preview changed source/artifact bytes or metadata")
	}
	if _, err := j.Repair(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	once := repairSnapshot(t, root)
	again, err := j.Repair(context.Background(), false)
	if err != nil || again.Changed || len(again.Actions) != 0 || !reflect.DeepEqual(once, repairSnapshot(t, root)) {
		t.Fatalf("repeat was not no-op: %+v err=%v", again, err)
	}
}
func TestRepairFutureOrphanIsPreservedBeforeRemovalAndNeverChosenForAppend(t *testing.T) {
	j := repairFixture(t)
	name := "2099-01.jsonl"
	future := filepath.Join(j.Dir, name)
	if err := os.WriteFile(future, []byte("synthetic unreferenced future bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(j.Dir, "2099-01.seal.json"), []byte(`{"unreferenced":"synthetic seal"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Append(context.Background(), event(t)); !errors.Is(err, ErrOrphanSegment) {
		t.Fatalf("future orphan captured writes: %v", err)
	}
	result, err := j.Repair(context.Background(), false)
	if err != nil || len(result.Actions) != 2 {
		t.Fatalf("orphan repair result=%+v err=%v", result, err)
	}
	if _, err := os.Lstat(future); !os.IsNotExist(err) {
		t.Fatal("future source was not explicitly quarantined")
	}
	for _, a := range result.Actions {
		if a.Source == name {
			q := filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".quarantine", a.Artifact)
			if string(contents(t, q)) != "synthetic unreferenced future bytes" {
				t.Fatal("future orphan lost bytes")
			}
		}
	}
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
}
func TestRepairNeverQuarantinesCommittedFutureSegment(t *testing.T) {
	j := fixture(t)
	j.AdmitSubject = ownedSubjectAdmission
	j.RefusalSink = func(Refusal) {}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	j.now = func() time.Time { return time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC) }
	if _, err := j.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
	j.now = func() time.Time { return time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC) }
	before := repairSnapshot(t, filepath.Dir(j.Dir))
	_, err := j.Repair(context.Background(), false)
	if !errors.Is(err, ErrRepairUnsafe) || !reflect.DeepEqual(before, repairSnapshot(t, filepath.Dir(j.Dir))) {
		t.Fatal("committed future segment was mutated or blessed")
	}
}
func TestRepairCorruptCommittedPrefixIsRefusedWithoutRehashBlessing(t *testing.T) {
	j := repairFixture(t)
	c, _, _ := repairSeedUnpublished(t, j)
	path := filepath.Join(j.Dir, c.Segment)
	raw := contents(t, path)
	at := bytes.Index(raw, []byte("reviewed"))
	if at < 0 {
		t.Fatal("corruption witness missing")
	}
	raw[at] = 'R'
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	before := repairSnapshot(t, filepath.Dir(j.Dir))
	_, err := j.Repair(context.Background(), false)
	if !errors.Is(err, ErrRepairUnsafe) || !reflect.DeepEqual(before, repairSnapshot(t, filepath.Dir(j.Dir))) {
		t.Fatalf("corrupt committed prefix was changed/blessed: %v", err)
	}
}
func TestRepairPrivateAndCancelledRefuseBeforeFilesystem(t *testing.T) {
	for _, name := range []string{"private", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			j := repairFixture(t)
			before := repairSnapshot(t, filepath.Dir(j.Dir))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if name == "private" {
				t.Setenv("COMMANDEM_CHAT_INCOGNITO", "1")
			} else {
				cancel()
			}
			ops := j.fs()
			ops.openLock = func(string, int, os.FileMode) (*os.File, error) {
				t.Fatal("refused repair reached lock I/O")
				return nil, nil
			}
			ops.mkdirAll = func(string, os.FileMode) error { t.Fatal("refused repair reached mkdir"); return nil }
			j.ops = &ops
			_, err := j.Repair(ctx, false)
			if err == nil {
				t.Fatal("private/cancelled repair admitted")
			}
			if name == "private" && !errors.Is(err, ErrSuppressedIncognito) {
				t.Error("private refusal lost type")
			}
			if name == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Error("cancel refusal lost type")
			}
			if !reflect.DeepEqual(before, repairSnapshot(t, filepath.Dir(j.Dir))) {
				t.Fatal("refused repair changed bytes")
			}
		})
	}
}

type repairStaleAfterCopy struct {
	appendFile
	once   *bool
	source string
	t      *testing.T
}

func (f *repairStaleAfterCopy) Write(b []byte) (int, error) {
	n, err := f.appendFile.Write(b)
	if err == nil && !*f.once {
		*f.once = true
		raw := contents(f.t, f.source)
		raw[len(raw)-1] ^= 1
		if e := os.WriteFile(f.source, raw, 0600); e != nil {
			f.t.Fatal(e)
		}
	}
	return n, err
}
func TestRepairStalePlanAfterPreservationRefusesBeforeTruncate(t *testing.T) {
	j := repairFixture(t)
	c, _, _ := repairSeedUnpublished(t, j)
	path := filepath.Join(j.Dir, c.Segment)
	size := len(contents(t, path))
	once := false
	ops := j.fs()
	open := ops.openFile
	ops.openFile = func(p string, flags int, m os.FileMode) (appendFile, error) {
		f, err := open(p, flags, m)
		if err == nil && strings.HasPrefix(filepath.Base(p), ".repair-") {
			return &repairStaleAfterCopy{f, &once, path, t}, nil
		}
		return f, err
	}
	j.ops = &ops
	_, err := j.Repair(context.Background(), false)
	if !once || !errors.Is(err, ErrRepairStale) {
		t.Fatalf("stale source not detected: witness=%v err=%v", once, err)
	}
	if len(contents(t, path)) != size {
		t.Fatal("stale plan truncated source")
	}
}

func TestRestoreBirthUsesExactActiveCheckpointValuesAndPreviewNeverWrites(t *testing.T) {
	j := repairFixture(t)
	original := append([]byte(nil), contents(t, j.birthPath())...)
	cpBefore := append([]byte(nil), contents(t, j.checkpointPath())...)
	if err := os.Remove(j.birthPath()); err != nil {
		t.Fatal(err)
	}
	before := repairSnapshot(t, filepath.Dir(j.Dir))
	preview, err := j.RestoreBirth(context.Background(), true)
	if err != nil || preview.Changed || len(preview.Actions) != 1 || !reflect.DeepEqual(before, repairSnapshot(t, filepath.Dir(j.Dir))) {
		t.Fatalf("birth preview changed source or failed: %+v %v", preview, err)
	}
	result, err := j.RestoreBirth(context.Background(), false)
	if err != nil || !result.Changed || len(result.Actions) != 1 || !result.Actions[0].Applied {
		t.Fatalf("birth restoration failed: %+v %v", result, err)
	}
	if !bytes.Equal(original, contents(t, j.birthPath())) || !bytes.Equal(cpBefore, contents(t, j.checkpointPath())) {
		t.Fatal("restoration changed original birth values or checkpoint")
	}
	if _, present, err := j.Birth(); !present || err != nil {
		t.Fatalf("exact restored birth failed corroboration: present=%v err=%v", present, err)
	}
	once := repairSnapshot(t, filepath.Dir(j.Dir))
	again, err := j.RestoreBirth(context.Background(), false)
	if err != nil || again.Changed || !reflect.DeepEqual(once, repairSnapshot(t, filepath.Dir(j.Dir))) {
		t.Fatal("repeat birth restoration was not a no-op")
	}
}
func TestRestoreBirthNeverOverwritesUnknownExistingStampOrRecreatesLostHistory(t *testing.T) {
	for _, name := range []string{"newer-stamp", "malformed-stamp", "lost-journal", "corrupt-prefix", "initializing"} {
		t.Run(name, func(t *testing.T) {
			j := repairFixture(t)
			switch name {
			case "newer-stamp":
				if err := os.WriteFile(j.birthPath(), []byte(`{"v":99,"synthetic":"newer-format"}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "malformed-stamp":
				if err := os.WriteFile(j.birthPath(), []byte("synthetic incomplete stamp"), 0600); err != nil {
					t.Fatal(err)
				}
			case "lost-journal":
				if err := os.Remove(j.birthPath()); err != nil {
					t.Fatal(err)
				}
				if err := os.RemoveAll(j.Dir); err != nil {
					t.Fatal(err)
				}
			case "corrupt-prefix":
				if err := os.Remove(j.birthPath()); err != nil {
					t.Fatal(err)
				}
				c, err := j.readCheckpoint()
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(j.Dir, c.Segment)
				raw := contents(t, path)
				at := bytes.Index(raw, []byte("reviewed"))
				if at < 0 {
					t.Fatal("missing corruption witness")
				}
				raw[at] = 'R'
				if err = os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "initializing":
				if err := os.Remove(j.birthPath()); err != nil {
					t.Fatal(err)
				}
				c, err := j.readCheckpoint()
				if err != nil {
					t.Fatal(err)
				}
				c.Phase = "initializing"
				c.Bytes = 0
				c.Lines = 0
				c.SHA256 = ""
				raw, _ := json.Marshal(c)
				if err = os.WriteFile(j.checkpointPath(), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := repairSnapshot(t, filepath.Dir(j.Dir))
			result, err := j.RestoreBirth(context.Background(), false)
			if err == nil || result.Changed || !reflect.DeepEqual(before, repairSnapshot(t, filepath.Dir(j.Dir))) {
				t.Fatalf("unsafe stamp restoration was admitted: %+v err=%v", result, err)
			}
		})
	}
}
func TestRepairUnknownTornInitializationIsPreservedForManualRestore(t *testing.T) {
	j := fixture(t)
	j.AdmitSubject = ownedSubjectAdmission
	j.RefusalSink = func(Refusal) {}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	if err := os.MkdirAll(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(j.Dir, "journal.lck"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(j.segmentPath(), []byte(`{"v":1,"type":"journal.segment_opened"`), 0600); err != nil {
		t.Fatal(err)
	}
	before := repairSnapshot(t, filepath.Dir(j.Dir))
	result, err := j.Repair(context.Background(), false)
	if err == nil || result.Changed || !reflect.DeepEqual(before, repairSnapshot(t, filepath.Dir(j.Dir))) {
		t.Fatalf("unknown initialization was discarded/re-dated: %+v err=%v", result, err)
	}
}

func TestRepairHealthyCommittedJournalIsNoOpWithoutArtifacts(t *testing.T) {
	j := repairFixture(t)
	before := repairSnapshot(t, filepath.Dir(j.Dir))
	for _, preview := range []bool{true, false} {
		result, err := j.Repair(context.Background(), preview)
		if err != nil || result.Changed || len(result.Actions) != 0 {
			t.Fatalf("healthy committed journal was not a no-op: %+v err=%v", result, err)
		}
	}
	if !reflect.DeepEqual(before, repairSnapshot(t, filepath.Dir(j.Dir))) {
		t.Fatal("healthy no-op created/changed artifact or source files")
	}
}
