package wblease

import (
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/lanelive"
)

// Unknown describes a view without a lease or usable Git facts. It is outside
// the six modeled lease states returned by AllStates.
const Unknown State = "unknown"

// GitFacts is the observed subset of Git state needed to derive a lease view.
// Missing marks a vanished worktree whose counts no longer describe its branch.
type GitFacts struct {
	Head           string
	Ahead, Behind  int
	Dirty, Missing bool
}

// LaneObservation supplies stored chat activity and the process identity check
// needed to verify a ledger row. Zero LiveMinutes uses the shared F2 default.
type LaneObservation struct {
	Entries        []chatlanes.Entry
	ProcessMatches func(int, string) bool
	LiveMinutes    int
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
	if taken, err := parseUTC(lease.TakenAt); err == nil && taken.Before(now) {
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
		v.State = deriveState(*v.Git, v.SessionLive, v.Blocked)
	}
	return v
}

func deriveState(git GitFacts, sessionLive bool, blocked string) State {
	hasWork := git.Dirty || git.Ahead > 0
	switch {
	case !hasWork && git.Behind == 0:
		// A clean slot at trunk wins over an older block or activity report.
		return Landed
	case !hasWork && sessionLive:
		// A clean slot behind trunk can be refreshed for its live owner.
		return Ready
	case !hasWork:
		return Abandoned
	case !sessionLive:
		// Preserve the block reason in the view, but surface unattended work.
		return Stale
	case blocked != "":
		return Blocked
	default:
		return Active
	}
}
