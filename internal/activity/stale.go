package activity

import "time"

// StaleRunWindow is the default project-news staleness window
// (Mission: m-6719091c): a finished RUN event older than this is dropped
// from Project News by default, rather than repeating the same stale
// completion indefinitely on a project nobody has touched in weeks.
const StaleRunWindow = 7 * 24 * time.Hour

// DropStaleRuns removes RUN events at or before cutoff. Only KindRun is
// affected -- commits/checks/deploys carry their own meaning regardless of
// age and are left alone, matching the committee audit's specific "run
// rows" finding. Order is preserved; returns the kept events plus how many
// were dropped, so a caller can DISCLOSE the count (see
// contract.ProjectNewsResponse.StaleRunsDropped) rather than silently
// shrinking the feed.
func DropStaleRuns(events []Event, cutoff time.Time) (kept []Event, dropped int) {
	kept = make([]Event, 0, len(events))
	for _, e := range events {
		if e.Kind == KindRun && !e.TS.After(cutoff) {
			dropped++
			continue
		}
		kept = append(kept, e)
	}
	return kept, dropped
}
