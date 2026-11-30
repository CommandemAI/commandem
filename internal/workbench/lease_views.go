package workbench

import (
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/wblease"
)

// LeaseViews supplies the observations shared by workbench lease projections.
type LeaseViews struct {
	leases wblease.Store
	lane   wblease.LaneObservation
	now    time.Time
}

// NewLeaseViews uses one ledger, liveness setting and clock instant for the
// entire view. A partial ledger can supply positive evidence for a verified
// row but cannot establish the absence of activity.
func NewLeaseViews(leases wblease.Store, ledger chatlanes.Snapshot, processMatches func(int, string) bool, liveMinutes int, now time.Time) LeaseViews {
	return LeaseViews{
		leases: leases, now: now,
		lane: wblease.LaneObservation{
			Entries: ledger.Lanes, ProcessMatches: processMatches, LiveMinutes: liveMinutes,
			AbsenceUnknown: processMatches == nil || incompleteLaneActivity(ledger),
		},
	}
}

func incompleteLaneActivity(ledger chatlanes.Snapshot) bool {
	if ledger.SourceStatus != chatlanes.SourceAvailable {
		return true
	}
	for _, warning := range ledger.Warnings {
		switch warning.Field {
		case "", "session_id", "pid", "lstart", "state", "last_turn_end":
			return true
		}
	}
	return false
}

// Read projects one slot through the shared derivation. If the lease cannot be
// read, it returns an unknown lease view alongside the error and Git facts.
func (s LeaseViews) Read(project, slot string, git *wblease.GitFacts) (*wblease.Lease, wblease.View, error) {
	lease, err := s.leases.Read(Slugify(project), project, slot)
	if err != nil && git != nil {
		// An unreadable or newer lease is not an absent one: never call the
		// slot free on its Git facts alone.
		g := *git
		g.Busy, g.BusyKnown = false, false
		git = &g
	}
	return lease, wblease.Derive(lease, git, s.lane, s.now), err
}
