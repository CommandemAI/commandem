package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/agents"
)

// approveRuns is the aggregated-approval surface for runner-produced
// AgentRuns: execute every awaiting-approval run (--all) or exactly
// one (--run <id>), serially, with write permission. The dry-run
// gate holds: only awaiting-approval runs are eligible - a queued or
// already-executed run is refused, nothing executes that wasn't
// planned and explicitly approved here.
func approveRuns(all bool, runID string) int {
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}

	var targets []*agents.AgentRun
	switch {
	case runID != "":
		r := store.GetRun(runID)
		if r == nil {
			fmt.Fprintf(os.Stderr, "polaris: no run %q.\n", runID)
			return 1
		}
		if r.Phase != agents.AwaitingApproval {
			fmt.Fprintf(os.Stderr,
				"polaris: run %s is %q, not 'awaiting-approval' - refused.\n",
				runID, r.Phase)
			return 1
		}
		targets = []*agents.AgentRun{r}
	default: // --all
		targets = store.RunsByPhase(agents.AwaitingApproval)
		if len(targets) == 0 {
			fmt.Println("polaris: nothing awaiting approval.")
			return 0
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	ok, failed := 0, 0
	for _, r := range targets {
		if ctx.Err() != nil {
			fmt.Fprintln(os.Stderr, "polaris: interrupted - remaining runs left awaiting-approval.")
			break
		}
		fmt.Printf("polaris: executing run %s (%s, write permission)...\n", r.RunID, r.Project)
		if err := executeRun(ctx, store, r); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: run %s failed: %v\n", r.RunID, err)
			failed++
			continue
		}
		ok++
		fmt.Printf("polaris: run %s -> done (review the diff; push is yours).\n", r.RunID)
	}
	fmt.Printf("polaris: approved %d, failed %d.\n", ok, failed)
	if failed > 0 {
		return 1
	}
	return 0
}

// executeRun runs one awaiting-approval AgentRun with write
// permission. Phase transitions are committed BEFORE the spawn
// (crash-safe, the polaris-next discipline); RiskyToolDenylist
// applies inside agents.Execute exactly as everywhere else.
func executeRun(ctx context.Context, store *agents.Store, r *agents.AgentRun) error {
	cfg := projectByName(r.Project)
	if cfg == nil {
		r.Phase = agents.Failed
		r.Err = "project no longer in registry"
		r.EndedAt = time.Now().UTC()
		_ = store.PutRun(r) // best-effort; already returning failure
		return fmt.Errorf("execute failed: %s", r.Err)
	}
	r.Phase = agents.Executing
	r.PID = os.Getpid()
	r.ProcStarted = agents.ProcLstart(os.Getpid())
	r.StartedAt = time.Now().UTC()
	if err := store.PutRun(r); err != nil {
		return err
	}
	out, xerr := agents.Execute(ctx, cfg.WorkingDir, r.Task, r.Model, r.Effort, resolveMemLimit(cfg))
	r.EndedAt = time.Now().UTC()
	if xerr != nil {
		r.Phase = agents.Failed
		r.Err = xerr.Error()
		_ = store.PutRun(r) // best-effort; execute error returned below
		return xerr
	}
	r.Phase = agents.Done
	r.Err = ""
	r.Plan = r.Plan + "\n\n--- executed ---\n" + out
	return store.PutRun(r)
}

// cmdEnqueue records a cross-project agent task as a queued AgentRun.
// It NEVER spawns claude - it is pure durable state, the safe
// foundation of the 15b runtime. `polaris runner` (a later, opt-in
// verb) is what actually executes queued runs; until then this is a
// durable cross-project agent todo and nothing autonomous happens.
func cmdEnqueue(args []string) int {
	flagSet := flag.NewFlagSet("enqueue", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris enqueue [--mode M] [--model M] [--effort E] <pattern> <task...>")
		fmt.Fprintln(flagSet.Output(),
			"  Records a queued agent task. Does NOT run it - `polaris runner` does.")
		flagSet.PrintDefaults()
	}
	flagSet.String("mode", "plan",
		"claude --mode the runner will use (plan|acceptEdits|dontAsk|bypassPermissions|default)")
	model := flagSet.String("model", "", "claude model (empty = default)")
	effort := flagSet.String("effort", "", "claude effort (low|medium|high; empty = default)")
	force := flagSet.Bool("force", false,
		"enqueue even if the project's checks are failing")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	// Three-tier: explicit --mode > preference > hardcoded "plan".
	mode := resolveMode(flagSet, "plan")
	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr,
			"polaris: invalid --mode %q (plan|acceptEdits|dontAsk|bypassPermissions|default).\n", mode)
		return 2
	}
	rest := flagSet.Args()
	if len(rest) < 2 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris enqueue [--mode M] <pattern> <task...>")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}
	if err := checkHealthy(cfg.Name, *force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	task := strings.Join(rest[1:], " ")

	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       task,
		Mode:       mode,
		Model:      *model,
		Effort:     *effort,
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
	}
	if err := store.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: enqueue failed: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: queued %s for %s (mode %s, run %s).\n",
		shorten(task, 60), cfg.Name, mode, r.RunID)
	fmt.Println("polaris: inspect with `polaris queue`; nothing runs until `polaris runner`.")
	return 0
}

// cmdQueue lists every AgentRun across projects, grouped by phase
// (the aggregated review surface). Read-only.
func cmdQueue(args []string) int {
	flagSet := flag.NewFlagSet("queue", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(), "Usage: polaris queue [--json] [--prune]")
		flagSet.PrintDefaults()
	}
	jsonOut := flagSet.Bool("json", false, "machine-readable JSON")
	prune := flagSet.Bool("prune", false,
		"drop terminal runs (done/failed/killed) - in-flight kept - then list")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}
	if *prune {
		// Reconcile ran first, so a crashed in-flight run is already
		// failed and thus prunable here.
		n, perr := store.PruneTerminalRuns()
		if perr != nil {
			fmt.Fprintf(os.Stderr, "polaris: prune failed: %v\n", perr)
			return 1
		}
		fmt.Printf("polaris: pruned %d terminal run(s) (done/failed/killed).\n", n)
		// fall through to list what remains
	}
	runs := store.ListRuns()
	sort.Slice(runs, func(i, j int) bool {
		return runs[i].EnqueuedAt.Before(runs[j].EnqueuedAt)
	})

	if *jsonOut {
		out, err := json.MarshalIndent(runs, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}
	if len(runs) == 0 {
		fmt.Println("polaris: no agent runs queued. `polaris enqueue <project> <task>` to add one.")
		return 0
	}
	// Group by phase, ordered queued -> in-flight -> terminal.
	order := []agents.Phase{
		agents.Queued, agents.Planning, agents.AwaitingApproval,
		agents.Executing, agents.Done, agents.Failed, agents.Killed,
	}
	byPhase := map[agents.Phase][]*agents.AgentRun{}
	for _, r := range runs {
		byPhase[r.Phase] = append(byPhase[r.Phase], r)
	}
	for _, ph := range order {
		group := byPhase[ph]
		if len(group) == 0 {
			continue
		}
		fmt.Printf("\n%s (%d)\n", strings.ToUpper(string(ph)), len(group))
		for _, r := range group {
			fmt.Printf("  %s  %-16s  %s\n",
				r.RunID, r.Project, shorten(r.Task, 70))
		}
	}
	return 0
}

// shorten trims s to n runes with an ellipsis, single-lined.
func shorten(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n-1]) + "..."
}
