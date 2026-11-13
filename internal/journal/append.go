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
			return nil, fmt.Errorf("%w: housekeeping is owned by the append path", ErrReservedType)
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
	if err := j.admitBusiness(ctx, es); err != nil {
		return nil, err
	}
	if err := j.fs().mkdirAll(j.Dir, 0700); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(j.Dir); err != nil {
		return nil, err
	} else if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: unsafe journal directory", ErrInvalidEvent)
	} else if fi.Mode().Perm() != 0700 {
		return nil, fmt.Errorf("%w: journal directory mode is %04o; require private mode 0700 (left unchanged)", ErrInvalidEvent, fi.Mode().Perm())
	}
	unlock, err := j.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	path := j.segmentPath()
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: unsafe segment", ErrInvalidEvent)
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	f, err := j.fs().openFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("%w: active segment mode is %04o; require a regular file with private mode 0600 (left unchanged)", ErrInvalidEvent, fi.Mode().Perm())
	}
	size := fi.Size()
	if size > 0 {
		if err := openingHeader(path); err != nil {
			return nil, err
		}
	}
	var body bytes.Buffer
	if size == 0 {
		h, err := j.prepare(Event{Type: SegmentOpened, Payload: json.RawMessage(`{"prev":null}`)})
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(h)
		if err != nil {
			return nil, err
		}
		body.Write(b)
		body.WriteByte('\n')
	}
	if size > 0 {
		offset, length, err := trailingFragment(path, size)
		if err != nil {
			return nil, err
		}
		if length > 0 {
			payload, _ := json.Marshal(struct {
				Offset int64 `json:"offset"`
				Bytes  int64 `json:"bytes"`
			}{offset, length})
			torn, err := j.prepare(Event{Type: TornTail, Payload: payload})
			if err != nil {
				return nil, err
			}
			line, err := json.Marshal(torn)
			if err != nil {
				return nil, err
			}
			body.WriteByte('\n')
			body.Write(line)
			body.WriteByte('\n')
		}
	}
	refs := make([]Ref, 0, len(records))
	for _, b := range records {
		refs = append(refs, Ref{Segment: filepath.Base(path), Offset: size + int64(body.Len())})
		body.Write(b)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n, writeErr := f.Write(body.Bytes())
	if writeErr == nil && n != body.Len() {
		writeErr = io.ErrShortWrite
	}
	if writeErr != nil {
		if err = f.Truncate(size); err != nil {
			return nil, fmt.Errorf("%w; rollback failed: %v; bytes may remain on disk", writeErr, err)
		}
		if err = f.Sync(); err != nil {
			return nil, fmt.Errorf("%w; rollback sync failed: %v", writeErr, err)
		}
		return nil, writeErr
	}
	if err = f.Sync(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSyncMayPersist, err)
	}
	return refs, nil
}
