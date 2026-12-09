package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/i18n"
	"github.com/CommandemAI/commandem/internal/process"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/spf13/cobra"
)

// cmdKill is the hard kill switch for the 15b runtime. It lands
// BEFORE the runner exists, by design: nothing unattended may run
// until there is a tested way to stop it.
//
//	commandem kill                emergency stop: write the runner stop
//	                            sentinel + SIGTERM every in-flight
//	                            worker, mark those runs killed.
//	commandem kill --all          same as no-arg (explicit form).
//	commandem kill <pattern>      targeted: kill that project's
//	                            in-flight run (no global sentinel).
//	commandem kill --run <id>     targeted: kill exactly that run.
//	commandem kill --clear        remove the stop sentinel so a runner
//	                            may start again (kills nothing).
//
// The stop sentinel is the load-bearing brake: a looping runner that
// is mid-task and unreachable by signal still halts because it checks
// the sentinel each tick. Queued runs are NOT discarded by a kill -
// the queue is the user's; the sentinel just stops it being drained.
func cmdKill(cmd *cobra.Command, args []string) int {
	all, _ := cmd.Flags().GetBool("all")
	runID, _ := cmd.Flags().GetString("run")
	clear, _ := cmd.Flags().GetBool("clear")
	swarmRef, _ := cmd.Flags().GetString("swarm")

	if clear {
		if err := agents.ClearStop(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: clear stop sentinel: %v\n", err)
			return 1
		}
		fmt.Println("commandem: runner stop sentinel cleared - `commandem runner` may start again.")
		return 0
	}

	// Kill-through to a remote Outpost node: a namespaced run id `<node>:<id>`
	// is stopped over that node's own web API (POST /api/dispatch {kill})
	// instead of locally. A local run id (`<unix>-<hex>`) can NEVER contain the
	// ':' separator, so a namespaced id is unambiguously remote -- if the node
	// isn't registered it's an error, NOT a silent fall-through to a local kill
	// that would match nothing and falsely report "killed 0" with exit 0.
	if runID != "" {
		if nodeName, localID, ok := fleet.SplitRunID(runID); ok {
			n, found := fleet.FindNode(nodeName)
			if !found {
				fmt.Fprintf(os.Stderr, "commandem: no fleet node %q registered for run %s (see `commandem fleet ls`).\n", nodeName, runID)
				return 1
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			// Managed Agents surface (M3, design-agent-builder.md section
			// 5.2 "Approve and kill"): localID here is a SESSION id, not an
			// Outpost run id, and it is stopped over internal/managedagents
			// instead of the node dispatch protocol.
			if n.IsManaged() {
				if err := killManagedSession(ctx, n, localID); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: kill managed session %s on %q: %v\n", localID, nodeName, err)
					return 1
				}
				fmt.Printf("commandem: interrupted and archived managed session %s on %q.\n", localID, nodeName)
				return 0
			}
			if err := fleet.KillRemote(ctx, n, localID); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: kill run %s on node %q: %v\n", localID, nodeName, err)
				return 1
			}
			fmt.Printf("commandem: sent kill for run %s to fleet node %q.\n", localID, nodeName)
			return 0
		}
	}

	// Swarm-wide brake (Mission 771): `kill --swarm <id|prefix|name>` stops one
	// swarm -- it requests the swarm stop (its launcher starts no more pending
	// workers) and marks every in-flight member Killed through the same
	// targeted path as --run. Surgical, so it never sets the global sentinel.
	if swarmRef != "" {
		if runID != "" || len(args) > 0 || all {
			fmt.Fprintln(os.Stderr, "commandem: --swarm cannot be combined with --run, --all or a project pattern.")
			return 2
		}
		store, err := agents.LoadStore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
		}
		sw, killed, err := killSwarmMembers(store, swarmRef, time.Now().UTC())
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: kill --swarm: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: squadron %s: stop requested; killed %d run(s). Workers halt at their next turn boundary.\n", sw.ID, killed)
		remote := 0
		for _, w := range sw.Workers {
			if w.Surface != "" && w.Surface != "local" && w.State == swarm.WorkerLaunched {
				remote++
			}
		}
		if remote > 0 {
			fmt.Printf("commandem: note: %d worker(s) run on fleet nodes and are NOT stopped here -- use `commandem kill --run <node>:<id>`.\n", remote)
		}
		return 0
	}

	targeted := runID != "" || len(args) == 1

	// Engage the brake FIRST for an emergency (non-targeted) stop, BEFORE
	// loading or reaping anything. The stop sentinel is the load-bearing
	// brake (a looping runner checks it each tick); writing it before
	// LoadStore means a corrupt agents.json -- or any failure in the
	// reaping path below -- cannot prevent the runner from halting. The
	// sentinel is a bare file write with no dependency on store
	// parseability. A targeted kill (--run / <pattern>) is a surgical
	// stop, not an emergency, so it does not set the global sentinel.
	if !targeted {
		if err := agents.RequestStop(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write stop sentinel: %v\n", err)
			return 1
		}
	}

	store, err := agents.LoadStore()
	if err != nil {
		// For a non-targeted kill the sentinel is already set, so the
		// runner WILL halt; we just couldn't load the store to reap
		// in-flight worker pids. Report and exit non-zero, but the brake
		// is engaged.
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		if !targeted {
			fmt.Fprintln(os.Stderr, "commandem: stop sentinel is set; the runner will halt even though reaping failed.")
		}
		return 1
	}
	// Reconcile first so a run whose worker is already gone is shown
	// as failed, not falsely "killed" by us.
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}

	now := time.Now().UTC()

	// Selector for which runs this invocation kills.
	var sel func(r *agents.AgentRun) bool
	switch {
	case runID != "":
		sel = func(r *agents.AgentRun) bool { return r.RunID == runID }
	case len(args) == 1:
		cfg, code := resolveConfig(args[0])
		if cfg == nil {
			return code
		}
		sel = func(r *agents.AgentRun) bool { return r.Project == cfg.Name }
	default: // no arg or --all: everything in-flight
		_ = all
		sel = func(r *agents.AgentRun) bool { return true }
	}

	killed := 0
	for _, r := range store.ListRuns() {
		if !killInFlight(r.Phase) || !sel(r) {
			continue
		}
		if killShouldSignal(r, targeted) {
			// Best-effort: the process may already be gone (reconcile
			// would have caught a dead one; this covers the live case).
			if err := process.Signal(r.PID, syscall.SIGTERM); err != nil && runtime.GOOS == "windows" {
				fmt.Fprintf(os.Stderr, "commandem: kill worker: %v\n", err)
				return 1
			}
		} else if targeted && r.PID > 0 {
			fmt.Println(i18n.T("kill.fleet_worker", r.RunID))
		}
		r.Phase = agents.Killed
		r.Err = "killed via commandem kill"
		r.EndedAt = now
		if err := store.PutRun(r); err != nil {
			if errors.Is(err, agents.ErrTerminalRun) {
				// Raced: the run reached a terminal phase (e.g. its worker
				// finished Done) between our ListRuns snapshot and the
				// locked write. Nothing left to kill; not a failure.
				continue
			}
			fmt.Fprintf(os.Stderr, "commandem: persist kill of %s: %v\n", r.RunID, err)
			return 1
		}
		killed++
	}

	// The non-targeted stop sentinel was already written up front (the
	// brake engages before any reaping). Here we just report the result.
	if !targeted {
		fmt.Printf("commandem: stop sentinel set; killed %d in-flight run(s). "+
			"`commandem kill --clear` to allow the runner again.\n", killed)
		// Honesty: the emergency brake is Mac-LOCAL (the sentinel + the local
		// SIGTERMs). Runs on remote fleet nodes are NOT stopped by it, so don't
		// let "killed N" imply a fleet-wide halt.
		if nodes, _ := fleet.List(); len(nodes) > 0 {
			fmt.Printf("commandem: note: %d fleet node(s) are NOT affected -- stop a "+
				"remote run with `commandem kill --run <node>:<id>` (ids in `commandem queue`).\n", len(nodes))
		}
		return 0
	}
	fmt.Printf("commandem: killed %d run(s).\n", killed)
	return 0
}

// killShouldSignal decides whether killing this run may SIGTERM its recorded
// pid. Fleet workers (conduct/orchestrate) all carry the SHARED parent
// process's pid -- signaling it on a TARGETED kill (--run <id> or a project
// pattern) would cancel the parent's context and take down every sibling
// worker, not the one the user aimed at. So a targeted kill of a fleet run
// only marks it Killed; the worker's between-turns halt poll stops exactly
// that worker at its next turn boundary. The untargeted emergency brake
// (bare kill / --all) still signals everything, fleet parent included --
// that IS the intent there.
//
// Recipe broadcast workers ("recipe") share the parent pid exactly like
// conduct/orchestrate ones, and so does every swarm-stamped worker; before
// Mission 771 a targeted kill of ONE recipe worker SIGTERMed the whole fan-out
// (Defect B).
func killShouldSignal(r *agents.AgentRun, targeted bool) bool {
	if r.PID <= 0 {
		return false
	}
	if targeted && (r.SwarmID != "" || r.Kind == "conduct" || r.Kind == "orchestrate" || r.Kind == "recipe") {
		return false
	}
	return true
}

// killInFlight is the phase set a kill may stop.
func killInFlight(p agents.Phase) bool {
	return p == agents.Queued || p == agents.Planning || p == agents.Executing || p == agents.WaitingQuota || p == agents.AwaitingContextReview
}
