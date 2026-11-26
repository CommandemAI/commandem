// Package laneid resolves the current delivery address of a recorded chat
// session. A cached address does not establish session identity.
package laneid

import (
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
)

// Resolve returns the one addressable, live ledger row for an exact session.
// The caller supplies the process identity check used for PID and start time.
// Missing or ambiguous sessions are unresolved.
func Resolve(sessionID string, lanes []chatlanes.Entry, processMatches func(int, string) bool) (chatlanes.Entry, bool) {
	if sessionID == "" {
		return chatlanes.Entry{}, false
	}
	var live chatlanes.Entry
	for _, lane := range lanes {
		if lane.SessionID == nil || *lane.SessionID != sessionID ||
			lane.Address == nil || !announce.ValidLaneAddress(*lane.Address) ||
			!MatchesProcess(lane, processMatches) {
			continue
		}
		if live.Address != nil {
			return chatlanes.Entry{}, false
		}
		live = lane
	}
	return live, live.Address != nil
}

// MatchesProcess checks a row's recorded process identity. It does not infer
// activity from heartbeat, turn age, or the row's display state.
func MatchesProcess(lane chatlanes.Entry, processMatches func(int, string) bool) bool {
	if lane.PID == nil || *lane.PID <= 0 || lane.Lstart == nil || *lane.Lstart == "" || processMatches == nil {
		return false
	}
	pid := int(*lane.PID)
	return int64(pid) == *lane.PID && processMatches(pid, *lane.Lstart)
}
