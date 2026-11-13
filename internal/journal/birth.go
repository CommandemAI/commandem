package journal

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type BirthStamp struct {
	V                 int       `json:"v"`
	EnabledAt         time.Time `json:"enabled_at"`
	FirstSegment      string    `json:"first_segment"`
	FirstHeaderID     string    `json:"first_header_id"`
	FirstHeaderSHA256 string    `json:"first_header_sha256"`
}

var ErrBirthIntegrity = errors.New("journal birth integrity unavailable; retain failed rows and inspect journal verify")
var ErrNotEnabled = errors.New("journal is not enabled; explicitly enable it before activating failure retention")

func (j *Journal) birthPath() string {
	return filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".birth.json")
}
func sameBirth(a, b BirthStamp) bool {
	return a.V == b.V && a.EnabledAt.Equal(b.EnabledAt) && a.FirstSegment == b.FirstSegment && a.FirstHeaderID == b.FirstHeaderID && a.FirstHeaderSHA256 == b.FirstHeaderSHA256
}
func (j *Journal) birthStampOnly() (BirthStamp, bool, error) {
	var b BirthStamp
	if j.Dir == "" || !filepath.IsAbs(j.Dir) {
		return b, false, ErrBirthIntegrity
	}
	fi, err := os.Lstat(j.birthPath())
	if errors.Is(err, os.ErrNotExist) {
		if _, ce := os.Lstat(j.checkpointPath()); ce == nil {
			c, ce := j.readCheckpoint()
			if ce != nil {
				return c.Birth, true, fmt.Errorf("%w: checkpoint exists but is incomplete", ErrBirthIntegrity)
			}
			return c.Birth, true, fmt.Errorf("%w: original activation has no final birth stamp", ErrBirthIntegrity)
		} else if !errors.Is(ce, os.ErrNotExist) {
			return b, true, ErrBirthIntegrity
		}
		if _, de := os.Lstat(j.Dir); errors.Is(de, os.ErrNotExist) {
			return b, false, nil
		}
		return b, false, fmt.Errorf("%w: unstamped tree has no known activation intent", ErrBirthIntegrity)
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 || fi.Size() > 4096 {
		return b, true, ErrBirthIntegrity
	}
	f, err := os.Open(j.birthPath())
	if err != nil {
		return b, true, ErrBirthIntegrity
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(fi, opened) {
		return b, true, ErrBirthIntegrity
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &b) != nil || b.V != 1 || b.EnabledAt.IsZero() || !validSegmentName(b.FirstSegment) || len(b.FirstHeaderID) != 18 || len(b.FirstHeaderSHA256) != 64 {
		return b, true, ErrBirthIntegrity
	}
	return b, true, nil
}
func (j *Journal) Birth() (BirthStamp, bool, error) {
	b, present, err := j.birthStampOnly()
	if err != nil || !present {
		return b, present, err
	}
	fi, err := os.Lstat(j.Dir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return b, true, fmt.Errorf("%w: enabled tree missing or unsafe", ErrBirthIntegrity)
	}
	c, err := j.readCheckpoint()
	if err != nil || c.Phase != phaseActive || !sameBirth(b, c.Birth) {
		return b, true, fmt.Errorf("%w: active checkpoint missing or original cut-over differs", ErrBirthIntegrity)
	}
	h, line, err := readBirthHeader(filepath.Join(j.Dir, b.FirstSegment))
	sum := sha256.Sum256(line)
	if err != nil || h.ID != b.FirstHeaderID || !h.TS.Equal(b.EnabledAt) || hex.EncodeToString(sum[:]) != b.FirstHeaderSHA256 {
		return b, true, fmt.Errorf("%w: first header missing or differs", ErrBirthIntegrity)
	}
	return b, true, nil
}
func readBirthHeader(path string) (Event, []byte, error) {
	var e Event
	fi, err := os.Lstat(path)
	if err != nil {
		return e, nil, err
	}
	if !fi.Mode().IsRegular() {
		return e, nil, ErrBirthIntegrity
	}
	f, err := os.Open(path)
	if err != nil {
		return e, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(fi, opened) {
		return e, nil, ErrBirthIntegrity
	}
	line, err := bufio.NewReaderSize(io.LimitReader(f, MaxLine+1), MaxLine).ReadSlice('\n')
	if err != nil || len(line) > MaxLine || json.Unmarshal(line, &e) != nil || e.V != Version || e.Type != SegmentOpened || e.ID == "" || e.TS.IsZero() {
		return e, nil, ErrBirthIntegrity
	}
	return e, append([]byte(nil), line...), nil
}
func (j *Journal) Enable(ctx context.Context) (BirthStamp, error) {
	b, err := j.enable(ctx)
	if err != nil {
		j.reportRefusalFor("enable", err)
	}
	return b, err
}
func (j *Journal) enable(ctx context.Context) (BirthStamp, error) {
	var zero BirthStamp
	if err := j.guards(); err != nil {
		return zero, err
	}
	for _, p := range []string{j.birthPath(), j.checkpointPath()} {
		if err := j.fs().guard(p); err != nil {
			return zero, err
		}
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if b, present, err := j.Birth(); present && err == nil {
		return b, nil
	}
	// Existing immutable birth must never be repaired/reset by Enable.
	if _, err := os.Lstat(j.birthPath()); err == nil {
		return zero, ErrBirthIntegrity
	} else if !errors.Is(err, os.ErrNotExist) {
		return zero, err
	}
	if _, err := os.Lstat(j.checkpointPath()); err == nil {
		c, err := j.readCheckpoint()
		if err != nil {
			return c.Birth, err
		}
		if c.Phase == phaseActive {
			return c.Birth, fmt.Errorf("%w: active checkpoint requires explicit original-stamp restore, not Enable", ErrBirthIntegrity)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return zero, err
	}
	if err := j.fs().mkdirAll(j.Dir, 0700); err != nil {
		return zero, err
	}
	fi, err := os.Lstat(j.Dir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != 0700 {
		return zero, ErrBirthIntegrity
	}
	unlock, err := j.lock(ctx)
	if err != nil {
		return zero, err
	}
	defer unlock()
	if b, present, err := j.Birth(); present && err == nil {
		return b, nil
	}
	if _, err := os.Lstat(j.birthPath()); err == nil {
		return zero, ErrBirthIntegrity
	} else if !errors.Is(err, os.ErrNotExist) {
		return zero, err
	}
	var c CommitCheckpoint
	if _, err := os.Lstat(j.checkpointPath()); err == nil {
		c, err = j.readCheckpoint()
		if err != nil {
			return c.Birth, err
		}
		if c.Phase != "initializing" {
			return c.Birth, ErrBirthIntegrity
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return zero, err
	} else {
		es, err := os.ReadDir(j.Dir)
		if err != nil {
			return zero, err
		}
		for _, e := range es {
			if e.Name() != "journal.lck" {
				return zero, fmt.Errorf("%w: unknown prior tree cannot be re-dated", ErrBirthIntegrity)
			}
		}
		h, err := j.prepare(Event{Type: SegmentOpened, TS: j.clock(), Payload: json.RawMessage(`{"prev":null}`)})
		if err != nil {
			return zero, err
		}
		raw, err := json.Marshal(h)
		if err != nil {
			return zero, err
		}
		if len(raw) > maxInitialHeaderBytes {
			return zero, ErrCheckpointIntegrity
		}
		line := append(append([]byte(nil), raw...), '\n')
		sum := sha256.Sum256(line)
		b := BirthStamp{V: 1, EnabledAt: h.TS, FirstSegment: h.TS.UTC().Format("2006-01") + ".jsonl", FirstHeaderID: h.ID, FirstHeaderSHA256: hex.EncodeToString(sum[:])}
		c = CommitCheckpoint{V: 1, Phase: "initializing", Birth: b, InitialHeader: raw, Segment: b.FirstSegment}
		if err = j.writeCheckpointLocked(c); err != nil {
			return b, fmt.Errorf("%w: initialization intent: %v", ErrSyncMayPersist, err)
		}
	}
	// No acknowledged/business record can be written while this phase is pending.
	es, err := os.ReadDir(j.Dir)
	if err != nil {
		return c.Birth, err
	}
	for _, e := range es {
		if e.Name() != "journal.lck" && e.Name() != c.Birth.FirstSegment {
			return c.Birth, ErrBirthIntegrity
		}
	}
	if err = j.finishInitializationHeader(ctx, c); err != nil {
		return c.Birth, err
	}
	if err = j.syncDataDirectoryLocked(); err != nil {
		return c.Birth, err
	}
	if _, err = j.publishCheckpointLocked(c.Segment, int64(len(c.InitialHeader)+1)); err != nil {
		return c.Birth, fmt.Errorf("%w: activation checkpoint: %v", ErrSyncMayPersist, err)
	}
	raw, err := json.Marshal(c.Birth)
	if err != nil {
		return c.Birth, err
	}
	if err = publishBirth(j.birthPath(), append(raw, '\n')); err != nil {
		return c.Birth, err
	}
	return c.Birth, nil
}
func (j *Journal) finishInitializationHeader(ctx context.Context, c CommitCheckpoint) error {
	if c.Phase != "initializing" {
		return ErrCheckpointIntegrity
	}
	if err := validateInitialization(c.Birth, c.InitialHeader); err != nil {
		return err
	}
	expected := append(append([]byte(nil), c.InitialHeader...), '\n')
	path := filepath.Join(j.Dir, c.Birth.FirstSegment)
	var existing []byte
	before, err := os.Lstat(path)
	if err == nil {
		if !before.Mode().IsRegular() || before.Mode().Perm() != 0600 || before.Size() > int64(len(expected)) {
			return ErrBirthIntegrity
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		opened, err := f.Stat()
		if err != nil || !os.SameFile(before, opened) {
			_ = f.Close()
			return ErrBirthIntegrity
		}
		existing, err = io.ReadAll(io.LimitReader(f, int64(len(expected)+1)))
		ce := f.Close()
		if err != nil {
			return err
		}
		if ce != nil {
			return ce
		}
		if !bytes.HasPrefix(expected, existing) {
			return ErrBirthIntegrity
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	f, err := j.fs().openFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	named, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !opened.Mode().IsRegular() || opened.Mode().Perm() != 0600 || !os.SameFile(opened, named) || opened.Size() != int64(len(existing)) || (before != nil && !os.SameFile(before, opened)) {
		return ErrBirthIntegrity
	}
	if missing := expected[len(existing):]; len(missing) > 0 {
		n, err := f.Write(missing)
		if err != nil {
			return err
		}
		if n != len(missing) {
			return io.ErrShortWrite
		}
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("%w: activation header: %v", ErrSyncMayPersist, err)
	}
	return nil
}
func publishBirth(path string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".journal-immutable-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	n, err := f.Write(raw)
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	if err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("%w: immutable metadata: %v", ErrSyncMayPersist, err)
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Link(tmp, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return fmt.Errorf("%w: immutable metadata directory: %v", ErrSyncMayPersist, err)
	}
	return nil
}
