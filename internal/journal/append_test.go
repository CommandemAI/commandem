package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) *Journal {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	return &Journal{Dir: filepath.Join(root, "journal"), AdmitSubject: ownedSubjectAdmission}
}
func event(t *testing.T) Event {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	return Event{ID: id, Type: OwnerSeen, Subject: Subject{Project: "Harbor Desk", Run: id}, Payload: json.RawMessage(`{"reason":"reviewed"}`)}
}
func contents(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestAppendRefusesUnknownAndReservedTypes(t *testing.T) {
	for _, typ := range []string{"run.completed", "unknown", "owner.accepted", "check.accepted", "mission.comment", "journal.excised"} {
		t.Run(typ, func(t *testing.T) {
			j := fixture(t)
			e := event(t)
			e.Type = typ
			_, err := j.Append(context.Background(), e)
			want := ErrUnknownType
			if reservedType(typ) {
				want = ErrReservedType
			}
			if !errors.Is(err, want) {
				t.Errorf("type %s admitted: %v", typ, err)
			}
			if b := contents(t, j.segmentPath()); len(b) != 0 {
				t.Errorf("refused type wrote %d bytes", len(b))
			}
		})
	}
}
func TestAppendRejectsAnyProof(t *testing.T) {
	j := fixture(t)
	e := event(t)
	e.Actor.Proof = &Proof{Method: "touchid", KeyID: "forged", Sig: "not-a-proof"}
	_, err := j.Append(context.Background(), e)
	if !errors.Is(err, ErrProofNotSupported) {
		t.Errorf("forged proof accepted: %v", err)
	}
	if len(contents(t, j.segmentPath())) != 0 {
		t.Error("proof wrote bytes")
	}
}
func TestAppendRejectsOwnerAttribution(t *testing.T) {
	j := fixture(t)
	e := event(t)
	e.Actor.Kind = "owner"
	_, err := j.Append(context.Background(), e)
	if !errors.Is(err, ErrProofNotSupported) {
		t.Errorf("actor mark fabricated owner proof: %v", err)
	}
}
func TestOversizeRefused(t *testing.T) {
	j := fixture(t)
	e := event(t)
	b, _ := json.Marshal(map[string]string{"reason": strings.Repeat("x", MaxLine)})
	e.Payload = b
	_, err := j.Append(context.Background(), e)
	if !errors.Is(err, ErrInvalidEvent) {
		t.Errorf("oversize accepted: %v", err)
	}
	if len(contents(t, j.segmentPath())) != 0 {
		t.Error("oversize wrote bytes")
	}
}
func TestNoFailOpenLockInPackage(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range names {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"store.WithLock(", "store.AppendLine(", "store.AppendLineCapped("} {
			if bytes.Contains(b, []byte(s)) {
				t.Errorf("unsafe append primitive %s in %s", s, p)
			}
		}
	}
}

type countingFile struct {
	appendFile
	writes, syncs *int
	short         bool
	syncErr       error
}

func (f *countingFile) Write(b []byte) (int, error) {
	*f.writes++
	if f.short {
		return f.appendFile.Write(b[:len(b)/2])
	}
	return f.appendFile.Write(b)
}
func (f *countingFile) Sync() error {
	*f.syncs++
	if f.syncErr != nil {
		return f.syncErr
	}
	return f.appendFile.Sync()
}
func TestBatchIsOneWriteOneSync(t *testing.T) {
	j := enabledFixture(t)
	ops := j.fs()
	open := ops.openFile
	writes, syncs := 0, 0
	metadataPublishes := 0
	publish := ops.writeCheckpoint
	ops.writeCheckpoint = func(path string, raw []byte) error { metadataPublishes++; return publish(path, raw) }
	ops.openFile = func(p string, flags int, m os.FileMode) (appendFile, error) {
		f, err := open(p, flags, m)
		if err != nil {
			return nil, err
		}
		return &countingFile{appendFile: f, writes: &writes, syncs: &syncs}, nil
	}
	j.ops = &ops
	refs, err := j.AppendBatch(context.Background(), []Event{event(t), event(t)})
	if err != nil {
		t.Fatal(err)
	}
	if writes != 1 || syncs != 1 {
		t.Errorf("batch operations writes=%d syncs=%d, want one each", writes, syncs)
	}
	if metadataPublishes != 1 {
		t.Errorf("metadata publication calls=%d, want one separately from data Sync", metadataPublishes)
	}
	if len(refs) != 2 || refs[0].Offset <= 0 || refs[1].Offset <= refs[0].Offset {
		t.Errorf("header/record offsets lost: %+v", refs)
	}
}
func TestShortWriteRollsBack(t *testing.T) {
	j := enabledFixture(t)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	before := contents(t, j.segmentPath())
	ops := j.fs()
	open := ops.openFile
	writes, syncs := 0, 0
	ops.openFile = func(p string, flags int, m os.FileMode) (appendFile, error) {
		f, err := open(p, flags, m)
		if err != nil {
			return nil, err
		}
		return &countingFile{appendFile: f, writes: &writes, syncs: &syncs, short: true}, nil
	}
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, io.ErrShortWrite) {
		t.Errorf("short write not reported: %v", err)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("short write left partial bytes")
	}
}
func TestSyncErrorNamesPossiblyPersistedBytes(t *testing.T) {
	j := enabledFixture(t)
	ops := j.fs()
	open := ops.openFile
	writes, syncs := 0, 0
	ops.openFile = func(p string, flags int, m os.FileMode) (appendFile, error) {
		f, err := open(p, flags, m)
		if err != nil {
			return nil, err
		}
		return &countingFile{appendFile: f, writes: &writes, syncs: &syncs, syncErr: errors.New("synthetic sync fault")}, nil
	}
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrSyncMayPersist) {
		t.Errorf("sync ambiguity hidden: %v", err)
	}
}
