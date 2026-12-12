// Package lanestart is the pure start decision for a chat lane (design:
// the lane record note (internal) section 2). It does no I/O: callers pass the lane
// state, the pending start requests and the global start count, and get back
// what to do and why. Shells enforce the result; they do not re-decide it.
package lanestart

import "sort"

// State is a lane's state.
// TODO: switch to the internal/lanerecord state type once it lands.
type State string

const (
	NeverStarted     State = "never_started"
	Idle             State = "idle"
	MidTurn          State = "mid_turn"
	AwaitingDecision State = "awaiting_decision"
	QuotaHeld        State = "quota_held"
	Stopped          State = "stopped"
	Private          State = "private"
)

// Kind is who asks for a start. Declared in precedence order, highest first.
type Kind string

const (
	OwnerAction        Kind = "owner_action"
	AdmiralBootstrap   Kind = "admiral_bootstrap"
	PlannedRecovery    Kind = "planned_recovery"
	CrashRecovery      Kind = "crash_recovery"
	NamedNoteColdStart Kind = "named_note_cold_start"
	PaneMount          Kind = "pane_mount"
)

var rank = map[Kind]int{
	OwnerAction: 6, AdmiralBootstrap: 5, PlannedRecovery: 4,
	CrashRecovery: 3, NamedNoteColdStart: 2, PaneMount: 1,
}

// Outranks reports whether k has strictly higher precedence than o.
func (k Kind) Outranks(o Kind) bool { return rank[k] > rank[o] }

// MaxConcurrentStarts is the one global cap on starts in progress.
const MaxConcurrentStarts = 3

// Request is one ask to start a lane.
type Request struct {
	Kind Kind
}

// Input is everything the decision depends on.
type Input struct {
	State    State
	Requests []Request // any order; the highest precedence decides
	// InFlight is true when this lane already has a start running or pending.
	InFlight     bool
	InFlightKind Kind
	// ActiveStarts is the global count of starts in progress, all lanes.
	ActiveStarts int
	// IdleOutsideWindow: an idle lane past the 6 h window reattaches lazily.
	IdleOutsideWindow bool
	// ContinuedThisEpisode: a mid_turn episode is continued once.
	ContinuedThisEpisode bool
}

// Action is the outcome.
type Action string

const (
	ActionStart   Action = "start"
	ActionMerge   Action = "merge"
	ActionPromote Action = "promote"
	ActionWait    Action = "wait"
	ActionSkip    Action = "skip"
)

// Named reasons. Callers record these as the lane's last_start reason.
const (
	ReasonOwnerAction           = "owner_action"
	ReasonAdmiralBootstrap      = "admiral_bootstrap"
	ReasonPlannedRecovery       = "planned_recovery"
	ReasonCrashRecovery         = "crash_recovery"
	ReasonNamedNote             = "named_note_cold_start"
	ReasonPaneMount             = "pane_mount"
	ReasonNoRequest             = "no_request"
	ReasonUnknownState          = "unknown_state"
	ReasonNeverStartedNoAuto    = "never_started_waits_for_owner_or_mount"
	ReasonIdleLazy              = "idle_outside_window_lazy"
	ReasonQuotaTimer            = "quota_held_timer_only"
	ReasonStateNever            = "state_never_auto_starts"
	ReasonMergeIntoPending      = "merge_into_pending_start"
	ReasonPromotePending        = "promote_pending_start"
	ReasonLaunchDecisionPending = "launch_decision_pending"
	ReasonStartCap              = "global_start_cap"
)

var kindReason = map[Kind]string{
	OwnerAction: ReasonOwnerAction, AdmiralBootstrap: ReasonAdmiralBootstrap,
	PlannedRecovery: ReasonPlannedRecovery, CrashRecovery: ReasonCrashRecovery,
	NamedNoteColdStart: ReasonNamedNote, PaneMount: ReasonPaneMount,
}

// Decision is the result. Continue and ShowCard describe the start's payload
// and are set only for start, merge and promote.
type Decision struct {
	Action   Action
	Reason   string
	Winner   Kind
	Continue bool // send the continuation (mid_turn, once per episode)
	ShowCard bool // show the pending decision card (awaiting_decision)
}

// Decide is pure and deterministic.
func Decide(in Input) Decision {
	if len(in.Requests) == 0 {
		return Decision{Action: ActionSkip, Reason: ReasonNoRequest}
	}
	rs := append([]Request(nil), in.Requests...)
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].Kind.Outranks(rs[j].Kind) })
	w := rs[0].Kind
	d := Decision{Winner: w}
	owner := w == OwnerAction

	// 1. State gate: may this kind start this state at all?
	switch in.State {
	case NeverStarted:
		if w != OwnerAction && w != PaneMount && w != AdmiralBootstrap {
			return d.with(ActionSkip, ReasonNeverStartedNoAuto)
		}
	case Idle:
		if in.IdleOutsideWindow && !owner && w != PaneMount {
			return d.with(ActionSkip, ReasonIdleLazy)
		}
	case MidTurn:
		d.Continue = !in.ContinuedThisEpisode
	case AwaitingDecision:
		d.ShowCard = true
	case QuotaHeld:
		if !owner {
			return d.with(ActionWait, ReasonQuotaTimer)
		}
	case Stopped, Private:
		if !owner {
			return d.with(ActionSkip, ReasonStateNever)
		}
	default:
		return d.with(ActionSkip, ReasonUnknownState)
	}

	// 2. One start in flight per lane: merge, promote or wait, never a second.
	if in.InFlight {
		switch {
		case w == PaneMount:
			return d.with(ActionWait, ReasonLaunchDecisionPending)
		case w.Outranks(in.InFlightKind):
			return d.with(ActionPromote, ReasonPromotePending)
		default:
			return d.with(ActionMerge, ReasonMergeIntoPending)
		}
	}

	// 3. Global cap; an owner action is never made to wait.
	if !owner && in.ActiveStarts >= MaxConcurrentStarts {
		return d.with(ActionWait, ReasonStartCap)
	}
	return d.with(ActionStart, kindReason[w])
}

func (d Decision) with(a Action, reason string) Decision {
	d.Action, d.Reason = a, reason
	if a == ActionSkip || a == ActionWait {
		d.Continue, d.ShowCard = false, false
	}
	return d
}
