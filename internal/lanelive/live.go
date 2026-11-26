// Package lanelive derives chat liveness from verified session activity.
package lanelive

import (
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
)

// DefaultMinutes is the default for lane_live_minutes.
const DefaultMinutes = 20

// Window returns the configured liveness duration or the default for an
// unset or unrepresentable value.
func Window(minutes int) time.Duration {
	const maxMinutes = (1<<63 - 1) / time.Minute
	if minutes <= 0 || time.Duration(minutes) > maxMinutes {
		minutes = DefaultMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// Activity is the busy state and latest recorded turn of the exact chat session.
// Squadron progress beats never enter this observation.
type Activity struct {
	Busy        bool
	LastTurnEnd time.Time
}

// Observe gathers activity only from ledger rows of the recorded session whose
// process identity is verified. Delivery addresses are irrelevant to liveness.
func Observe(sessionID string, lanes []chatlanes.Entry, processMatches func(int, string) bool) Activity {
	var result Activity
	if sessionID == "" {
		return result
	}
	for _, lane := range lanes {
		if lane.SessionID == nil || *lane.SessionID != sessionID ||
			!laneid.MatchesProcess(lane, processMatches) {
			continue
		}
		result.Busy = result.Busy || lane.State == chatlanes.StateBusy
		if lane.LastTurnEnd != nil {
			ended, err := time.Parse(time.RFC3339, *lane.LastTurnEnd)
			if err == nil && ended.After(result.LastTurnEnd) {
				result.LastTurnEnd = ended
			}
		}
	}
	return result
}

// Live reports whether the verified chat is busy or completed a turn within
// window. Zero and future turn times supply no evidence of activity.
func (a Activity) Live(now time.Time, window time.Duration) bool {
	age := now.Sub(a.LastTurnEnd)
	return a.Busy || (!a.LastTurnEnd.IsZero() && age >= 0 && age <= window)
}
