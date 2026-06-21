package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/agents"
)

// cmdKill is the hard kill switch for the 15b runtime. It lands
// BEFORE the runner exists, by design: nothing unattended may run
// until there is a tested way to stop it.
//
//	polaris kill                emergency stop: write the runner stop
//	                            sentinel + SIGTERM every in-flight
//	                            worker, mark those runs killed.
//	polaris kill --all          same as no-arg (explicit form).
//	polaris kill <pattern>      targeted: kill that project's
//	                            in-flight run (no global sentinel).
//	polaris kill --run <id>     targeted: kill exactly that run.
//	polaris kill --clear        remove the stop sentinel so a runner
//	                            may start again (kills nothing).
//
// The stop sentinel is the load-bearing brake: a looping runner that
// is mid-task and unreachable by signal still halts because it checks
// the sentinel each tick. Queued runs are NOT discarded by a kill -
// the queue is the user's; the sentinel just stops it being drained.
func cmdKill(args []string) int {
	flagSet := flag.NewFlagSet("kill", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris kill [--all | <pattern> | --run <id> | --clear]")
		fmt.Fprintln(flagSet.Output(),
			"  Emergency-stop the agent runtime. No arg = stop everything.")
		flagSet.PrintDefaults()
	}
	all := flagSet.Bool("all", false, "stop everything (default when no pattern given)")
	runID := flagSet.String("run", "", "kill exactly this run id")
	clear := flagSet.Bool("clear", false, "remove the stop sentinel (kills nothing)")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *clear {
		if err := agents.ClearStop(); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: clear stop sentinel: %v\n", err)
			return 1
		}
		fmt.Println("polaris: runner stop sentinel cleared - `polaris runner` may start again.")
		return 0
	}

	rest := flagSet.Args()
	targeted := *runID != "" || len(rest) == 1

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
			fmt.Fprintf(os.Stderr, "polaris: write stop sentinel: %v\n", err)
			return 1
		}
	}

	store, err := agents.LoadStore()
	if err != nil {
		// For a non-targeted kill the sentinel is already set, so the
		// runner WILL halt; we just couldn't load the store to reap
		// in-flight worker pids. Report and exit non-zero, but the brake
		// is engaged.
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		if !targeted {
			fmt.Fprintln(os.Stderr, "polaris: stop sentinel is set; the runner will halt even though reaping failed.")
		}
		return 1
	}
	// Reconcile first so a run whose worker is already gone is shown
	// as failed, not falsely "killed" by us.
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}

	now := time.Now().UTC()

	// Selector for which runs this invocation kills.
	var sel func(r *agents.AgentRun) bool
	switch {
	case *runID != "":
		sel = func(r *agents.AgentRun) bool { return r.RunID == *runID }
	case len(rest) == 1:
		cfg, code := resolveConfig(rest[0])
		if cfg == nil {
			return code
		}
		sel = func(r *agents.AgentRun) bool { return r.Project == cfg.Name }
	default: // no arg or --all: everything in-flight
		_ = *all
		sel = func(r *agents.AgentRun) bool { return true }
	}

	inFlight := func(p agents.Phase) bool {
		return p == agents.Queued || p == agents.Planning || p == agents.Executing
	}
	killed := 0
	for _, r := range store.ListRuns() {
		if !inFlight(r.Phase) || !sel(r) {
			continue
		}
		if r.PID > 0 {
			// Best-effort: the process may already be gone (reconcile
			// would have caught a dead one; this covers the live case).
			_ = syscall.Kill(r.PID, syscall.SIGTERM)
		}
		r.Phase = agents.Killed
		r.Err = "killed via polaris kill"
		r.EndedAt = now
		if err := store.PutRun(r); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: persist kill of %s: %v\n", r.RunID, err)
			return 1
		}
		killed++
	}

	// The non-targeted stop sentinel was already written up front (the
	// brake engages before any reaping). Here we just report the result.
	if !targeted {
		fmt.Printf("polaris: stop sentinel set; killed %d in-flight run(s). "+
			"`polaris kill --clear` to allow the runner again.\n", killed)
		return 0
	}
	fmt.Printf("polaris: killed %d run(s).\n", killed)
	return 0
}
