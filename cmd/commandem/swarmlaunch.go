package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// swarmSpec is what a launch verb (conduct, orchestrate, recipe broadcast,
// swarm run) knows about the swarm it is starting. It is passed down to the
// shared fan-out core, which creates the record once worker routing has been
// resolved, and links the resulting launch back here so the caller can attach
// the integrate synthesis afterwards. A nil *swarmSpec means "not a swarm"
// (unstamped), which keeps every existing caller and test unchanged.
type swarmSpec struct {
	origin swarm.Origin
	name   string
	goal   string
	id     string // from the hidden --swarm-id (a detached child reusing its parent's id); "" mints
	launch *swarmLaunch

	template *swarm.TemplateRef // optional validated source supplied by a template caller
	// leader is the 1-based roster position of the squad leader; 0 means none.
	leader int
	// poolReasons is the model-pool choice line per roster position (empty
	// where no tier was resolved). Recorded on the swarm worker and squadron
	// member by beginSwarm.
	poolReasons []string
	// briefs is the delivered Orders per roster position (nil entries where
	// none were sent); beginSwarm stores each text and stamps its id.
	briefs      []*deliveredOrders
	missionRefs map[string]string
}

// swarmLaunch is one live launch's handle on its record. Record updates
// after creation are best-effort: the durable link is the swarm_id stamped on
// every AgentRun, so a failed record write warns and never stops a worker.
type swarmLaunch struct {
	mu          sync.RWMutex // protects assignment mapping while added workers arrive
	st          *swarm.Store
	id          string
	workers     []string   // assignment index -> roster worker id
	caps        swarm.Caps // the caps every worker is launched with
	teamMu      sync.Mutex
	teams       map[string]string // project -> squadron for this launch
	title       string
	missionRefs map[string]string // immutable validated refs by project
}

// newSwarmSpec builds the spec from a launch verb's --name and hidden
// --swarm-id flags. goal is the swarm's stated goal (the conduct goal, the
// broadcast goal, or a "recipe: <name>" label).
func newSwarmSpec(origin swarm.Origin, name, id, goal string) *swarmSpec {
	return &swarmSpec{origin: origin, name: strings.TrimSpace(name), id: strings.TrimSpace(id), goal: goal}
}

// beginSwarm creates the record (status launching, every worker pending, plan
// revision over the confirmed roster, launcher = this process) and links it to
// spec. It is called AFTER confirmation and never on a dry-run. A failure is
// returned so the caller FAILS CLOSED: an unattended fan-out whose swarm-wide
// brake (`kill --swarm`) cannot find it must not start.
func beginSwarm(spec *swarmSpec, roster []swarm.Worker, caps swarm.Caps, verify string) (*swarmLaunch, error) {
	if spec == nil {
		return nil, nil
	}
	now := time.Now().UTC()
	s := swarm.New(spec.origin, spec.goal, now)
	if spec.id != "" {
		if !swarm.IsID(spec.id) {
			return nil, fmt.Errorf("--swarm-id %q is not a swarm id", spec.id)
		}
		s.ID = spec.id
	}
	s.Name = spec.name
	if spec.template != nil {
		ref := *spec.template
		s.Template = &ref
	}
	s.Caps = caps
	authorized := caps
	s.AuthorizedCaps = &authorized
	s.Verify = verify
	pid := os.Getpid()
	s.Launcher = &swarm.Proc{PID: pid, ProcStarted: agents.ProcLstart(pid)}
	l := &swarmLaunch{st: swarm.Open(), id: s.ID, caps: caps}
	for i, w := range roster {
		if spec.leader > 0 && i == spec.leader-1 {
			w.Leader = true
		}
		if w.Verify == "" {
			w.Verify = verify
		}
		if i < len(spec.poolReasons) {
			w.PoolReason = spec.poolReasons[i]
		}
		if i < len(spec.briefs) && spec.briefs[i] != nil {
			w.BriefID = saveDeliveredOrders(spec.briefs[i], w.Project, now)
		}
		added, err := s.AddWorker(w, "launcher", now)
		if err != nil {
			return nil, fmt.Errorf("swarm roster: %w", err)
		}
		l.workers = append(l.workers, added.ID)
	}
	s.PlanRevision = swarm.PlanRevision(s.Workers)
	if err := l.st.Create(s); err != nil {
		return nil, fmt.Errorf("create swarm record: %w", err)
	}
	spec.launch = l
	if len(s.Workers) > 1 {
		l.teams = make(map[string]string)
		l.missionRefs = spec.missionRefs
		l.title = s.Name
		if l.title == "" {
			l.title = "Squadron " + s.ID
		}
		for _, w := range s.Workers {
			l.squadronFor(w.Project, now)
		}
	}
	fmt.Fprintf(os.Stderr, "commandem: swarm %s (%d worker(s)) -- stop it with `commandem kill --swarm %s`\n", s.ID, len(s.Workers), s.ID)
	return l, nil
}

// swarmID is the launch's id, or "" for an unstamped launch.
func (l *swarmLaunch) swarmID() string {
	if l == nil {
		return ""
	}
	return l.id
}

// workerFor maps an assignment index to its roster worker id ("" if none).
func (l *swarmLaunch) workerFor(i int) string {
	if l == nil {
		return ""
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if i < 0 || i >= len(l.workers) {
		return ""
	}
	return l.workers[i]
}

// nextPending reloads the live roster. Original and already dispatched workers
// are excluded even while their durable state is still pending.
func (l *swarmLaunch) nextPending(dispatched func(string) bool) (swarm.Worker, bool) {
	if l == nil {
		return swarm.Worker{}, false
	}
	s, err := l.st.Load(l.id)
	if err != nil || s.StopRequested != nil {
		return swarm.Worker{}, false
	}
	l.mu.RLock()
	known := make(map[string]bool, len(l.workers))
	for _, id := range l.workers {
		known[id] = true
	}
	l.mu.RUnlock()
	for _, w := range s.Workers {
		if w.State != swarm.WorkerPending || known[w.ID] || (dispatched != nil && dispatched(w.ID)) {
			continue
		}
		if w.Verify == "" {
			w.Verify = s.Verify
		}
		return w, true
	}
	return swarm.Worker{}, false
}

// addAssignment extends the mapping before the pulled task can launch.
func (l *swarmLaunch) addAssignment(id string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.workers = append(l.workers, id)
	return len(l.workers) // SubTask IDs are one-based assignment positions.
}

// shouldLaunch reports whether assignment i may still start: false once the
// swarm stop was requested (`kill --swarm`) or the worker was removed. An
// unreadable record never blocks work (fail-open here is safe: kill --run and
// the global brake still apply, and the record is observability).
func (l *swarmLaunch) shouldLaunch(i int) bool {
	if l == nil {
		return true
	}
	s, err := l.st.Load(l.id)
	if err != nil {
		return true
	}
	if s.StopRequested != nil {
		return false
	}
	w := s.Worker(l.workerFor(i))
	return w == nil || w.State == swarm.WorkerPending
}

func (l *swarmLaunch) update(what string, fn func(*swarm.Swarm) error) {
	if l == nil {
		return
	}
	if err := l.st.Update(l.id, fn); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: warning: swarm %s: %s not recorded (%v)\n", l.id, what, err)
	}
}

// launched links assignment i's worker to its run.
func (l *swarmLaunch) launched(i int, runID string) {
	wid := l.workerFor(i)
	if wid == "" {
		return
	}
	var recorded swarm.Caps
	var worker swarm.Worker
	stopped := false
	l.update("worker launch", func(s *swarm.Swarm) error {
		recorded = s.Caps
		if existing := s.Worker(wid); existing != nil {
			worker = *existing
		}
		if s.StopRequested != nil || worker.State == swarm.WorkerRemoved {
			stopped = true
			return nil
		}
		return s.MarkLaunched(wid, runID, "", time.Now())
	})
	if stopped {
		// The owner can stop a worker between the initial check and run
		// registration. Mark that exact run terminal before the launcher
		// tries to persist its next active update or spawn the provider.
		if err := l.stopLateRun(wid, runID); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: swarm %s: could not stop late run %s: %v\n", l.id, runID, err)
		}
		return
	}
	if worker.State == swarm.WorkerPending {
		l.recordSquadronWorker(worker, runID, "", time.Now())
	}
	// `swarm budget` without --worker changes the record's caps "for pending
	// workers", but the launcher hands every worker the launch-time caps. A
	// worker that starts after such a change gets the new values as a per-run
	// override, which the Caps hook applies from its first turn.
	o := agents.CapsOverride{Actor: "launcher"}
	if recorded.MaxTurns > 0 && recorded.MaxTurns != l.caps.MaxTurns {
		o.MaxTurns = recorded.MaxTurns
	}
	if recorded.MaxBudgetUSD > 0 && recorded.MaxBudgetUSD != l.caps.MaxBudgetUSD {
		o.MaxBudgetUSD = recorded.MaxBudgetUSD
	}
	if runID != "" && (o.MaxTurns > 0 || o.MaxBudgetUSD > 0) {
		if err := agents.WriteCapsOverride(runID, o); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: swarm %s: pending caps change not applied to %s (%v)\n", l.id, runID, err)
		}
	}
}

func (l *swarmLaunch) stopLateRun(workerID, runID string) error {
	runs, err := agents.LoadStore()
	if err != nil {
		return err
	}
	run := runs.GetRun(runID)
	if run == nil || run.SwarmID != l.id || run.SwarmWorker != workerID {
		return fmt.Errorf("run is not registered to this swarm worker")
	}
	if !killInFlight(run.Phase) {
		return nil
	}
	stopped := *run
	stopped.Phase, stopped.Err, stopped.EndedAt = agents.Killed, "swarm stopped before launch", time.Now().UTC()
	if err := runs.PutRun(&stopped); err != nil && !errors.Is(err, agents.ErrTerminalRun) {
		return err
	}
	return nil
}

// finished snapshots assignment i's outcome (receipts roll over at 500 lines,
// so the swarm keeps what its workers produced) and its branch.
func (l *swarmLaunch) finished(i int, r orchestrate.SubResult, phase string, now time.Time) {
	wid := l.workerFor(i)
	if wid == "" {
		return
	}
	var worker swarm.Worker
	l.update("worker outcome", func(s *swarm.Swarm) error {
		w := s.Worker(wid)
		if w == nil {
			return swarm.ErrNoWorker
		}
		if w.State == swarm.WorkerPending && r.RunID != "" {
			// The launch link write was lost; the run id still identifies it.
			_ = s.MarkLaunched(wid, r.RunID, "", now)
		}
		if w.State == swarm.WorkerPending && r.RunID == "" && r.Reason == "error" {
			// The launcher TRIED this worker but it failed before any run
			// existed (an added worker whose project no longer resolves, a
			// refused run-store write). Record it as launched-without-run with
			// a failed outcome: left pending, the swarm would derive
			// (owner request) once the launcher exits, telling the owner the work
			// never started when it actually failed. A stop/removal skip
			// (reason "stopped"/"skipped") stays pending on purpose.
			_ = s.MarkLaunched(wid, "", "", now)
		}
		if w.State != swarm.WorkerLaunched {
			return nil // never launched (stopped/removed first): nothing to snapshot
		}
		if r.Branch != "" {
			w.Branch = r.Branch
		}
		worker = *w
		return s.RecordOutcome(wid, swarm.Outcome{
			Phase: phase, Reason: r.Reason, Err: r.Err, CostUSD: r.CostUSD, Turns: r.Turns,
			Graded: r.Graded, GradeDetail: r.GradeDetail, DiffStat: r.DiffStat,
		}, "launcher", now)
	})
	if worker.ID != "" {
		l.recordSquadronWorker(worker, r.RunID, phase, now)
	}
}

// close records the derived status once the launcher is done launching (the
// launcher counts as gone: any still-pending worker can never start now) and
// stamps EndedAt when that status is terminal.
func (l *swarmLaunch) close(lookup swarm.Lookup) {
	terminal := false
	l.update("final status", func(s *swarm.Swarm) error {
		s.Status = swarm.Derive(s, lookup, false)
		terminal = s.Status.Terminal()
		if terminal && s.EndedAt == nil {
			at := time.Now().UTC()
			s.EndedAt = &at
		}
		return nil
	})
	if terminal {
		l.closeSquadrons(time.Now())
	}
}

// setSynthesis attaches the integrate synthesis to the swarm the spec
// launched. A nil spec or an unlaunched spec is a no-op.
func (spec *swarmSpec) setSynthesis(text string) {
	if spec == nil || spec.launch == nil || strings.TrimSpace(text) == "" {
		return
	}
	spec.launch.update("synthesis", func(s *swarm.Swarm) error {
		s.SetSynthesis(text, "launcher", time.Now())
		return nil
	})
}

// swarmIDOf is the spec's launched swarm id ("" when unstamped or not yet
// launched), for --json results.
func (spec *swarmSpec) swarmIDOf() string {
	if spec == nil {
		return ""
	}
	return spec.launch.swarmID()
}

// runPhaseLookup backs swarm.Derive/ComputeVerdict with the agent store.
func runPhaseLookup(store *agents.Store) swarm.Lookup {
	return func(id string) (string, bool) {
		if store == nil || id == "" {
			return "", false
		}
		r := store.GetRun(id)
		if r == nil {
			return "", false
		}
		return string(r.Phase), true
	}
}

// killSwarmMembers is `kill --swarm <ref>`: request the swarm stop (so its
// launcher stops starting pending workers), then mark every in-flight member
// run Killed through the SAME targeted path as `kill --run` -- no SIGTERM to
// the shared launcher pid; each worker halts at its next turn boundary.
// Returns the swarm and how many runs it killed.
func killSwarmMembers(store *agents.Store, ref string, now time.Time) (*swarm.Swarm, int, error) {
	st := swarm.Open()
	s, err := st.Resolve(ref)
	if err != nil {
		return nil, 0, err
	}
	if err := st.Update(s.ID, func(sw *swarm.Swarm) error { sw.RequestStop("owner", now); return nil }); err != nil {
		// The brake must still engage on the runs even if the record write
		// fails (e.g. a newer-schema record): report, then keep going.
		fmt.Fprintf(os.Stderr, "commandem: warning: swarm %s stop not recorded (%v); killing its runs anyway\n", s.ID, err)
	}
	killed, err := markSwarmRunsKilled(store, st, s.ID, "", "killed via commandem kill --swarm", now)
	return s, killed, err
}

// markSwarmRunsKilled uses the existing per-run brake without signaling the
// launcher. A project filter preserves workers on sibling project Squadrons.
func markSwarmRunsKilled(store *agents.Store, st *swarm.Store, id, project, reason string, now time.Time) (int, error) {
	killed := 0
	var killedWorkers []string
	for _, r := range store.ListRuns() {
		if r.SwarmID != id || (project != "" && r.Project != project) || !killInFlight(r.Phase) {
			continue
		}
		r.Phase = agents.Killed
		r.Err = reason
		r.EndedAt = now
		if err := store.PutRun(r); err != nil {
			if errors.Is(err, agents.ErrTerminalRun) {
				continue
			}
			return killed, fmt.Errorf("persist kill of %s: %w", r.RunID, err)
		}
		killed++
		killedWorkers = append(killedWorkers, r.SwarmWorker)
	}
	if len(killedWorkers) > 0 {
		_ = st.Update(id, func(sw *swarm.Swarm) error {
			for _, w := range killedWorkers {
				sw.AppendEvent(swarm.Event{At: now, Kind: swarm.EventWorkerKilled, Worker: w, Actor: "owner"})
			}
			return nil
		})
	}
	return killed, nil
}

// fleetRunPhase is a finished worker's phase: the run record's when present
// (it already reflects a kill that won the race), else the same mapping
// finishFleetRun applies to the result reason.
func fleetRunPhase(store *agents.Store, r orchestrate.SubResult) string {
	if store != nil && r.RunID != "" {
		if rec := store.GetRun(r.RunID); rec != nil {
			return string(rec.Phase)
		}
	}
	switch r.Reason {
	case "error", "quota_exhausted", "read-only-diverged", "read-only-check-error", "stopped":
		return string(agents.Failed)
	default:
		return string(agents.Done)
	}
}
