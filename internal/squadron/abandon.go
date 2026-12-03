package squadron

import (
	"fmt"
	"strings"
	"time"
)

// AbandonGrace is added to the member's stale threshold before a silent lane
// counts as abandoned, so a lane between long tool calls is never closed over.
const AbandonGrace = 30 * time.Minute

// deriveAbandon decides whether a board whose lanes are all gone may close
// without a Git-verified landing (the landed path is deriveAutoClose), and
// whether a silent coordinator alone needs attention instead.
//
// A member counts as gone when it left, reported done, or is silent past
// threshold plus AbandonGrace with no sign of life (recorded pid, session in
// the chat lane ledger, or a process in its workbench). Liveness must have been
// observed (ClaimInventoryKnown); an unobserved ledger is not evidence. One
// live lane keeps the board open. Closing finalizes only members with no live process.
func deriveAbandon(s *Squadron, members []MemberView, now time.Time, thr time.Duration, d Deps) (ready bool, reason, attention string) {
	if s.Standing || s.Closed() || len(members) == 0 {
		return false, "", ""
	}
	bound := thr + AbandonGrace
	// While the app is down or has just relaunched no lane can beat, so
	// silence is not evidence of abandonment until the bound has passed since
	// the quit or restart (sq-e1b1de3b, 2026-11-29).
	if d.AppDisruption != nil {
		if at := d.AppDisruption(); !at.IsZero() && now.Sub(at) < bound {
			return false, "", ""
		}
	}
	var gone []string // unsettled members that are provably abandoned
	for _, m := range members {
		if !m.Live() || m.Status == StatusDone {
			continue
		}
		if m.alive || (m.Staleness != StalenessStale && m.Staleness != StalenessDead) ||
			now.Sub(m.HeartbeatAt) < bound ||
			d.ClaimInventoryKnown == nil || !d.ClaimInventoryKnown(m.Member) {
			return false, "", ""
		}
		gone = append(gone, m.ID)
	}
	if len(gone) == 0 {
		return false, "", "" // everyone settled: the landed path decides
	}
	if len(gone) == 1 && s.CurrentCoordinator() != "" && gone[0] == s.CurrentCoordinator() {
		return false, "", fmt.Sprintf("coordinator %s has been silent past %s with every other lane finished; the board stays open until you close or resume it", s.CurrentCoordinator(), bound)
	}
	return true, fmt.Sprintf("auto-closed: %d member(s) silent past %s with no live lane (%s)", len(gone), bound, joinIDs(gone)), ""
}

func joinIDs(ids []string) string {
	return strings.Join(ids, ", ")
}

// CloseAbandoned closes the board and records why on the closed event. It
// finalizes only members with no live process (see finalizeMembers).
func (s *Squadron) CloseAbandoned(now time.Time, reason string) error {
	_, err := s.CloseAbandonedWith(now, reason, Deps{})
	return err
}

// CloseAbandonedWith is CloseAbandoned with observed liveness; it returns the
// members left running.
func (s *Squadron) CloseAbandonedWith(now time.Time, reason string, d Deps) ([]string, error) {
	if s.Closed() {
		return nil, fmt.Errorf("%w: %s", ErrClosed, s.ID)
	}
	t := now.UTC()
	s.ClosedAt = &t
	s.AddEvent(now, EventClosed, "", reason)
	return s.finalizeMembers(now, LeaveAbandoned, d), nil
}
