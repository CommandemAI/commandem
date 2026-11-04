package approvals

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	maxApprovalFiles     = 256
	maxApprovalFileBytes = 64 << 10
	psTimeout            = 2 * time.Second
)

// Stats says what a read-only listing could NOT see, so a caller can refuse to
// call the result an all-clear.
type Stats struct {
	// Unreadable counts .json files that could not be read, exceeded the
	// per-file byte bound, or did not parse.
	Unreadable int
	// PSFailed counts entries whose owner start time could not be checked
	// (ps failed or timed out). They are listed, not hidden.
	PSFailed int
	// CountCapped is true when the directory held more than maxApprovalFiles.
	CountCapped bool
}

// Incomplete reports whether the listing may be missing or over-reporting entries.
func (s Stats) Incomplete() bool { return s.Unreadable > 0 || s.PSFailed > 0 || s.CountCapped }

// psStart is the start-time probe; a var so tests can inject failure.
var psStart = psStartDefault

// ListReadOnly is List for read-only inspection of dir. See ListReadOnlyStats.
func ListReadOnly(dir string) ([]Entry, error) {
	e, _, err := ListReadOnlyStats(dir)
	return e, err
}

// ListReadOnlyStats applies the same expiry and owner-liveness filters as List
// but never unlinks anything, bounds file count/size and bounds every ps call
// with a timeout, and reports what it could not see. A missing dir is an empty,
// complete listing.
func ListReadOnlyStats(dir string) ([]Entry, Stats, error) {
	var st Stats
	if dir == "" {
		return nil, st, errors.New("approvals: could not resolve support dir")
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, st, nil
		}
		return nil, st, err
	}
	var out []Entry
	seen := 0
	for _, de := range des {
		if de.IsDir() || filepath.Ext(de.Name()) != ".json" {
			continue
		}
		if seen++; seen > maxApprovalFiles {
			st.CountCapped = true
			break
		}
		f, err := os.Open(filepath.Join(dir, de.Name()))
		if err != nil {
			st.Unreadable++
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, maxApprovalFileBytes+1))
		f.Close()
		if err != nil || len(b) > maxApprovalFileBytes {
			st.Unreadable++
			continue
		}
		var e Entry
		if json.Unmarshal(b, &e) != nil || e.ID == "" {
			st.Unreadable++
			continue
		}
		if !e.ExpiresAt.IsZero() && !time.Now().Before(e.ExpiresAt) {
			continue
		}
		if !pidAlive(e.OwnerPID) {
			continue
		}
		if e.ProcStarted != "" {
			ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
			got, perr := psStart(ctx, e.OwnerPID)
			cancel()
			switch {
			case perr != nil || got == "":
				// Cannot disprove the owner: keep the entry and say so.
				st.PSFailed++
			case got != e.ProcStarted:
				continue // pid reused by another process
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, st, nil
}
