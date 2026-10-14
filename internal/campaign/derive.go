package campaign

import "time"

// DeriveGroupStatus computes one group's GroupStatus purely from its own
// persisted lanes and Integration -- never from campaign-level ordering
// context ("ready" is Derive/GroupDisplayStatuses' job: a group alone cannot
// know whether an earlier group has cleared the way for it).
//
// P1 ships no dispatch (P2) or integrator (P4) yet, so in practice every
// lane the planner builds starts -- and stays -- LanePlanned, and every
// group derives Pending until a later phase starts writing
// Dispatched/Integrated lane states and Integration records. The logic below
// is written against the FULL vocabulary now so this function's shape does
// not change once P2/P4 start producing those states; only new code paths
// get exercised.
func DeriveGroupStatus(g *Group) GroupStatus {
	if len(g.Lanes) == 0 {
		return GroupPending
	}
	allSkipped := true
	for _, l := range g.Lanes {
		if l.State != LaneSkipped {
			allSkipped = false
			break
		}
	}
	if allSkipped {
		return GroupSkipped
	}
	if g.Integration != nil {
		switch g.Integration.Status {
		case "passed":
			return GroupDone
		case "partial", "failed", "conflict":
			return GroupDegraded
		case "running":
			return GroupIntegrating
		}
	}
	dispatched, integrated, skipped := 0, 0, 0
	for _, l := range g.Lanes {
		switch l.State {
		case LaneDispatched:
			dispatched++
		case LaneIntegrated:
			integrated++
		case LaneSkipped:
			skipped++
		}
	}
	switch {
	case integrated+skipped == len(g.Lanes) && integrated > 0:
		return GroupDone
	case dispatched > 0:
		return GroupRunning
	case g.DispatchedAt != nil:
		return GroupDispatching
	default:
		return GroupPending
	}
}

// GroupDisplayStatuses returns the per-group status IN EXECUTION ORDER, with
// "ready" resolved from campaign-level context: a Pending group whose every
// earlier group is Done or Skipped is shown Ready (eligible to dispatch now)
// rather than Pending (blocked behind an earlier group). This is the only
// place ordering context enters -- DeriveGroupStatus itself stays pure per
// group, matching swarm's "status is derived, never trusted" discipline one
// level up.
func GroupDisplayStatuses(c *Campaign) []GroupStatus {
	out := make([]GroupStatus, len(c.Groups))
	unblocked := true
	for i := range c.Groups {
		gs := DeriveGroupStatus(&c.Groups[i])
		if gs == GroupPending && unblocked {
			gs = GroupReady
		}
		out[i] = gs
		if gs != GroupDone && gs != GroupSkipped {
			unblocked = false
		}
	}
	return out
}

// ReadyGroups returns the indices of groups GroupDisplayStatuses reports
// Ready right now -- the group(s) a scheduler tick (P5) would consider
// dispatching next, and what the dry-run renderer highlights.
func ReadyGroups(c *Campaign) []int {
	var out []int
	for i, gs := range GroupDisplayStatuses(c) {
		if gs == GroupReady {
			out = append(out, i)
		}
	}
	return out
}

// Derive computes the campaign LIFECYCLE Status from its groups, mirroring
// swarm.Derive one level up (docs/design-campaign-runner.md section 3.3).
// Pure: no I/O, no swarm/agents lookup needed in P1 because nothing has
// dispatched yet -- a group's state is read entirely from what the planner
// (or, from P2 on, the scheduler) already wrote into the record. This is the
// function the "a restart survives from disk alone" doctrine rests on: call
// it again after a fresh Store.Load and the answer is identical, because
// nothing it reads lives only in process memory.
//
// A draft campaign (never authorized via the future `campaign start
// --execute`) is never auto-transitioned by Derive -- a draft's own stored
// Status is definitive until the owner authorizes it, mirroring "a swarm
// never starts itself."
func Derive(c *Campaign, now time.Time) Status {
	if c.Status == StatusDraft {
		return StatusDraft
	}

	statuses := make([]GroupStatus, len(c.Groups))
	for i := range c.Groups {
		statuses[i] = DeriveGroupStatus(&c.Groups[i])
	}

	activeIndex := -1
	for i, gs := range statuses {
		if gs == GroupDispatching || gs == GroupRunning || gs == GroupIntegrating {
			activeIndex = i
		}
	}
	activeTerminal := activeIndex == -1

	switch {
	case c.KillRequested != nil:
		if activeTerminal {
			return StatusStopped
		}
		return StatusStopping
	case c.StopRequested != nil:
		if activeTerminal {
			return StatusStopped
		}
		return StatusStopping
	}

	if !activeTerminal {
		return StatusRunning
	}

	allDone := true
	anyDegraded := false
	for _, gs := range statuses {
		if gs != GroupDone && gs != GroupSkipped {
			allDone = false
		}
		if gs == GroupDegraded {
			anyDegraded = true
		}
	}
	switch {
	case allDone:
		return StatusFinished
	case anyDegraded:
		// activeTerminal is true here (we returned above otherwise), so by
		// construction no group after the degraded one is running -- the
		// design's "with no group after it running" qualifier always holds
		// at this point in the branch.
		return StatusDegraded
	default:
		return StatusScheduled
	}
}
