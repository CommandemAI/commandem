package announce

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

	"github.com/CommandemAI/commandem/internal/support"
)

// Note records are never deleted; they are archived. Before any record leaves
// a live store it is appended to a dated, append-only file under
// <support>/announce-archive/, one JSON object per line, one file per UTC day
// and store kind (receipts-YYYY-MM-DD.jsonl, staged-YYYY-MM-DD.jsonl). Nothing
// in this package removes anything from an archive, and the hot paths (List,
// ListReceipts, DeliveryStatuses) never read it.
//
// Privacy: the archive is exactly as private as the store it came from. The
// staged store holds note text, so staged archives do too (0600 file, 0700
// directory). The receipt store is content-free, so receipt archives are.

// ArchiveKind names the live store an archived record came from.
type ArchiveKind string

const (
	ArchiveStaged   ArchiveKind = "staged"
	ArchiveNamed    ArchiveKind = "named" // written by the app's named-note store
	ArchiveReceipts ArchiveKind = "receipts"
	ArchiveTrace    ArchiveKind = "trace"
)

// ArchiveReason says why a record left its live store.
type ArchiveReason string

const (
	ArchiveRouted  ArchiveReason = "routed"
	ArchiveExpired ArchiveReason = "expired"
	ArchivePruned  ArchiveReason = "pruned"
	ArchiveRotated ArchiveReason = "rotated"
)

// ArchiveEntry is one archived line. Record is the store's own bytes.
type ArchiveEntry struct {
	ArchivedAt time.Time       `json:"archived_at"`
	Reason     ArchiveReason   `json:"reason"`
	Kind       ArchiveKind     `json:"kind"`
	Record     json.RawMessage `json:"record"`
}

// ArchiveError names an archive failure. The record it concerns was NOT
// removed from its live store, so a live cap may be exceeded.
type ArchiveError struct {
	Kind ArchiveKind
	ID   string
	Err  error
}

func (e *ArchiveError) Error() string {
	return fmt.Sprintf("announce: archive %s record %q failed, record kept in live store: %v", e.Kind, e.ID, e.Err)
}
func (e *ArchiveError) Unwrap() error { return e.Err }

// ArchiveDir is the archive directory.
func ArchiveDir() string { return support.Path("announce-archive") }

func archivePath(kind ArchiveKind, at time.Time) string {
	d := ArchiveDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, fmt.Sprintf("%s-%s.jsonl", kind, at.UTC().Format("2006-01-02")))
}

// archiveRaw appends one record (its stored bytes) to the day's archive.
func archiveRaw(kind ArchiveKind, id string, reason ArchiveReason, raw []byte, now time.Time) error {
	fail := func(err error) error { return &ArchiveError{Kind: kind, ID: id, Err: err} }
	p := archivePath(kind, now)
	if p == "" {
		return fail(errors.New("could not resolve support dir"))
	}
	rec := json.RawMessage(bytes.TrimSpace(raw))
	if !json.Valid(rec) {
		// Keep unparseable bytes as evidence rather than refusing to archive.
		quoted, _ := json.Marshal(string(raw))
		rec = quoted
	}
	line, err := json.Marshal(ArchiveEntry{ArchivedAt: now.UTC(), Reason: reason, Kind: kind, Record: rec})
	if err != nil {
		return fail(err)
	}
	if err := support.GuardTestWrite(p); err != nil {
		return fail(err)
	}
	if err := appendArchiveLine(filepath.Dir(p), filepath.Base(p), append(line, '\n')); err != nil {
		return fail(err)
	}
	return nil
}

// RemoveArchived archives a staged record (note text included, 0600) and only
// then unlinks it. If the archive append fails the record stays staged and a
// *ArchiveError is returned. Missing is not an error.
func RemoveArchived(id string, reason ArchiveReason) error {
	p := recordPath(id)
	if p == "" {
		return nil
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &ArchiveError{Kind: ArchiveStaged, ID: id, Err: err}
	}
	if err := archiveRaw(ArchiveStaged, id, reason, raw, time.Now()); err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ArchiveReadWarning reports skipped oversized lines; readable siblings remain available.
// Byte offsets are zero-based, line numbers one-based. Archive bytes are untouched.
type ArchiveReadWarning struct{ Messages []string }

func (w *ArchiveReadWarning) Error() string { return strings.Join(w.Messages, "; ") }

// ReadArchive returns every readable archived entry (oldest file first) of the
// given kinds (all kinds when none given) and the count of corrupt lines it
// skipped. It never rewrites or removes anything.
func ReadArchive(kinds ...ArchiveKind) ([]ArchiveEntry, int, error) {
	d := ArchiveDir()
	if d == "" {
		return nil, 0, errors.New("announce: could not resolve support dir")
	}
	des, err := os.ReadDir(d)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	want := func(name string) bool {
		if !strings.HasSuffix(name, ".jsonl") {
			return false
		}
		if len(kinds) == 0 {
			return true
		}
		for _, k := range kinds {
			if strings.HasPrefix(name, string(k)+"-") {
				return true
			}
		}
		return false
	}
	var names []string
	for _, de := range des {
		if !de.IsDir() && want(de.Name()) {
			names = append(names, de.Name())
		}
	}
	sort.Strings(names)
	var out []ArchiveEntry
	skipped := 0
	warnings := &ArchiveReadWarning{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(d, n))
		if err != nil {
			return out, skipped, err
		}
		for offset, line := 0, 1; offset < len(b); line++ {
			start := offset
			end := len(b)
			if n := bytes.IndexByte(b[offset:], '\n'); n >= 0 {
				end = offset + n
			}
			offset = end
			if offset < len(b) {
				offset++
			}
			raw := b[start:end]
			if len(raw) > 4*1024*1024 {
				skipped++
				warnings.Messages = append(warnings.Messages, fmt.Sprintf("%s: line %d at byte %d skipped: exceeds 4 MiB archive line limit", filepath.Join(d, n), line, start))
				continue
			}
			if len(bytes.TrimSpace(raw)) == 0 {
				continue
			}
			var e ArchiveEntry
			if json.Unmarshal(raw, &e) != nil || e.Kind == "" || len(e.Record) == 0 {
				skipped++
				continue
			}
			out = append(out, e)
		}
	}
	if len(warnings.Messages) > 0 {
		return out, skipped, warnings
	}

	return out, skipped, nil
}
