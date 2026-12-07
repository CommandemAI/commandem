package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/codexprice"
	"github.com/CommandemAI/commandem/internal/safegit"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/debrief"
	"github.com/CommandemAI/commandem/internal/execsurface"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/i18n"
	"github.com/CommandemAI/commandem/internal/launch"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/secrets"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/tokens"
	"github.com/CommandemAI/commandem/internal/wiretime"
	"github.com/CommandemAI/commandem/internal/workspace"
	"github.com/CommandemAI/commandem/internal/worktree"
	"github.com/spf13/cobra"
)

// approveRuns is the aggregated-approval surface for runner-produced
// AgentRuns: execute every awaiting-approval run (--all) or exactly
// one (--run <id>), serially, with write permission. The dry-run
// gate holds: only awaiting-approval runs are eligible - a queued or
// already-executed run is refused, nothing executes that wasn't
// planned and explicitly approved here.
func approveRuns(all bool, runID string, inPlace bool, contextDecision string) int {
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(store); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}

	contextDecision = strings.ToLower(strings.TrimSpace(contextDecision))
	if all && contextDecision != "" {
		fmt.Fprintln(os.Stderr, "commandem: --context requires one exact --run; context review decisions are never bulk-applied.")
		return 2
	}
	var targets []*agents.AgentRun
	switch {
	case runID != "":
		r := store.GetRun(runID)
		if r == nil {
			fmt.Fprintf(os.Stderr, "commandem: no run %q.\n", runID)
			return 1
		}
		if r.Phase == agents.AwaitingContextReview {
			if contextDecision == "" {
				fmt.Fprintf(os.Stderr, "commandem: run %s requires --context task_only, reviewed_matrix, or cancel.\n", runID)
				return 2
			}
			reviewRevision := ""
			if contextDecision == agents.ContextDecisionReviewedMatrix {
				review, reviewErr := continuationrelay.ReadReviewedRelay(runID)
				if reviewErr != nil || review.Status != continuationrelay.ReviewedRelayArmed {
					fmt.Fprintf(os.Stderr, "commandem: run %s has no readable armed review; run `commandem transition review --arm-run %s ...` first.\n", runID, runID)
					return 1
				}
				reviewRevision = review.ReviewRevision
			}
			resolved, resolveErr := store.ResolveContextReview(runID, contextDecision, reviewRevision, time.Now().UTC())
			if resolveErr != nil {
				fmt.Fprintf(os.Stderr, "commandem: resolve context review: %v\n", resolveErr)
				return 1
			}
			if contextDecision == agents.ContextDecisionCancel {
				fmt.Printf("commandem: run %s cancelled at context review.\n", runID)
				return 0
			}
			r = resolved
		} else if contextDecision != "" {
			fmt.Fprintf(os.Stderr, "commandem: run %s is %q, not awaiting_context_review; --context refused.\n", runID, r.Phase)
			return 1
		}
		if r.Phase != agents.AwaitingApproval {
			fmt.Fprintf(os.Stderr,
				"commandem: run %s is %q, not 'awaiting-approval' - refused.\n",
				runID, r.Phase)
			return 1
		}
		targets = []*agents.AgentRun{r}
	default: // --all
		targets = store.RunsByPhase(agents.AwaitingApproval)
		if len(targets) == 0 {
			fmt.Println("commandem: nothing awaiting approval.")
			return 0
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	ok, failed := 0, 0
	for _, r := range targets {
		// Hosted credits require this owner's exact run approval. Bulk,
		// unattended and plugin invocations cannot authorize that spend.
		if r.Node != "" && (all || os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
			fmt.Fprintf(os.Stderr, "commandem: hosted run %s needs an exact owner approve --run; bulk, unattended and plugin approval refused.\n", r.RunID)
			failed++
			continue
		}
		if ctx.Err() != nil {
			fmt.Fprintln(os.Stderr, "commandem: interrupted - remaining runs left awaiting-approval.")
			break
		}
		fmt.Printf("commandem: executing run %s (%s, write permission)...\n", r.RunID, r.Project)
		if err := executeRun(ctx, store, r, !inPlace); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: run %s failed: %v\n", r.RunID, err)
			failed++
			continue
		}
		ok++
		fmt.Printf("commandem: run %s -> done (review the diff; push is yours).\n", r.RunID)
	}
	fmt.Printf("commandem: approved %d, failed %d.\n", ok, failed)
	if failed > 0 {
		return 1
	}
	return 0
}

// executeRun runs one awaiting-approval AgentRun with write
// permission. Phase transitions are committed BEFORE the spawn
// (crash-safe, the commandem-next discipline); RiskyToolDenylist
// applies inside agents.Execute exactly as everywhere else.
//
// isolate (the default; `approve --in-place` turns it off) runs the approved
// plan in a throwaway git worktree on a fresh branch, like autopilot and
// runner --worktree. Two reasons, both observed 2026-09-24: an open chat on
// the project holds the per-project agent lock on its working dir, so an
// in-place Approve from the app ALWAYS failed with "an agent (chat) is
// already running" while the owner was talking to it; and an approved run's
// changes belong on a reviewable branch, not in the tree the chat is editing.
func executeRun(ctx context.Context, store *agents.Store, r *agents.AgentRun, isolate bool) error {
	// A run's cost cap lives in a sidecar older processes cannot strip. If that
	// file cannot be read, a capped run's cap cannot be verified, and falling
	// back to the $5 per-invocation backstop would silently ignore it.
	if cerr := store.CapsError(); cerr != nil {
		return fmt.Errorf("execute refused: run cost caps cannot be verified (%v); fix or remove run_caps.json in the support directory", cerr)
	}
	// Claim FIRST, atomically, before any worktree/spawn work: two concurrent
	// approvals of the same run (the same project open in two panes, each
	// independently offering "Approve & Execute" for the same underlying
	// run, or a UI click racing a CLI call) must not both pass a stale
	// AwaitingApproval read and each spawn their own isolated worktree +
	// turn. See ClaimForApproval's doc comment.
	claimed, cerr := store.ClaimForApproval(r.RunID, os.Getpid(), agents.ProcLstart(os.Getpid()))
	if cerr != nil {
		return fmt.Errorf("execute failed: %w", cerr)
	}
	// Stamp the claimed fields onto the CALLER's r rather than swapping to
	// claimed's pointer: mutate() reloads the store from disk under the
	// flock before ClaimForApproval's closure runs, so claimed is a
	// distinct struct even for the same RunID. Callers (and their tests)
	// hold onto their own r and expect it mutated in place.
	r.Phase, r.PID, r.ProcStarted, r.StartedAt =
		claimed.Phase, claimed.PID, claimed.ProcStarted, claimed.StartedAt
	// Claim reloads the budget guards. Preserve the reviewed task/plan and the
	// stricter positive cap, while spend/unknown-turn evidence only increases.
	if claimed.MaxBudgetUSD > 0 && (r.MaxBudgetUSD <= 0 || claimed.MaxBudgetUSD < r.MaxBudgetUSD) {
		r.MaxBudgetUSD = claimed.MaxBudgetUSD
	}
	if claimed.SpentUSD > r.SpentUSD {
		r.SpentUSD = claimed.SpentUSD
	}
	if claimed.UnreportedTurns > r.UnreportedTurns {
		r.UnreportedTurns = claimed.UnreportedTurns
	}

	// A run with its own cap charges every turn below to one ledger.
	ctx = withRunBudget(ctx, r)
	if r.Node != "" {
		// Reuse the atomic approval claim before any API call, so duplicate
		// approvals cannot create multiple budgeted hosted sessions.
		runnerExecuteManaged(ctx, store, r, func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", args...)
		})
		if r.Phase != agents.Done {
			return fmt.Errorf("execute failed: %s", r.Err)
		}
		return nil
	}
	cfg := projectByName(r.Project)
	if cfg == nil {
		r.Phase = agents.Failed
		r.Err = "project no longer in registry"
		r.EndedAt = time.Now().UTC()
		_ = store.PutRun(r) // best-effort; already returning failure
		return fmt.Errorf("execute failed: %s", r.Err)
	}
	ctx = withProjectChildCredentials(ctx, cfg, true, nil)
	// Admission runs before any worktree exists: a refused engine must leave
	// nothing behind (D3: approval does not waive the non-Claude verify gate).
	binding := runnerRole(*cfg, r, true)
	binding = executionRole(binding)
	binding, xerr := bindStoredDispatchAccount(binding, r.Account)
	if xerr != nil {
		r.Phase = agents.Failed
		r.Err = xerr.Error()
		r.EndedAt = time.Now().UTC()
		_ = store.PutRun(r)
		return xerr
	}
	if _, err := admitEngine(engineAdmission{Agent: binding.Agent, Surface: engineSurfaceApprove, Phase: engineExecute,
		Verify: runVerificationFloor(r, "")}); err != nil {
		r.Phase, r.Err, r.EndedAt = agents.Failed, err.Error(), time.Now().UTC()
		_ = store.PutRun(r)
		return err
	}
	if err := validateRunBudgetRoute(r, binding.Agent, r.LimitFailover); err != nil {
		r.Phase, r.Err, r.Reason, r.EndedAt = agents.Failed, err.Error(), "budget", time.Now().UTC()
		_ = store.PutRun(r)
		return err
	}
	discloseRole(binding)
	posture := agents.PostureFor(binding.Agent, false, agents.ApprovedExecuteMode(r.Mode)).SingleInvocation()
	r.Posture = &posture
	r.Role, r.Model, r.Agent, r.Account = string(binding.Role), binding.Model, binding.Agent, binding.Account
	r.FallbackAccount = binding.FallbackAccount
	if err := store.PutRun(r); err != nil {
		return err
	}
	runDir := cfg.WorkingDir
	var wt *worktree.Worktree
	if isolate {
		var w *worktree.Worktree
		var werr error
		if r.WorktreeBranch != "" {
			w, werr = worktree.ResumeAt(cfg.WorkingDir, r.WorktreeBranch, r.WorktreeTip, resumeAnchor(r)...)
		} else {
			w, werr = worktree.CreateForRun(cfg.WorkingDir, "approve-"+cfg.Name, time.Now().Format("20060102-150405"))
		}
		if werr != nil {
			r.Phase = agents.Failed
			r.Err = "isolated worktree: " + werr.Error() + " (retry with --in-place to run in the project directory)"
			r.EndedAt = time.Now().UTC()
			_ = store.PutRun(r)
			return fmt.Errorf("execute failed: %s", r.Err)
		}
		wt, runDir = w, w.Dir
		r.StartCommit = w.Base() // actual worktree base at run start
		fmt.Printf("commandem: run %s: executing in isolated worktree %s (branch %s)\n", r.RunID, w.Dir, w.Branch)
	}
	// finishWorktree commits whatever the agent changed onto the branch and
	// keeps it for review (or discards an empty one). It runs on success AND
	// failure: a verify-failed branch is exactly the partial diff to inspect.
	finishWorktree := func() {
		if wt == nil {
			return
		}
		if stat := presentWorktree(wt, "commandem approve: "+shorten(r.Task, 50)); stat != "" {
			r.WorktreeBranch = wt.Branch
			r.WorktreeTip, _ = worktree.RecordedTip(wt.Branch)
			r.WorktreeAnchor = recordedAnchor(wt.Branch)
		}
		wt = nil
	}
	defer finishWorktree()
	var out, sessionID string
	var cost float64
	makeTurn := func(active roleRow) autopilot.TurnFunc {
		return func(ctx context.Context, task, resume string) (string, string, float64, error) {
			et, err := newEngineTurn(engineTurnSpec{Row: active, Project: cfg.Name, Surface: engineSurfaceApprove, Phase: engineExecute,
				Verify: runVerificationFloor(r, "")}, agents.ApprovedExecuteMode(r.Mode))
			if err != nil {
				return "", "", 0, err
			}
			// Effort comes from the stored run, as before.
			return et.Approved(runDir, r.Mode, r.Effort, resolveMemLimit(cfg))(ctx, task, resume)
		}
	}
	orderedFallbacks, xerr := resolveLimitFallbacks(binding, r.LimitFailover)
	if xerr == nil {
		makeTurn, xerr = contextReviewResumeFactory(r, binding, orderedFallbacks, makeTurn)
	}
	if xerr == nil {
		persistSwitch := func(from, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
			r.Agent, r.Account, r.Model = fallback.Agent, fallback.Account, fallback.Model
			r.FailoverFrom = failoverIdentity(from)
			r.QuotaResetAt = resetAt
			r.FailoverHistory = append(r.FailoverHistory, transition)
			return store.PutRun(r)
		}
		logSwitch := func(message string) { fmt.Fprintf(os.Stderr, "commandem: run %s: %s\n", r.RunID, message) }
		var turn autopilot.TurnFunc
		var failover *dispatchFailover
		persistRelayState := func(transition agents.FailoverTransition) error {
			r.FailoverHistory = finalizeFailoverHistory(r.FailoverHistory, []agents.FailoverTransition{transition})
			return store.PutRun(r)
		}
		reviewedRelay := reviewedRelayHooksForRun(r, persistRelayState)
		if len(orderedFallbacks) > 0 {
			turn, failover = withOrderedFailover(binding, orderedFallbacks, makeTurn, nil, persistSwitch, logSwitch, reviewedRelay)
		} else {
			turn, failover = withDeclaredFailover(binding, makeTurn, persistSwitch, logSwitch, reviewedRelay)
		}
		execTask, execResume := approvedPlanTask(r.Task, agents.ResolveStoredPlan(r.Plan, os.ReadFile)), ""
		if r.SessionID != "" && (r.ContextReview == nil || r.ContextReview.State != "resolved") {
			execTask, execResume = quotaResumePrompt, r.SessionID
		}
		out, sessionID, cost, xerr = turn(ctx, execTask, execResume)
		if sessionID != "" {
			r.SessionID = sessionID
		}
		r.Account = failover.Account
		r.Agent, r.Model = failover.Agent, failover.Model
		r.FailoverFrom = failover.FailoverFrom
		r.QuotaResetAt = firstNonEmpty(r.QuotaResetAt, failover.QuotaResetAt)
		r.FailoverHistory = finalizeFailoverHistory(r.FailoverHistory, failover.History)
	}
	var gateResult *gatecontract.GateResult
	gateFailureReason := ""
	if xerr == nil && r.GateContract != nil {
		statusCmd := safegit.Command(ctx, runDir, "status", "--porcelain")
		statusOut, statusErr := statusCmd.Output()
		if statusErr != nil {
			gateFailureReason = "gate-infrastructure-error"
			xerr = fmt.Errorf("gate could not inspect worktree diff: %w", statusErr)
		} else {
			result := gatecontract.Evaluate(ctx, *r.GateContract, runDir, r.RunID,
				len(bytes.TrimSpace(statusOut)) > 0, nil)
			gateResult = &result
			if result.Status != gatecontract.ResultPassed {
				gateFailureReason = "gate-" + string(result.Status)
				xerr = fmt.Errorf("evidence-backed gate %s", result.Status)
			}
		}
	}
	if xerr == nil && r.VerifyCmd != "" {
		check := gateCommand(ctx, runDir, r.VerifyCmd)
		if output, err := check.CombinedOutput(); err != nil {
			r.VerifyFailed = true
			xerr = fmt.Errorf("verify failed: %w: %s", err, output)
		}
	}
	if wt != nil && xerr == nil {
		ierr := wt.CheckIntegrity()
		r.RefChanges = wt.RefChanges()
		if ierr == nil {
			// Capture now: a capture that fails (an LFS-style filter outside the roots) fails the run.
			if _, cerr := wt.Commit("commandem approve: " + shorten(r.Task, 50)); cerr != nil {
				ierr = fmt.Errorf("capture failed: %w", cerr)
			}
			r.ReviewCaveats = wt.ReviewCaveats()
			if nerr := notCapturedError(wt); ierr == nil && nerr != nil {
				r.NotCaptured = wt.NotCapturedPaths()
				ierr = nerr
			}
		}
		if ierr != nil {
			gateFailureReason = "worktree-integrity"
			xerr = fmt.Errorf("run failed, its work was kept in %s for inspection and nothing was merged: %w", wt.Dir, ierr)
		}
	}
	r.EndedAt = time.Now().UTC()
	finishWorktree()
	if xerr != nil {
		if applyContextReviewPause(r, xerr, time.Now().UTC()) {
			if err := store.PutRun(r); err != nil {
				return fmt.Errorf("persist context review pause: %w", err)
			}
			return xerr
		}
		r.Phase = agents.Failed
		r.Err = xerr.Error()
		r.Reason = firstNonEmpty(gateFailureReason, runStopReason(xerr, "error"))
		if _, _, resetAt, exhausted := agents.QuotaDetails(xerr); exhausted {
			r.Reason = "quota_exhausted"
			r.QuotaResetAt = firstNonEmpty(resetAt, r.QuotaResetAt)
		}
		_ = store.PutRun(r) // best-effort; execute error returned below
		_ = agents.AppendReceipt(agents.Receipt{OriginSignal: r.OriginSignal, Posture: r.Posture,
			Role: r.Role, Account: r.Account, FallbackAccount: r.FallbackAccount,
			FailoverFrom: r.FailoverFrom, FailoverHistory: r.FailoverHistory, QuotaResetAt: r.QuotaResetAt,
			Project: cfg.Name, Task: r.Task, Kind: "runner", Model: r.Model,
			Agent: r.Agent, Effort: r.Effort,
			Reason: r.Reason, CostUSD: cost, CumulativeUSD: cumulativeUSD(r), BudgetCapUSD: capOf(r), RunID: r.RunID, SessionID: sessionID,
			Gate: gateResult, MissionRef: r.MissionRef,
		}.WithCheck(runCheck(r, ""), approvedFailureOutcome(runCheck(r, ""), gateResult, r.VerifyFailed)))
		return xerr
	}
	r.Phase = agents.Done
	r.Reason = "done"
	r.Err = ""
	r.Plan = r.Plan + "\n\n--- executed ---\n" + out
	if err := store.PutRun(r); err != nil {
		return err
	}
	return agents.AppendReceipt(agents.Receipt{OriginSignal: r.OriginSignal, Posture: r.Posture,
		Role: r.Role, Account: r.Account, FallbackAccount: r.FallbackAccount,
		FailoverFrom: r.FailoverFrom, FailoverHistory: r.FailoverHistory, QuotaResetAt: r.QuotaResetAt,
		Project: cfg.Name, Task: r.Task, Kind: "runner", Model: r.Model,
		Agent: r.Agent, Effort: r.Effort,
		Reason: "done", CostUSD: cost, CumulativeUSD: cumulativeUSD(r), BudgetCapUSD: capOf(r), RunID: r.RunID, SessionID: sessionID,
		Gate: gateResult, MissionRef: r.MissionRef,
	}.WithCheck(runCheck(r, ""), passedOutcome(runCheck(r, ""))))
}

// approvedPlanTask is the execution prompt for an approved plan. Before
// 2026-09-24 every approve path executed the ORIGINAL task in a fresh
// session: the plan the owner reviewed never reached the executing agent, so
// approval authorized one thing and the run could do another. The plan now
// rides in the prompt, labelled as reviewed, with an explicit instruction to
// report rather than silently diverge.
//
// humanApproved labels the plan honestly: the runner's --auto-execute path
// also carries its plan forward, but nobody reviewed it, so it must not be
// presented to the agent as owner-approved.
func approvedPlanTask(task, plan string) string { return planExecutionTask(task, plan, true) }

func planExecutionTask(task, plan string, humanApproved bool) string {
	plan = strings.TrimSpace(plan)
	if plan == "" {
		return task
	}
	label := "APPROVED PLAN (reviewed and approved by the owner)"
	if !humanApproved {
		label = "PLAN (produced by this run's planning turn; auto-executed, not human-reviewed)"
	}
	return task + "\n\n--- " + label + " ---\n" + plan +
		"\n--- END PLAN ---\n\nImplement the plan above. Follow it; if a step " +
		"proves wrong or impossible, say which and why instead of silently doing something else."
}

// cmdEnqueue records a cross-project agent task as a queued AgentRun.
// It NEVER spawns claude - it is pure durable state, the safe
// foundation of the 15b runtime. `commandem runner` (a later, opt-in
// verb) is what actually executes queued runs; until then this is a
// durable cross-project agent todo and nothing autonomous happens.
func cmdEnqueue(cmd *cobra.Command, args []string) int {
	originSignal, originErr := originSignalFlag(cmd)
	if originErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", originErr)
		return 2
	}
	role, roleErr := commandRole(cmd, roles.Worker)
	if roleErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", roleErr)
		return 2
	}
	agentName, _ := cmd.Flags().GetString("agent")
	model, _ := cmd.Flags().GetString("model")
	accountName, _ := cmd.Flags().GetString("account")
	effort, _ := cmd.Flags().GetString("effort")
	force, _ := cmd.Flags().GetBool("force")
	tag, _ := cmd.Flags().GetString("tag")
	group, _ := cmd.Flags().GetString("group")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	gateID, _ := cmd.Flags().GetString("gate")
	expectedGateRevision, _ := cmd.Flags().GetString("gate-revision")
	missionRaw, _ := cmd.Flags().GetString("mission")
	maxBudget, budgetErr := parseRunBudgetFlag(cmd)
	if budgetErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", budgetErr)
		return 2
	}
	if maxBudget > 0 && (tag != "" || group != "") {
		fmt.Fprintln(os.Stderr, "commandem: --max-budget-usd requires one project; refusing to drop it for --tag/--group.")
		return 2
	}
	if expectedGateRevision != "" && gateID == "" {
		fmt.Fprintln(os.Stderr, "commandem: --gate-revision requires --gate")
		return 2
	}
	if agentName != "" {
		if _, err := resolveAutopilotAgent(agentName); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
		// The runner and approve admit an engine again before spawning and would
		// always refuse these; refuse here too, before any run record exists, so
		// a dead queue entry is never staged (engine canary P5, 2026-11-12).
		if err := refuseUnverifiedSandboxEngine(agentName, engineSurfaceRunner); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
		if err := refuseToollessUnattended(agentName); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
	}

	mode := resolveModeCobra(cmd, "plan")
	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr,
			"commandem: invalid --mode %q (%s).\n", mode, agents.ModesHelp())
		return 2
	}

	// --tag/--group stage the SAME task for every matching project (no <pattern>
	// positional then; all args are the task). Plan-only, so it spends nothing
	// until you start the runner.
	if tag != "" || group != "" {
		if agentName != "" {
			fmt.Fprintln(os.Stderr, "commandem: --agent with --tag/--group is not supported until each destination route is preflighted; use a role binding instead")
			return 2
		}
		if gateID != "" {
			fmt.Fprintln(os.Stderr, "commandem: --gate requires one project so its frozen revision is unambiguous")
			return 2
		}
		if missionRaw != "" {
			fmt.Fprintln(os.Stderr, "commandem: --mission requires one project so the Mission reference is unambiguous")
			return 2
		}
		if len(args) < 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem enqueue --group <g> <task...>")
			return 2
		}
		if !cmd.Flags().Changed("role") {
			role = ""
		}
		return enqueueMany(tag, group, strings.Join(args, " "), mode, model, effort, force, string(role), verifyCmd, accountName, cmd.Flags().Changed("account"), originSignal)
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem enqueue [--mode M] <pattern> <task...> (or --tag/--group <task...>, or <node>:<project> <task...> for a fleet node)")
		return 2
	}

	// FLEET remote-enqueue: a `<node>:<project>` target STAGES the task on a
	// registered Outpost node over its own gated /api/dispatch, mirroring the
	// `kill --run <node>:<id>` through-path. It is the safest push-work rung --
	// enqueue stages a durable run and executes nothing; the node's runner runs
	// it later under the node's guardrails. We route remote ONLY when the prefix
	// is a REGISTERED node, so a local project whose name happens to contain ':'
	// still resolves locally (the colon alone doesn't hijack it).
	if nodeName, project, ok := fleet.SplitRunID(args[0]); ok {
		if n, found := fleet.FindNode(nodeName); found {
			// Managed Agents surface (M3, design-agent-builder.md section
			// 5.2): unlike an Outpost node, enqueue makes NO HTTP call at
			// all -- Managed Agents has no server-side "queued" state of
			// its own (session creation starts the agent immediately), so
			// commandem's own local queue IS the queue here, exactly like
			// an ordinary project enqueue. `commandem runner` is what
			// dispatches it later (runnerExecuteManaged, runner.go).
			if n.IsManaged() {
				if gateID != "" || cmd.Flags().Changed("account") || agentName != "" || missionRaw != "" || maxBudget > 0 {
					fmt.Fprintln(os.Stderr, "commandem: --gate/--account/--agent/--mission are not supported for a managed-agents enqueue target yet; refusing to drop them (--max-budget-usd included)")
					return 2
				}
				task := strings.Join(args[1:], " ")
				return enqueueManaged(n, project, task, originSignal)
			}
			if originSignal != "" {
				fmt.Fprintln(os.Stderr, "commandem: --origin-signal is not yet carried by fleet-node enqueue; refusing to drop it")
				return 2
			}
			if gateID != "" {
				fmt.Fprintln(os.Stderr, "commandem: --gate is not yet carried by the fleet-node enqueue contract; refusing to drop it")
				return 2
			}
			if maxBudget > 0 {
				fmt.Fprintln(os.Stderr, "commandem: --max-budget-usd is not carried by the fleet-node enqueue contract; refusing to drop it")
				return 2
			}
			if missionRaw != "" {
				fmt.Fprintln(os.Stderr, "commandem: --mission is not yet carried by the fleet-node enqueue contract; refusing to drop it")
				return 2
			}
			if cmd.Flags().Changed("account") {
				fmt.Fprintln(os.Stderr, "commandem: --account for fleet-node enqueue is not supported until the node dispatch contract carries accounts; refusing to drop it")
				return 2
			}
			if agentName != "" {
				fmt.Fprintln(os.Stderr, "commandem: --agent for fleet-node enqueue is not supported until the node dispatch contract carries providers; refusing to drop it")
				return 2
			}
			task := strings.Join(args[1:], " ")
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := fleet.EnqueueRemote(ctx, n, project, task); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: enqueue on node %q: %v\n", nodeName, err)
				return 1
			}
			fmt.Printf("commandem: staged a task for %q on fleet node %q (its runner will run it; watch with `commandem queue`).\n", project, nodeName)
			return 0
		}
	}

	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	if !cmd.Flags().Changed("role") {
		role = resolveTaskRunRole(*cfg, "implement", strings.Join(args[1:], " "), "", model, "").Role
	}
	if maxBudget > 0 {
		// A limits.failover agent: link to a non-claude agent has no per-turn
		// cap either, so the run's bound would silently lapse on a switch.
		if prefs, perr := support.LoadPreferences(); perr == nil {
			limits := cfg.Limits
			if live, lerr := registry.LoadManifest(cfg.WorkingDir); lerr == nil {
				limits = live.Limits
			}
			if rule, rerr := limitpolicy.Resolve(prefs.Limits, limits, limitpolicy.Session{}); rerr == nil {
				if why := capFailoverRefusal(launchFallbackAgents(rule.Failover)); why != "" {
					fmt.Fprintln(os.Stderr, "commandem:", why)
					return 2
				}
			}
		}
		// The cap is charged to reported cost, which only claude reports today.
		// Refuse an inert flag rather than accept it and not enforce it.
		if a := executionRole(resolveRunRole(*cfg, role, agentName, model)).Agent; a != "claude" {
			fmt.Fprintf(os.Stderr, "commandem: --max-budget-usd is not enforceable for agent %q: its cost is not tracked yet, so the cap would be inert. Use a claude binding, or omit the flag.\n", a)
			return 2
		}
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	choice, merr := resolveMissionChoice(cmd, *cfg, "enqueue")
	if merr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", merr)
		return 2
	}
	missionRef := choice.Ref
	task := strings.Join(args[1:], " ")
	gateRevision := ""
	var frozenGate *gatecontract.GateContract
	if gateID != "" {
		gatePath, pathErr := gatecontract.ContractPath(cfg.WorkingDir, gateID, "")
		if pathErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: gate:", pathErr)
			return 2
		}
		contract, loadErr := gatecontract.Load(gatePath)
		if loadErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: gate:", loadErr)
			return 2
		}
		resolved, resolveErr := contract.WithRevision()
		if resolveErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: gate:", resolveErr)
			return 2
		}
		if resolved.Readiness(time.Now(), 24*time.Hour) != gatecontract.ReadinessPreflighted {
			fmt.Fprintf(os.Stderr, "commandem: gate %q is %s; review and preflight it before queueing\n", gateID, resolved.Readiness(time.Now(), 24*time.Hour))
			return 2
		}
		if expectedGateRevision != "" && resolved.Revision != expectedGateRevision {
			fmt.Fprintf(os.Stderr, "commandem: gate %q changed after dispatch review (reviewed %s, current %s); reopen the review before queueing\n",
				gateID, expectedGateRevision, resolved.Revision)
			return 2
		}
		gateRevision = resolved.Revision
		frozenGate = &resolved
	}
	runAgent, runAccount := "", ""
	if agentName != "" {
		runAgent = executionRole(resolveRunRole(*cfg, role, agentName, model)).Agent
	}
	if cmd.Flags().Changed("account") {
		row := executionRole(resolveRunRole(*cfg, role, agentName, model))
		row, err := bindDispatchAccount(row, accountName)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
		runAgent, runAccount = row.Agent, row.Account
	}

	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		OriginSignal:   originSignal,
		Agent:          runAgent,
		Account:        runAccount,
		Role:           string(role),
		RunID:          agents.NewRunID(),
		Project:        cfg.Name,
		Task:           task,
		Mode:           mode,
		Model:          model,
		Effort:         effort,
		Phase:          agents.Queued,
		Unattended:     true,
		EnqueuedAt:     time.Now().UTC(),
		VerifyCmd:      verifyCmd,
		GateContractID: gateID, GateContractRevision: gateRevision, GateContract: frozenGate,
		MissionRef: missionRef, MaxBudgetUSD: maxBudget,
		RunLinks: agents.RunLinks{MissionID: choice.ID, MissionBasis: choice.Basis},
	}
	if err := agentStore.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: enqueue failed: %v\n", err)
		return 1
	}
	fmt.Println(i18n.T("agent.enqueued", shorten(task, 60), cfg.Name, mode, r.RunID))
	fmt.Println(i18n.T("agent.enqueued_hint"))
	return 0
}

// enqueueManaged stages a Managed Agents task as a DURABLE LOCAL AgentRun --
// no HTTP call at all (M3 acceptance: "enqueue stages with no POST"), unlike
// fleet.EnqueueRemote's immediate dispatch to an Outpost node's own queue.
// `project` is a free-form label (commandem_project metadata on the eventual
// session), not required to be a locally registered project: a hosted
// session runs in Anthropic's own sandboxed environment, never the local
// checkout, so none of the local health/worktree/role machinery applies.
//
// Node stays set on the persisted record even after the runner later
// dispatches it (runnerExecuteManaged) -- a deliberate, disclosed exception
// to AgentRun.Node's doc comment ("never persisted... only in-memory for
// runs folded in from `commandem fleet` nodes"), which predates Managed
// Agents: a Managed run has no remote queue of its own to delegate to the
// way an Outpost node does, so commandem's local store IS its queue for the
// run's entire pre-dispatch lifetime, exactly like an ordinary local
// project's queued run.
func enqueueManaged(n fleet.Node, project, task, originSignal string) int {
	project = strings.TrimSpace(project)
	task = strings.TrimSpace(task)
	if project == "" {
		fmt.Fprintln(os.Stderr, "commandem: enqueue needs a project label after the fleet surface name, e.g. `enqueue anthropic:myproject \"...\"`.")
		return 2
	}
	if task == "" {
		fmt.Fprintln(os.Stderr, "commandem: enqueue needs a task.")
		return 2
	}
	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		OriginSignal: originSignal,
		RunID:        agents.NewRunID(),
		Node:         n.Name,
		Project:      project,
		Task:         task,
		Phase:        agents.Queued,
		Unattended:   true,
		EnqueuedAt:   time.Now().UTC(),
	}
	if err := agentStore.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: enqueue failed: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: staged a managed-agents task for %q on %q (run %s); `commandem runner` will create the session.\n", project, n.Name, r.RunID)
	return 0
}

// enqueueMany stages the same plan-only task for every project matching the
// tag/group filter -- the "queue work for the whole group" path. Still
// plan-only: nothing executes until the runner is started.
func enqueueMany(tag, group, task, mode, model, effort string, force bool, role, verifyCmd, accountName string, accountExplicit bool, originSignal string) int {
	set, err := projectsMatchingTagGroup(tag, group)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(set) == 0 {
		fmt.Println("commandem: no projects match the filter.")
		return 0
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	accounts := make(map[string]roleRow, len(names))
	if accountExplicit {
		// Validate the entire batch before writing its first run so a typo never
		// leaves a surprising half-queued fan-out.
		for _, name := range names {
			cfg := projectByName(name)
			if cfg == nil {
				continue
			}
			projectRole := roles.Role(role)
			if projectRole == "" {
				projectRole = resolveTaskRunRole(*cfg, "implement", task, "", model, "").Role
			}
			row, rerr := bindDispatchAccount(executionRole(resolveRunRole(*cfg, projectRole, "", model)), accountName)
			if rerr != nil {
				fmt.Fprintf(os.Stderr, "commandem: %s: %v\n", name, rerr)
				return 2
			}
			accounts[name] = row
		}
	}

	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}

	queued := 0
	for _, name := range names {
		if err := checkHealthy(name, force); err != nil {
			fmt.Fprintf(os.Stderr, "commandem:   skip %s: %v\n", name, err)
			continue
		}
		projectRole := role
		if projectRole == "" {
			if cfg := projectByName(name); cfg != nil {
				projectRole = string(resolveTaskRunRole(*cfg, "implement", task, "", model, "").Role)
			}
		}
		r := &agents.AgentRun{
			OriginSignal: originSignal,
			Agent:        accounts[name].Agent,
			Account:      accounts[name].Account,
			Role:         projectRole,
			RunID:        agents.NewRunID(),
			Project:      name,
			Task:         task,
			Mode:         mode,
			Model:        model,
			VerifyCmd:    verifyCmd,
			Effort:       effort,
			Phase:        agents.Queued,
			Unattended:   true,
			EnqueuedAt:   time.Now().UTC(),
		}
		if err := agentStore.PutRun(r); err != nil {
			fmt.Fprintf(os.Stderr, "commandem:   skip %s: %v\n", name, err)
			continue
		}
		queued++
		fmt.Println(i18n.T("agent.enqueued_for", name, mode, r.RunID))
	}
	fmt.Println(i18n.T("agent.enqueued_summary", queued))
	return 0
}

// cmdQueue lists every AgentRun across projects, grouped by phase
// (the aggregated review surface). Read-only.
func cmdQueue(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	prune, _ := cmd.Flags().GetBool("prune")
	watch, _ := cmd.Flags().GetBool("watch")
	showReceipts, _ := cmd.Flags().GetBool("receipts")
	timeline, _ := cmd.Flags().GetBool("timeline")
	if repair, _ := cmd.Flags().GetBool("repair-caps"); repair {
		return queueRepairCaps()
	}

	swarmID, err := resolveSwarmFacet(cmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if timeline {
		runID := ""
		if len(args) > 0 {
			runID = args[0]
		}
		return queueTimeline(runID, jsonOut, swarmID)
	}
	if one, _ := cmd.Flags().GetString("run"); one != "" {
		return queueShowRun(one, jsonOut, swarmID)
	}
	if showReceipts {
		md, _ := cmd.Flags().GetBool("md")
		groupBy, _ := cmd.Flags().GetString("group-by")
		period, _ := cmd.Flags().GetString("period")
		return printReceipts(jsonOut, md, groupBy, period, swarmID)
	}
	if watch {
		return watchQueue(swarmID)
	}
	return queueOnce(jsonOut, prune, swarmID)
}

// queueShowRun prints one LOCAL run with its full plan. It is the narrow read
// the app's plan card uses: the full queue listing pulls every fleet node
// (seconds when a node is unreachable) and every run, and the stream snapshot
// deliberately carries no plan text (it ticks every 3s for every project).
// A plan that only points at a plans/*.md file is resolved to the file.
func queueShowRun(runID string, jsonOut bool, swarmIDs ...string) int {
	store, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	r := store.GetRun(runID)
	if r == nil || !matchesSwarmFacet(r.SwarmID, swarmIDs) {
		fmt.Fprintf(os.Stderr, "commandem: no run %q.\n", runID)
		return 1
	}
	shown := *r
	shown.Plan = agents.ResolveStoredPlan(r.Plan, os.ReadFile)
	if jsonOut {
		// runJSON (not the bare AgentRun) so enqueued_at/started_at/ended_at
		// are omitted-when-zero like the list path -- the menubar's
		// CommandemAgentRuns.one() decodes this exact {"run": ...} shape.
		b, err := json.MarshalIndent(map[string]any{"run": runJSON{AgentRun: &shown}}, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("run %s  %s  %s\n\ntask: %s\n", shown.RunID, shown.Project, shown.Phase, shown.Task)
	if shown.Plan != "" {
		fmt.Printf("\nplan:\n%s\n", shown.Plan)
	}
	if shown.Err != "" {
		fmt.Printf("\nerror: %s\n", shown.Err)
	}
	if shown.Phase == agents.AwaitingContextReview && shown.ContextReview != nil {
		fmt.Printf("\ncontext review: %s -> %s (%s)\n", shown.ContextReview.SourceIdentity,
			shown.ContextReview.DestinationIdentity, shown.ContextReview.Reason)
		fmt.Printf("actions: commandem approve --run %s --context task_only|reviewed_matrix|cancel\n", shown.RunID)
	}
	return 0
}

// fleetQueueTimeout bounds how long a `commandem queue` render waits on remote
// fleet nodes before giving up on the slow ones (shorter than the per-node HTTP
// timeout so the interactive listing / --watch tick stays responsive).
const fleetQueueTimeout = 3 * time.Second

// runJSON is the exact shape `commandem queue --json` serializes (and what
// the menubar's Agents window decodes -- CommandemAgentRuns.swift reads
// `commandem queue --json` directly, not a web endpoint). It embeds
// *agents.AgentRun by pointer so every AgentRun field flattens into the
// row, plus Live (computed per-tick, not part of the durable record).
//
// It has its OWN MarshalJSON for EnqueuedAt/StartedAt/EndedAt rather than
// giving agents.AgentRun one: AgentRun is embedded like this in more than
// one place (execsurface.Run, cmd/commandem/private_demo.go), and a method
// on AgentRun itself would get PROMOTED to every one of those wrappers,
// silently dropping whatever fields THEY add (Live here, Bucket/Suggest on
// project.Project's own near-identical hazard -- see runs.go's matching
// note). A method declared directly on runJSON, a package-level type used
// only here, has no such risk.
type runJSON struct {
	*agents.AgentRun
	Live string `json:"live,omitempty"`
}

func (r runJSON) MarshalJSON() ([]byte, error) {
	type wire runJSON
	var enqueuedAt, startedAt, endedAt *time.Time
	if r.AgentRun != nil {
		enqueuedAt = wiretime.Ptr(r.AgentRun.EnqueuedAt)
		startedAt = wiretime.Ptr(r.AgentRun.StartedAt)
		endedAt = wiretime.Ptr(r.AgentRun.EndedAt)
	}
	return json.Marshal(struct {
		wire
		EnqueuedAt *time.Time `json:"enqueued_at,omitempty"`
		StartedAt  *time.Time `json:"started_at,omitempty"`
		EndedAt    *time.Time `json:"ended_at,omitempty"`
	}{
		wire:       wire(r),
		EnqueuedAt: enqueuedAt,
		StartedAt:  startedAt,
		EndedAt:    endedAt,
	})
}

// queueOnce loads + renders the agent run queue a single time (the body of the
// non-watch path; the --watch loop re-invokes it each tick).
func queueOnce(jsonOut, prune bool, swarmIDs ...string) int {
	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Self-heal: a worker that crashed/was killed mid-run can't leave
	// a run wedged in-flight - reconcile before we read or mutate.
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: reconcile warning: %v\n", rerr)
	}
	if prune {
		// Reconcile ran first, so a crashed in-flight run is already
		// failed and thus prunable here.
		n, perr := agentStore.PruneTerminalRuns()
		if perr != nil {
			fmt.Fprintf(os.Stderr, "commandem: prune failed: %v\n", perr)
			return 1
		}
		writer := io.Writer(os.Stdout)
		if jsonOut {
			writer = os.Stderr
		}
		fmt.Fprintf(writer, "commandem: archived %d terminal live run(s); pending failed/stopped history remains in the archive.\n", n)
		// fall through to list what remains
	}
	// Iterate the ExecutionSurface set (internal/execsurface) instead of
	// special-casing local + each remote node: the local host is a
	// LocalSurface, every registered `commandem fleet` node a NodeSurface, and
	// execsurface.MergeRuns folds them all -- namespaced, offline-tolerant --
	// into one slice. This is the seam a future third surface (Cowork/Design)
	// plugs into. BOUNDED so a slow/dead node adds at most fleetQueueTimeout of
	// latency to the disk-hot local listing rather than the full per-node HTTP
	// timeout. (A fully non-blocking background poll is the documented
	// fast-follow.) Node runs carry their live line on the surface Run; local
	// runs derive it lazily from the transcript at render time (Live is empty
	// here), so remoteLive holds only the node-sourced lines -- byte-identical
	// to the prior ListRuns()+remoteRunsForQueue merge.
	fctx, fcancel := context.WithTimeout(context.Background(), fleetQueueTimeout)
	surfaces := append([]execsurface.Surface{execsurface.Local(agentStore)}, fleetSurfaces()...)
	surfaceRuns, unreachable := execsurface.MergeRuns(fctx, surfaces)
	fcancel()
	runs := make([]*agents.AgentRun, 0, len(surfaceRuns))
	remoteLive := map[string]string{}
	for _, r := range surfaceRuns {
		if !matchesSwarmFacet(r.SwarmID, swarmIDs) {
			continue
		}
		runs = append(runs, r.AgentRun)
		if r.Live != "" {
			remoteLive[r.RunID] = r.Live
		}
	}
	// Scope to the ACTIVE workspace so the menubar Home + `commandem queue`
	// follow it (the same seam repos/activity use). MemberNames is nil when no
	// workspace is active -> no-op; --all-workspaces bypasses via ActiveName.
	// Display-only: the runner reads the store directly, so this never hides a
	// run from EXECUTION -- only from this listing. Remote node runs (non-member
	// projects) drop under a workspace, matching the activity feed's scope.
	if members := workspace.MemberNames(); members != nil {
		kept := make([]*agents.AgentRun, 0, len(runs))
		for _, r := range runs {
			if members[r.Project] {
				kept = append(kept, r)
			}
		}
		runs = kept
	}
	sort.Slice(runs, func(i, j int) bool {
		ei, ej := runs[i].EnqueuedAt, runs[j].EnqueuedAt
		zi, zj := ei.IsZero(), ej.IsZero()
		if zi != zj {
			return zj // a DATED run sorts before an undated (zero-time) one
		}
		if !zi && !ei.Equal(ej) {
			return ei.Before(ej)
		}
		return runs[i].RunID < runs[j].RunID // deterministic tiebreak: no --watch flicker
	})

	if jsonOut {
		// Enrich in-flight runs with a plain live-activity line so the app's
		// agents view can show what the agent is doing now, not just its phase.
		dirByName := projectDirMap()
		enriched := make([]runJSON, len(runs))
		for i, r := range runs {
			rj := runJSON{AgentRun: r}
			if r.Node != "" {
				rj.Live = remoteLive[r.RunID] // remote live comes over the wire
			} else if r.Phase == agents.Planning || r.Phase == agents.Executing || r.Phase == agents.WaitingQuota {
				rj.Live = runLiveLine(r, dirByName[r.Project])
			}
			enriched[i] = rj
		}
		// Object envelope with a named key (the --json convention + the web
		// /api/queue shape), replacing the legacy bare array. The menubar decoder
		// accepts both, so this needs no lockstep release. `runs` is never null:
		// an empty queue emits [].
		if enriched == nil {
			enriched = []runJSON{}
		}
		out, err := json.MarshalIndent(map[string]any{
			"runs": enriched, "schema_version": 1,
		}, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		noteUnreachableNodes(unreachable)
		return 0
	}
	if len(runs) == 0 {
		fmt.Println("commandem: no agent runs queued. `commandem enqueue <project> <task>` to add one.")
		return 0
	}
	// Group by phase, ordered queued -> in-flight -> terminal.
	order := []agents.Phase{
		agents.Queued, agents.Planning, agents.AwaitingApproval,
		agents.AwaitingContextReview, agents.Executing, agents.WaitingQuota, agents.Done, agents.Failed, agents.Killed,
	}
	byPhase := map[agents.Phase][]*agents.AgentRun{}
	for _, r := range runs {
		byPhase[r.Phase] = append(byPhase[r.Phase], r)
	}
	// Project name -> working dir, so an in-flight run can surface the live
	// tail of the claude transcript the agent is actively writing.
	dirByName := projectDirMap()
	// Safety net: render any phase a run reports that isn't in the fixed order
	// (e.g. a remote node on an older/legacy phase vocabulary) after the known
	// ones, so a run is never silently dropped from the listing.
	seen := map[agents.Phase]bool{}
	for _, ph := range order {
		seen[ph] = true
	}
	var extra []agents.Phase
	for ph := range byPhase {
		if !seen[ph] {
			extra = append(extra, ph)
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i] < extra[j] }) // deterministic
	renderOrder := append(append([]agents.Phase{}, order...), extra...)
	for _, ph := range renderOrder {
		group := byPhase[ph]
		if len(group) == 0 {
			continue
		}
		label := strings.ToUpper(string(ph))
		if label == "" {
			label = "UNKNOWN"
		}
		fmt.Printf("\n%s (%d)\n", label, len(group))
		for _, r := range group {
			fmt.Printf("  %s  %-16s  %s%s\n",
				r.RunID, r.Project, shorten(r.Task, 60), runMeta(r))
			// Live output: for a running phase, show what the agent is doing
			// right now. Remote runs carry their live line over the wire; local
			// runs read the last transcript turn.
			if r.Node != "" {
				if act := remoteLive[r.RunID]; act != "" {
					fmt.Printf("  %s  %s\n", strings.Repeat(" ", len(r.RunID)), act)
				}
			} else if ph == agents.Planning || ph == agents.Executing || ph == agents.WaitingQuota {
				if act := liveActivityLine(r, dirByName[r.Project]); act != "" {
					fmt.Printf("  %s  %s\n", strings.Repeat(" ", len(r.RunID)), act)
				}
			}
		}
	}
	noteUnreachableNodes(unreachable)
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
//
// CACHED with a short TTL (the in-process analog of the internal/cache
// snapshot idiom: cheap staleness bound, no invalidation protocol). The
// uncached scan is expensive -- claudesrc.Sessions fully parses EVERY
// transcript in the project's session dir, then Transcript re-reads the
// newest -- and the hot consumers re-invoke it per in-flight run per tick:
// the web server's /api/queue is polled every ~3s by the Mac app AND the
// phone, and `queue --watch` re-renders every 2s. The TTL collapses that to
// at most one scan per project per liveActivityTTL regardless of poller
// count; a few seconds of staleness is invisible in a "(3m ago)" line.
func liveActivityPlain(workingDir, sessionID string) string {
	if workingDir == "" || sessionID == "" {
		return ""
	}
	key := workingDir + "\x00" + sessionID
	now := time.Now()
	liveActCache.mu.Lock()
	if e, ok := liveActCache.m[key]; ok && now.Before(e.expires) {
		liveActCache.mu.Unlock()
		return e.val
	}
	liveActCache.mu.Unlock()
	v := liveActivityFetch(workingDir, sessionID)
	liveActCache.mu.Lock()
	if len(liveActCache.m) > liveActCacheMaxEntries { // bound: keys are registry dirs, but a long-lived server never grows stale keys unbounded
		liveActCache.m = map[string]liveActEntry{}
	}
	liveActCache.m[key] = liveActEntry{val: v, expires: now.Add(liveActivityTTL)}
	liveActCache.mu.Unlock()
	return v
}

// liveActivityTTL bounds how stale a cached live-activity line can be. It
// sits at the pollers' cadence (web 3s, queue --watch 2s) so each poller
// mostly hits cache while a human still sees second-fresh activity.
const liveActivityTTL = 3 * time.Second

// liveActCacheMaxEntries is a defensive bound; the key space is project
// working dirs, so it should never be reached in practice.
const liveActCacheMaxEntries = 512

type liveActEntry struct {
	val     string
	expires time.Time
}

var liveActCache = struct {
	mu sync.Mutex
	m  map[string]liveActEntry
}{m: map[string]liveActEntry{}}

// liveActivityFetch is the uncached scan; a package var so the cache test
// can stub it deterministically.
var liveActivityFetch = liveActivityScan

// liveActivityTailBytes bounds how much of the newest transcript the scan
// reads to find its last turn. Generous enough for a normal final turn;
// a session whose last turn is a single record larger than this simply
// renders as no activity for a tick, which is fine for a hint line.
const liveActivityTailBytes = 1 << 20 // 1MB

// liveActivityScan is the real (uncached) implementation of
// liveActivityPlain; see that doc comment for semantics. It is stat-only
// plus ONE bounded tail-read: NewestSessionFile picks the live session by
// file mtime (no content parsed -- Sessions() would re-parse every
// transcript in the dir, hundreds of MB for a long-history project, which
// is what made the polled /api/queue path disk-hot), and TranscriptTail
// reads at most liveActivityTailBytes of it. File mtime IS last activity
// for a session claude is actively appending to; a newest-file that is an
// abandoned zero-turn spawn yields no turns and degrades to "".
func liveActivityScan(workingDir, sessionID string) string {
	path, mod, ok := claudesrc.SessionFileByID(workingDir, sessionID)
	if !ok {
		if rd := resolvedDir(workingDir); rd != workingDir {
			path, mod, ok = claudesrc.SessionFileByID(rd, sessionID)
		}
	}
	if !ok {
		return ""
	}
	age := time.Since(mod)
	if age > 10*time.Minute { // not live
		return ""
	}
	turns, err := claudesrc.TranscriptTail(path, 1, liveActivityTailBytes)
	if err != nil || len(turns) == 0 {
		return ""
	}
	last := turns[len(turns)-1]
	snippet := liveLineText(last.Text, 56)
	if snippet == "" {
		snippet = liveLineText(last.Role, 20)
	}
	return liveLineText(last.Role, 20) + ": " + snippet + "  (" + shortAge(age) + " ago)"
}

// liveActivity is the terminal-rendered form: the plain summary with a dim
// tree-branch prefix.
func liveActivityLine(r *agents.AgentRun, workingDir string) string {
	if s := runLiveLine(r, workingDir); s != "" {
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
	if r.Account != "" {
		parts = append(parts, "account="+r.Account)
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
func watchQueue(swarmIDs ...string) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	for {
		fmt.Print("\033[H\033[2J") // clear screen + home cursor
		fmt.Printf("commandem queue · %s (Ctrl-C to exit)\n", time.Now().Format("15:04:05"))
		queueOnce(false, false, swarmIDs...)
		select {
		case <-ctx.Done():
			fmt.Println()
			return 0
		case <-time.After(2 * time.Second):
		}
	}
}

// receiptRow is a receipt as `queue --receipts --json` emits it: every stored
// field unchanged plus a derived, additive `verdict` (debrief.ReceiptVerdict),
// so compact surfaces share Debrief's gate reading instead of copying it. The
// verdict is computed at print time and never written to receipts.jsonl.
type receiptRow struct {
	agents.Receipt
	Verdict debrief.Verdict     `json:"verdict"`
	Owner   tokens.ReceiptOwner `json:"owner"`
	// Additive list-price estimate for a Codex receipt with tokens but no
	// reported cost. Display only; never used for budget caps.
	codexprice.Result
}

func receiptRows(receipts []agents.Receipt, now time.Time) []receiptRow {
	configs, err := registry.Load()
	var projects []tokens.ArchiveProject
	for _, p := range configs {
		projects = append(projects, tokens.ArchiveProject{Name: p.Name, WorkingDir: p.WorkingDir, Tags: p.Tags})
	}
	owners := tokens.ReceiptProjectOwners(projects)
	receipts = receiptBranchStates(receipts, configs)
	out := make([]receiptRow, 0, len(receipts))
	for _, r := range receipts {
		owner, known := owners[r.Project]
		if err != nil {
			owner = tokens.ReceiptOwner{Reason: "project registry could not be read"}
		} else if !known {
			owner = tokens.ReceiptOwner{Reason: "receipt project is not registered; owner unknown"}
		}
		row := receiptRow{Receipt: r, Verdict: debrief.ReceiptVerdict(r, now), Owner: owner}
		if r.CostUSD <= 0 {
			row.Result = codexprice.Estimate(r.Agent, r.Model, r.ActualModel, r.InTokens, r.InCachedTokens, r.OutTokens)
		}
		out = append(out, row)
	}
	return out
}

// printReceipts lists the recent unattended-run receipts (P6 audit log): cost,
// duration, why each stopped, and the branch/diffstat to review. With
// groupBy/period set, it instead reports a period-scoped, grouped summary
// table (see groupReceipts) -- both empty reproduces the flat default view
// unchanged.
func printReceipts(jsonOut, md bool, groupBy, period string, swarmIDs ...string) int {
	limit := 20
	if groupBy != "" || period != "" {
		// A period/group view must not be silently truncated to the last 20
		// receipts the way the flat default view is.
		limit = 0
	}
	receipts, err := agents.RecentReceiptsStrict(limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if receipts == nil {
		receipts = []agents.Receipt{} // emit [] not null on empty (audit M5)
	}

	if len(swarmIDs) > 0 && swarmIDs[0] != "" {
		kept := make([]agents.Receipt, 0, len(receipts))
		for _, r := range receipts {
			if matchesSwarmFacet(r.SwarmID, swarmIDs) {
				kept = append(kept, r)
			}
		}
		receipts = kept
	}

	if period != "" {
		cutoff, perr := parsePeriod(period)
		if perr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", perr)
			return 2
		}
		receipts = filterReceiptsSince(receipts, cutoff)
	}

	// Scope to the active workspace (the Home "Branches to review" reads this).
	// nil members = no workspace = no-op; --all-workspaces bypasses.
	if members := workspace.MemberNames(); members != nil {
		kept := make([]agents.Receipt, 0, len(receipts))
		for _, r := range receipts {
			if members[r.Project] {
				kept = append(kept, r)
			}
		}
		receipts = kept
	}

	if groupBy != "" {
		fields, ferr := parseReceiptGroupBy(groupBy)
		if ferr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", ferr)
			return 2
		}
		return printReceiptGroups(receipts, fields, groupBy, jsonOut)
	}

	if jsonOut {
		return emitJSON(map[string]any{"receipts": receiptRows(receipts, nowUTC()), "economics": receiptEconomics(receipts)})
	}
	if len(receipts) == 0 {
		fmt.Println("commandem: no run receipts yet (autopilot writes one per finished run).")
		return 0
	}
	// EXECUTION-ECONOMICS ROLLUP (Gartner G00851361 lever, power-dev tier): what
	// the fleet's unattended work COST and what it DELIVERED, in one glance. The
	// per-run rows are the detail; this line is the total.
	e := receiptEconomics(receipts)
	if md {
		fmt.Printf("# Agent execution economics\n\n%d runs · ~$%.2f · %d turns · %s · %d completed / %d incomplete",
			e.Runs, e.CostUSD, e.Turns, humanizeDur(e.DurationS), e.Completed, e.Runs-e.Completed)
		if e.VerifyFails > 0 {
			fmt.Printf(" · %d verify-fail", e.VerifyFails)
		}
		fmt.Print("\n\n| Finished | Project | Outcome | Cost | Turns | Duration | Delivered |\n|---|---|---|---|---|---|---|\n")
		for _, r := range receipts {
			cost := fmt.Sprintf("~$%.2f", r.CostUSD)
			if r.CostUSD == 0 {
				cost = receiptNoCostText(r)
			}
			delivered := r.DiffStat
			if r.Branch != "" && delivered != "" {
				delivered = r.Branch + " (" + delivered + ")"
			}
			if len(r.MCPTools) > 0 {
				delivered += " mcp=" + strings.Join(r.MCPTools, ",")
			}
			if r.Role != "" {
				delivered += " role=" + r.Role
			}
			if r.Account != "" {
				delivered += " account=" + r.Account
			}
			if len(r.ReadOnlyDivergence) > 0 {
				delivered += " read-only-rejected=" + strings.Join(r.ReadOnlyDivergence, ";")
			}
			delivered = strings.ReplaceAll(delivered, "|", "\\|")
			fmt.Printf("| %s | %s | %s | %s | %d | %ds | %s |\n",
				r.FinishedAt.Local().Format("01-02 15:04"), r.Project, debrief.ReceiptVerdict(r, nowUTC()).TrustLabel, cost, r.Turns, r.DurationS, delivered)
		}
		return 0
	}
	fmt.Printf("Execution economics: %d runs · ~$%.2f · %d turns · %s · %d completed, %d incomplete\n\n",
		e.Runs, e.CostUSD, e.Turns, humanizeDur(e.DurationS), e.Completed, e.Runs-e.Completed)
	fmt.Println("Recent unattended-run receipts (newest last):")
	for _, r := range receipts {
		costStr := fmt.Sprintf("~$%.2f", r.CostUSD)
		if r.CostUSD == 0 {
			costStr = receiptNoCostText(r)
		}
		line := fmt.Sprintf("  %s · %-14s · %-9s · %d turn(s) · %s · %ds",
			r.FinishedAt.Local().Format("01-02 15:04"), shorten(r.Project, 14),
			debrief.ReceiptVerdict(r, nowUTC()).TrustLabel, r.Turns, costStr, r.DurationS)
		if r.Role != "" {
			line += " · role=" + r.Role
		}
		if r.Account != "" {
			line += " · account=" + r.Account
		}
		if r.VerifyFails > 0 {
			line += fmt.Sprintf(" · %d verify-fail", r.VerifyFails)
		}
		if r.Branch != "" {
			badge := ""
			switch r.Graded {
			case "pass":
				badge = " ✓check"
			case "fail":
				badge = " ✗check-FAILED"
			}
			line += fmt.Sprintf(" · %s (%s)%s", r.Branch, r.DiffStat, badge)
		}
		if len(r.MCPTools) > 0 {
			line += " · mcp=" + strings.Join(r.MCPTools, ",")
		}
		if r.Lifted != "" {
			line += fmt.Sprintf(" · --allow:%s", r.Lifted)
		}
		fmt.Println(line)
	}
	return 0
}

// econSummary is the execution-economics rollup over a set of run receipts:
// total spend + effort + how many actually completed their goal.
type econSummary struct {
	Runs              int     `json:"runs"`
	CostUSD           float64 `json:"cost_usd"`
	CostReportedRuns  int     `json:"cost_reported_runs"`
	CostUnknownRuns   int     `json:"cost_unknown_runs"`
	Turns             int     `json:"turns"`
	InputTokens       int64   `json:"input_tokens"`
	OutputTokens      int64   `json:"output_tokens"`
	TokenReportedRuns int     `json:"token_reported_runs"`
	TokenUnknownRuns  int     `json:"token_unknown_runs"`
	DurationS         int     `json:"duration_s"`
	Completed         int     `json:"completed"`
	VerifyFails       int     `json:"verify_fails"`
	QuotaExhausted    int     `json:"quota_exhausted"`
	// List-price estimate over Codex runs that reported tokens but no cost.
	// Separate from CostUSD, which stays reported-only.
	EstCostUSD     *float64 `json:"est_cost_usd,omitempty"`
	EstRuns        int      `json:"est_runs,omitempty"`
	EstUnknownRuns int      `json:"est_unknown_runs,omitempty"`
}

func receiptEconomics(rs []agents.Receipt) econSummary {
	var e econSummary
	for _, r := range rs {
		accumulateReceiptEconomics(&e, r)
	}
	return e
}

// accumulateReceiptEconomics preserves the difference between an observed
// zero and an unreported value. Historical receipts did not carry a
// cost-reported/token-reported boolean, so zero-valued rows are explicitly
// counted as unknown instead of being presented as measured free usage.
func accumulateReceiptEconomics(e *econSummary, r agents.Receipt) {
	e.Runs++
	e.CostUSD += r.CostUSD
	if r.CostUSD > 0 {
		e.CostReportedRuns++
	} else {
		e.CostUnknownRuns++
	}
	e.Turns += r.Turns
	e.InputTokens += r.InTokens
	e.OutputTokens += r.OutTokens
	if r.InTokens > 0 || r.OutTokens > 0 {
		e.TokenReportedRuns++
	} else {
		e.TokenUnknownRuns++
	}
	if r.CostUSD <= 0 {
		switch est := codexprice.Estimate(r.Agent, r.Model, r.ActualModel, r.InTokens, r.InCachedTokens, r.OutTokens); {
		case est.USD != nil:
			v := *est.USD
			if e.EstCostUSD != nil {
				v += *e.EstCostUSD
			}
			e.EstCostUSD = &v
			e.EstRuns++
		case est.State == codexprice.StateUnknownModel || est.State == codexprice.StateNoSplit:
			e.EstUnknownRuns++
		}
	}
	e.DurationS += r.DurationS
	e.VerifyFails += r.VerifyFails
	if r.Reason == "quota_exhausted" {
		e.QuotaExhausted++
	}
	if receiptCompleted(r.Reason) {
		e.Completed++
	}
}

// filterReceiptsSince keeps only receipts that finished at or after cutoff.
func filterReceiptsSince(receipts []agents.Receipt, cutoff time.Time) []agents.Receipt {
	kept := make([]agents.Receipt, 0, len(receipts))
	for _, r := range receipts {
		if !r.FinishedAt.Before(cutoff) {
			kept = append(kept, r)
		}
	}
	return kept
}

// receiptGroupFields is the set of dimensions `queue --receipts --group-by`
// accepts, in the order they compose a group key/label.
var receiptGroupFields = []string{"role", "agent", "account", "model", "effort"}

// parseReceiptGroupBy splits a comma list (e.g. "agent,model") and validates
// each field against receiptGroupFields.
func parseReceiptGroupBy(s string) ([]string, error) {
	parts := strings.Split(s, ",")
	fields := make([]string, 0, len(parts))
	for _, p := range parts {
		f := strings.ToLower(strings.TrimSpace(p))
		if f == "" {
			continue
		}
		valid := false
		for _, vf := range receiptGroupFields {
			if f == vf {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("invalid --group-by field %q (valid: %s)", f, strings.Join(receiptGroupFields, ", "))
		}
		fields = append(fields, f)
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("--group-by needs at least one field (valid: %s)", strings.Join(receiptGroupFields, ", "))
	}
	return fields, nil
}

// receiptGroup is one row of a `queue --receipts --group-by` summary table:
// the selected dimension values (an unselected dimension stays empty, so
// grouping by "agent" alone merges across every account/model/effort) plus
// the same economics rollup receiptEconomics reports at the top level.
type receiptGroup struct {
	Role        string `json:"role,omitempty"`
	Agent       string `json:"agent,omitempty"`
	Account     string `json:"account,omitempty"`
	Model       string `json:"model,omitempty"`
	Effort      string `json:"effort,omitempty"`
	Attribution string `json:"attribution"` // complete | unknown
	econSummary
}

const unknownReceiptDimension = "unknown"

func selectedReceiptDimension(value string, selected bool) string {
	if !selected {
		return ""
	}
	if strings.TrimSpace(value) == "" {
		return unknownReceiptDimension
	}
	return value
}

// groupReceipts buckets receipts by only the selected fields and accumulates
// each bucket's economics, sorted deterministically (agent, account, model,
// effort ascending) so output is stable across runs.
func groupReceipts(receipts []agents.Receipt, fields []string) []receiptGroup {
	has := make(map[string]bool, len(fields))
	for _, f := range fields {
		has[f] = true
	}
	type key struct{ role, agent, account, model, effort string }
	order := make([]key, 0)
	buckets := make(map[key]*receiptGroup)
	for _, r := range receipts {
		k := key{
			role:    selectedReceiptDimension(r.Role, has["role"]),
			agent:   selectedReceiptDimension(r.Agent, has["agent"]),
			account: selectedReceiptDimension(r.Account, has["account"]),
			model:   selectedReceiptDimension(r.Model, has["model"]),
			effort:  selectedReceiptDimension(r.Effort, has["effort"]),
		}
		g, ok := buckets[k]
		if !ok {
			attribution := "complete"
			if k.role == unknownReceiptDimension || k.agent == unknownReceiptDimension || k.account == unknownReceiptDimension ||
				k.model == unknownReceiptDimension || k.effort == unknownReceiptDimension {
				attribution = "unknown"
			}
			g = &receiptGroup{Role: k.role, Agent: k.agent, Account: k.account, Model: k.model, Effort: k.effort, Attribution: attribution}
			buckets[k] = g
			order = append(order, k)
		}
		accumulateReceiptEconomics(&g.econSummary, r)
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.role != b.role {
			return a.role < b.role
		}
		if a.agent != b.agent {
			return a.agent < b.agent
		}
		if a.account != b.account {
			return a.account < b.account
		}
		if a.model != b.model {
			return a.model < b.model
		}
		return a.effort < b.effort
	})
	groups := make([]receiptGroup, 0, len(order))
	for _, k := range order {
		groups = append(groups, *buckets[k])
	}
	return groups
}

// printReceiptGroups renders the --group-by summary table (JSON or text).
func printReceiptGroups(receipts []agents.Receipt, fields []string, spec string, jsonOut bool) int {
	groups := groupReceipts(receipts, fields)
	if jsonOut {
		return emitJSON(map[string]any{"groups": groups, "economics": receiptEconomics(receipts)})
	}
	if len(groups) == 0 {
		fmt.Println("commandem: no run receipts in this period.")
		return 0
	}
	e := receiptEconomics(receipts)
	fmt.Printf("Execution economics grouped by %s: %d runs · ~$%.2f · %d turns · %s · %d completed, %d incomplete\n\n",
		spec, e.Runs, e.CostUSD, e.Turns, humanizeDur(e.DurationS), e.Completed, e.Runs-e.Completed)
	for _, g := range groups {
		label := fmt.Sprintf("%s / %s / %s / %s / %s",
			firstNonEmpty(g.Role, "-"), firstNonEmpty(g.Agent, "-"), firstNonEmpty(g.Account, "-"),
			firstNonEmpty(g.Model, "-"), firstNonEmpty(g.Effort, "-"))
		fmt.Printf("  %-52s · %d runs · ~$%.2f · %d turns · %s · %d completed, %d incomplete",
			label, g.Runs, g.CostUSD, g.Turns, humanizeDur(g.DurationS), g.Completed, g.Runs-g.Completed)
		if g.TokenReportedRuns > 0 {
			fmt.Printf(" · %d in/%d out tokens", g.InputTokens, g.OutputTokens)
		}
		if g.CostUnknownRuns > 0 || g.TokenUnknownRuns > 0 {
			fmt.Printf(" · unknown: cost %d, tokens %d run(s)", g.CostUnknownRuns, g.TokenUnknownRuns)
		}
		if g.QuotaExhausted > 0 {
			fmt.Printf(" · %d quota-exhausted", g.QuotaExhausted)
		}
		if g.VerifyFails > 0 {
			fmt.Printf(" · %d verify-fail", g.VerifyFails)
		}
		fmt.Println()
	}
	return 0
}

// receiptCompleted delegates to agents.ReceiptCompleted, the ONE success
// definition every Receipt.Reason consumer now shares (internal/activity's
// feed OK/significance and the remote fleet-receipt fold-in included --
// see agents.ReceiptCompleted's doc comment for the committee-audit trigger).
// Kept as a thin wrapper so this file's existing call site and its test
// don't need to spell out the package name.
func receiptCompleted(reason string) bool {
	return agents.ReceiptCompleted(reason)
}

func humanizeDur(s int) string {
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	default:
		return fmt.Sprintf("%dh%02dm", s/3600, (s%3600)/60)
	}
}

// resolveSwarmFacet resolves once at the verb boundary, before any output.
func resolveSwarmFacet(cmd *cobra.Command) (string, error) {
	ref, _ := cmd.Flags().GetString("swarm")
	if !cmd.Flags().Changed("swarm") {
		return "", nil
	}
	s, err := swarm.Open().Resolve(ref)
	if err != nil {
		return "", fmt.Errorf("resolve swarm: %w", err)
	}
	return s.ID, nil
}

func matchesSwarmFacet(id string, resolved []string) bool {
	return len(resolved) == 0 || resolved[0] == "" || id == resolved[0]
}

// runLiveLine is the live line for ONE run, or "" when the run cannot be tied
// to a transcript. Never borrows: the project's newest session may belong to
// another chat, a worktree run (different directory) or another agent.
//
// What a run knows, and when: Agent/Account/WorktreeBranch are set at
// enqueue/start; SessionID is recorded only once a turn returns (or on a
// quota resume), and no worktree PATH is stored at all. So an in-flight first
// turn has no key and shows nothing, a worktree run's session lives under a
// directory we do not know, and only Claude transcripts have a cheap reader.
// Those cases stay empty rather than guessed.
func runLiveLine(r *agents.AgentRun, workingDir string) string {
	if r == nil || r.Node != "" || workingDir == "" || (r.SessionID == "" && r.LiveSessionID == "") || r.Account != "" {
		return ""
	}
	if r.Agent != "" && r.Agent != "claude" {
		return ""
	}
	switch r.Phase {
	case agents.Planning, agents.Executing, agents.WaitingQuota:
	default:
		return ""
	}
	sid := r.LiveSessionID
	if sid == "" {
		sid = r.SessionID // also this run's own (recorded at a turn end / resume)
	}
	if sid == "" {
		return ""
	}
	if r.WorktreePath != "" {
		workingDir = r.WorktreePath // Claude keys transcripts by the cwd it ran in
	}
	return liveActivityPlain(workingDir, sid)
}

// sessionRecorder returns the in-flight session observer for a run. It runs
// on the stream reader's goroutine, so it only sets fields on the worker's
// own copy inline (so the worker's later whole-record PutRun keeps them) and
// hands the persistence to a goroutine: a narrow store write that sets just
// LiveSessionID/WorktreePath on freshly loaded state and refuses terminal
// runs. SessionID is never touched. A failure never affects the turn but is
// logged. The worktree path is stored symlink-resolved, since Claude keys
// transcripts by the resolved cwd (MkdirTemp's /var/folders is /private/var).
func sessionRecorder(store *agents.Store, run *agents.AgentRun, dir string, isolated bool, logf func(string, ...any)) func(string) {
	return func(id string) {
		if store == nil || run == nil || id == "" || id == run.LiveSessionID {
			return
		}
		path := ""
		if isolated {
			path = resolvedDir(dir)
		}
		run.LiveSessionID = id
		if path != "" {
			run.WorktreePath = path
		}
		runID := run.RunID
		go func() {
			defer func() {
				if r := recover(); r != nil && logf != nil {
					logf("run %s: live session record panicked, ignored: %v", runID, r)
				}
			}()
			if err := store.SetRunLiveSession(runID, id, path); err != nil && !errors.Is(err, agents.ErrTerminalRun) && logf != nil {
				logf("run %s: could not record live session (live line stays blank): %v", runID, err)
			}
		}()
	}
}

func resolvedDir(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

// liveLineText redacts secrets and flattens control characters in transcript
// text before it is shown on the queue, /api/queue or the terminal.
func liveLineText(s string, n int) string {
	if len(s) > 2000 {
		s = s[:2000]
	}
	s, _ = secrets.Redact(s)
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return shorten(strings.Join(strings.Fields(s), " "), n)
}

// parseRunBudgetFlag reads enqueue --max-budget-usd. Absent means no per-run
// cap (today's behaviour). The flag can only LOWER spend: zero, negative, NaN,
// infinite and anything above the existing per-invocation backstop are refused,
// so it cannot widen what a run may spend.
func parseRunBudgetFlag(cmd *cobra.Command) (float64, error) {
	if !cmd.Flags().Changed("max-budget-usd") {
		return 0, nil
	}
	v, _ := cmd.Flags().GetFloat64("max-budget-usd")
	return validateRunBudgetUSD("--max-budget-usd", v)
}

func validateRunBudgetUSD(flag string, v float64) (float64, error) {
	backstop, _ := strconv.ParseFloat(agents.MaxBudgetUSD, 64)
	switch {
	case math.IsNaN(v) || math.IsInf(v, 0) || v <= 0:
		return 0, fmt.Errorf("%s %v: must be a positive number (0 is not 'uncapped' here; omit the flag for the default)", flag, v)
	case v > backstop:
		return 0, fmt.Errorf("%s %v is above the $%s per-invocation backstop; this flag can only lower a run's spend", flag, v, agents.MaxBudgetUSD)
	}
	return v, nil
}

// withRunBudget attaches the run's cost ledger to ctx when the run carries a
// cap. Every provider turn started under the returned context is charged to
// it and handed only the remainder; the total is written back to run.SpentUSD
// (persisted by the caller's next PutRun). No cap: ctx is returned unchanged.
func withRunBudget(ctx context.Context, run *agents.AgentRun) context.Context {
	if run != nil {
		ctx = agents.WithRun(ctx, run.RunID, run.Privacy) // the child sees its own run id and privacy
	}
	if run == nil || run.MaxBudgetUSD <= 0 {
		return ctx
	}
	return agents.WithRunBudget(ctx, agents.NewRunBudget(run.MaxBudgetUSD, run.SpentUSD, run.UnreportedTurns,
		func(spent float64, unreported int) { run.SpentUSD, run.UnreportedTurns = spent, unreported }))
}

// runStopReason is the receipt reason for a failed run: "budget" when the
// run's own cap stopped it, else def.
func runStopReason(err error, def string) string {
	if errors.Is(err, agents.ErrRunBudget) {
		return "budget"
	}
	return def
}

// cumulativeUSD is a capped run's total reported spend, for the receipt's
// separate cumulative_usd field; cost_usd keeps its per-receipt meaning so
// rollups never double count. Zero for an uncapped run.
func cumulativeUSD(run *agents.AgentRun) float64 {
	if run != nil && run.MaxBudgetUSD > 0 {
		return run.SpentUSD
	}
	return 0
}

func launchFallbackAgents(links []string) []string { return launch.FallbackAgents(links) }

// capFailoverRefusal explains why a per-run cap cannot be accepted when
// limits.failover can move the run to an agent with no per-turn cap. Empty
// when every fallback agent is claude (or there is none).
func capFailoverRefusal(fallbackAgents []string) string {
	for _, a := range fallbackAgents {
		if a != "claude" {
			return fmt.Sprintf("--max-budget-usd is not enforceable: limits.failover can switch this run to agent %q, whose cost is not tracked, so the cap would lapse on a switch. Remove that failover link or drop the cap.", a)
		}
	}
	return ""
}

// capOf is the per-run cost cap recorded on a receipt so a Debrief can show it
// even if the run record later loses it (0 = none).
func capOf(run *agents.AgentRun) float64 {
	if run == nil {
		return 0
	}
	return run.MaxBudgetUSD
}

// queueRepairCaps is the explicit repair for an unusable run_caps.json. It is a
// self-gate verb: an unattended run must not clear its own cap check.
func queueRepairCaps() int {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: queue --repair-caps is owner-only; an unattended run or plugin cannot clear its own cost-cap check.")
		return 1
	}
	st, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	uncapped, err := st.RepairRunCaps()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: repair run caps: %v\n", err)
		return 1
	}
	fmt.Println("commandem: run caps file rebuilt from the run records that still carry a cap.")
	if len(uncapped) > 0 {
		fmt.Printf("commandem: %d queued run(s) have no cap on record and would run under the $5 backstop. Re-enqueue any that need their cap, or kill them:\n", len(uncapped))
		for _, id := range uncapped {
			fmt.Println("  " + id)
		}
	}
	return 0
}

// Routing is re-resolved at execution, so enqueue-time cap validation alone
// cannot establish that every future provider turn enforces the run's cap.
func validateRunBudgetRoute(run *agents.AgentRun, agent string, failover []string) error {
	if run.MaxBudgetUSD <= 0 {
		return nil
	}
	if agent != "claude" {
		return fmt.Errorf("%w: --max-budget-usd is not enforceable for agent %q: its cost and remaining budget are not tracked by this adapter", agents.ErrRunBudget, agent)
	}
	if why := capFailoverRefusal(launchFallbackAgents(failover)); why != "" {
		return fmt.Errorf("%w: %s", agents.ErrRunBudget, why)
	}
	return nil
}

// receiptNoCostText is the cost cell for a receipt with no reported dollars:
// a Codex list-price estimate when tokens and a priced model exist, else the
// historical "Max plan" wording. Tokens stay visible on their own surfaces.
func receiptNoCostText(r agents.Receipt) string {
	if est := codexprice.Estimate(r.Agent, r.Model, r.ActualModel, r.InTokens, r.InCachedTokens, r.OutTokens); est.USD != nil {
		return fmt.Sprintf("~$%.2f est.", *est.USD)
	} else if est.State != "" {
		return "cost not reported; " + est.Label()
	}
	return "Max plan"
}
