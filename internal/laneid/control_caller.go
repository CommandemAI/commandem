package laneid

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

// ControlCaller is one process and lane-ledger observation. It does not prove
// a caller's authority. Receivers must supply a PID obtained from their own
// transport, never a PID carried by caller-supplied request data.
type ControlCaller struct {
	Lane                   *chatlanes.Entry
	RecordedParentVerified bool
	UntrackedCommandem     bool
	rows                   map[int]processRow
	lanes                  []chatlanes.Entry
}

// ObserveControlCaller collects complete ancestry before a lane-control
// decision. The same process evidence verifies both the caller's lane and the
// live target of its registered name.
func ObserveControlCaller(ledger string, callerPID int) (ControlCaller, error) {
	snapshot, err := chatlanes.Read(ledger)
	if err != nil || snapshot.SourceStatus != chatlanes.SourceAvailable || len(snapshot.Warnings) != 0 {
		return ControlCaller{}, fmt.Errorf("chat lane ledger is unavailable or incomplete")
	}
	var rows map[int]processRow
	if runtime.GOOS == "darwin" {
		rows = observeDarwinRows()
	} else {
		rows = observePSRowsWithName(true)
	}
	return controlCallerFrom(rows, snapshot.Lanes, callerPID)
}

func controlCallerFrom(rows map[int]processRow, lanes []chatlanes.Entry, callerPID int) (ControlCaller, error) {
	ancestors, complete := completeProcessAncestry(rows, callerPID)
	if !complete {
		return ControlCaller{}, fmt.Errorf("caller process ancestry is unavailable")
	}
	result := ControlCaller{rows: rows, lanes: lanes}
	for _, ancestor := range ancestors {
		name := rows[ancestor.pid].name
		if name == "" {
			return ControlCaller{}, fmt.Errorf("caller process ancestry is incomplete")
		}
		for i := range lanes {
			if !MatchesProcess(lanes[i], func(pid int, birth string) bool {
				return pid == ancestor.pid && sameProcessBirth(birth, ancestor.birth)
			}) {
				continue
			}
			if result.Lane != nil {
				return ControlCaller{}, fmt.Errorf("caller chat lane is ambiguous")
			}
			result.Lane = &lanes[i]
		}
		if result.Lane != nil {
			owner := result.Lane.OwnerPID
			if owner != nil && result.Lane.OwnerLstart != nil && *owner > 1 &&
				int64(rows[ancestor.pid].ppid) == *owner {
				result.RecordedParentVerified = sameProcessBirth(*result.Lane.OwnerLstart, rows[int(*owner)].birth)
			}
			return result, nil
		}
		if strings.EqualFold(filepath.Base(name), "commandem") {
			result.UntrackedCommandem = true
		}
	}
	return result, nil
}

// ResolveLiveKey resolves against the same process snapshot used for caller
// ancestry, so a second read cannot silently supply a replacement process.
func (o ControlCaller) ResolveLiveKey(key string) (chatlanes.Entry, bool) {
	return ResolveKey(key, o.lanes, func(pid int, birth string) bool {
		return sameProcessBirth(birth, o.rows[pid].birth)
	})
}
