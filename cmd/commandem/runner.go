package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/execsurface"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/managedagents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	claudesource "github.com/CommandemAI/commandem/internal/sources/claude"
	codexsource "github.com/CommandemAI/commandem/internal/sources/codex"
	geminisource "github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// runnerRunRetention is how long a terminal agent run stays in
// agents.json before the runner auto-prunes it (housekeeping so the runs
// array is bounded over long uptime). Recent runs stay reviewable in
// `queue`; `queue --prune` clears them all on demand regardless.
const runnerRunRetention = 7 * 24 * time.Hour

// cmdRunner is the opt-in unattended agent loop - THE phase-15b
// product-shape change, deliberately minimal and guarded:
//
//   - PLAN-ONLY. It runs `agents.Plan` (read-only; RiskyToolDenylist
//     applies as on every agent run) and stops at awaiting-approval.
//     It NEVER executes. Moving plan->execute stays an explicit human
//     `commandem approve` (inc8). Auto-execute is a separate later
//     increment behind its own off-by-default flag.
//   - OPT-IN. Only this verb starts it; daemon/status/stream never do.
//   - BOUNDED PARALLELISM. One FIFO batch per tick, at most one run per
//     project and --workers concurrent projects. The shared per-project lock
//     (agents.Acquire, inside agents.Plan) still serializes against interactive
//     work, while maxFanoutCeiling is the hard global fan-out bound.
//   - QUOTA-AWARE. Before each task it consults RunnerShouldPause
//     (built on existing telemetry) and holds off while the Claude
//     quota is in overage.
//   - STOPPABLE. It clears the stop sentinel on startup (starting is
//     explicit intent), then checks it every tick AND before each
//     dequeue, so `commandem kill` halts it even mid-loop.
//   - CRASH-SAFE. The queued->planning transition is committed
//     atomically BEFORE claude is spawned (the `commandem next`
//     discipline): a crash abandons one run in a non-terminal phase
//     for the reconciler, never double-runs.
//
// runCapsWarned limits the unverifiable-caps warning to once per episode.
var runCapsWarned bool

func cmdRunner(cmd *cobra.Command, _ []string) int {
	return cmdRunnerWithTurns(cmd, agents.Plan, agents.ExecuteTurn)
}

func cmdRunnerWithTurns(cmd *cobra.Command,
	plan func(context.Context, string, string, string, string, int) (string, float64, error),
	execute func(context.Context, string, string, string, string, string, int) (string, string, float64, error),
) int {
	// AUTHORIZATION PIN (release gate H2): freeze the owner's global policy as
	// it stands NOW, so a run cannot rewrite policy.toml mid-flight and lift
	// the hard floor on itself next turn. See policy.PinGlobal.
	policy.PinGlobal()

	intervalStr, _ := cmd.Flags().GetString("interval")
	budgetRunsStr, _ := cmd.Flags().GetString("budget-runs")
	workers, _ := cmd.Flags().GetInt("workers")
	autoExec, _ := cmd.Flags().GetBool("auto-execute")
	accountName, _ := cmd.Flags().GetString("account")
	waitQuota, _ := cmd.Flags().GetDuration("wait-quota")
	waitQuotaSet := cmd.Flags().Changed("wait-quota")
	useWorktree, _ := cmd.Flags().GetBool("worktree")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	fromLaunchd, _ := cmd.Flags().GetBool("from-launchd")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --interval %q: %v\n", intervalStr, err)
		return 2
	}
	budgetRuns, err := strconv.Atoi(budgetRunsStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --budget-runs %q: %v\n", budgetRunsStr, err)
		return 2
	}

	if interval < 5*time.Second {
		interval = 5 * time.Second
	}
	requestedWorkers := workers
	workers = runnerWorkerCount(workers)
	if requestedWorkers != workers {
		fmt.Fprintf(os.Stderr, "commandem: capping runner workers at %d (the bounded-orchestration ceiling).\n", workers)
	}

	if uninstall {
		if err := launchd.RunnerUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: runner launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: runner launchd agent removed.")
		return 0
	}
	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot resolve own path: %v\n", err)
			return 1
		}
		// Embed the chosen flags so the installed job is
		// self-describing. --from-launchd is added by runnerSpec.
		extra := []string{"--interval", interval.String(), "--workers", strconv.Itoa(workers)}
		if budgetRuns > 0 {
			extra = append(extra, "--budget-runs", fmt.Sprintf("%d", budgetRuns))
		}
		if autoExec {
			extra = append(extra, "--auto-execute")
		}
		if cmd.Flags().Changed("account") {
			extra = append(extra, "--account", accountName)
		}
		if waitQuotaSet {
			extra = append(extra, "--wait-quota", waitQuota.String())
		}
		if useWorktree {
			extra = append(extra, "--worktree")
		}
		if verifyCmd != "" {
			extra = append(extra, "--verify", verifyCmd)
		}
		if err := launchd.RunnerInstall(bin, extra); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: runner launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.RunnerPlistPath()
		fmt.Printf("commandem: runner launchd agent installed (%s).\n", plist)
		fmt.Println("commandem: it starts at login (RunAtLoad, KeepAlive=false:")
		fmt.Println("commandem: a `commandem kill` stays in effect until the next login).")
		if autoExec {
			fmt.Println("commandem: WARNING - installed with --auto-execute: it will")
			fmt.Println("commandem: execute unattended at login (denylist-confined).")
		}
		fmt.Println("commandem: undo with `commandem runner --uninstall`.")
		return 0
	}

	// Background the whole loop if asked, so it outlives this terminal / the
	// menubar app (mission m-1066c30f: an app-started, non-detached unattended
	// run previously died with the app on quit/relaunch). The parent has
	// already handled --install/--uninstall above; the re-exec'd child
	// (COMMANDEM_DETACHED=1) runs the loop with output to a log. Meaningless
	// after --install, which already returned above (a launchd job survives
	// independently of this process).
	if handled, code := maybeDetach(cmd, "runner"); handled {
		return code
	}

	// Stop-sentinel handling differs by how we were started (see
	// runnerStartDecision, which is the testable seam for this kill-switch
	// safety property).
	proceed, clearSentinel := runnerStartDecision(fromLaunchd, agents.StopRequested())
	if !proceed {
		fmt.Fprintln(os.Stderr,
			"polaris-runner: stop sentinel present - launchd start declined. "+
				"`commandem kill --clear` to re-enable.")
		return 0
	}
	if clearSentinel {
		if err := agents.ClearStop(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: clear stale stop sentinel: %v\n", err)
			return 1
		}
	}

	// Pin all currently registered projects before the first claim. A
	// previous claim must not be able to change a later project's baseline.
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: cannot pin runner project policy: %v\n", err)
		return 1
	}
	for _, project := range projects {
		policy.PinProject(project.WorkingDir)
	}

	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer cancel()

	logf := func(format string, a ...any) {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
	}
	mode := "plan-only"
	if autoExec {
		mode = "AUTO-EXECUTE (denylist-confined to local reversible diffs)"
	}
	logf("started (%s); interval=%s budget-runs=%d workers=%d. `commandem kill` stops.",
		mode, interval, budgetRuns, workers)

	done := 0
	limitSession := limitpolicy.Session{}
	if waitQuotaSet {
		limitSession.OnExhausted = string(limitpolicy.Wait)
		limitSession.WaitMax = waitQuota.String()
	}
	executeRun := runnerRunFunc(func(ctx context.Context, store *agents.Store, run *agents.AgentRun, logf func(string, ...any), autoExec, useWorktree bool, globalVerify string) bool {
		if cmd.Flags().Changed("account") && run.Account == "" {
			run.Account = accountName
		}
		return runnerExecuteClaimedWithTurns(ctx, store, run, logf, autoExec, useWorktree, globalVerify,
			plan, execute, limitSession)
	})
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if stop := runnerStep(ctx, logf, &done, budgetRuns, workers, autoExec, useWorktree, verifyCmd, executeRun); stop {
			return 0
		}
		select {
		case <-ctx.Done():
			logf("shutdown (signal)")
			return 0
		case <-ticker.C:
		}
	}
}

// runnerStartDecision is the kill-switch safety property at startup, as a
// pure function so both branches are pinnable in a test (the inline
// version was untested -- a refactor could silently let a launchd start
// clear a deliberate `commandem kill`).
//
//   - manual `commandem runner` (the user typed it): an explicit intent to
//     run, so proceed AND clear a stale stop sentinel.
//   - launchd (--from-launchd, an AUTOMATIC start): proceed only if no
//     stop is pending, and NEVER clear -- an automatic start must not
//     silently undo a deliberate `commandem kill`.
func runnerStartDecision(fromLaunchd, stopRequested bool) (proceed, clearSentinel bool) {
	if fromLaunchd {
		return !stopRequested, false
	}
	return true, true
}

type runnerRunFunc func(context.Context, *agents.Store, *agents.AgentRun, func(string, ...any), bool, bool, string) bool

// runnerWorkerCount applies the same configurable hard ceiling as the other
// bounded fan-out surfaces. Invalid/non-positive values fall back to one so a
// malformed flag can never create an unbounded or inert pool.
func runnerWorkerCount(requested int) int {
	if requested <= 0 {
		return 1
	}
	if requested > maxFanoutCeiling() {
		return maxFanoutCeiling()
	}
	return requested
}

// runnerStep claims one FIFO batch and executes it through a bounded pool.
// Returns stop=true when the loop should exit (sentinel, budget, or ctx).
// execute is injected so concurrency is testable without spawning an agent.
func runnerStep(ctx context.Context, logf func(string, ...any), done *int, budget, workers int, autoExec bool, useWorktree bool, globalVerify string, execute runnerRunFunc) (stop bool) {
	// Backstop: a panic in one drain step must not crash the long-running
	// runner loop. Recover, log, and keep looping (stop stays false).
	defer func() {
		if r := recover(); r != nil {
			logf("runner step panicked, recovered: %v", r)
		}
	}()
	if agents.StopRequested() {
		logf("stop sentinel present - halting. `commandem kill --clear` to allow restart.")
		return true
	}
	if ctx.Err() != nil {
		return true
	}
	now := time.Now().UTC()
	if pause, until, reason := agents.RunnerShouldPause(now); pause {
		logf("quota pause: %s - holding until reset", reason)
		// Sleep until the window resets or ctx/sentinel intervenes;
		// cap the nap so the sentinel is re-checked promptly.
		nap := time.Until(until)
		if nap > 2*time.Minute || nap <= 0 {
			nap = 2 * time.Minute
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(nap):
		}
		return false
	}

	store, err := agents.LoadStore()
	if err != nil {
		logf("store load failed: %v (retry next tick)", err)
		return false
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		logf("reconcile warning: %v", rerr)
	}
	// Housekeeping: auto-prune terminal runs older than the retention
	// window so agents.json (re-parsed every tick) can't grow without
	// bound over months of uptime. Recent terminal runs stay visible in
	// `queue`; `queue --prune` still clears them all on demand.
	if n, perr := store.PruneTerminalRunsOlderThan(time.Now().Add(-runnerRunRetention)); perr != nil {
		logf("auto-prune warning: %v", perr)
	} else if n > 0 {
		log.Debugf("runner tick: auto-pruned %d terminal run(s) older than %s", n, runnerRunRetention)
	}

	runs := store.ListRuns()
	log.Debugf("runner tick: %d queued runs", countQueued(runs))

	slots := runnerWorkerCount(workers)
	if budget > 0 {
		remaining := budget - *done
		if remaining <= 0 {
			logf("budget-runs=%d reached - exiting (queue preserved)", budget)
			return true
		}
		if slots > remaining {
			slots = remaining
		}
	}
	if cerr := store.CapsError(); cerr != nil {
		// Leave queued runs queued (not failed): this is infrastructure, not
		// their fault. Warn once per episode; status and inbox show it too.
		if !runCapsWarned {
			runCapsWarned = true
			logf("run cost caps cannot be verified (%v): queued runs stay queued. Fix: commandem queue --repair-caps", cerr)
		}
		return false
	}
	runCapsWarned = false
	claimed, err := store.ClaimQueuedBatch(slots, os.Getpid(), agents.ProcLstart(os.Getpid()))
	if err != nil {
		logf("claim batch failed: %v (retry next tick)", err)
		return false
	}
	if len(claimed) == 0 {
		return false // nothing queued; wait for the next tick
	}
	log.Debugf("runner tick: claimed %d run(s), workers=%d", len(claimed), slots)
	accounted := runClaimedPool(ctx, claimed, slots, logf, func(ctx context.Context, run *agents.AgentRun) bool {
		return execute(ctx, store, run, logf, autoExec, useWorktree, globalVerify)
	})
	*done += accounted
	if budget > 0 && *done >= budget {
		logf("budget-runs=%d reached - exiting (queue preserved)", budget)
		return true
	}
	return false
}

// runClaimedPool executes already-claimed runs with at most workers calls in
// flight. The executor is intentionally tiny and injected: tests can prove
// overlap, the ceiling, distinct IDs, and panic isolation without a paid CLI
// request. A panic in one injected worker is logged and does not crash peers.
func runClaimedPool(ctx context.Context, claimed []*agents.AgentRun, workers int, logf func(string, ...any), execute func(context.Context, *agents.AgentRun) bool) int {
	if len(claimed) == 0 {
		return 0
	}
	workers = runnerWorkerCount(workers)
	if workers > len(claimed) {
		workers = len(claimed)
	}
	jobs := make(chan *agents.AgentRun)
	accounted := make(chan bool, len(claimed))
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for run := range jobs {
				func() {
					defer func() {
						if r := recover(); r != nil {
							logf("run %s: worker panicked, recovered: %v", run.RunID, r)
							accounted <- false
						}
					}()
					accounted <- execute(ctx, run)
				}()
			}
		}()
	}
	for _, run := range claimed {
		jobs <- run
	}
	close(jobs)
	wg.Wait()
	close(accounted)
	n := 0
	for ok := range accounted {
		if ok {
			n++
		}
	}
	return n
}

// runnerExecuteClaimed performs one already-committed Planning run. Claiming
// is deliberately outside this function so a pool never races N workers for
// the same oldest queue item.
func runnerExecuteClaimed(ctx context.Context, store *agents.Store, run *agents.AgentRun, logf func(string, ...any), autoExec bool, useWorktree bool, globalVerify string) (accounted bool) {
	return runnerExecuteClaimedWithTurns(ctx, store, run, logf, autoExec, useWorktree, globalVerify, agents.Plan, agents.ExecuteTurn)
}

// runnerExecuteManaged dispatches ONE already-claimed Managed Agents run
// (run.Node set to a registered `fleet add --kind managed-agents` surface,
// M3 design-agent-builder.md section 5.2): it creates a hosted session with
// a REQUIRED budget (the surface's own --max-budget-usd, else a
// conservative $2 default -- managedBudgetCentsFor, managed_fleet.go) and
// the surface's registered environment, seeds it with the task as a
// user.message, and records the resulting session id on the run.
//
// Unlike a local claude turn, this never blocks the runner worker waiting
// for the session to finish: the agent executes on Anthropic's own
// infrastructure, and its ongoing status is read LIVE by
// execsurface.ManagedSurface (already folded into `commandem queue`/
// `status`/`inbox` under <surface>:<session_id> -- see fleetSurfaces/
// remoteRunsForQueue in fleet.go), not by this worker babysitting a
// subprocess. On a successful dispatch the LOCAL record is marked Done with
// a "dispatched" Reason specifically so it stops reading as an ACTIVE
// (queued/executing) entry once the live ManagedSurface entry exists under
// its own namespaced identity -- the two would otherwise double-count one
// unit of work in `commandem queue`.
func runnerExecuteManaged(ctx context.Context, store *agents.Store, run *agents.AgentRun, logf func(string, ...any)) (accounted bool) {
	fail := func(reason string) bool {
		run.Phase = agents.Failed
		run.Err = reason
		run.EndedAt = time.Now().UTC()
		if err := store.PutRun(run); err != nil && !errors.Is(err, agents.ErrTerminalRun) {
			logf("run %s: persist failure: %v", run.RunID, err)
		}
		logf("run %s: %s", run.RunID, reason)
		return true // accounted: the runner made a real (failed) dispatch attempt
	}

	n, found := fleet.FindNode(run.Node)
	if !found {
		return fail(fmt.Sprintf("managed-agents surface %q is no longer registered", run.Node))
	}
	if !n.IsManaged() {
		return fail(fmt.Sprintf("fleet surface %q is not a managed-agents surface", run.Node))
	}
	if n.AgentID == "" {
		return fail("managed-agents surface has no agent_id configured (link an existing agent with `commandem fleet add --agent-id`, or create and link one with `agents --deploy --execute`)")
	}
	if n.EnvironmentID == "" {
		return fail("managed-agents surface has no environment_id configured")
	}

	client := managedClientFor(n)
	budget := managedagents.NewUSDBudget(managedBudgetCentsFor(n))
	meta := map[string]string{execsurface.MetadataRunIDKey: run.RunID}
	if run.Project != "" {
		meta[execsurface.MetadataProjectKey] = run.Project
	}
	if run.Task != "" {
		meta[execsurface.MetadataTaskKey] = run.Task
	}
	var initial []map[string]any
	if task := strings.TrimSpace(run.Task); task != "" {
		initial = []map[string]any{{
			"type":    managedagents.EventTypeUserMessage,
			"content": []map[string]any{{"type": "text", "text": task}},
		}}
	}
	sess, err := client.CreateSession(ctx, managedagents.CreateSessionParams{
		Agent:         n.AgentID,
		EnvironmentID: n.EnvironmentID,
		Budget:        &budget,
		InitialEvents: initial,
		Metadata:      meta,
	})
	if err != nil {
		return fail("create managed session: " + err.Error())
	}

	run.SessionID = sess.ID
	run.Phase = agents.Done
	run.Reason = fmt.Sprintf("dispatched to managed session %s on %q", sess.ID, n.Name)
	run.EndedAt = time.Now().UTC()
	if err := store.PutRun(run); err != nil && !errors.Is(err, agents.ErrTerminalRun) {
		logf("run %s: persist dispatch: %v", run.RunID, err)
	}
	logf("run %s: dispatched to managed session %s on %q (budget %s)",
		run.RunID, sess.ID, n.Name, formatUSD(managedBudgetUSDFor(n)))
	return true
}

type queuedSessionAvailability string

const (
	queuedSessionAvailable   queuedSessionAvailability = "available"
	queuedSessionUnavailable queuedSessionAvailability = "unavailable"
	queuedSessionAdoptOnly   queuedSessionAvailability = "adopt_only"
)

// queuedProviderSessionAvailability verifies a queued continuation against
// the exact provider, Profile root, project path, and native session id. The
// runner must not hand a provider an unverifiable stale id and then call a
// fresh thread a resume. Providers without a readable local archive remain
// adopt-only: their native id is retained, but Commandem does not claim that
// relaunch recovery was verified.
func queuedProviderSessionAvailability(agent, accountHome, workingDir, sessionID string) queuedSessionAvailability {
	if sessionID == "" {
		return queuedSessionUnavailable
	}
	agent = strings.ToLower(strings.TrimSpace(agent))
	if strings.HasPrefix(agent, "api:") {
		// API profiles are stateless across processes. Their adapter explicitly
		// discards caller-supplied ids, so retaining one would claim continuity
		// that cannot exist.
		return queuedSessionUnavailable
	}
	switch agent {
	case "claude":
		if _, ok := claudesource.SessionPathAt(accountHome, workingDir, sessionID); ok {
			return queuedSessionAvailable
		}
	case "codex":
		if _, err := codexsource.ReadHistoryAt(accountHome, workingDir, sessionID); err == nil {
			return queuedSessionAvailable
		}
	case "gemini":
		if _, err := geminisource.ReadHistoryAt(accountHome, workingDir, sessionID); err == nil {
			return queuedSessionAvailable
		}
	case "local":
		if _, err := localchat.ReadHistory(workingDir, sessionID); err == nil {
			return queuedSessionAvailable
		}
	default:
		return queuedSessionAdoptOnly
	}
	return queuedSessionUnavailable
}

func runnerPlanningContext(ctx context.Context, agent string) context.Context {
	if agent == "claude" {
		return agents.WithWriteConfinement(ctx)
	}
	return ctx
}

// Inject the provider boundary so receipt outcomes can be checked without paid turns.
func runnerExecuteClaimedWithTurns(ctx context.Context, store *agents.Store, run *agents.AgentRun, logf func(string, ...any), autoExec bool, useWorktree bool, globalVerify string,
	plan func(context.Context, string, string, string, string, int) (string, float64, error),
	execute func(context.Context, string, string, string, string, string, int) (string, string, float64, error),
	limitSessions ...limitpolicy.Session,
) (accounted bool) {
	defer func() {
		if r := recover(); r != nil {
			run.Phase = agents.Failed
			run.Err = fmt.Sprintf("runner worker panic: %v", r)
			run.EndedAt = time.Now().UTC()
			_ = store.PutRun(run)
			logf("run %s: worker panicked, recovered: %v", run.RunID, r)
			accounted = false
		}
	}()
	if cerr := store.CapsError(); cerr != nil {
		// See executeRun: do not run under the $5 backstop when a cap may exist.
		run.Phase = agents.Failed
		run.Err = fmt.Sprintf("run cost caps cannot be verified (%v)", cerr)
		run.Reason = "caps-unreadable"
		run.EndedAt = time.Now().UTC()
		_ = store.PutRun(run)
		logf("run %s: refused, %s", run.RunID, run.Err)
		return false
	}
	// Managed Agents dispatch (M3, design-agent-builder.md section 5.2): a
	// run enqueued against a `commandem fleet add --kind managed-agents`
	// surface (`enqueue <surface>:<project> ...`, enqueueManaged in
	// agentq.go) carries Node set to that surface's name and has none of the
	// local project/worktree/claude-turn shape the rest of this function
	// assumes (run.Project is a free-form label here, not necessarily a
	// registered project -- projectByName below would just fail it).
	// Intercept before any of that local-run machinery runs.
	if run.Node != "" {
		if !autoExec {
			run.Phase = agents.AwaitingApproval
			run.Reason = "hosted session spends credits: needs explicit approve --run " + run.RunID + " (or runner --auto-execute for newly queued tasks)"
			run.Plan = run.Reason
			if err := store.PutRun(run); err != nil {
				logf("run %s: persist hosted approval failed: %v", run.RunID, err)
				return false
			}
			logf("run %s: %s", run.RunID, run.Reason)
			return true
		}
		return runnerExecuteManaged(ctx, store, run, logf)
	}
	if recovered, changed, err := recoverDeliveredRelayHistory(run.Project, run.FailoverHistory); err != nil {
		run.Phase, run.Err = agents.Failed, "recover quota relay delivery: "+err.Error()
		run.EndedAt = time.Now().UTC()
		_ = store.PutRun(run)
		logf("run %s: %v", run.RunID, err)
		return false
	} else if changed {
		run.FailoverHistory = recovered
		if err := store.PutRun(run); err != nil {
			logf("run %s: persist recovered quota relay delivery: %v", run.RunID, err)
			return false
		}
	}

	// Resolve the project (exact name recorded at enqueue time).
	cfg := projectByName(run.Project)
	if cfg == nil {
		run.Phase = agents.Failed
		run.Err = "project no longer in registry"
		run.EndedAt = time.Now().UTC()
		_ = store.PutRun(run) // best-effort; already returning failure
		logf("run %s: project %q gone - marked failed", run.RunID, run.Project)
		return false
	}

	// Capture primary policy before dispatch resolution can delay the first read.
	policy.PinProject(cfg.WorkingDir)

	// A run with its own cap (enqueue --max-budget-usd) charges every turn
	// below -- plan, execute, ESCALATE, resumes -- to one persisted ledger.
	ctx = withRunBudget(ctx, run)
	ctx = withProjectChildCredentials(ctx, cfg, true, logf)

	binding := runnerRole(*cfg, run, autoExec)
	binding = executionRole(binding)
	var accountErr error
	binding, accountErr = bindStoredDispatchAccount(binding, run.Account)
	if accountErr != nil {
		run.Phase = agents.Failed
		run.Err = accountErr.Error()
		run.EndedAt = time.Now().UTC()
		_ = store.PutRun(run)
		logf("run %s: %v", run.RunID, accountErr)
		return false
	}
	if !binding.Role.Valid() {
		run.Phase = agents.Failed
		run.Err = "invalid role: " + string(binding.Role)
		_ = store.PutRun(run)
		return false
	}
	if run.Effort == "" {
		run.Effort = binding.Effort
	}
	run.Role, run.Model, run.Agent, run.Account = string(binding.Role), binding.Model, binding.Agent, binding.Account
	run.FallbackAccount = binding.FallbackAccount
	projectLimits := cfg.Limits
	if live, err := registry.LoadManifest(cfg.WorkingDir); err == nil {
		projectLimits = live.Limits
	}
	prefs, prefsErr := support.LoadPreferences()
	if prefsErr != nil {
		run.Phase, run.Err = agents.Failed, "load limit settings: "+prefsErr.Error()
		_ = store.PutRun(run)
		return false
	}
	limitSession := limitpolicy.Session{}
	if len(limitSessions) > 0 {
		limitSession = limitSessions[0]
	}
	limitRule, limitErr := limitpolicy.Resolve(prefs.Limits, projectLimits, limitSession)
	if limitErr != nil {
		run.Phase, run.Err = agents.Failed, "resolve limit policy: "+limitErr.Error()
		_ = store.PutRun(run)
		return false
	}
	run.LimitRuleRevision = limitRule.Revision
	run.LimitRuleSource = limitRule.Sources["on_exhausted"]
	run.LimitFailover = append([]string(nil), limitRule.Failover...)
	if err := validateRunBudgetRoute(run, binding.Agent, limitRule.Failover); err != nil {
		run.Phase, run.Err, run.Reason, run.EndedAt = agents.Failed, err.Error(), "budget", time.Now().UTC()
		_ = store.PutRun(run)
		logf("run %s: %v", run.RunID, err)
		return false
	}
	orderedFallbacks, fallbackErr := resolveLimitFallbacks(binding, limitRule.Failover)
	if fallbackErr != nil {
		run.Phase, run.Err = agents.Failed, fallbackErr.Error()
		_ = store.PutRun(run)
		return false
	}
	accountLimitAction, accountLimitSource := limitRule.ActionFor(limitpolicy.Window("unknown"))
	automaticAntigravity := accountLimitAction == limitpolicy.Failover || accountLimitSource == "built-in"
	if limitRule.OnExhausted != limitpolicy.Failover && limitRule.Sources["on_exhausted"] != "built-in" {
		binding.FallbackAccount, binding.fallbackHome = "", ""
	}
	effectiveVerify := run.VerifyCmd
	if effectiveVerify == "" {
		effectiveVerify = globalVerify
	}
	runnerPhase := enginePlan
	if autoExec {
		runnerPhase = engineExecute
	}
	engineSpec := func(row roleRow) engineTurnSpec {
		return engineTurnSpec{Row: row, Project: cfg.Name, Surface: engineSurfaceRunner, Phase: runnerPhase,
			Verify: runVerificationFloor(run, globalVerify)}
	}
	primaryTurn, roleErr := newEngineTurn(engineSpec(binding), run.Mode)
	if roleErr != nil {
		run.Phase = agents.Failed
		run.Err = roleErr.Error()
		_ = store.PutRun(run)
		logf("run %s: %v", run.RunID, roleErr)
		return false
	}
	adapter := primaryTurn.adapter
	run.Posture = &primaryTurn.Posture
	if adapter != nil || binding.accountHome != "" {
		plan = primaryTurn.Plan
		execute = func(ctx context.Context, dir, task, mode, model, effort string, mem int) (string, string, float64, error) {
			return primaryTurn.Execute(ctx, dir, task, mode, model, effort, "", mem)
		}
	}
	runDir := cfg.WorkingDir
	primaryBinding := binding
	planFor := func(active roleRow, task string) (out string, cost float64, err error) {
		started := time.Now()
		defer func() {
			// Record reported spend; a zero/unknown result is not a cost claim.
			if cost <= 0 {
				return
			}
			reason := "planned"
			if err != nil {
				reason = runStopReason(err, "plan-error")
			}
			if receiptErr := agents.AppendReceipt(agents.Receipt{OriginSignal: run.OriginSignal, Posture: run.Posture,
				RunID: run.RunID, Project: cfg.Name, MissionRef: run.MissionRef,
				Task: run.Task, Kind: "runner-plan", Role: string(active.Role),
				Agent: active.Agent, Account: active.Account, Model: active.Model,
				Effort: active.Effort, Reason: reason, CostUSD: cost,
				DurationS:     int(time.Since(started).Seconds()),
				CumulativeUSD: cumulativeUSD(run), BudgetCapUSD: capOf(run),
			}.WithCheck(runCheck(run, effectiveVerify), notRunOutcome(runCheck(run, effectiveVerify)))); receiptErr != nil {
				logf("run %s: planning receipt failed: %v", run.RunID, receiptErr)
			}
		}()

		// Claude's permission-mode=plan is a UI/tool policy, not a kernel
		// write boundary: Bash can still mutate files. Runner planning is a
		// read-only phase, so confine this one provider process tree before it
		// can touch the primary checkout. The context-scoped switch is safe
		// with concurrent runner workers (unlike a process-wide env var).
		planCtx := runnerPlanningContext(ctx, active.Agent)
		activeEffort := active.Effort
		if activeEffort == "" {
			activeEffort = run.Effort
		}
		if active.Agent == primaryBinding.Agent && active.Account == primaryBinding.Account {
			return plan(planCtx, runDir, task, active.Model, activeEffort, resolveMemLimit(cfg))
		}
		activeTurn, activeErr := newEngineTurn(engineSpec(active), run.Mode)
		if activeErr != nil {
			return "", 0, activeErr
		}
		return activeTurn.Plan(planCtx, runDir, task, active.Model, activeEffort, resolveMemLimit(cfg))
	}
	executeFor := func(active roleRow, task, resume string) (string, string, float64, error) {
		// Execute turns only (the plan turn shares ctx but not this closure):
		// report the session at its init event so the live line can key to it.
		ctx := agents.WithSessionObserver(ctx, func(id string) {
			sessionRecorder(store, run, runDir, runDir != cfg.WorkingDir, logf)(id)
		})
		activeEffort := active.Effort
		if activeEffort == "" {
			activeEffort = run.Effort
		}
		if active.Agent == primaryBinding.Agent && active.Account == primaryBinding.Account {
			if resume != "" && (active.Agent == "claude" || adapter != nil) {
				return primaryTurn.Execute(ctx, runDir, task, run.Mode, active.Model, activeEffort, resume, resolveMemLimit(cfg))
			}
			return execute(ctx, runDir, task, run.Mode, active.Model, activeEffort, resolveMemLimit(cfg))
		}
		activeTurn, activeErr := newEngineTurn(engineSpec(active), run.Mode)
		if activeErr != nil {
			return "", "", 0, activeErr
		}
		return activeTurn.Execute(ctx, runDir, task, run.Mode, active.Model, activeEffort, resume, resolveMemLimit(cfg))
	}
	persistFailover := func(from, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
		run.Account = fallback.Account
		run.FailoverFrom = from.Account
		run.QuotaResetAt = resetAt
		run.FailoverHistory = append(run.FailoverHistory, transition)
		return store.PutRun(run)
	}
	// Persist the resolved provider/Profile before its first process starts.
	if err := store.PutRun(run); err != nil {
		logf("run %s: persist dispatch identity failed: %v", run.RunID, err)
		return false
	}
	// Provider transcripts are scoped to the working directory. A quota-queued
	// continuation can resume only from the directory that owns its transcript;
	// moving it into a fresh runner worktree makes `--resume` unable to find the
	// conversation. Resume in place when the durable session is addressable.
	// If an earlier disposable worktree has already gone away, clear the stale
	// session id and restart from the durable task instead of looping forever on
	// "No conversation found".
	resumeInPlace := false
	if autoExec && run.SessionID != "" {
		switch queuedProviderSessionAvailability(binding.Agent, binding.accountHome, cfg.WorkingDir, run.SessionID) {
		case queuedSessionAvailable:
			resumeInPlace = true
			run.SessionRecovery = "resume_in_place"
		case queuedSessionUnavailable:
			run.SessionRecovery = "restart_missing_archive"
			logf("run %s: queued %s session %s is unavailable for the selected Profile and project path; restarting from the durable task", run.RunID, binding.Agent, shortID(run.SessionID))
			run.SessionID = ""
		case queuedSessionAdoptOnly:
			run.SessionRecovery = "adopt_only_unverified_archive"
			logf("run %s: queued %s session %s is adopt-only because the provider exposes no readable local archive; attempting the native id without claiming relaunch recovery", run.RunID, binding.Agent, shortID(run.SessionID))
		}
		if err := store.PutRun(run); err != nil {
			logf("run %s: persist session recovery decision failed: %v", run.RunID, err)
			return false
		}
	}
	// --worktree: isolate the run in a throwaway git worktree so the agent
	// never touches the live working tree. Same isolation as autopilot --worktree.
	var wt *worktree.Worktree
	if useWorktree && !resumeInPlace {
		w, werr := worktree.CreateForRun(cfg.WorkingDir, "runner-"+cfg.Name, time.Now().Format("20060102-150405"))
		if werr != nil {
			logf("run %s: worktree creation failed: %v", run.RunID, werr)
			run.Phase = agents.Failed
			run.Err = werr.Error()
			run.EndedAt = time.Now().UTC()
			_ = store.PutRun(run)
			return false
		}
		wt = w
		run.StartCommit = w.Base() // actual worktree base at run start
		runDir = w.Dir
		releasePolicyPin := policy.PinProjectFrom(runDir, cfg.WorkingDir)
		defer releasePolicyPin()
		logf("run %s: isolated in %s (branch %s)", run.RunID, w.Dir, w.Branch)
	} else if useWorktree && resumeInPlace {
		logf("run %s: resuming queued %s session in its owning project path", run.RunID, binding.Agent)
	}
	ctx = agents.WithRunSessionPolicy(ctx, runDir)
	logf("run %s: planning %q for %s", run.RunID, shorten(run.Task, 50), cfg.Name)

	discloseRole(binding, "plan")
	makePlanTurn := func(active roleRow) autopilot.TurnFunc {
		return func(_ context.Context, task, resume string) (string, string, float64, error) {
			out, cost, err := planFor(active, task)
			return out, "", cost, err
		}
	}
	logFailover := func(message string) { logf("run %s: %s", run.RunID, message) }
	var planTurn autopilot.TurnFunc
	var planFailover *dispatchFailover
	if len(orderedFallbacks) > 0 {
		var failoverWindow, failoverSource string
		planTurn, planFailover = withOrderedFailover(binding, orderedFallbacks, makePlanTurn,
			func(quotaErr error) bool {
				failoverWindow = agents.QuotaWindowOf(quotaErr)
				action, source := limitRule.ActionFor(limitpolicy.Window(failoverWindow))
				failoverSource = source
				return action == limitpolicy.Failover
			}, func(from, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
				run.Agent, run.Account, run.Model = fallback.Agent, fallback.Account, fallback.Model
				run.FailoverFrom, run.QuotaResetAt = failoverIdentity(from), resetAt
				run.QuotaWindow, run.LimitAction, run.LimitRuleSource = failoverWindow, string(limitpolicy.Failover), failoverSource
				run.FailoverHistory = append(run.FailoverHistory, transition)
				return store.PutRun(run)
			}, logFailover)
	} else {
		planTurn, planFailover = withDeclaredOrCapacityFailover(binding, automaticAntigravity, makePlanTurn, persistFailover, logFailover)
	}
	planTurn = withQuotaWait(planTurn, limitRule, quotaWaitHooks{
		ShouldStop: func() bool { return agents.StopRequested() || runHalted(run.RunID) },
		OnWait: func(resetAt, window, source string) error {
			run.Phase = agents.WaitingQuota
			run.QuotaResetAt, run.QuotaWindow, run.WaitingUntil = resetAt, window, resetAt
			run.LimitAction, run.LimitRuleSource = string(limitpolicy.Wait), source
			return store.PutRun(run)
		},
		OnResume: func() error {
			run.Phase, run.WaitingUntil = agents.Planning, ""
			return store.PutRun(run)
		},
		Log: func(message string) { logf("run %s: %s", run.RunID, message) },
	})
	contextSeq := 0
	planTurn = withContextCapture(planTurn, binding, turnContextCapture{
		RunID: func() string { return run.RunID }, Project: cfg.Name, WorkingDir: runDir,
		FirstTask: run.Task, FirstPrompt: run.Task, Sequence: &contextSeq,
	})
	var out string
	var perr error
	if run.SessionID != "" && autoExec {
		out = run.Plan
		logf("run %s: resuming queued provider session %s after quota", run.RunID, shortID(run.SessionID))
	} else {
		out, _, _, perr = planTurn(ctx, run.Task, "")
	}
	run.FailoverHistory = finalizeFailoverHistory(run.FailoverHistory, planFailover.History)
	if planFailover.FailoverFrom != "" {
		for _, candidate := range append([]roleRow{binding}, orderedFallbacks...) {
			if candidate.Agent == planFailover.Agent && candidate.Account == planFailover.Account && candidate.Model == planFailover.Model {
				binding = candidate
				break
			}
		}
		if len(orderedFallbacks) == 0 {
			binding.Account = planFailover.Account
			binding.accountHome = planFailover.accountHome
			binding.FallbackAccount = ""
			binding.fallbackHome = ""
		}
	}
	if autoExec && perr == nil && limitRule.Near.Action != limitpolicy.NearIgnore &&
		(limitRule.Near.Action == limitpolicy.NearNotify || len(orderedFallbacks) > 0) {
		active, remaining := currentNearLimitRows(primaryBinding, orderedFallbacks, planFailover)
		stageNearLimitRoute(ctx, limitRule, active, remaining, run, store,
			func(message string) { logf("run %s: %s", run.RunID, message) }, time.Now().UTC())
	}
	escalated := false
	if run.SessionID == "" {
		if question := autopilot.EscalationQuestion(out); question != "" && perr == nil && binding.Role != roles.Super {
			escalated = true
			super := resolveRunRole(*cfg, roles.Super, "", "")
			super, perr = bindDispatchAccount(super, binding.Account)
			if perr != nil {
				logf("run %s: super Profile unavailable: %v", run.RunID, perr)
			}
			discloseRole(super, "escalate plan")
			var guidance string
			if perr == nil {
				agents.AuditRoleRouting(cfg.Name, "escalate", "runner planning turn requested super judgment")
			}
			if perr == nil && super.Agent == "claude" {
				guidance, _, perr = planFor(super, run.Task+"\n\nESCALATE: "+question)
			} else if perr == nil {
				guidance, _, perr = planFor(super, run.Task+"\n\n"+question)
			}
			if perr == nil {
				discloseRole(binding, "resume worker plan")
				out, _, perr = planFor(binding, run.Task+"\n\nSuper guidance:\n"+guidance)
			}
		}
	}
	run.EndedAt = time.Now().UTC()
	if perr != nil {
		if wt != nil {
			_ = wt.Discard()
		}
		applyLimitOutcome(run, perr, limitRule)
		run.Phase = agents.Failed
		run.Err = perr.Error()
		run.Reason = runStopReason(perr, "error")
		if _, _, resetAt, exhausted := agents.QuotaDetails(perr); exhausted {
			run.Reason = "quota_exhausted"
			run.QuotaResetAt = firstNonEmpty(resetAt, planFailover.QuotaResetAt)
			if run.LimitAction == string(limitpolicy.Queue) {
				run.Phase, run.PID, run.ProcStarted = agents.Queued, 0, ""
				run.StartedAt, run.EndedAt = time.Time{}, time.Time{}
			}
		}
		_ = store.PutRun(run) // best-effort; plan error already logged below
		logf("run %s: plan failed: %v", run.RunID, perr)
		_ = agents.AppendReceipt(agents.Receipt{OriginSignal: run.OriginSignal, Posture: run.Posture,
			Role: run.Role, Account: run.Account, FallbackAccount: run.FallbackAccount,
			FailoverFrom: run.FailoverFrom, QuotaResetAt: run.QuotaResetAt,
			LimitFailover: run.LimitFailover, FailoverHistory: run.FailoverHistory,
			QuotaWindow: run.QuotaWindow, LimitAction: run.LimitAction,
			LimitRuleSource: run.LimitRuleSource, LimitRuleRevision: run.LimitRuleRevision,
			NearLimitRoute: run.NearLimitRoute, MissionRef: run.MissionRef,
			Project: cfg.Name, Task: run.Task, Kind: "runner", Model: run.Model,
			Agent: run.Agent, Effort: run.Effort,
			Reason: run.Reason, RunID: run.RunID, CumulativeUSD: cumulativeUSD(run), BudgetCapUSD: capOf(run),
		}.WithCheck(runCheck(run, effectiveVerify), notRunOutcome(runCheck(run, effectiveVerify))))
		return false
	}
	run.Plan = out
	run.Phase = agents.AwaitingApproval

	if !autoExec {
		if wt != nil {
			if ds := presentWorktree(wt, "commandem runner: "+shorten(run.Task, 50)); ds != "" {
				run.WorktreeBranch = wt.Branch
				run.WorktreeTip, _ = worktree.RecordedTip(wt.Branch)
				run.WorktreeAnchor = recordedAnchor(wt.Branch)
			}
		}
		if err := store.PutRun(run); err != nil {
			logf("run %s: persist plan failed: %v", run.RunID, err)
			return false
		}
		logf("run %s: plan ready -> awaiting-approval (`commandem approve --run %s`)",
			run.RunID, run.RunID)
		return true
	}

	if err := store.PutRun(run); err != nil {
		if wt != nil {
			_ = wt.Discard()
		}
		logf("run %s: persist plan failed: %v", run.RunID, err)
		return false
	}

	// --auto-execute: continue straight into execution. Commit
	// awaiting-approval -> executing BEFORE spawning (same crash-safe
	// discipline). RiskyToolDenylist still applies inside
	// agents.Execute -- this stays confined to locally-reversible
	// diffs; it physically cannot push/reset/rebase/remote/tag.
	run.Phase = agents.Executing
	run.StartedAt = time.Now().UTC()
	if err := store.PutRun(run); err != nil {
		if wt != nil {
			_ = wt.Discard()
		}
		logf("run %s: commit executing failed: %v", run.RunID, err)
		return false
	}
	logf("run %s: auto-executing (denylist-confined)", run.RunID)
	discloseRole(binding, "execute")
	makeExecuteTurn := func(active roleRow) autopilot.TurnFunc {
		return func(_ context.Context, task, resume string) (string, string, float64, error) {
			return executeFor(active, task, resume)
		}
	}
	remainingFallbacks := orderedFallbacks
	for i, candidate := range orderedFallbacks {
		if failoverIdentity(candidate) == failoverIdentity(binding) {
			remainingFallbacks = orderedFallbacks[i+1:]
			break
		}
	}
	var executeTurn autopilot.TurnFunc
	var executeFailover *dispatchFailover
	reviewedRelay := reviewedRelayHooksForRun(run, func(transition agents.FailoverTransition) error {
		run.FailoverHistory = finalizeFailoverHistory(run.FailoverHistory, []agents.FailoverTransition{transition})
		return store.PutRun(run)
	})
	if len(remainingFallbacks) > 0 {
		var failoverWindow, failoverSource string
		executeTurn, executeFailover = withOrderedFailover(binding, remainingFallbacks, makeExecuteTurn,
			func(quotaErr error) bool {
				failoverWindow = agents.QuotaWindowOf(quotaErr)
				action, source := limitRule.ActionFor(limitpolicy.Window(failoverWindow))
				failoverSource = source
				return action == limitpolicy.Failover
			}, func(from, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
				run.Agent, run.Account, run.Model = fallback.Agent, fallback.Account, fallback.Model
				run.FailoverFrom, run.QuotaResetAt = failoverIdentity(from), resetAt
				run.QuotaWindow, run.LimitAction, run.LimitRuleSource = failoverWindow, string(limitpolicy.Failover), failoverSource
				run.FailoverHistory = append(run.FailoverHistory, transition)
				return store.PutRun(run)
			}, logFailover, reviewedRelay)
	} else {
		executeTurn, executeFailover = withDeclaredOrCapacityFailover(binding, automaticAntigravity, makeExecuteTurn, persistFailover, logFailover, reviewedRelay)
	}
	executeTurn = withQuotaWait(executeTurn, limitRule, quotaWaitHooks{
		ShouldStop: func() bool { return agents.StopRequested() || runHalted(run.RunID) },
		OnWait: func(resetAt, window, source string) error {
			run.Phase = agents.WaitingQuota
			run.QuotaResetAt, run.QuotaWindow, run.WaitingUntil = resetAt, window, resetAt
			run.LimitAction, run.LimitRuleSource = string(limitpolicy.Wait), source
			return store.PutRun(run)
		},
		OnResume: func() error {
			run.Phase, run.WaitingUntil = agents.Executing, ""
			return store.PutRun(run)
		},
		Log: func(message string) { logf("run %s: %s", run.RunID, message) },
	})
	execTask, execResume := planExecutionTask(run.Task, out, false), ""
	if run.SessionID != "" {
		execTask, execResume = "Please continue where you left off after the provider quota reset.", run.SessionID
	}
	executeTurn = withContextCapture(executeTurn, binding, turnContextCapture{
		RunID: func() string { return run.RunID }, Project: cfg.Name, WorkingDir: runDir,
		FirstTask: execTask, FirstPrompt: execTask, Sequence: &contextSeq,
	})
	xout, sessionID, execCost, xerr := executeTurn(ctx, execTask, execResume)
	run.FailoverHistory = finalizeFailoverHistory(run.FailoverHistory, executeFailover.History)
	if sessionID != "" {
		run.SessionID = sessionID
	}
	if executeFailover.FailoverFrom != "" {
		binding.Account = executeFailover.Account
		binding.accountHome = executeFailover.accountHome
		binding.FallbackAccount = ""
		binding.fallbackHome = ""
	}
	if question := autopilot.EscalationQuestion(xout); question != "" && xerr == nil && !escalated && binding.Role != roles.Super && !agents.StopRequested() {
		guidance, _, cost, err := roleEscalation(*cfg, runDir, effectiveVerify, resolveMemLimit(cfg), false, nil, binding.Account)(ctx, run.Task+"\n\n"+question, "")
		execCost += cost
		xerr = err
		if xerr == nil && !agents.StopRequested() {
			discloseRole(binding, "resume worker execute")
			var workerCost float64
			workerTurn := withContextCapture(roleWorkerTurn(binding, cfg.Name, runDir, run.Effort, resolveMemLimit(cfg), false, nil), binding, turnContextCapture{
				RunID: func() string { return run.RunID }, Project: cfg.Name, WorkingDir: runDir,
				Sequence: &contextSeq,
			})
			xout, sessionID, workerCost, xerr = workerTurn(ctx, "Super guidance:\n"+guidance, sessionID)
			execCost += workerCost
		}
	}
	run.EndedAt = time.Now().UTC()
	durS := int(run.EndedAt.Sub(run.StartedAt).Seconds())
	if xerr != nil {
		var reviewErr *contextReviewRequiredError
		if errors.As(xerr, &reviewErr) {
			if wt != nil {
				branch, _, checkpointErr := checkpointContextReviewWorktree(wt, "commandem context review: "+shorten(run.Task, 50))
				if checkpointErr != nil {
					run.Phase, run.Reason = agents.Failed, "context_review_checkpoint_failed"
					run.Err = fmt.Sprintf("checkpoint before context review: %v; worktree kept at %s", checkpointErr, wt.Dir)
					run.PID, run.ProcStarted = 0, ""
					_ = store.PutRun(run)
					logf("run %s: %s", run.RunID, run.Err)
					wt = nil // deliberately retain the live checkout named in Err
					return true
				} else {
					run.WorktreeBranch = branch
					run.WorktreeTip, _ = worktree.RecordedTip(branch)
					run.WorktreeAnchor = recordedAnchor(branch)
					wt = nil
				}
			}
			if applyContextReviewPause(run, xerr, time.Now().UTC()) {
				if err := store.PutRun(run); err != nil {
					logf("run %s: persist context review pause failed: %v", run.RunID, err)
					return false
				}
				logf("run %s: awaiting context review; choose task_only, reviewed_matrix, or cancel with `commandem approve --run %s --context <choice>`", run.RunID, run.RunID)
				return true
			}
		}
		if wt != nil {
			_ = wt.Discard()
		}
		applyLimitOutcome(run, xerr, limitRule)
		run.Phase = agents.Failed
		run.Err = xerr.Error()
		run.Reason = runStopReason(xerr, "error")
		if _, _, resetAt, exhausted := agents.QuotaDetails(xerr); exhausted {
			run.Reason = "quota_exhausted"
			run.QuotaResetAt = firstNonEmpty(resetAt, executeFailover.QuotaResetAt, planFailover.QuotaResetAt)
			if run.LimitAction == string(limitpolicy.Queue) {
				run.Phase, run.PID, run.ProcStarted = agents.Queued, 0, ""
				run.StartedAt, run.EndedAt = time.Time{}, time.Time{}
			}
		}
		_ = store.PutRun(run) // best-effort; execute error already logged below
		logf("run %s: execute failed: %v", run.RunID, xerr)
		_ = agents.AppendReceipt(agents.Receipt{OriginSignal: run.OriginSignal, Posture: run.Posture,
			Role:     run.Role,
			Account:  run.Account,
			MCPTools: agents.MCPToolsForSession(sessionID),
			Project:  cfg.Name, Task: run.Task, Kind: "runner", Model: run.Model,
			Agent: run.Agent, Effort: run.Effort,
			FallbackAccount: run.FallbackAccount, FailoverFrom: run.FailoverFrom, QuotaResetAt: run.QuotaResetAt,
			LimitFailover: run.LimitFailover, FailoverHistory: run.FailoverHistory,
			QuotaWindow: run.QuotaWindow, LimitAction: run.LimitAction,
			LimitRuleSource: run.LimitRuleSource, LimitRuleRevision: run.LimitRuleRevision,
			NearLimitRoute: run.NearLimitRoute, MissionRef: run.MissionRef,
			Reason: run.Reason, DurationS: durS, CostUSD: execCost, CumulativeUSD: cumulativeUSD(run), BudgetCapUSD: capOf(run), RunID: run.RunID, SessionID: sessionID,
		}.WithCheck(runCheck(run, effectiveVerify), notRunOutcome(runCheck(run, effectiveVerify))))
		return true
	}
	var gateResult *gatecontract.GateResult
	if run.GateContract != nil {
		statusCmd := safegit.Command(ctx, runDir, "status", "--porcelain")
		statusOut, statusErr := statusCmd.Output()
		if statusErr != nil {
			run.Phase = agents.Failed
			run.Reason = "gate-infrastructure-error"
			run.Err = "gate could not inspect worktree diff: " + statusErr.Error()
			_ = store.PutRun(run)
			logf("run %s: %s", run.RunID, run.Err)
			return true
		}
		result := gatecontract.Evaluate(ctx, *run.GateContract, runDir, run.RunID, len(bytes.TrimSpace(statusOut)) > 0, nil)
		gateResult = &result
		if result.Status != gatecontract.ResultPassed {
			run.Phase = agents.Failed
			run.Reason = "gate-" + string(result.Status)
			run.Err = "evidence-backed gate " + string(result.Status)
			_ = store.PutRun(run)
			logf("run %s: gate %s revision %s -> %s", run.RunID, result.ContractID, result.ContractRevision, result.Status)
			_ = agents.AppendReceipt(agents.Receipt{OriginSignal: run.OriginSignal, Posture: run.Posture, Role: run.Role, Account: run.Account, Project: cfg.Name, Task: run.Task,
				Kind: "runner", Model: run.Model, Agent: run.Agent, Effort: run.Effort, Reason: run.Reason, DurationS: durS, CostUSD: execCost, CumulativeUSD: cumulativeUSD(run), BudgetCapUSD: capOf(run),
				LimitFailover: run.LimitFailover, FailoverHistory: run.FailoverHistory, QuotaWindow: run.QuotaWindow,
				LimitAction: run.LimitAction, LimitRuleSource: run.LimitRuleSource, LimitRuleRevision: run.LimitRuleRevision,
				NearLimitRoute: run.NearLimitRoute, MissionRef: run.MissionRef,
				RunID: run.RunID, SessionID: sessionID, Gate: gateResult}.WithCheck(runCheck(run, effectiveVerify), agents.CheckFailed))
			return true
		}
		logf("run %s: gate %s passed %d claim(s)", run.RunID, result.ContractID, len(result.Claims))
	}
	// Verify gate: per-task VerifyCmd takes precedence over the global flag.
	if effectiveVerify != "" {
		vc := gateCommand(ctx, runDir, effectiveVerify)
		vout, verr := vc.CombinedOutput()
		if verr != nil {
			if wt != nil {
				_ = wt.Discard()
			}
			run.Phase = agents.Failed
			run.VerifyFailed = true
			run.Err = "verify failed: " + string(vout)
			run.EndedAt = time.Now().UTC()
			_ = store.PutRun(run)
			logf("run %s: verify gate failed (%v) - marking failed", run.RunID, verr)
			_ = agents.AppendReceipt(agents.Receipt{OriginSignal: run.OriginSignal, Posture: run.Posture,
				Role:     run.Role,
				Account:  run.Account,
				MCPTools: agents.MCPToolsForSession(sessionID),
				Project:  cfg.Name, Task: run.Task, Kind: "runner", Model: run.Model,
				Agent: run.Agent, Effort: run.Effort,
				LimitFailover: run.LimitFailover, FailoverHistory: run.FailoverHistory, QuotaWindow: run.QuotaWindow,
				LimitAction: run.LimitAction, LimitRuleSource: run.LimitRuleSource, LimitRuleRevision: run.LimitRuleRevision,
				NearLimitRoute: run.NearLimitRoute, MissionRef: run.MissionRef,
				Reason: "verify-failed", DurationS: durS, CostUSD: execCost, CumulativeUSD: cumulativeUSD(run), BudgetCapUSD: capOf(run), RunID: run.RunID, SessionID: sessionID,
			}.WithCheck(runCheck(run, effectiveVerify), agents.CheckFailed))
			return true
		}
		logf("run %s: verify gate passed", run.RunID)
	}

	if wt != nil {
		ierr := wt.CheckIntegrity()
		run.RefChanges = wt.RefChanges()
		if ierr == nil {
			// Capture now: a capture that fails (an LFS-style filter outside the roots) fails the run.
			if _, cerr := wt.Commit("commandem runner: " + shorten(run.Task, 50)); cerr != nil {
				ierr = fmt.Errorf("capture failed: %w", cerr)
			}
			run.ReviewCaveats = wt.ReviewCaveats()
			if nerr := notCapturedError(wt); ierr == nil && nerr != nil {
				run.NotCaptured = wt.NotCapturedPaths()
				ierr = nerr
			}
		}
		if ierr != nil {
			run.Phase, run.Reason, run.EndedAt = agents.Failed, "worktree-integrity", time.Now().UTC()
			run.Err = fmt.Sprintf("run failed, its work was kept in %s for inspection and nothing was merged: %v", wt.Dir, ierr)
			_ = store.PutRun(run)
			_ = agents.AppendReceipt(agents.Receipt{OriginSignal: run.OriginSignal, Posture: run.Posture,
				Role: run.Role, Account: run.Account, Project: cfg.Name, Task: run.Task, Kind: "runner", Model: run.Model,
				Agent: run.Agent, Effort: run.Effort, Reason: "worktree-integrity", DurationS: durS, CostUSD: execCost,
				RunID: run.RunID, SessionID: sessionID, MissionRef: run.MissionRef,
			}.WithCheck(runCheck(run, effectiveVerify), agents.CheckFailed))
			logf("run %s: %s", run.RunID, run.Err)
			return true
		}
	}
	run.Phase = agents.Done
	run.Reason = "done"
	run.Plan = out + "\n\n--- executed ---\n" + xout
	// presentWorktree returns the diffstat; the branch name is on wt.Branch.
	var runDiffStat string
	if wt != nil {
		runDiffStat = presentWorktree(wt, "commandem runner: "+shorten(run.Task, 50))
		if runDiffStat != "" {
			run.WorktreeBranch = wt.Branch
		}
	}
	if perr := store.PutRun(run); perr != nil {
		// Don't swallow: if this write is lost the run stays "executing" on
		// disk, and a restart's crash reconciler (pid gone) marks this
		// SUCCEEDED run as failed and drops its output.
		logf("run %s: WARNING could not persist done (%v); a restart may record it failed", run.RunID, perr)
	}
	_ = agents.AppendReceipt(agents.Receipt{OriginSignal: run.OriginSignal, Posture: run.Posture,
		Role:     run.Role,
		Account:  run.Account,
		MCPTools: agents.MCPToolsForSession(sessionID),
		Project:  cfg.Name, Task: run.Task, Kind: "runner", Model: run.Model,
		Agent: run.Agent, Effort: run.Effort,
		Reason: "done", DurationS: durS, CostUSD: execCost, CumulativeUSD: cumulativeUSD(run), BudgetCapUSD: capOf(run),
		FallbackAccount: run.FallbackAccount, FailoverFrom: run.FailoverFrom, QuotaResetAt: run.QuotaResetAt,
		LimitFailover: run.LimitFailover, FailoverHistory: run.FailoverHistory, QuotaWindow: run.QuotaWindow,
		LimitAction: run.LimitAction, LimitRuleSource: run.LimitRuleSource, LimitRuleRevision: run.LimitRuleRevision,
		NearLimitRoute: run.NearLimitRoute, MissionRef: run.MissionRef,
		Branch: run.WorktreeBranch, DiffStat: runDiffStat, RunID: run.RunID, SessionID: sessionID,
		Gate: gateResult,
	}.WithCheck(runCheck(run, effectiveVerify), passedOutcome(runCheck(run, effectiveVerify))))
	logf("run %s: auto-executed -> done (review the diff; push is yours)", run.RunID)
	return true
}

func checkpointContextReviewWorktree(wt *worktree.Worktree, message string) (branch, stat string, err error) {
	if wt == nil {
		return "", "", nil
	}
	changed, err := wt.Commit(message)
	if err != nil {
		return "", "", fmt.Errorf("commit partial worktree %s: %w", wt.Dir, err)
	}
	if !changed {
		committed, checkErr := wt.HasCommits()
		if checkErr != nil {
			return "", "", fmt.Errorf("inspect partial worktree %s: %w", wt.Dir, checkErr)
		}
		if !committed {
			if keepWorktreeForNested(wt) {
				return "", "", nil
			}
			if err := wt.Discard(); err != nil {
				return "", "", err
			}
			return "", "", nil
		}
	}
	stat, _ = wt.Stat()
	branch = wt.Branch
	if !keepWorktreeForNested(wt) {
		if err := wt.Remove(); err != nil {
			return "", "", fmt.Errorf("remove checkpoint worktree %s: %w", wt.Dir, err)
		}
	}
	return branch, stat, nil
}

// countQueued returns how many runs are still in Queued phase.
func countQueued(runs []*agents.AgentRun) int {
	n := 0
	for _, r := range runs {
		if r.Phase == agents.Queued {
			n++
		}
	}
	return n
}

// oldestQueued returns the earliest-enqueued run still in Queued, or
// nil. Deterministic FIFO drain order.
func oldestQueued(runs []*agents.AgentRun) *agents.AgentRun {
	var pick *agents.AgentRun
	for _, r := range runs {
		if r.Phase != agents.Queued {
			continue
		}
		if pick == nil || r.EnqueuedAt.Before(pick.EnqueuedAt) {
			pick = r
		}
	}
	return pick
}

// projectByName does a quiet exact-name registry lookup (the runner
// must not print/exit like resolveConfig's interactive resolver).
func projectByName(name string) *registry.ProjectConfig {
	cfgs, err := registry.Load()
	if err != nil {
		return nil
	}
	for i := range cfgs {
		if cfgs[i].Name == name {
			return &cfgs[i]
		}
	}
	return nil
}
