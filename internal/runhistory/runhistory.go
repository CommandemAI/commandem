// Package runhistory is the one reader of run history that includes archives.
//
// Trigger: on 2026-11-12 the run history was archived, so receipts.jsonl holds
// only recent records while older ones sit in receipts.jsonl.archive-<stamp>-<n>
// segments and runs_archive.jsonl. A reader that opens only the live file shows
// near-zero history although nothing was lost. This package yields live plus
// archive records newest-first, bounded by record count and bytes.
//
// Rules: read-only (an archive is never rewritten, merged or repaired); a
// segment that cannot be read, or whose non-empty content decodes to nothing,
// is skipped with a self-describing note (the quarantine rule: read as empty,
// never overwritten); a corrupt line is counted, not fatal.
package runhistory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Default bounds. They keep one query from loading an unbounded archive.
const (
	DefaultMaxRecords = 5000
	DefaultMaxBytes   = 16 << 20 // total bytes read across all segments
	maxSegmentBytes   = 8 << 20  // per segment; larger ones are read from the tail
)

// Bounds limits one read. Zero values take the defaults; MaxRecords < 0 means
// no record limit (bytes still apply).
type Bounds struct {
	MaxRecords int
	MaxBytes   int64
}

func (b Bounds) norm() Bounds {
	if b.MaxRecords == 0 {
		b.MaxRecords = DefaultMaxRecords
	}
	if b.MaxBytes <= 0 {
		b.MaxBytes = DefaultMaxBytes
	}
	return b
}

// Report says what the read covered, so output can explain itself.
type Report struct {
	Segments  int      `json:"segments"`   // files read (live plus archives)
	BytesRead int64    `json:"bytes_read"` // bytes actually read
	Skipped   int      `json:"skipped"`    // undecodable lines
	Truncated bool     `json:"truncated"`  // a bound stopped the read early
	Notes     []string `json:"notes,omitempty"`
}

// Note returns the notes as one line, or "" when the read was complete.
func (r Report) Note() string {
	var out string
	for i, n := range r.Notes {
		if i > 0 {
			out += "; "
		}
		out += n
	}
	return out
}

// ReceiptPaths lists receipts segments for the live path, newest first: the
// live file, then archives by descending name (names embed a UTC stamp).
func ReceiptPaths(live string) []string {
	archives, _ := filepath.Glob(live + ".archive-*")
	sort.Sort(sort.Reverse(sort.StringSlice(archives)))
	return append([]string{live}, archives...)
}

// Read decodes records from paths in the given order (pass newest-first
// segments), returning records newest-first. Within a segment lines are
// appended oldest-to-newest, so each is read from its end.
func Read[T any](paths []string, b Bounds) ([]T, Report) {
	b = b.norm()
	var out []T
	var rep Report
	remaining := b.MaxBytes
	for _, p := range paths {
		if b.MaxRecords > 0 && len(out) >= b.MaxRecords {
			rep.Truncated = true
			break
		}
		if remaining <= 0 {
			rep.Truncated = true
			rep.Notes = append(rep.Notes, "byte bound reached before "+filepath.Base(p))
			break
		}
		data, cut, err := readTail(p, minInt64(remaining, maxSegmentBytes))
		if err != nil {
			if !os.IsNotExist(err) {
				rep.Notes = append(rep.Notes, fmt.Sprintf("%s unreadable, skipped (%v)", filepath.Base(p), err))
			}
			continue
		}
		rep.Segments++
		rep.BytesRead += int64(len(data))
		remaining -= int64(len(data))
		if cut {
			rep.Truncated = true
			rep.Notes = append(rep.Notes, filepath.Base(p)+" read from its tail only (size bound)")
		}
		lines := bytes.Split(data, []byte{'\n'})
		decoded, bad, nonEmpty := 0, 0, 0
		var seg []T
		for i := len(lines) - 1; i >= 0; i-- {
			line := bytes.TrimSpace(lines[i])
			if len(line) == 0 {
				continue
			}
			nonEmpty++
			var v T
			if json.Unmarshal(line, &v) != nil {
				bad++
				continue
			}
			decoded++
			seg = append(seg, v)
		}
		if nonEmpty > 0 && decoded == 0 {
			rep.Notes = append(rep.Notes, filepath.Base(p)+" is corrupt, skipped and left unmodified")
			rep.Skipped += bad
			continue
		}
		if bad > 0 {
			rep.Skipped += bad
			rep.Notes = append(rep.Notes, fmt.Sprintf("%s: %d unreadable line(s) skipped", filepath.Base(p), bad))
		}
		out = append(out, seg...)
		if b.MaxRecords > 0 && len(out) > b.MaxRecords {
			out = out[:b.MaxRecords]
			rep.Truncated = true
		}
	}
	return out, rep
}

// Receipts reads receipts for a live receipts.jsonl path plus its archives.
func Receipts[T any](live string, b Bounds) ([]T, Report) {
	return Read[T](ReceiptPaths(live), b)
}

// readTail reads at most max bytes from the end of a regular file, dropping a
// partial first line when it cut. It only opens read-only.
func readTail(path string, max int64) ([]byte, bool, error) {
	if li, err := os.Lstat(path); err != nil {
		return nil, false, err
	} else if !li.Mode().IsRegular() {
		return nil, false, fmt.Errorf("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("not a regular file")
	}
	cut := info.Size() > max
	if cut {
		if _, err := f.Seek(info.Size()-max, io.SeekStart); err != nil {
			return nil, false, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, max))
	if err != nil {
		return nil, false, err
	}
	if cut {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	return data, cut, nil
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
