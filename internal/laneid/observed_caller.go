package laneid

import (
	"fmt"
	"os"
	"runtime"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

// ObservedCallerLane reads raw lane namespace and process evidence together.
// A nil row with no error indicates a complete observation found no chat
// ancestor. Invalid or ambiguous evidence must not permit a terminal fallback.
func ObservedCallerLane(ledger string) (*chatlanes.Entry, error) {
	snapshot, err := chatlanes.Read(ledger)
	if err != nil || snapshot.SourceStatus != chatlanes.SourceAvailable || len(snapshot.Warnings) != 0 {
		return nil, fmt.Errorf("chat lane ledger is unavailable or incomplete")
	}
	var rows map[int]processRow
	if runtime.GOOS == "darwin" {
		rows = observeDarwinRows()
	} else {
		rows = observePSRows()
	}
	ancestors, complete := completeProcessAncestry(rows, os.Getpid())
	if !complete {
		return nil, fmt.Errorf("caller process ancestry is unavailable")
	}
	for _, ancestor := range ancestors {
		var found *chatlanes.Entry
		for i := range snapshot.Lanes {
			lane := &snapshot.Lanes[i]
			if !MatchesProcess(*lane, func(pid int, birth string) bool {
				return pid == ancestor.pid && sameProcessBirth(birth, ancestor.birth)
			}) {
				continue
			}
			if found != nil {
				return nil, fmt.Errorf("caller chat lane is ambiguous")
			}
			found = lane
		}
		if found != nil {
			return found, nil
		}
	}
	return nil, nil
}

// Owner fallback requires a chain to PID 1. A missing parent, truncated
// chain or unusable start time is not evidence that the caller is a terminal.
func completeProcessAncestry(rows map[int]processRow, caller int) ([]processAncestor, bool) {
	row, exists := rows[caller]
	if !exists || row.birth == "" {
		return nil, false
	}
	chain := processAncestorsFromRows(rows, caller)
	if len(chain) > 0 {
		row = rows[chain[len(chain)-1].pid]
	}
	return chain, row.ppid == 1
}
