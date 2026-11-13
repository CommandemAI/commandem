package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const MaxBatchEvents = 1024
const MaxBatchBytes = 8 << 20

func (j *Journal) AppendBatch(ctx context.Context, es []Event) ([]Ref, error) {
	refs, err := j.appendBatch(ctx, es)
	if err != nil {
		j.reportRefusal(err)
	}
	return refs, err
}
func (j *Journal) appendBatch(ctx context.Context, es []Event) ([]Ref, error) {
	if len(es) == 0 {
		return []Ref{}, nil
	}
	if len(es) > MaxBatchEvents {
		return nil, fmt.Errorf("%w: batch exceeds %d events", ErrInvalidEvent, MaxBatchEvents)
	}
	records := make([][]byte, len(es))
	total := 0
	for i, e := range es {
		if e.Type == SegmentOpened || e.Type == TornTail {
			return nil, fmt.Errorf("%w: housekeeping is owned by append/repair", ErrReservedType)
		}
		v, err := j.prepare(e)
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		records[i] = append(b, '\n')
		total += len(records[i])
		if total > MaxBatchBytes {
			return nil, fmt.Errorf("%w: batch exceeds 8 MiB", ErrInvalidEvent)
		}
	}
	if err := j.guards(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Mandatory subject privacy classification comes before stamp/header/lock IO.
	if err := j.admitBusiness(ctx, es); err != nil {
		return nil, err
	}
	if _, present, err := j.Birth(); err != nil {
		return nil, err
	} else if !present {
		return nil, ErrNotEnabled
	}
	fi, err := os.Lstat(j.Dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != 0700 {
		return nil, fmt.Errorf("%w: journal requires a private mode0700 directory (left unchanged)", ErrInvalidEvent)
	}
	unlock, err := j.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if _, present, err := j.Birth(); err != nil {
		return nil, err
	} else if !present {
		return nil, ErrNotEnabled
	}
	path, _, err := j.segmentForAppend(j.clock())
	if err != nil {
		return nil, err
	}
	c, err := j.readCheckpoint()
	if err != nil {
		return nil, err
	}
	if filepath.Base(path) != c.Segment {
		return nil, ErrCheckpointIntegrity
	}
	// The segment selector already proved this prefix. Check again after it may
	// have finished a rollover; never append through an unpublished suffix.
	if suffix, err := j.validateCheckpointLocked(c); err != nil {
		return nil, err
	} else if suffix != 0 {
		return nil, ErrUnpublishedBatch
	}
	f, err := j.fs().openFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	named, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || opened.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("%w: active segment mode is %04o; require private mode0600 (left unchanged)", ErrInvalidEvent, opened.Mode().Perm())
	}
	if !os.SameFile(opened, named) || opened.Size() != c.Bytes {
		return nil, fmt.Errorf("%w: active segment identity/size changed (left unchanged)", ErrCheckpointIntegrity)
	}

	if c.Bytes+int64(total) > maxCheckpointSegmentBytes {
		return nil, fmt.Errorf("%w: open segment exceeds256MiB publication bound", ErrCheckpointIntegrity)
	}
	var body bytes.Buffer
	refs := make([]Ref, 0, len(records))
	for _, b := range records {
		refs = append(refs, Ref{Segment: c.Segment, Offset: c.Bytes + int64(body.Len())})
		body.Write(b)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n, we := f.Write(body.Bytes())
	if we == nil && n != body.Len() {
		we = io.ErrShortWrite
	}
	if we != nil {
		if err = f.Truncate(c.Bytes); err != nil {
			return nil, fmt.Errorf("%w; rollback failed: %v; unpublished bytes may remain", we, err)
		}
		if err = f.Sync(); err != nil {
			return nil, fmt.Errorf("%w; rollback sync failed: %v", we, err)
		}
		return nil, we
	}
	if err = f.Sync(); err != nil {
		return nil, fmt.Errorf("%w: batch remains unpublished unless a checkpoint is visible: %v", ErrSyncMayPersist, err)
	}
	// Publication is a separate atomic metadata transition. A killed writer can
	// leave complete physical lines but none are readable until this succeeds.
	if _, err = j.publishCheckpointLocked(c.Segment, c.Bytes+int64(body.Len())); err != nil {
		return nil, fmt.Errorf("%w: checkpoint publication failed: %v", ErrSyncMayPersist, err)
	}
	return refs, nil
}
