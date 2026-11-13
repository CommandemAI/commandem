package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type segmentFile struct{ Name, Month, Path string }

func validSegmentName(name string) bool {
	if len(name) != len("2006-01.jsonl") || !strings.HasSuffix(name, ".jsonl") {
		return false
	}
	m := strings.TrimSuffix(name, ".jsonl")
	v, e := time.Parse("2006-01", m)
	return e == nil && v.Year() > 0 && v.Format("2006-01") == m
}
func (j *Journal) segments() ([]segmentFile, error) {
	fi, err := os.Lstat(j.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("unsafe journal directory")
	}
	es, err := j.fs().readDir(j.Dir)
	if err != nil {
		return nil, err
	}
	out := make([]segmentFile, 0, len(es))
	for _, e := range es {
		if validSegmentName(e.Name()) {
			out = append(out, segmentFile{Name: e.Name(), Month: strings.TrimSuffix(e.Name(), ".jsonl"), Path: filepath.Join(j.Dir, e.Name())})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, nil
}

type previousSeal struct {
	Segment string `json:"segment"`
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
}

var ErrUnpublishedBatch = errors.New("journal has unpublished bytes; preserve them and run commandem journal verify --repair before another append")
var ErrOrphanSegment = errors.New("journal contains an uncommitted or future segment; explicit inspection/repair is required")

// Caller holds the journal lock. Never follows a newest filename: checkpoint is
// the sole open-segment pointer. The second return is retained for old callers;
// the selected header has already been committed, so it is always nil.
func (j *Journal) segmentForAppend(now time.Time) (string, json.RawMessage, error) {
	c, err := j.readCheckpoint()
	if err != nil {
		return "", nil, err
	}
	suffix, err := j.validateCheckpointLocked(c)
	if err != nil {
		return "", nil, err
	}
	if suffix != 0 {
		return "", nil, ErrUnpublishedBatch
	}
	ss, err := j.segments()
	if err != nil {
		return "", nil, err
	}
	month := now.UTC().Format("2006-01")
	var pending *segmentFile
	for _, s := range ss {
		if s.Name < c.Segment {
			if _, ok, err := j.validateExistingSeal(s); err != nil || !ok {
				if err == nil {
					err = ErrCheckpointIntegrity
				}
				return "", nil, err
			}
		}
		if s.Name > c.Segment {
			if pending != nil || s.Month != month || s.Month <= strings.TrimSuffix(c.Segment, ".jsonl") {
				return "", nil, ErrOrphanSegment
			}
			copy := s
			pending = &copy
		}
	}
	currentMonth := strings.TrimSuffix(c.Segment, ".jsonl")
	if month <= currentMonth {
		if pending != nil {
			return "", nil, ErrOrphanSegment
		}
		if _, sealed, err := readSeal(j.Dir, currentMonth); err != nil {
			return "", nil, err
		} else if sealed {
			return "", nil, ErrClockBehindSeal
		}
		return filepath.Join(j.Dir, c.Segment), nil, nil
	}
	if pending != nil {
		expected, _ := json.Marshal(struct {
			Prev *previousSeal `json:"prev"`
		}{&previousSeal{Segment: currentMonth, SHA256: c.SHA256, Bytes: c.Bytes}})
		e, line, pe := readBirthHeader(pending.Path)
		fi, se := os.Lstat(pending.Path)
		if pe != nil || se != nil || fi.Size() != int64(len(line)) || fi.Mode().Perm() != 0600 || !bytes.Equal(bytes.TrimSpace(e.Payload), expected) {
			return "", nil, ErrOrphanSegment
		}
	}
	seal, err := j.sealCommittedSegment(c)
	if err != nil {
		return "", nil, err
	}
	prev := previousSeal{Segment: seal.Segment, SHA256: seal.SHA256, Bytes: seal.Bytes}
	payload, _ := json.Marshal(struct {
		Prev *previousSeal `json:"prev"`
	}{&prev})
	name := month + ".jsonl"
	path := filepath.Join(j.Dir, name)
	if pending == nil {
		h, err := j.prepare(Event{Type: SegmentOpened, Payload: payload})
		if err != nil {
			return "", nil, err
		}
		raw, err := json.Marshal(h)
		if err != nil {
			return "", nil, err
		}
		raw = append(raw, '\n')
		if err = j.createOpeningHeader(path, raw); err != nil {
			return "", nil, err
		}
	} else {
		// Exact crash-after-header/before-checkpoint state only. A touch'd empty file,
		// extra event, different previous seal or future filename never qualifies.
		e, line, err := readBirthHeader(path)
		if err != nil {
			return "", nil, ErrOrphanSegment
		}
		fi, err := os.Lstat(path)
		if err != nil || fi.Size() != int64(len(line)) || fi.Mode().Perm() != 0600 || !bytes.Equal(bytes.TrimSpace(e.Payload), payload) {
			return "", nil, ErrOrphanSegment
		}
	}
	if err = j.syncDataDirectoryLocked(); err != nil {
		return "", nil, err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return "", nil, err
	}
	if _, err = j.publishCheckpointLocked(name, fi.Size()); err != nil {
		return "", nil, fmt.Errorf("%w: rollover checkpoint: %v", ErrSyncMayPersist, err)
	}
	return path, nil, nil
}
func (j *Journal) createOpeningHeader(path string, raw []byte) error {
	f, err := j.fs().openFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	n, we := f.Write(raw)
	if we == nil && n != len(raw) {
		we = fmt.Errorf("short opening-header write")
	}
	if we != nil {
		te := f.Truncate(0)
		se := f.Sync()
		return errors.Join(we, te, se)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("%w: rollover header: %v", ErrSyncMayPersist, err)
	}
	// Caller separately syncs j.Dir before publishing the OUTSIDE checkpoint.
	return nil
}
