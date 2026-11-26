package wblease

import (
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/lanelive"
)

// Unknown describes a view without a lease or usable Git facts. It is outside
// the six modeled lease states returned by AllStates.
const Unknown State = "unknown"

// AbandonAfter is the minimum age evidence needed to distinguish old
// unattended work from a recently stale slot. Abandoned slots can hold work.
const AbandonAfter = 24 * time.Hour

// GitFacts is the observed subset of Git state needed to derive a lease view.
// Missing marks a vanished worktree whose counts no longer describe its branch.
type GitFacts struct {
	Head           string
	Ahead, Behind  int
	Dirty, Missing bool
}

// LaneObservation supplies stored chat activity and the process identity check
// needed to verify a ledger row. A nil ProcessMatches leaves absence unverified.
// Zero LiveMinutes uses the shared F2 default.
type LaneObservation struct {
	Entries        []chatlanes.Entry
	ProcessMatches func(int, string) bool
	LiveMinutes    int
	// AbsenceUnknown marks an incomplete ledger. Verified positive activity
	// can still establish liveness, but a missing observation cannot age work.
	AbsenceUnknown bool
}

// View combines a lease's reported fields and read-time observations. Its
// lifecycle state belongs to the view and never enters the persisted Lease.
type View struct {
	State    State
	Owner    Owner
	Task     string
	Mission  string
	Squadron string
	Blocked  string

	Age         time.Duration
	Git         *GitFacts
	SessionLive bool
	// IdleFor is time since the last verified turn, or nil when unobserved.
	IdleFor *time.Duration
}

// Derive reads the exact recorded chat session and the supplied Git facts.
// A sub-agent uses its parent session when one is recorded.
func Derive(lease *Lease, git *GitFacts, lane LaneObservation, now time.Time) View {
	v := View{State: Unknown}
	if git != nil {
		observedGit := *git
		v.Git = &observedGit
	}
	if lease == nil {
		return v
	}
	v.Owner = lease.Owner
	v.Task, v.Mission, v.Squadron, v.Blocked = lease.Task, lease.Mission, lease.Squadron, lease.Blocked
	taken, _ := parseUTC(lease.TakenAt)
	if !taken.IsZero() && taken.Before(now) {
		v.Age = now.Sub(taken)
	}

	session := lease.Owner.ParentSession
	if session == "" {
		session = lease.Owner.SessionID
	}
	activity := lanelive.Observe(session, lane.Entries, lane.ProcessMatches)
	v.SessionLive = activity.Live(now, lanelive.Window(lane.LiveMinutes))
	if !activity.LastTurnEnd.IsZero() && !activity.LastTurnEnd.After(now) {
		idle := now.Sub(activity.LastTurnEnd)
		v.IdleFor = &idle
	}

	if v.Git != nil && !v.Git.Missing && v.Git.Ahead >= 0 && v.Git.Behind >= 0 {
		agedAbsence := !v.SessionLive && !lane.AbsenceUnknown && lane.ProcessMatches != nil &&
			oldAbsence(taken, lease.UpdatedAt, activity.LastTurnEnd, now)
		v.State = deriveState(*v.Git, v.SessionLive, lane.AbsenceUnknown, agedAbsence, v.Blocked)
	}
	return v
}

// oldAbsence uses the later of the verified turn and the persisted lease
// update. A status update can defer abandonment without establishing liveness.
func oldAbsence(taken time.Time, update string, lastTurn, now time.Time) bool {
	updated, err := parseUTC(update)
	if err != nil || taken.IsZero() || updated.Before(taken) || updated.After(now) || lastTurn.After(now) {
		return false
	}
	if lastTurn.After(updated) {
		updated = lastTurn
	}
	return now.Sub(updated) > AbandonAfter
}

func deriveState(git GitFacts, sessionLive, absenceUnknown, agedAbsence bool, blocked string) State {
	switch {
	case !git.Dirty && git.Ahead == 0:
		// The slot has no work outside trunk even when trunk has advanced.
		return Landed
	case !sessionLive && absenceUnknown:
		return Unknown
	case !sessionLive && agedAbsence:
		return Abandoned
	case !sessionLive:
		return Stale
	case blocked != "":
		return Blocked
	case !git.Dirty:
		// Clean ahead work is ready in Git terms. Review evidence is separate.
		return Ready
	default:
		return Active
	}
}
