package swarm

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Lookup returns the live phase of a run id (agents.Phase as a string) and
// whether the run is known. Injected so Derive/ComputeVerdict stay pure: the
// CLI backs it with agents.json (plus fleet node runs), tests with a map.
type Lookup func(runID string) (phase string, ok bool)

// isTerminalPhase mirrors agents' terminal set (done/failed/killed).
func isTerminalPhase(p string) bool {
	return p == string(agents.Done) || p == string(agents.Failed) || p == string(agents.Killed)
}

// workerPhase resolves a launched worker's phase: the live run when known,
// else its Outcome snapshot, else "" (the run record is gone and nothing was
// snapshotted -- counted terminal, never a pass, so a lost run cannot hold a
// swarm "running" forever or inflate its verdict).
func workerPhase(w Worker, lookup Lookup) (phase string, terminal bool) {
	if lookup != nil {
		if p, ok := lookup(w.RunID); ok {
			return p, isTerminalPhase(p)
		}
	}
	if w.Outcome != nil {
		return w.Outcome.Phase, true
	}
	return "", true
}

// Derive computes the lifecycle Status from the roster and member runs. Rules
// (the swarms workspace design note (internal) section 2.3):
//
//  1. stop requested: stopping while any launched worker is non-terminal,
//     else stopped (pending workers never start after a stop);
//  2. any launched worker non-terminal: running;
//  3. pending workers and a live launcher: launching if nothing launched yet,
//     else running;
//  4. pending workers (or an empty roster) and a dead launcher: abandoned --
//     nothing can ever start them;
//  5. otherwise finished.
func Derive(s *Swarm, lookup Lookup, launcherAlive bool) Status {
	launched, inFlight, pending := 0, 0, 0
	for _, w := range s.Workers {
		switch w.State {
		case WorkerRemoved:
			continue
		case WorkerPending:
			pending++
		case WorkerLaunched:
			launched++
			if _, terminal := workerPhase(w, lookup); !terminal {
				inFlight++
			}
		}
	}
	switch {
	case s.StopRequested != nil:
		if inFlight > 0 {
			return StatusStopping
		}
		return StatusStopped
	case inFlight > 0:
		return StatusRunning
	case (pending > 0 || launched == 0) && launcherAlive:
		if launched == 0 {
			return StatusLaunching
		}
		return StatusRunning
	case pending > 0 || launched == 0:
		return StatusAbandoned
	default:
		return StatusFinished
	}
}

// WorkerPassed reports whether a launched worker delivered: its run is done,
// a completion was ACCEPTED, its branch did not grade fail, and its verify gate
// did not accept a no-op. An ungraded done (no check_command) passes; the
// report labels it ungraded.
//
// "Done" alone is not delivery: a run that hit its turn or budget cap is moved
// to the done phase too (finishFleetRun), yet nothing accepted its work. So a
// known stop reason must be an accepted completion -- "verified" when the
// worker declared a verify gate (a bare sentinel cannot bypass the gate), else
// "sentinel"/"verified"/"until". Found by the S17 smoke harness: without a
// check_command grading the branch, a worker whose gate rejected every claim
// would otherwise have counted as a pass. A done run with no outcome
// snapshot, or with no recorded stop reason, carries no evidence of an
// accepted completion and is NOT a pass (the report counts it unverified).
func WorkerPassed(w Worker, phase string) bool {
	if w.State != WorkerLaunched || phase != string(agents.Done) {
		return false
	}
	if w.Outcome == nil {
		// No snapshot (a launcher crash before RecordOutcome, a lost write)
		// is no evidence of an accepted completion: unverified, not a pass.
		return false
	}
	if w.Outcome.Graded == "fail" || w.Outcome.VacuousVerify {
		return false
	}
	switch r := w.Outcome.Reason; {
	case r == "":
		return false // no recorded stop reason: unverified, not a pass
	case strings.TrimSpace(w.Verify) != "":
		return r == "verified" || r == "until"
	default:
		return r == "verified" || r == "sentinel" || r == "until"
	}
}

// ComputeVerdict grades a swarm. Incomplete while the lifecycle is not
// terminal; otherwise every non-removed worker counts -- a pending worker that
// never ran is an undelivered part of the job, not an absent one.
func ComputeVerdict(s *Swarm, status Status, lookup Lookup) Verdict {
	if !status.Terminal() {
		return VerdictIncomplete
	}
	counted, passed := 0, 0
	for _, w := range s.Workers {
		if w.State == WorkerRemoved {
			continue
		}
		counted++
		if w.State != WorkerLaunched {
			continue
		}
		phase, _ := workerPhase(w, lookup)
		if WorkerPassed(w, phase) {
			passed++
		}
	}
	switch {
	case counted > 0 && passed == counted:
		return VerdictPass
	case passed == 0:
		return VerdictFail
	default:
		return VerdictPartial
	}
}
