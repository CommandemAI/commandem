package operation

import "time"

// DeriveStageStatus computes one stage's StageStatus purely from its own
// persisted lanes and Integration -- never from operation-level ordering
// context ("ready" is Derive/StageDisplayStatuses' job: a stage alone cannot
// know whether an earlier stage has cleared the way for it).
//
// P1 ships no dispatch (P2) or integrator (P4) yet, so in practice every
// lane the planner builds starts -- and stays -- LanePlanned, and every
// stage derives Pending until a later phase starts writing
// Dispatched/Integrated lane states and Integration records. The logic below
// is written against the FULL vocabulary now so this function's shape does
// not change once P2/P4 start producing those states; only new code paths
// get exercised.
func DeriveStageStatus(g *Stage) StageStatus {
	if len(g.Lanes) == 0 {
		return StagePending
	}
	allSkipped := true
	for _, l := range g.Lanes {
		if l.State != LaneSkipped {
			allSkipped = false
			break
		}
	}
	if allSkipped {
		return StageSkipped
	}
	if g.Integration != nil {
		switch g.Integration.Status {
		case "passed":
			return StageDone
		case "partial", "failed", "conflict":
			return StageDegraded
		case "awaiting_review":
			return StageAwaitingReview
		case "running":
			return StageIntegrating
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
		return StageDone
	case dispatched > 0:
		return StageRunning
	case g.DispatchedAt != nil:
		return StageDispatching
	default:
		return StagePending
	}
}

// StageDisplayStatuses returns the per-stage status IN EXECUTION ORDER, with
// "ready" resolved from operation-level context: a Pending stage whose every
// earlier stage is Done or Skipped is shown Ready (eligible to dispatch now)
// rather than Pending (blocked behind an earlier stage). This is the only
// place ordering context enters -- DeriveStageStatus itself stays pure per
// stage, matching swarm's "status is derived, never trusted" discipline one
// level up.
func StageDisplayStatuses(c *Operation) []StageStatus {
	out := make([]StageStatus, len(c.Stages))
	unblocked := true
	for i := range c.Stages {
		gs := DeriveStageStatus(&c.Stages[i])
		if gs == StagePending && unblocked {
			gs = StageReady
		}
		out[i] = gs
		if gs != StageDone && gs != StageSkipped {
			unblocked = false
		}
	}
	return out
}

// ReadyStages returns the indices of stages StageDisplayStatuses reports
// Ready right now -- the stage(s) a scheduler tick (P5) would consider
// dispatching next, and what the dry-run renderer highlights.
func ReadyStages(c *Operation) []int {
	var out []int
	for i, gs := range StageDisplayStatuses(c) {
		if gs == StageReady {
			out = append(out, i)
		}
	}
	return out
}

// Derive computes the operation LIFECYCLE Status from its stages, mirroring
// swarm.Derive one level up (the operation runner design note (internal) section 3.3).
// Pure: no I/O, no swarm/agents lookup needed in P1 because nothing has
// dispatched yet -- a stage's state is read entirely from what the planner
// (or, from P2 on, the scheduler) already wrote into the record. This is the
// function the "a restart survives from disk alone" doctrine rests on: call
// it again after a fresh Store.Load and the answer is identical, because
// nothing it reads lives only in process memory.
//
// A draft operation (never authorized via the future `operation start
// --execute`) is never auto-transitioned by Derive -- a draft's own stored
// Status is definitive until the owner authorizes it, mirroring "a swarm
// never starts itself."
func Derive(c *Operation, now time.Time) Status {
	if c.Status == StatusDraft {
		return StatusDraft
	}

	statuses := make([]StageStatus, len(c.Stages))
	for i := range c.Stages {
		statuses[i] = DeriveStageStatus(&c.Stages[i])
	}

	activeIndex := -1
	for i, gs := range statuses {
		if gs == StageDispatching || gs == StageRunning || gs == StageIntegrating {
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
		if gs != StageDone && gs != StageSkipped {
			allDone = false
		}
		// StageAwaitingReview folds into the SAME operation-level StatusDegraded
		// bucket as a real failure: both mean "the plan is not moving and needs
		// you," which is the honest top-line summary even though the per-stage
		// StageStatus (what `op status`/`op report` actually shows per stage)
		// keeps the finer distinction between "something broke" and "a manual
		// `op integrate` is owed."
		if gs == StageDegraded || gs == StageAwaitingReview {
			anyDegraded = true
		}
	}
	// Paused is checked only once nothing is in flight (pause is graceful:
	// "finish the active stage, dispatch nothing new", so an in-flight stage
	// still reports Running above until it actually finishes) AND only when
	// there is still something left to pause -- an already-finished plan
	// reports Finished regardless of a stale PausedAt (nothing to resume
	// into).
	switch {
	case allDone:
		return StatusFinished
	case c.PausedAt != nil:
		return StatusPaused
	case anyDegraded:
		// activeTerminal is true here (we returned above otherwise), so by
		// construction no stage after the degraded one is running -- the
		// design's "with no stage after it running" qualifier always holds
		// at this point in the branch.
		return StatusDegraded
	default:
		return StatusScheduled
	}
}
