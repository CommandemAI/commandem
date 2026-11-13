package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type Finding struct {
	Kind     string   `json:"kind"`
	Count    int      `json:"count"`
	Severe   bool     `json:"severe"`
	Segments []string `json:"segments,omitempty"`
}
type Report struct {
	NeverWritten bool           `json:"never_written,omitempty"`
	Writable     bool           `json:"writable"`
	Findings     []Finding      `json:"findings"`
	Sources      []SourceStatus `json:"sources"`
	Stats        ScanStats      `json:"stats"`
}

func (r Report) HasSevere() bool {
	for _, f := range r.Findings {
		if f.Severe && f.Count > 0 {
			return true
		}
	}
	return false
}
func (r Report) Count(kind string) int {
	for _, f := range r.Findings {
		if f.Kind == kind {
			return f.Count
		}
	}
	return 0
}

// Verify creates no path and performs no repair. A bounded existing lock gives
// one publication snapshot; an in-progress append is BUSY, not corrupted data.
func (j *Journal) Verify() Report {
	r := Report{Findings: []Finding{}, Sources: []SourceStatus{}}
	counts := map[string]*Finding{}
	add := func(kind string, severe bool, name string, n int) {
		if n <= 0 {
			return
		}
		f := counts[kind]
		if f == nil {
			f = &Finding{Kind: kind, Severe: severe}
			counts[kind] = f
		}
		f.Count += n
		if name != "" {
			found := false
			for _, old := range f.Segments {
				if old == name {
					found = true
				}
			}
			if !found {
				f.Segments = append(f.Segments, name)
			}
		}
	}
	source := func(name string, err error) {
		if err == nil {
			return
		}
		add("source_error", true, name, 1)
		r.Sources = append(r.Sources, SourceStatus{Name: name, Error: err.Error()})
	}
	_, present, birthErr := j.birthStampOnly()
	fi, dirErr := os.Lstat(j.Dir)
	if errors.Is(dirErr, os.ErrNotExist) {
		if !present && birthErr == nil {
			r.NeverWritten = true
			return r
		}
		add("birth_integrity", true, filepath.Base(j.birthPath()), 1)
		source("journal", ErrBirthIntegrity)
		return finishReport(r, counts)
	}
	if dirErr != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		if dirErr == nil {
			dirErr = fmt.Errorf("unsafe journal directory")
		}
		source("journal", dirErr)
		return finishReport(r, counts)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	unlock, err := j.lockExisting(ctx)
	if err != nil {
		add("source_busy_or_unavailable", true, "journal.lck", 1)
		r.Sources = append(r.Sources, SourceStatus{Name: "journal.lck", Error: err.Error() + "; integrity was not evaluated"})
		return finishReport(r, counts)
	}
	defer unlock()
	// Refresh AFTER admission: a concurrent Enable may have finished while this
	// reader waited. No earlier partial initialization is mislabeled corruption.
	_, enabled, birthErr := j.Birth()
	if birthErr != nil || !enabled {
		add("birth_integrity", true, filepath.Base(j.birthPath()), 1)
		if birthErr == nil {
			birthErr = ErrNotEnabled
		}
		source(filepath.Base(j.birthPath()), birthErr)
	}
	r.Writable = fi.Mode().Perm()&0200 != 0
	add("writable", false, "journal", boolCount(r.Writable))
	c, checkpointErr := j.readCheckpoint()
	if checkpointErr != nil {
		add("checkpoint_integrity", true, "journal.commit.json", 1)
		source("journal.commit.json", checkpointErr)
		return finishReport(r, counts)
	}
	suffix, prefixErr := j.validateCheckpointLocked(c)
	if prefixErr != nil {
		add("checkpoint_integrity", true, c.Segment, 1)
		source(c.Segment, prefixErr)
	}
	if suffix > 0 {
		add("unpublished_batch", true, c.Segment, 1)
		r.Sources = append(r.Sources, SourceStatus{Name: c.Segment, Error: ErrUnpublishedBatch.Error()})
	}
	// The internal form does not reacquire the held lock. It preserves good rows
	// and named errors; physical proof checks below deliberately bypass dedup.
	_, st, scanErr := j.scanLocked(Cursor{}, nil, scanOptions{})
	r.Stats = st
	r.Sources = append(r.Sources, st.Sources...)
	if scanErr != nil && !errors.Is(scanErr, ErrUnpublishedBatch) {
		n := countSourceErrors(st.Sources)
		if n == 0 {
			n = 1
			r.Sources = append(r.Sources, SourceStatus{Name: "journal", Error: scanErr.Error()})
		}
		add("source_error", true, "journal", n)
	}
	add("duplicates", false, "", st.Duplicates)
	add("unknown_type", false, "", st.UnknownType)
	add("newer_version", false, "", st.Newer)
	ss, err := j.segments()
	if err != nil {
		source("journal", err)
		return finishReport(r, counts)
	}
	isDefault := j.fs().isDefault(j.Dir)
	var prior *segmentSeal
	var consumed int64
	for _, s := range ss {
		if s.Name > c.Segment {
			add("orphan_segment", true, s.Name, 1)
			source(s.Name, ErrOrphanSegment)
			continue
		}
		var seal segmentSeal
		var sealed bool
		var se error
		limit := c.Bytes
		if s.Name < c.Segment {
			seal, sealed, se = j.validateExistingSeal(s)
			if se != nil || !sealed {
				add("seal_mismatch", true, s.Name, 1)
				if se == nil {
					se = fmt.Errorf("past committed segment has no seal")
				}
				source(s.Name, se)
				continue
			}
			limit = seal.Bytes
		} else {
			seal, sealed, se = readSeal(j.Dir, s.Month)
			if se != nil {
				add("seal_mismatch", true, s.Name, 1)
				source(s.Name, se)
			}
			if sealed && (seal.Bytes != c.Bytes || seal.SHA256 != c.SHA256 || int64(seal.Lines) != c.Lines) {
				add("seal_mismatch", true, s.Name, 1)
			}
			if !sealed && s.Month < j.clock().Format("2006-01") {
				add("unsealed_past_month", false, s.Name, 1)
			}
		}
		consumed += limit
		if limit <= 0 || limit > maxCheckpointSegmentBytes || consumed > maxScanTotalBytes {
			source(s.Name, fmt.Errorf("journal verify exceeds bounded committed read"))
			continue
		}
		var header *Event
		first := true
		invalid := 0
		lineCount := int64(0)
		var pending *rawLine
		consume := func(line rawLine, explained bool) {
			lineCount++

			// Proof and origin are checked on physical committed records, BEFORE type
			// filtering/deduplication and even if an unrelated envelope field is bad.
			var object map[string]json.RawMessage
			if json.Unmarshal(line.Bytes, &object) == nil {
				var actor map[string]json.RawMessage
				if json.Unmarshal(object["actor"], &actor) == nil {
					if proof, exists := actor["proof"]; exists && !bytes.Equal(bytes.TrimSpace(proof), []byte("null")) {
						add("proof_present", true, s.Name, 1)
					}
				}
				var origin map[string]json.RawMessage
				if isDefault && json.Unmarshal(object["origin"], &origin) == nil {
					var test bool
					if json.Unmarshal(origin["test"], &test) == nil && test {
						add("test_origin", true, s.Name, 1)
					}
				}
			}
			if explained {
				add("torn_explained", false, s.Name, 1)
				return
			}
			e, ok := parseEvent(line)
			if !ok {
				invalid++
				add("invalid_unexplained", true, s.Name, 1)
				return
			}
			if first {
				first = false
				if e.V == Version && e.Type == SegmentOpened {
					copy := e
					header = &copy
				}
			}
		}
		readErr := verifyCommittedPhysical(s, limit, func(line rawLine) bool {
			if pending != nil {
				e, ok := parseEvent(line)
				consume(*pending, ok && tornPair(*pending, e))
			}
			copy := line
			pending = &copy
			return true
		})
		if pending != nil {
			consume(*pending, false)
		}
		if readErr != nil {
			source(s.Name, readErr)
			continue
		}
		if sealed && (lineCount != int64(seal.Lines) || invalid != seal.InvalidLines) {
			add("seal_mismatch", true, s.Name, 1)
		}
		if s.Name == c.Segment && lineCount != c.Lines {
			add("checkpoint_integrity", true, s.Name, 1)
		}
		if header == nil {
			add("link_mismatch", true, s.Name, 1)
		} else {
			var h struct {
				Prev *previousSeal `json:"prev"`
			}
			err := json.Unmarshal(header.Payload, &h)
			bad := err != nil
			if prior == nil {
				bad = bad || h.Prev != nil
			} else {
				bad = bad || h.Prev == nil || h.Prev != nil && (h.Prev.Segment != prior.Segment || h.Prev.Bytes != prior.Bytes || h.Prev.SHA256 != prior.SHA256)
			}
			if bad {
				add("link_mismatch", true, s.Name, 1)
			}
		}
		prior = nil
		if sealed && se == nil {
			copy := seal
			prior = &copy
		}
	}
	return finishReport(r, counts)
}
func verifyCommittedPhysical(s segmentFile, limit int64, fn func(rawLine) bool) error {
	before, err := os.Lstat(s.Path)
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() || before.Size() < limit {
		return ErrCheckpointIntegrity
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return ErrCheckpointIntegrity
	}
	_, _, err = walkReader(io.NewSectionReader(f, 0, limit), fn)
	if err != nil {
		return err
	}
	after, err := os.Lstat(s.Path)
	if err != nil || !os.SameFile(before, after) || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return fmt.Errorf("journal source changed during locked verification")
	}
	return nil
}
func finishReport(r Report, counts map[string]*Finding) Report {
	names := make([]string, 0, len(counts))
	for k := range counts {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		r.Findings = append(r.Findings, *counts[k])
	}
	return r
}
func boolCount(v bool) int {
	if v {
		return 1
	}
	return 0
}
func countSourceErrors(ss []SourceStatus) int {
	n := 0
	for _, s := range ss {
		if !s.OK {
			n++
		}
	}
	return n
}
