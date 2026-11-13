package journal

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type segmentSeal struct {
	Segment      string    `json:"segment"`
	Bytes        int64     `json:"bytes"`
	Lines        int       `json:"lines"`
	InvalidLines int       `json:"invalid_lines"`
	SHA256       string    `json:"sha256"`
	SealedAt     time.Time `json:"sealed_at"`
	SealedBy     string    `json:"sealed_by"`
}

func sealPath(dir, month string) string { return filepath.Join(dir, month+".seal.json") }
func readSeal(dir, month string) (segmentSeal, bool, error) {
	var s segmentSeal
	path := sealPath(dir, month)
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 || fi.Size() > 8<<10 {
		return s, false, fmt.Errorf("unsafe or oversized seal %s", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return s, false, err
	}
	defer f.Close()
	got, err := f.Stat()
	if err != nil || !got.Mode().IsRegular() || !os.SameFile(fi, got) {
		return s, false, ErrCheckpointIntegrity
	}
	b, err := io.ReadAll(io.LimitReader(f, (8<<10)+1))
	if err != nil || len(b) > 8<<10 || json.Unmarshal(b, &s) != nil {
		return s, false, fmt.Errorf("unreadable seal %s", filepath.Base(path))
	}
	if s.Segment != month || s.Bytes <= 0 || s.Bytes > maxCheckpointSegmentBytes || s.Lines <= 0 || s.InvalidLines < 0 || len(s.SHA256) != 64 || s.SealedAt.IsZero() {
		return s, false, fmt.Errorf("invalid seal %s", filepath.Base(path))
	}
	if _, err = hex.DecodeString(s.SHA256); err != nil {
		return s, false, fmt.Errorf("invalid seal digest %s", filepath.Base(path))
	}
	return s, true, nil
}
func (j *Journal) validateExistingSeal(s segmentFile) (segmentSeal, bool, error) {
	seal, present, err := readSeal(j.Dir, s.Month)
	if err != nil || !present {
		return seal, present, err
	}
	fi, err := os.Lstat(s.Path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != seal.Bytes {
		return seal, true, ErrCheckpointIntegrity
	}
	c, err := j.checkpointForPrefix(s.Name, seal.Bytes)
	if err != nil {
		return seal, true, err
	}
	if c.SHA256 != seal.SHA256 || c.Lines != int64(seal.Lines) {
		return seal, true, ErrCheckpointIntegrity
	}
	return seal, true, nil
}
func (j *Journal) sealCommittedSegment(c CommitCheckpoint) (segmentSeal, error) {
	if c.Phase != phaseActive || !validSegmentName(c.Segment) {
		return segmentSeal{}, ErrCheckpointIntegrity
	}
	s := segmentFile{Name: c.Segment, Month: c.Segment[:7], Path: filepath.Join(j.Dir, c.Segment)}
	suffix, err := j.validateCheckpointLocked(c)
	if err != nil {
		return segmentSeal{}, err
	}
	if suffix != 0 {
		return segmentSeal{}, ErrUnpublishedBatch
	}
	fi, err := os.Lstat(s.Path)
	if err != nil || !fi.Mode().IsRegular() {
		return segmentSeal{}, ErrCheckpointIntegrity
	}
	if old, present, err := j.validateExistingSeal(s); err != nil {
		return old, err
	} else if present {
		if old.Bytes != c.Bytes || old.SHA256 != c.SHA256 || int64(old.Lines) != c.Lines {
			return old, ErrCheckpointIntegrity
		}
		if fi.Mode().Perm() != 0400 {
			if fi.Mode().Perm() != 0600 {
				return old, ErrCheckpointIntegrity
			}
			if err = os.Chmod(s.Path, 0400); err != nil {
				return old, err
			}
		}
		return old, nil
	}
	if fi.Mode().Perm() != 0600 {
		return segmentSeal{}, ErrCheckpointIntegrity
	}
	seal := segmentSeal{Segment: s.Month, Bytes: c.Bytes, Lines: int(c.Lines), SHA256: c.SHA256, SealedAt: j.clock(), SealedBy: binaryVersion()}
	b, err := json.Marshal(seal)
	if err != nil {
		return seal, err
	}
	// The old bytes were validated against the committed digest. Publication is
	// exclusive; an already-existing seal is never overwritten or blessed.
	if err = publishBirth(sealPath(j.Dir, s.Month), append(b, '\n')); err != nil {
		return seal, fmt.Errorf("seal publication: %w", err)
	}
	if err = os.Chmod(s.Path, 0400); err != nil {
		return seal, fmt.Errorf("seal saved but segment mode repair failed: %w", err)
	}
	return seal, nil
}

// Compatibility boundary for prior JN2 tests/callers. There is no longer a safe
// route from an arbitrary old placeholder to committed history.
func (j *Journal) sealSegment(s segmentFile, _ json.RawMessage) (segmentSeal, error) {
	c, err := j.readCheckpoint()
	if err != nil {
		return segmentSeal{}, err
	}
	if c.Segment != s.Name {
		seal, present, err := j.validateExistingSeal(s)
		if err != nil {
			return seal, err
		}
		if !present {
			return seal, ErrCheckpointIntegrity
		}
		return seal, nil
	}
	return j.sealCommittedSegment(c)
}
func (j *Journal) repairUnsealedTail(string) error                      { return ErrUnpublishedBatch }
func (j *Journal) initializeEmptySegment(string, json.RawMessage) error { return ErrOrphanSegment }
