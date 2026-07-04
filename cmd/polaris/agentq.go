package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/registry"
	claudesrc "github.com/example-org/private-repo/internal/sources/claude"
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
	out, _, xerr := agents.Execute(ctx, cfg.WorkingDir, r.Task, r.Mode, r.Model, r.Effort, resolveMemLimit(cfg))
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
func cmdEnqueue(cmd *cobra.Command, args []string) int {
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	force, _ := cmd.Flags().GetBool("force")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")
	verifyCmd, _ := cmd.Flags().GetString("verify")

	mode := resolveModeCobra(cmd, "plan")
	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr,
			"polaris: invalid --mode %q (%s).\n", mode, agents.ModesHelp())
		return 2
	}

	// --tag/--group stage the SAME task for every matching project (no <pattern>
	// positional then; all args are the task). Plan-only, so it spends nothing
	// until you start the runner.
	if tag != "" || group != "" {
		if len(args) < 1 {
			fmt.Fprintln(os.Stderr, "polaris: usage: polaris enqueue --group <g> <task...>")
			return 2
		}
		return enqueueMany(tag, group, strings.Join(args, " "), mode, model, effort, force)
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris enqueue [--mode M] <pattern> <task...> (or --tag/--group <task...>)")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	task := strings.Join(args[1:], " ")

	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       task,
		Mode:       mode,
		Model:      model,
		Effort:     effort,
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
		VerifyCmd:  verifyCmd,
	}
	if err := agentStore.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: enqueue failed: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: queued %s for %s (mode %s, run %s).\n",
		shorten(task, 60), cfg.Name, mode, r.RunID)
	fmt.Println("polaris: inspect with `polaris queue`; nothing runs until `polaris runner`.")
	return 0
}

// enqueueMany stages the same plan-only task for every project matching the
// tag/group filter -- the "queue work for the whole group" path. Still
// plan-only: nothing executes until the runner is started.
func enqueueMany(tag, group, task, mode, model, effort string, force bool) int {
	set, err := projectsMatchingTagGroup(tag, group)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if len(set) == 0 {
		fmt.Println("polaris: no projects match the filter.")
		return 0
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)

	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}

	queued := 0
	for _, name := range names {
		if err := checkHealthy(name, force); err != nil {
			fmt.Fprintf(os.Stderr, "polaris:   skip %s: %v\n", name, err)
			continue
		}
		r := &agents.AgentRun{
			RunID:      agents.NewRunID(),
			Project:    name,
			Task:       task,
			Mode:       mode,
			Model:      model,
			Effort:     effort,
			Phase:      agents.Queued,
			Unattended: true,
			EnqueuedAt: time.Now().UTC(),
		}
		if err := agentStore.PutRun(r); err != nil {
			fmt.Fprintf(os.Stderr, "polaris:   skip %s: %v\n", name, err)
			continue
		}
		queued++
		fmt.Printf("polaris: queued for %s (mode %s, run %s).\n", name, mode, r.RunID)
	}
	fmt.Printf("polaris: queued %d task(s). `polaris queue` to review; nothing runs until `polaris runner`.\n", queued)
	return 0
}

// cmdQueue lists every AgentRun across projects, grouped by phase
// (the aggregated review surface). Read-only.
func cmdQueue(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	prune, _ := cmd.Flags().GetBool("prune")
	watch, _ := cmd.Flags().GetBool("watch")
	showReceipts, _ := cmd.Flags().GetBool("receipts")

	if showReceipts {
		return printReceipts(jsonOut)
	}
	if watch {
		return watchQueue()
	}
	return queueOnce(jsonOut, prune)
}

// queueOnce loads + renders the agent run queue a single time (the body of the
// non-watch path; the --watch loop re-invokes it each tick).
func queueOnce(jsonOut, prune bool) int {
	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}
	if prune {
		// Reconcile ran first, so a crashed in-flight run is already
		// failed and thus prunable here.
		n, perr := agentStore.PruneTerminalRuns()
		if perr != nil {
			fmt.Fprintf(os.Stderr, "polaris: prune failed: %v\n", perr)
			return 1
		}
		fmt.Printf("polaris: pruned %d terminal run(s) (done/failed/killed).\n", n)
		// fall through to list what remains
	}
	runs := agentStore.ListRuns()
	sort.Slice(runs, func(i, j int) bool {
		return runs[i].EnqueuedAt.Before(runs[j].EnqueuedAt)
	})

	if jsonOut {
		// Enrich in-flight runs with a plain live-activity line so the app's
		// agents view can show what the agent is doing now, not just its phase.
		dirByName := projectDirMap()
		type runJSON struct {
			*agents.AgentRun
			Live string `json:"live,omitempty"`
		}
		enriched := make([]runJSON, len(runs))
		for i, r := range runs {
			rj := runJSON{AgentRun: r}
			if r.Phase == agents.Planning || r.Phase == agents.Executing {
				rj.Live = liveActivityPlain(dirByName[r.Project])
			}
			enriched[i] = rj
		}
		out, err := json.MarshalIndent(enriched, "", "  ")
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
	// Project name -> working dir, so an in-flight run can surface the live
	// tail of the claude transcript the agent is actively writing.
	dirByName := projectDirMap()
	for _, ph := range order {
		group := byPhase[ph]
		if len(group) == 0 {
			continue
		}
		fmt.Printf("\n%s (%d)\n", strings.ToUpper(string(ph)), len(group))
		for _, r := range group {
			fmt.Printf("  %s  %-16s  %s%s\n",
				r.RunID, r.Project, shorten(r.Task, 60), runMeta(r))
			// Live output: for a running phase, show what the agent is doing
			// right now (last transcript turn), not just its phase label.
			if ph == agents.Planning || ph == agents.Executing {
				if act := liveActivity(dirByName[r.Project]); act != "" {
					fmt.Printf("  %s  %s\n", strings.Repeat(" ", len(r.RunID)), act)
				}
			}
		}
	}
	return 0
}

// projectDirMap returns a name -> working_dir lookup from the registry
// (best-effort: an unreadable registry yields an empty map, so the caller
// just skips live activity).
func projectDirMap() map[string]string {
	m := map[string]string{}
	configs, err := registry.Load()
	if err != nil {
		return m
	}
	for _, c := range configs {
		m[c.Name] = c.WorkingDir
	}
	return m
}

// liveActivityPlain returns a one-line "what the agent is doing now" summary
// for a project's most-recent claude session -- the last transcript turn plus
// its age -- but only when that session was touched recently (else it's stale,
// not live). Empty when there's no fresh session or the dir is unknown. Plain
// text (no ANSI) so it's reusable in `--json`.
func liveActivityPlain(workingDir string) string {
	if workingDir == "" {
		return ""
	}
	sessions, err := claudesrc.Sessions(workingDir)
	if err != nil || len(sessions) == 0 {
		return ""
	}
	latest := sessions[0]
	for _, s := range sessions {
		if s.LastActivity.After(latest.LastActivity) {
			latest = s
		}
	}
	age := time.Since(latest.LastActivity)
	if age > 10*time.Minute { // not live
		return ""
	}
	turns, err := claudesrc.Transcript(latest.Path, 1)
	if err != nil || len(turns) == 0 {
		return ""
	}
	last := turns[len(turns)-1]
	snippet := shorten(last.Text, 56)
	if snippet == "" {
		snippet = last.Role
	}
	return last.Role + ": " + snippet + "  (" + shortAge(age) + " ago)"
}

// liveActivity is the terminal-rendered form: the plain summary with a dim
// tree-branch prefix.
func liveActivity(workingDir string) string {
	if s := liveActivityPlain(workingDir); s != "" {
		return dim("└ " + s)
	}
	return ""
}

// dim wraps s in a faint ANSI style when color is on (the queue monitor is a
// terminal surface), else returns it plain.
func dim(s string) string { return paint(s, ansiDim) }

// shortAge renders a duration compactly: 4s / 3m / 2h.
func shortAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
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

// runMeta is the per-run "(kind · elapsed · tokens)" suffix for the queue
// line: the fleet kind tag (conduct/orchestrate workers; empty for
// enqueue/ask runs), elapsed since start (to now while in-flight, to EndedAt
// once finished) and output tokens. Empty for never-started untagged runs.
func runMeta(r *agents.AgentRun) string {
	var parts []string
	if r.Kind != "" {
		parts = append(parts, r.Kind)
	}
	if !r.StartedAt.IsZero() {
		end := r.EndedAt
		if end.IsZero() {
			end = time.Now()
		}
		parts = append(parts, fmt.Sprintf("%ds", int(end.Sub(r.StartedAt).Seconds())))
	}
	if r.OutTokens > 0 {
		parts = append(parts, fmt.Sprintf("%d tok", r.OutTokens))
	}
	if len(parts) == 0 {
		return ""
	}
	return "  (" + strings.Join(parts, " · ") + ")"
}

// watchQueue re-renders the queue on an interval until Ctrl-C -- the live
// run monitor (P6): watch the overnight loop progress without re-running the
// command. The store is reloaded each tick so phase/cost changes show.
func watchQueue() int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	for {
		fmt.Print("\033[H\033[2J") // clear screen + home cursor
		fmt.Printf("polaris queue · %s (Ctrl-C to exit)\n", time.Now().Format("15:04:05"))
		queueOnce(false, false)
		select {
		case <-ctx.Done():
			fmt.Println()
			return 0
		case <-time.After(2 * time.Second):
		}
	}
}

// printReceipts lists the recent unattended-run receipts (P6 audit log): cost,
// duration, why each stopped, and the branch/diffstat to review.
func printReceipts(jsonOut bool) int {
	receipts, err := agents.RecentReceipts(20)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if receipts == nil {
		receipts = []agents.Receipt{} // emit [] not null on empty (audit M5)
	}
	if jsonOut {
		return emitJSON(map[string]any{"receipts": receipts})
	}
	if len(receipts) == 0 {
		fmt.Println("polaris: no run receipts yet (autopilot writes one per finished run).")
		return 0
	}
	fmt.Println("Recent unattended-run receipts (newest last):")
	for _, r := range receipts {
		costStr := fmt.Sprintf("~$%.2f", r.CostUSD)
		if r.CostUSD == 0 {
			costStr = "Max plan"
		}
		line := fmt.Sprintf("  %s · %-14s · %-9s · %d turn(s) · %s · %ds",
			r.FinishedAt.Local().Format("01-02 15:04"), shorten(r.Project, 14),
			r.Reason, r.Turns, costStr, r.DurationS)
		if r.VerifyFails > 0 {
			line += fmt.Sprintf(" · %d verify-fail", r.VerifyFails)
		}
		if r.Branch != "" {
			line += fmt.Sprintf(" · %s (%s)", r.Branch, r.DiffStat)
		}
		fmt.Println(line)
	}
	return 0
}
