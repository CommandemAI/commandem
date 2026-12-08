package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/readonlyrun"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/verifygate"
	"github.com/CommandemAI/commandem/internal/verifyguard"
	"github.com/CommandemAI/commandem/internal/worktree"
	"github.com/spf13/cobra"
)

// defaultMaxFanout is the out-of-the-box ceiling on concurrent sub-agents.
// absoluteMaxFanout is the HARD cap the configurable ceiling can never exceed --
// the line between a deliberate, bounded fan-out (which scales for a power user)
// and an unbounded always-on swarm (which commandem does not do). Even a huge
// COMMANDEM_MAX_FANOUT is clamped here.
const (
	defaultMaxFanout  = 6
	absoluteMaxFanout = 16 // matches the workflow concurrency cap; never exceeded
)

// maxFanoutCeiling is the effective concurrency ceiling: COMMANDEM_MAX_FANOUT if
// set and valid, else defaultMaxFanout, clamped to [1, absoluteMaxFanout]. This
// is the "scale the bounded fan-out" knob (swarm-A, roadmap phase 306): it raises
// the pool a power user can drive without ever removing the bound. Read at each
// cap site so it is pick-up-able without a restart.
func maxFanoutCeiling() int {
	c := defaultMaxFanout
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_MAX_FANOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c = n
		}
	}
	if c < 1 {
		c = 1
	}
	if c > absoluteMaxFanout {
		c = absoluteMaxFanout
	}
	return c
}

// cmdOrchestrate is commandem's DELIBERATE, BOUNDED parallel fan-out: when a goal
// genuinely splits into independent sub-tasks, run them concurrently instead of
// serially. Each sub-task is an ordinary autopilot run in its OWN throwaway git
// worktree, so parallel agents never touch each other's files or your live tree,
// and every autopilot guardrail holds (RiskyToolDenylist floor, per-run
// turn/budget caps, `commandem kill`, receipts). It is one-shot and user-invoked
// -- NOT a daemon, NOT a persistent swarm. Dry-run by default; --execute runs it
// after a single confirmation.
func cmdOrchestrate(cmd *cobra.Command, args []string) int {
	// AUTHORIZATION PIN (release gate H2): freeze the owner's global policy as
	// it stands NOW, so a run cannot rewrite policy.toml mid-flight and lift
	// the hard floor on itself next turn. See policy.PinGlobal.
	policy.PinGlobal()

	missionRaw, _ := cmd.Flags().GetString("mission")
	noMission, _ := cmd.Flags().GetBool("no-mission")
	taskList, _ := cmd.Flags().GetStringArray("task")
	fanout, _ := cmd.Flags().GetInt("fanout")
	execute, _ := cmd.Flags().GetBool("execute")
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	explicitBudget := 0.0
	if cmd.Flags().Changed("max-budget-usd") {
		explicitBudget = maxBudget
	}
	model, _ := cmd.Flags().GetString("model")
	agentName, _ := cmd.Flags().GetString("agent")
	accountName, _ := cmd.Flags().GetString("account")
	onLimit, _ := cmd.Flags().GetString("on-limit")
	waitQuota, _ := cmd.Flags().GetDuration("wait-quota")
	waitQuotaSet := cmd.Flags().Changed("wait-quota")
	effort, _ := cmd.Flags().GetString("effort")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	readOnly, _ := cmd.Flags().GetBool("read-only")
	allowWeb, _ := cmd.Flags().GetBool("allow-web")
	allowStr, _ := cmd.Flags().GetString("allow")
	allowList := parseAllow(allowStr)
	yes, _ := cmd.Flags().GetBool("yes")
	force, _ := cmd.Flags().GetBool("force")
	jsonOut, _ := cmd.Flags().GetBool("json")
	swarmName, _ := cmd.Flags().GetString("name")
	swarmIDFlag, _ := cmd.Flags().GetString("swarm-id")

	// Cross-project mode: broadcast ONE --goal to a selected set of projects
	// (--all/--group/--tag), each an isolated autopilot run in its own worktree.
	// The competitive "agents across projects" capability with every guardrail
	// kept (bounded fan-out, confirm-once, kill-switch, review-the-branches).
	goal, _ := cmd.Flags().GetString("goal")
	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	theater, _ := cmd.Flags().GetString("theater")
	projectsCSV, _ := cmd.Flags().GetString("projects")
	explicitProjects := splitProjectsList(projectsCSV)
	// A standalone absolute verifier is an external dependency. Refuse a
	// missing/non-executable path before detaching or starting any workers; a
	// 2026-09-19 five-task run otherwise spent USD 25.85 before every worker
	// discovered the same missing script after its first completion claim.
	if execute {
		if err := preflightVerifyCommand(verifyCmd); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
	}
	// Refuse invalid Mission attribution in the parent before --detach can
	// launch a child. The selected mode validates again before its dry run.
	if execute && strings.TrimSpace(missionRaw) != "" {
		var selected []registry.ProjectConfig
		if all || group != "" || tag != "" || theater != "" || goal != "" || len(explicitProjects) > 0 {
			var err error
			selected, err = selectExecProjectsList(all, tag, group, theater, "", explicitProjects)
			if err != nil {
				fmt.Fprintln(os.Stderr, "commandem:", err)
				return 2
			}
		} else {
			if len(args) == 0 {
				fmt.Fprintln(os.Stderr, "commandem: --mission requires a target project")
				return 2
			}
			cfg, code := resolveConfig(args[0])
			if cfg == nil {
				return code
			}
			selected = []registry.ProjectConfig{*cfg}
		}
		if _, err := resolveDispatchMissionRefFlag(missionRaw, selected); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
	}
	// Background the whole fan-out if asked (only meaningful when executing).
	// Placed before the mode split so both cross-project and per-project runs
	// detach uniformly; the re-exec'd child re-enters and runs its mode.
	if execute {
		if handled, code := maybeDetach(cmd, "orchestrate"); handled {
			return code
		}
	}
	if all || group != "" || tag != "" || theater != "" || goal != "" || len(explicitProjects) > 0 {
		return orchestrateAcross(orchestrateAcrossOpts{
			all: all, group: group, tag: tag, theater: theater, projects: explicitProjects, goal: goal, role: explicitCommandRole(cmd), missionRaw: missionRaw, noMission: noMission,
			fanout: fanout, execute: execute, maxTurns: maxTurns, maxBudget: maxBudget, budgetExplicit: explicitBudget > 0,
			agent: agentName, account: accountName, model: model, effort: effort, verifyCmd: verifyCmd, allowWeb: allowWeb, allow: allowList,
			onLimit: onLimit, waitQuota: waitQuota, waitQuotaSet: waitQuotaSet,
			yes: yes, force: force, jsonOut: jsonOut, readOnly: readOnly,
			swarm: newSwarmSpec(swarm.OriginBroadcast, swarmName, swarmIDFlag, goal),
		})
	}

	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem orchestrate [flags] <pattern> --task \"...\" --task \"...\"  (or `--goal \"...\" --all/--group/--tag` to broadcast across projects)")
		return 2
	}
	// JSON confirm rule (the same contract the across path + conduct enforce):
	// JSON mode has no interactive confirm (the prompt would corrupt the JSON
	// stream), so --execute --json requires the explicit --yes. Checked before
	// anything prints so stdout stays completely empty on the usage error.
	if execute && jsonOut && !yes {
		fmt.Fprintln(os.Stderr, "commandem: orchestrate --execute --json needs --yes (JSON mode has no interactive confirm).")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	missionChoice, missionErr := resolveMissionChoiceWarn(cmd, *cfg, "orchestrate", execute)
	if missionErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", missionErr)
		return 2
	}
	missionRef := missionChoice.Ref
	requestedModel, requestedEffort := model, effort
	binding := executionRole(resolveTaskRunRole(*cfg, "implement", "", agentName, model, explicitCommandRole(cmd)))
	var accountErr error
	binding, accountErr = bindDispatchAccount(binding, accountName)
	if accountErr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", accountErr)
		return 2
	}
	if effort == "" {
		effort = binding.Effort
	}
	model = binding.Model
	if _, err := admitEngine(engineAdmission{Agent: binding.Agent, Surface: engineSurfaceFanout, Phase: engineExecute,
		AllowWeb: allowWeb, Allow: allowList, Verify: agentVerificationGate(verifyCmd, "", readOnly), BudgetCapUSD: explicitBudget}); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}

	// Collect sub-tasks: --task entries plus any trailing positional goal split
	// would be ambiguous, so sub-tasks come ONLY from --task (explicit + clear).
	var subtasks []orchestrate.SubTask
	for i, t := range taskList {
		if s := strings.TrimSpace(t); s != "" {
			subtasks = append(subtasks, orchestrate.SubTask{ID: i + 1, Task: s})
		}
	}
	if len(subtasks) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: orchestrate needs at least 2 `--task` entries (for one task, use `commandem autopilot`).")
		return 2
	}
	taskBindings := make(map[int]roleRow, len(subtasks))
	for _, st := range subtasks {
		row := executionRole(resolveTaskRunRole(*cfg, "implement", st.Task, agentName, requestedModel, explicitCommandRole(cmd)))
		row, accountErr = bindDispatchAccount(row, accountName)
		if accountErr != nil {
			fmt.Fprintln(os.Stderr, "commandem:", accountErr)
			return 2
		}
		if _, err := admitEngine(engineAdmission{Agent: row.Agent, Surface: engineSurfaceFanout, Phase: engineExecute,
			AllowWeb: allowWeb, Allow: allowList, Verify: agentVerificationGate(verifyCmd, "", readOnly), BudgetCapUSD: explicitBudget}); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
		taskBindings[st.ID] = row
	}
	if fanout <= 0 {
		fanout = 3
	}
	if fanout > maxFanoutCeiling() {
		if jsonOut {
			// Diagnostic -> stderr in JSON mode so stdout carries only the payload.
			fmt.Fprintf(os.Stderr, "commandem: capping fan-out at %d (the bounded-orchestration ceiling).\n", maxFanoutCeiling())
		} else {
			fmt.Printf("commandem: capping fan-out at %d (the bounded-orchestration ceiling).\n", maxFanoutCeiling())
		}
		fanout = maxFanoutCeiling()
	}

	// Plan view (human; this IS the dry-run output). Suppressed in --json mode
	// so stdout carries only the JSON payload.
	if !jsonOut {
		fmt.Printf("commandem: orchestrate on %s -- %d sub-tasks, up to %d concurrent, each isolated in its own worktree:\n",
			cfg.Name, len(subtasks), fanout)
		for _, st := range subtasks {
			fmt.Printf("  %d. %s\n", st.ID, st.Task)
		}
		if missionRef != "" {
			fmt.Printf("  Mission: %s\n", missionRef)
		}
		caps := fmt.Sprintf("each sub-task: max %d turns", maxTurns)
		if maxBudget > 0 {
			caps += fmt.Sprintf(", $%.2f", maxBudget)
		}
		if verifyCmd != "" {
			caps += fmt.Sprintf(", verify(%s)", verifyCmd)
		}
		if readOnly {
			caps += ", read-only repository state"
		}
		fmt.Printf("  caps: %s; stops on AUTOPILOT_DONE or `commandem kill`.\n", caps)
		// Phase 384: a fan-out without a deliverable-asserting gate accepts a
		// no-op. Nudge with task-mined suggestions BEFORE --execute spends quota.
		if verifyCmd == "" && !readOnly {
			tasks := make([]string, len(subtasks))
			for i, st := range subtasks {
				tasks[i] = st.Task
			}
			fmt.Fprint(os.Stderr, verifygate.Hint(tasks))
		}
	}

	if !execute {
		if jsonOut {
			type subtaskJSON struct {
				ID   int    `json:"id"`
				Task string `json:"task"`
			}
			subs := make([]subtaskJSON, len(subtasks))
			for i, st := range subtasks {
				subs[i] = subtaskJSON{ID: st.ID, Task: st.Task}
			}
			var gateSuggestions []string
			if verifyCmd == "" && !readOnly {
				for _, st := range subtasks {
					gateSuggestions = append(gateSuggestions, verifygate.Suggest(st.Task)...)
				}
				if len(gateSuggestions) == 0 {
					gateSuggestions = verifygate.Generic()
				}
			}
			return emitJSON(map[string]any{
				"project": cfg.Name, "subtasks": subs, "dry_run": true, "read_only": readOnly, "mission_ref": missionRef,
				// Phase 384: deliverable-asserting --verify gates the app renders
				// as pickable chips; omitted when a gate is already set.
				"verify_suggestions": gateSuggestions,
			})
		}
		fmt.Println("\ncommandem: dry run. Re-run with --execute to fan out (worktree-isolated; each engine runs under its own limits, named in the confirmation).")
		return 0
	}

	if agents.StopRequested() {
		fmt.Fprintln(os.Stderr,
			"commandem: a stop sentinel is set (`commandem kill`); clear it with `commandem kill --clear` first.")
		return 1
	}

	// --allow: per-run, LOGGED denylist escape hatch (applies to every sub-task).
	// Classify + log BEFORE the confirmation/dispatch; an unknown tool fails
	// loudly (exit 2) before anything spawns.
	allowLifted, allowOK := auditAllow(allowWeb, allowList)
	if !allowOK {
		return 2
	}

	if !yes {
		var rosterEngines []string
		for _, st := range subtasks {
			rosterEngines = append(rosterEngines, taskBindings[st.ID].Agent)
		}
		printFanoutConfirm(rosterEngines, [3]string{
			fmt.Sprintf("\ncommandem: this runs %d UNATTENDED claude agents (up to %d at once), auto-approving every", len(subtasks), fanout),
			"  tool (bypassPermissions) under the egress denylist floor. Each runs in an isolated",
			"  worktree branch you review afterward. It spends Claude quota across many turns.",
		}, len(subtasks), fanout, "")
		if allowWeb {
			fmt.Println("  WEB ACCESS ENABLED (--allow-web): agents MAY fetch the web (can also send data out).")
		}
		if len(allowLifted) > 0 {
			fmt.Printf("  --allow: %s LIFTED for every sub-task (escape hatch; hard floor stays denied).\n", strings.Join(allowLifted, ", "))
		}
		fmt.Print("Proceed? [y/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Println("commandem: aborted.")
			return 0
		}
	}
	if allowWeb {
		if jsonOut {
			fmt.Fprintln(os.Stderr, "commandem: --allow-web ACTIVE: web fetch is enabled for every sub-task this run.")
		} else {
			fmt.Println("commandem: --allow-web ACTIVE: web fetch is enabled for every sub-task this run.")
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Queue visibility, same contract as the cross-project core: every
	// sub-task worker is a durable AgentRun (created before its agent
	// spawns), and a store-load failure FAILS CLOSED rather than running
	// unattended workers that `commandem queue` can't see and `kill --run`
	// can't target.
	runStore, serr := agents.LoadStore()
	if serr != nil {
		fmt.Fprintf(os.Stderr, "commandem: agent store unavailable; refusing to dispatch unattended workers without queue visibility + kill --run targetability: %v\n", serr)
		return 1
	}
	prefs, prefsErr := support.LoadPreferences()
	if prefsErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: load limit settings: %v\n", prefsErr)
		return 1
	}
	projectLimits := cfg.Limits
	if live, err := registry.LoadManifest(cfg.WorkingDir); err == nil {
		projectLimits = live.Limits
	}
	limitSession := limitpolicy.Session{OnExhausted: onLimit}
	if waitQuotaSet {
		limitSession.OnExhausted, limitSession.WaitMax = string(limitpolicy.Wait), waitQuota.String()
	}
	limitRule, limitErr := limitpolicy.Resolve(prefs.Limits, projectLimits, limitSession)
	if limitErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: limits: %v\n", limitErr)
		return 2
	}
	orderedByTask := make(map[int][]roleRow, len(taskBindings))
	for id, binding := range taskBindings {
		fallbacks, err := resolveLimitFallbacks(binding, limitRule.Failover)
		if err == nil {
			err = admitFallbackRows(binding, fallbacks, engineAdmission{Surface: engineSurfaceFanout, Phase: engineExecute,
				AllowWeb: allowWeb, Allow: allowList, Verify: agentVerificationGate(verifyCmd, "", readOnly), BudgetCapUSD: explicitBudget})
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: limits: %v\n", err)
			return 2
		}
		orderedByTask[id] = fallbacks
	}

	// Swarm record (Mission 771), created after confirmation and the store
	// check, fail-closed like the cross-project core. Sub-task ids can skip a
	// blank --task, so the roster is indexed explicitly by sub-task id.
	rosterIndex := make(map[int]int, len(subtasks))
	roster := make([]swarm.Worker, 0, len(subtasks))
	for _, st := range subtasks {
		b := taskBindings[st.ID]
		eff := requestedEffort
		if eff == "" {
			eff = b.Effort
		}
		rosterIndex[st.ID] = len(roster)
		roster = append(roster, swarm.Worker{Project: cfg.Name, Task: st.Task, Role: string(b.Role),
			Agent: b.Agent, Model: b.Model, Effort: eff, Account: b.Account})
	}
	spec := newSwarmSpec(swarm.OriginOrchestrate, swarmName, swarmIDFlag,
		fmt.Sprintf("orchestrate %s: %d sub-tasks", cfg.Name, len(subtasks)))
	if swarmCanonicalMissionRef(*cfg, missionRef) {
		spec.missionRefs = map[string]string{cfg.Name: missionRef}
	}
	launch, lerr := beginSwarm(spec, roster,
		swarm.Caps{MaxTurns: maxTurns, MaxBudgetUSD: maxBudget, Fanout: fanout}, verifyCmd)
	if lerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: refusing to dispatch orchestrate workers without a swarm record: %v\n", lerr)
		return 1
	}
	slot := func(id int) int {
		if i, ok := rosterIndex[id]; ok {
			return i
		}
		return -1
	}

	memLimit := resolveMemLimit(cfg)
	var wtMu sync.Mutex // serialize git worktree creation (avoid index.lock races)
	uniq := time.Now().Format("20060102-150405")

	runOne := func(ctx context.Context, st orchestrate.SubTask) orchestrate.SubResult {
		binding := taskBindings[st.ID]
		model, effort := binding.Model, requestedEffort
		if effort == "" {
			effort = binding.Effort
		}
		if !launch.shouldLaunch(slot(st.ID)) {
			return orchestrate.SubResult{Reason: "stopped", Err: "swarm stop requested or worker removed before launch"}
		}
		rec, rerr := registerFleetRun(runStore, cfg.Name, st.Task, acrossRunOpts{
			kind: "orchestrate", agent: binding.Agent, account: binding.Account, missionRef: missionRef, missionID: missionChoice.ID, missionBasis: missionChoice.Basis,
			accountSource: binding.AccountSource, fallbackAccount: binding.FallbackAccount, model: model, effort: effort,
			swarmID: launch.swarmID(), swarmWorker: launch.workerFor(slot(st.ID)),
		})
		if rerr != nil {
			return orchestrate.SubResult{Reason: "error", Err: fmt.Sprintf("register run: %v", rerr)}
		}
		launch.launched(slot(st.ID), rec.RunID)
		rec.LimitRuleRevision, rec.LimitRuleSource = limitRule.Revision, limitRule.Sources["on_exhausted"]
		rec.LimitFailover = append([]string(nil), limitRule.Failover...)
		if err := runStore.PutRun(rec); err != nil {
			return orchestrate.SubResult{Reason: "error", Err: fmt.Sprintf("pin limit rule: %v", err)}
		}

		wtMu.Lock()
		w, err := worktree.CreateForRun(cfg.WorkingDir, fmt.Sprintf("orch-%s-%d", cfg.Name, st.ID), uniq+"-"+strconv.Itoa(st.ID))
		wtMu.Unlock()
		if err != nil {
			res := orchestrate.SubResult{Reason: "error", Err: err.Error()}
			finishFleetRun(runStore, rec, res)
			return res
		}
		rec.StartCommit = w.Base() // the commit the worktree was cut from, not the HEAD at enqueue time
		var snap readonlyrun.Snapshot
		if readOnly {
			snap, err = readonlyrun.CaptureClean(w.Dir)
			if err != nil {
				_ = w.Discard()
				res := orchestrate.SubResult{Reason: "read-only-check-error", Err: err.Error()}
				finishFleetRun(runStore, rec, res)
				return res
			}
		}

		discloseRole(binding)
		turnBinding := binding
		if limitRule.OnExhausted != limitpolicy.Failover && limitRule.Sources["on_exhausted"] != "built-in" {
			turnBinding.FallbackAccount, turnBinding.fallbackHome = "", ""
		}
		makeTurn := func(active roleRow) autopilot.TurnFunc {
			return withHarnessVerifier(roleWorkerTurn(active, cfg.Name, w.Dir, effort, memLimit, allowWeb, allowList), active.Agent, verifyCmd)
		}
		logFailover := func(message string) { fmt.Fprintf(os.Stderr, "commandem: orchestrate: %s\n", message) }
		var turn autopilot.TurnFunc
		var failover *dispatchFailover
		if fallbacks := orderedByTask[st.ID]; len(fallbacks) > 0 {
			var failoverWindow, failoverSource string
			turn, failover = withOrderedFailover(turnBinding, fallbacks, makeTurn,
				func(quotaErr error) bool {
					failoverWindow = agents.QuotaWindowOf(quotaErr)
					action, source := limitRule.ActionFor(limitpolicy.Window(failoverWindow))
					failoverSource = source
					return action == limitpolicy.Failover
				}, func(from, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
					rec.Agent, rec.Account, rec.Model = fallback.Agent, fallback.Account, fallback.Model
					rec.FailoverFrom, rec.QuotaResetAt = failoverIdentity(from), resetAt
					rec.QuotaWindow, rec.LimitAction, rec.LimitRuleSource = failoverWindow, string(limitpolicy.Failover), failoverSource
					rec.FailoverHistory = append(rec.FailoverHistory, transition)
					return runStore.PutRun(rec)
				}, logFailover)
		} else {
			turn, failover = withDeclaredFailover(turnBinding, makeTurn,
				func(_, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
					rec.Account, rec.FailoverFrom, rec.QuotaResetAt = fallback.Account, binding.Account, resetAt
					rec.FailoverHistory = append(rec.FailoverHistory, transition)
					return runStore.PutRun(rec)
				}, logFailover)
		}
		turn = withQuotaWait(turn, limitRule, quotaWaitHooks{
			ShouldStop: func() bool { return agents.StopRequested() || runHalted(rec.RunID) },
			OnWait: func(resetAt, window, source string) error {
				rec.Phase = agents.WaitingQuota
				rec.QuotaResetAt, rec.QuotaWindow, rec.WaitingUntil = resetAt, window, resetAt
				rec.LimitAction, rec.LimitRuleSource = string(limitpolicy.Wait), source
				return runStore.PutRun(rec)
			},
			OnResume: func() error {
				rec.Phase, rec.WaitingUntil = agents.Executing, ""
				return runStore.PutRun(rec)
			},
			Log: logFailover,
		})
		hooks := fleetWorkerHooks(cfg.Name, func() string { return rec.RunID }, func() bool {
			return agents.StopRequested() || (rec != nil && runHalted(rec.RunID))
		})
		if fallbacks := orderedByTask[st.ID]; limitRule.Near.Action != limitpolicy.NearIgnore &&
			(limitRule.Near.Action == limitpolicy.NearNotify || len(fallbacks) > 0) {
			hooks.StableBoundary = func(_ autopilot.TurnBoundary) {
				active, remaining := currentNearLimitRows(turnBinding, fallbacks, failover)
				stageNearLimitRoute(ctx, limitRule, active, remaining, rec, runStore, logFailover, time.Now().UTC())
			}
		}
		// P4: re-seed context a mid-run compaction drops (per isolated worktree).
		orchSeeder := reseed.NewHeadlessSeeder(w.Dir, cfg.Name)
		hooks.Reseed = func(sessionID string) string { return orchSeeder.SeedForNextTurn(ctx, sessionID) }
		if verifyCmd != "" {
			hooks.Verify = func() (bool, string) {
				recordGateHead := launch.observeGateHead(ctx, rec, w, verifyCmd)
				c := gateCommand(ctx, w.Dir, verifyCmd)
				out, verr := c.CombinedOutput()
				recordGateHead(verr)
				return verr == nil, string(out)
			}
		}
		hooks.Escalate = roleEscalation(*cfg, w.Dir, verifyCmd, memLimit, allowWeb, allowList, binding.Account)
		workerGoal := readOnlyGoal(st.Task, readOnly)
		contextSeq := 0
		turn = withContextCapture(turn, binding, turnContextCapture{
			RunID: func() string { return rec.RunID }, Project: cfg.Name, WorkingDir: w.Dir,
			FirstTask: st.Task, FirstPrompt: workerGoal, Sequence: &contextSeq,
		})
		runCtx := withProjectChildCredentials(agents.WithRun(ctx, rec.RunID, rec.Privacy), cfg, true, nil)
		runCtx = agents.WithRunSessionPolicy(runCtx, w.Dir)
		out := autopilot.Run(runCtx, autopilot.Config{
			Goal: workerGoal, MaxTurns: maxTurns, MaxBudgetUSD: maxBudget,
		}, turn, hooks)
		if rec != nil {
			rec.FailoverHistory = finalizeFailoverHistory(rec.FailoverHistory, failover.History)
		}
		applyLimitOutcome(rec, out.Err, limitRule)
		var readOnlyDivergence []string
		if readOnly {
			d, derr := readonlyrun.Inspect(w.Dir, snap)
			if derr != nil {
				out.Reason, out.Err = "read-only-check-error", derr
				readOnlyDivergence = []string{"inspection-error:" + derr.Error()}
			} else if !d.Empty() {
				out.Reason = "read-only-diverged"
				out.Err = fmt.Errorf("inspection-only run changed repository state: %s", d.String())
				readOnlyDivergence = d.Kinds()
			}
		}

		ierr := w.CheckIntegrity()
		if rec != nil {
			rec.RefChanges = w.RefChanges()
		}
		if ierr == nil {
			// Capture now: a capture that fails (an LFS-style filter outside the roots) fails the run.
			if _, cerr := w.Commit("commandem orchestrate sub-task"); cerr != nil {
				ierr = fmt.Errorf("capture failed: %w", cerr)
			}
			if rec != nil {
				rec.ReviewCaveats = w.ReviewCaveats()
			}
			if nerr := notCapturedError(w); ierr == nil && nerr != nil {
				if rec != nil {
					rec.NotCaptured = w.NotCapturedPaths()
				}
				ierr = nerr
			}
		}
		if ierr != nil {
			out.Reason, out.Err = "error", fmt.Errorf("run failed, its work was kept in %s for inspection and nothing was merged: %w", w.Dir, ierr)
		}
		branch, stat, note, graded, gradeDetail := commitWorktreeQuiet(w, &wtMu, cfg.CheckCommand)
		res := orchestrate.SubResult{
			Reason: out.Reason, Turns: out.Turns, CostUSD: out.CostUSD, VerifyFails: out.VerifyFails,
			Branch: branch, DiffStat: stat, Note: note,
			Graded: graded, GradeDetail: gradeDetail,
			SessionID: out.SessionID, Account: failover.Account,
			FallbackAccount: failover.FallbackAccount, FailoverFrom: failover.FailoverFrom,
			QuotaResetAt: firstNonEmpty(out.QuotaResetAt, failover.QuotaResetAt),
			ReadOnlyBase: snap.Base, ReadOnlyDivergence: readOnlyDivergence,
		}
		if rec != nil {
			res.RunID = rec.RunID
		}
		if (out.Reason == "error" || out.Reason == "quota_exhausted") && out.Err != nil {
			res.Err = out.Err.Error()
		}
		finishFleetRun(runStore, rec, res)
		return res
	}

	if !jsonOut {
		fmt.Printf("\ncommandem: orchestrating %d sub-tasks (fan-out %d)...\n", len(subtasks), fanout)
	}
	var logMu sync.Mutex // serialize concurrent progress lines from the workers
	results := orchestrate.Run(ctx, orchestrate.Config{Fanout: fanout}, subtasks, runOne, orchestrate.Hooks{
		Log: func(msg string) {
			logMu.Lock()
			defer logMu.Unlock()
			if jsonOut {
				// Progress is diagnostic -> stderr, so --json stdout stays clean.
				fmt.Fprintf(os.Stderr, "commandem: orchestrate: %s\n", msg)
			} else {
				fmt.Printf("commandem: orchestrate: %s\n", msg)
			}
		},
		ShouldStop: agents.StopRequested,
	})

	// Summary + per-sub-task receipts (written serially here, not from the
	// worker goroutines, so the receipt log can't interleave).
	var totalCost float64
	for _, r := range results {
		totalCost += r.CostUSD
		modelName := model
		agentVal, effortVal := agentName, effort
		var limitFailover []string
		var failoverHistory []agents.FailoverTransition
		var nearLimitRoute *agents.NearLimitRoute
		var limitAction, limitSource, limitRevision, quotaWindow, missionRef string
		var posture *agents.EnginePosture
		if recorded := runStore.GetRun(r.RunID); recorded != nil {
			modelName = recorded.Model
			agentVal, effortVal = recorded.Agent, recorded.Effort
			limitFailover, failoverHistory = recorded.LimitFailover, recorded.FailoverHistory
			limitAction, limitSource = recorded.LimitAction, recorded.LimitRuleSource
			limitRevision, quotaWindow = recorded.LimitRuleRevision, recorded.QuotaWindow
			nearLimitRoute = recorded.NearLimitRoute
			missionRef = recorded.MissionRef
			posture = recorded.Posture
		}
		if rerr := agents.AppendReceipt(agents.Receipt{
			Posture:         posture,
			Role:            string(roles.Worker),
			Account:         r.Account,
			FallbackAccount: r.FallbackAccount, FailoverFrom: r.FailoverFrom, QuotaResetAt: r.QuotaResetAt,
			LimitFailover: limitFailover, FailoverHistory: failoverHistory, LimitAction: limitAction,
			LimitRuleSource: limitSource, LimitRuleRevision: limitRevision, QuotaWindow: quotaWindow,
			NearLimitRoute: nearLimitRoute,
			MCPTools:       agents.MCPToolsForSession(r.SessionID),
			Project:        cfg.Name, Task: r.Task, Kind: "orchestrate", Model: modelName,
			Agent: agentVal, Effort: effortVal,
			Reason: r.Reason, Turns: r.Turns, CostUSD: r.CostUSD, Branch: r.Branch, DiffStat: r.DiffStat,
			Graded: r.Graded, GradeDetail: r.GradeDetail,
			ReadOnlyBase: r.ReadOnlyBase, ReadOnlyDivergence: r.ReadOnlyDivergence,
			Lifted: strings.Join(allowLifted, ", "),
			RunID:  r.RunID, SessionID: r.SessionID,
			SwarmID: launch.swarmID(), SwarmWorker: launch.workerFor(slot(r.ID)),
			MissionRef: missionRef,
		}.WithCheck(orchestrateCheck(verifyCmd), orchestrateCheck(verifyCmd).OutcomeFor(r.Reason, r.VerifyFails))); rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: receipt not saved for %s (%v)\n", r.Task, rerr)
		}
		launch.finished(slot(r.ID), r, fleetRunPhase(runStore, r), time.Now().UTC())
	}
	if launch != nil {
		fresh, _ := agents.LoadStore()
		launch.close(runPhaseLookup(fresh))
	}

	if jsonOut {
		out := map[string]any{
			"project": cfg.Name, "fanout": fanout, "total_cost_usd": totalCost, "results": results,
		}
		if id := launch.swarmID(); id != "" {
			out["swarm_id"] = id
		}
		return emitJSON(out)
	}

	fmt.Printf("\ncommandem: orchestration complete -- %d sub-tasks, ~$%.2f total.\n", len(results), totalCost)
	for _, r := range results {
		status := orchestrateStatus(r)
		fmt.Printf("  %d. %-50s %s\n", r.ID, truncTask(r.Task, 50), status)
		if r.Branch != "" {
			g := ""
			switch r.Graded {
			case "pass":
				g = "  ✓ check passed"
			case "fail":
				g = "  ✗ check FAILED -- review"
			}
			fmt.Printf("       branch %s (%s)%s\n", r.Branch, r.DiffStat, g)
		}
		if r.Note != "" {
			fmt.Printf("       note: %s\n", r.Note)
		}
	}
	fmt.Printf("\ncommandem: review the branches, then merge the ones you want (git -C %s merge <branch>).\n", cfg.WorkingDir)
	return 0
}

// commitWorktreeQuiet lands a sub-task's changes on its branch WITHOUT printing
// (the parallel summary is rendered serially afterward). Returns
// (branch, diffstat, note): a no-change run discards the branch and returns
// ("","",""); a COMMIT FAILURE keeps the populated worktree on disk and returns
// a note pointing at it, so the agent's work is never silently stranded (the
// autopilot sibling presentWorktree does the same).
// gradeBranch runs the project's check_command against a populated worktree and
// returns ("pass"|"fail", short-detail), or ("","") when there is nothing to
// grade (no check_command). Phase 383: the receipt must report whether the
// deliverable actually builds+tests, not just whether the agent stopped
// cleanly -- the fan-out lesson that a "failed" receipt can sit on a clean
// branch. Bounded (2 min) so a hung test can't wedge the fan-out join; a
// timeout grades "fail" with a note, which is the safe review-it default.
func gradeBranch(dir, checkCmd string) (string, string) {
	checkCmd = strings.TrimSpace(checkCmd)
	if checkCmd == "" {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := gateCommand(ctx, dir, checkCmd)
	out, err := c.CombinedOutput()
	detail := strings.TrimSpace(string(out))
	if len(detail) > 240 {
		detail = "..." + detail[len(detail)-240:]
	}
	if ctx.Err() == context.DeadlineExceeded {
		return "fail", "check_command timed out (2m); review by hand"
	}
	if err != nil {
		return "fail", detail
	}
	return "pass", detail
}

func commitWorktreeQuiet(w *worktree.Worktree, wtMu *sync.Mutex, checkCmd string) (branch, diffstat, note, graded, gradeDetail string) {
	changed, err := w.Commit("commandem orchestrate sub-task")
	if err != nil {
		return "", "", fmt.Sprintf("commit failed, changes kept in worktree %s: %v", w.Dir, err), "", ""
	}
	stat, _ := w.Stat()
	// TEARDOWN (git worktree remove / branch -D) mutates the SHARED repo's
	// .git/worktrees + refs, so in a same-repo fan-out it races git worktree ADD
	// (worktree.Create) -- a collision on git's worktree/ref locks that surfaced
	// as a spurious sub-task "error". Serialize teardown under the SAME mutex
	// that guards Create. Commit above is per-worktree (its own index) and the
	// slow part, so it stays outside the lock.
	// An agent may commit during its turn. Then the index is clean and Commit
	// reports false, but base..HEAD still contains reviewable work (and is the
	// evidence that rejects an inspection-only run).
	if keepWorktreeForNested(w) {
		g, gd := gradeBranch(w.Dir, checkCmd)
		if stat == "" {
			return "", "", fmt.Sprintf("%v", notCapturedError(w)), g, gd
		}
		return w.Branch, stat, fmt.Sprintf("%v", notCapturedError(w)), g, gd
	}
	if !changed && stat == "" {
		wtMu.Lock()
		_ = w.Discard()
		wtMu.Unlock()
		return "", "", "", "", ""
	}
	// Grade the branch WHILE the worktree is still on disk (Remove is next).
	g, gd := gradeBranch(w.Dir, checkCmd)
	wtMu.Lock()
	_ = w.Remove()
	wtMu.Unlock()
	return w.Branch, stat, "", g, gd
}

func readOnlyGoal(task string, enabled bool) string {
	if !enabled {
		return task
	}
	return task + "\n\nThis is an inspection-only run. Do not edit, create, delete, stage, or commit files. Report findings only."
}

func orchestrateStatus(r orchestrate.SubResult) string {
	switch {
	case r.Skipped:
		return "skipped (stopped)"
	case r.Reason == "error" || r.Reason == "quota_exhausted":
		return "error: " + r.Err
	case r.Branch == "":
		return autopilotReason(r.Reason) + ", no changes"
	default:
		return autopilotReason(r.Reason)
	}
}

func truncTask(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// orchestrateAcrossOpts carries the cross-project orchestrate flags.
type orchestrateAcrossOpts struct {
	missionRaw       string
	noMission        bool
	role             string
	all              bool
	group, tag, goal string
	// theater composes (intersects) with all/group/tag/projects per the
	// theater-synergies design survey section 3; a bare theater with none of
	// those set is its own standalone selector. See selectExecProjectsList.
	theater        string
	projects       []string // explicit name list (the app's "Pinned" set)
	fanout         int
	execute        bool
	maxTurns       int
	maxBudget      float64
	budgetExplicit bool // --max-budget-usd was typed (D1 refuses it for a cost-less engine)
	agent          string
	account        string
	model, effort  string
	verifyCmd      string
	allowWeb       bool
	allow          []string
	yes, force     bool
	jsonOut        bool
	readOnly       bool
	onLimit        string
	waitQuota      time.Duration
	waitQuotaSet   bool
	// taskFor, when set, computes the PER-PROJECT task instead of broadcasting
	// `goal` verbatim -- the seam that lets `recipe run --all/--group/--tag`
	// render a recipe with each project's own context and dispatch it through
	// the same guarded fan-out (worktree isolation, denylist floor, kill,
	// receipts). label is the human/JSON descriptor for that mode ("recipe:
	// <name>"); kind/branchTag name the run in receipts (default orchestrate).
	taskFor         func(registry.ProjectConfig) string
	label           string
	kind, branchTag string
	// swarm makes the broadcast a swarm (Mission 771); nil = unstamped.
	swarm *swarmSpec
}

// orchestrateAcross broadcasts ONE goal to a selected set of projects
// (--all/--group/--tag), each an isolated autopilot run in its OWN git worktree
// in its OWN repo. This is the "agents across projects" capability WITH every
// guardrail kept: bounded fan-out (maxFanoutCeiling), dry-run by default,
// confirm-once, the RiskyToolDenylist floor, `commandem kill`, per-run turn/budget
// caps, receipts, and changes that land on branches you review before merge. It
// is user-invoked and one-shot -- deliberately NOT an always-on swarm.
func orchestrateAcross(o orchestrateAcrossOpts) int {
	goal := strings.TrimSpace(o.goal)
	if o.taskFor == nil && goal == "" {
		fmt.Fprintln(os.Stderr, "commandem: cross-project orchestrate needs --goal \"<goal>\".")
		return 2
	}
	// Display + receipt naming: a verbatim broadcast is "goal: <goal>" under the
	// orchestrate kind; a taskFor mode (recipe) supplies its own label + kind.
	label := o.label
	if label == "" {
		label = "goal: " + goal
	}
	kind, branchTag := o.kind, o.branchTag
	if kind == "" {
		kind, branchTag = "orchestrate", "orch"
	}
	// JSON mode has no interactive confirm (the prompt would corrupt the
	// JSON stream) -- require the explicit --yes, same contract as conduct.
	if o.execute && o.jsonOut && !o.yes {
		fmt.Fprintln(os.Stderr, "commandem: orchestrate --execute --json needs --yes (JSON mode has no interactive confirm).")
		return 2
	}
	if !o.all && o.group == "" && o.tag == "" && o.theater == "" && len(o.projects) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: --goal needs a target: --all, --group <g>, --tag <t>, --theater <n>, or --projects a,b,c.")
		return 2
	}
	projects, err := selectExecProjectsList(o.all, o.tag, o.group, o.theater, "", o.projects)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	missionRef, err := resolveDispatchMissionRefFlag(o.missionRaw, projects)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	missionID, missionBasis, berr := multiMissionBasis(missionRef, o.noMission, "orchestrate", o.execute)
	if berr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", berr)
		return 2
	}
	// Per-project health gate: drop unhealthy ones with a note (unless --force),
	// so one failing project doesn't block the whole broadcast.
	var targets []registry.ProjectConfig
	for _, p := range projects {
		if herr := checkHealthy(p.Name, o.force); herr != nil {
			fmt.Printf("commandem: skipping %s (%v)\n", p.Name, herr)
			continue
		}
		targets = append(targets, p)
	}
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no eligible projects (all filtered by health; --force to include).")
		return 1
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })

	fanout := o.fanout
	if fanout <= 0 {
		fanout = 3
	}
	if fanout > maxFanoutCeiling() {
		fmt.Printf("commandem: capping fan-out at %d (the bounded-orchestration ceiling).\n", maxFanoutCeiling())
		fanout = maxFanoutCeiling()
	}

	// Plan view (this IS the dry-run output).
	// Plan view (human dry-run output). Suppressed in --json mode so stdout
	// carries only the JSON payload (the menubar parses it).
	if !o.jsonOut {
		fmt.Printf("commandem: %s across %d project(s), up to %d concurrent, each isolated in its own worktree:\n", kind, len(targets), fanout)
		fmt.Printf("  %s\n", label)
		if o.theater != "" {
			fmt.Printf("  theater: %s\n", o.theater)
		}
		if missionRef != "" {
			fmt.Printf("  Mission: %s\n", missionRef)
		}
		for _, p := range targets {
			fmt.Printf("  - %s (%s)\n", p.Name, p.WorkingDir)
		}
		caps := fmt.Sprintf("each: max %d turns", o.maxTurns)
		if o.maxBudget > 0 {
			caps += fmt.Sprintf(", $%.2f", o.maxBudget)
		}
		if o.verifyCmd != "" {
			caps += fmt.Sprintf(", verify(%s)", o.verifyCmd)
		}
		if o.readOnly {
			caps += ", read-only repository state"
		}
		fmt.Printf("  caps: %s; stops on AUTOPILOT_DONE or `commandem kill`.\n", caps)
	}

	if !o.execute {
		if o.jsonOut {
			names := make([]string, len(targets))
			for i, p := range targets {
				names[i] = p.Name
			}
			return emitJSON(map[string]any{
				"goal": goal, "label": label, "kind": kind, "theater": o.theater,
				"projects": names, "fanout": fanout, "dry_run": true, "read_only": o.readOnly, "mission_ref": missionRef,
			})
		}
		fmt.Println("\ncommandem: dry run. Re-run with --execute to fan out (worktree-isolated; each engine runs under its own limits, named in the confirmation).")
		return 0
	}
	if agents.StopRequested() {
		fmt.Fprintln(os.Stderr, "commandem: a stop sentinel is set (`commandem kill`); clear it with `commandem kill --clear` first.")
		return 1
	}

	// --allow: per-run, LOGGED denylist escape hatch (applies to every project).
	// Classify + log before dispatch; an unknown tool fails loudly (exit 2).
	allowLifted, allowOK := auditAllow(o.allowWeb, o.allow)
	if !allowOK {
		return 2
	}

	if !o.yes {
		var rosterEngines []string
		for _, tp := range targets {
			rosterEngines = append(rosterEngines, executionRole(resolveTaskRunRole(tp, "implement", "", o.agent, o.model, o.role)).Agent)
		}
		printFanoutConfirm(rosterEngines, [3]string{
			fmt.Sprintf("\ncommandem: this runs %d UNATTENDED claude agents (up to %d at once), one per project, auto-approving", len(targets), fanout),
			"  every tool (bypassPermissions) under the egress denylist floor. Each runs in an isolated",
			"  worktree branch in its own repo, which you review afterward. It spends Claude quota.",
		}, len(targets), fanout, ", one per project")
		if o.allowWeb {
			fmt.Println("  WEB ACCESS ENABLED (--allow-web): agents MAY fetch the web (can also send data out).")
		}
		if len(allowLifted) > 0 {
			fmt.Printf("  --allow: %s LIFTED for every project (escape hatch; hard floor stays denied).\n", strings.Join(allowLifted, ", "))
		}
		fmt.Print("Proceed? [y/N] ")
		if !confirmYes() {
			fmt.Println("commandem: aborted.")
			return 0
		}
	}
	if o.allowWeb {
		fmt.Println("commandem: --allow-web ACTIVE: web fetch is enabled for every project this run.")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	assignments := make([]projectAssignment, len(targets))
	for i, p := range targets {
		task := goal
		if o.taskFor != nil {
			task = o.taskFor(p) // per-project rendered task (recipe mode)
		}
		assignments[i] = projectAssignment{proj: p, task: task}
	}

	if !o.jsonOut {
		fmt.Printf("\ncommandem: %s across %d project(s) (fan-out %d)...\n", kind, len(targets), fanout)
	}
	results, rerr := runAcrossProjects(ctx, assignments, acrossRunOpts{
		fanout: fanout, maxTurns: o.maxTurns, maxBudget: o.maxBudget, budgetExplicit: o.budgetExplicit, missionRef: missionRef, missionID: missionID, missionBasis: missionBasis,
		agent: o.agent, account: o.account, model: o.model, effort: o.effort, verifyCmd: o.verifyCmd, role: o.role,
		allowWeb: o.allowWeb, allow: o.allow, kind: kind, branchTag: branchTag, readOnly: o.readOnly,
		onLimit: o.onLimit, waitQuota: o.waitQuota, waitQuotaSet: o.waitQuotaSet,
		swarm: o.swarm,
	})
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
		return 1
	}

	var totalCost float64
	for _, r := range results {
		totalCost += r.CostUSD
	}

	if o.jsonOut {
		type acrossResult struct {
			orchestrate.SubResult
			Project string `json:"project"`
		}
		out := make([]acrossResult, 0, len(results))
		for _, r := range results {
			out = append(out, acrossResult{SubResult: r, Project: r.Project})
		}
		env := map[string]any{
			"goal": goal, "label": label, "kind": kind,
			"fanout": fanout, "total_cost_usd": totalCost, "results": out,
		}
		if id := o.swarm.swarmIDOf(); id != "" {
			env["swarm_id"] = id
		}
		return emitJSON(env)
	}

	fmt.Printf("\ncommandem: %s complete -- %d project(s), ~$%.2f total.\n", kind, len(results), totalCost)
	for _, r := range results {
		fmt.Printf("  %-24s %s\n", r.Project, orchestrateStatus(r))
		if r.Branch != "" {
			fmt.Printf("       branch %s (%s) in %s\n", r.Branch, r.DiffStat, r.WorkingDir)
		}
		if r.Note != "" {
			fmt.Printf("       note: %s\n", r.Note)
		}
	}
	fmt.Println("\ncommandem: review each project's branch, then merge the ones you want (git -C <dir> merge <branch>).")
	return 0
}

// projectAssignment is one (project, task) pair for a cross-project fan-out.
type projectAssignment struct {
	proj  registry.ProjectConfig
	task  string
	route *initialWorkerRoute
}

// fleetRunAdmission is a detached identity snapshot of a queue-visible worker
// after its run and limit policy have both been persisted. It does not claim
// that the provider has entered or that any work has completed.
type fleetRunAdmission struct {
	RunID, Project, MissionRef string
	Phase                      agents.Phase
	StartedAt                  time.Time
}

// initialWorkerRoute changes only declared initial-worker routing. Empty fields
// inherit shared options; nil keeps every established caller unchanged.
type initialWorkerRoute struct {
	role, agent, account, model, effort, verify string
	// loadout is the Loadout name recorded on the swarm member row (label
	// only); readOnly runs the worker as an inspection-only run. A Loadout
	// can only set readOnly (tighten), never lift the tool floor.
	loadout   string
	readOnly  bool
	maxTurns  int
	maxBudget float64
	// frozen binds an editable Operation route; gate is its actual reviewed
	// Mission outcome gate, never a fabricated executable verifier.
	frozen *operation.AuthorizedRoute
	gate   *gatecontract.GateContract
	// missionRef overrides acrossRunOpts.missionRef for exactly this
	// assignment -- the seam `op start --execute` uses (Mission m-fed79cd3)
	// so each lane in a stage carries its OWN operation.Lane.MissionRef
	// rather than one shared value for the whole fan-out.
	missionRef string
	// onAdmittedRun is operation-only publication; nil preserves generic workers.
	onAdmittedRun func(fleetRunAdmission) error
}

func initialAssignmentOptions(opts acrossRunOpts, route *initialWorkerRoute) (acrossRunOpts, error) {
	if route == nil {
		return opts, nil
	}
	opts.enforcedLaneCaps = route.maxTurns > 0 || route.maxBudget > 0
	if route.maxTurns > 0 && (opts.maxTurns <= 0 || route.maxTurns < opts.maxTurns) {
		opts.maxTurns = route.maxTurns
	}
	if route.maxBudget > 0 {
		if opts.maxBudget <= 0 || route.maxBudget < opts.maxBudget {
			opts.maxBudget = route.maxBudget
		}
		opts.budgetExplicit = true
	}
	if route.frozen != nil {
		opts.frozenRoute = route.frozen
	}
	if route.gate != nil {
		opts.gate = route.gate
	}
	if route.onAdmittedRun != nil {
		opts.onAdmittedRun = route.onAdmittedRun
	}
	if route.role != "" && !roles.Role(route.role).Valid() {
		return opts, fmt.Errorf("invalid initial worker role %q", route.role)
	}
	for _, field := range []struct {
		dst   *string
		value string
	}{
		{&opts.role, route.role}, {&opts.agent, route.agent}, {&opts.account, route.account},
		{&opts.model, route.model}, {&opts.effort, route.effort}, {&opts.verifyCmd, route.verify},
		{&opts.missionRef, route.missionRef},
	} {
		if field.value != "" {
			*field.dst = field.value
		}
	}
	opts.loadout = route.loadout
	if route.readOnly {
		opts.readOnly = true // tighten only; never cleared by a route
		opts.loadoutReadOnly = true
	}
	if route.missionRef != "" {
		// An operation lane's Mission was planned from the roadmap, not typed.
		opts.missionBasis = "planned"
		if p, ok := roadmap.ParseRef(route.missionRef); ok {
			opts.missionID = p.ID
		}
	}
	return opts, nil
}

// acrossRunOpts carries the dispatch knobs shared by the cross-project
// callers (orchestrateAcross's verbatim broadcast and conduct's LLM-tailored
// plan).
type acrossRunOpts struct {
	originSignal string
	// onAdmittedRun is installed per operation assignment, never globally.
	onAdmittedRun func(fleetRunAdmission) error
	// Operation-only, captured at authorization. Other callers leave these nil.
	frozenRoute *operation.AuthorizedRoute
	gate        *gatecontract.GateContract
	// swarm, when set, makes this fan-out a SWARM (Mission 771): the record is
	// created once routing is resolved, every worker run is stamped, and
	// outcomes are snapshotted. nil = an unstamped fan-out.
	swarm *swarmSpec
	// swarmID/swarmWorker are the PER-WORKER stamp registerFleetRun writes.
	swarmID, swarmWorker string
	role                 string
	fanout               int
	enforcedLaneCaps     bool
	maxTurns             int
	maxBudget            float64
	budgetExplicit       bool
	agent                string
	account              string
	accountSource        string // flag|role|stored|env|default (attribution, not selection)
	fallbackAccount      string
	model, effort        string
	verifyCmd            string
	verifyGuard          bool   // after a --verify PASS, reject a verifier-subverting run (phase 313, extended to the fleet)
	loadout              string // Loadout name recorded on the swarm member row
	// loadoutReadOnly marks readOnly that came from a Loadout. It must never
	// stand in for the verifier at admission (a read-only claim from a
	// Loadout is not a check), so the admission floor ignores it.
	loadoutReadOnly bool
	allowWeb        bool
	allow           []string // per-run --allow escape hatch (lifted denylist entries)
	kind            string   // receipt kind + progress label ("orchestrate" | "conduct")
	branchTag       string   // worktree branch prefix ("orch" | "conduct")
	readOnly        bool
	onLimit         string
	waitQuota       time.Duration
	waitQuotaSet    bool
	// missionRef is the shared default durable roadmap Mission reference
	// (roadmap.MissionRef.String() form) for every assignment in this
	// fan-out; initialWorkerRoute.missionRef overrides it per-assignment
	// (op lanes in one stage each carry their own). Empty = no Mission
	// attached. Carried onto registerFleetRun's AgentRun.MissionRef.
	missionRef string
	// missionID and missionBasis are the stage-1 link fields for the run:
	// the bare Mission id, and flag | none | planned ("" = never asked).
	missionID, missionBasis string
}

// runAcrossProjects is the SHARED cross-project dispatch core: each assignment
// runs as an ordinary autopilot run in an isolated git worktree in ITS OWN
// repo (bypassPermissions under the RiskyToolDenylist floor, per-run
// turn/budget caps, `commandem kill` polled between launches and turns), and a
// receipt is appended per assignment. Results come back in assignment order
// (results[i] is assignments[i]; SubResult.ID is i+1). Both `orchestrate
// --goal` and `conduct` dispatch through here, so the guardrails cannot
// diverge. Progress lines go to stderr so a --json caller's stdout stays
// clean; dry-run gating, confirmation, and output rendering stay in the
// callers.
//
// Queue visibility: every launched worker gets a durable AgentRun record,
// committed BEFORE its agent spawns (registerFleetRun; the crash-safe
// discipline, so a crash can never leave an invisible worker -- the stale-pid
// reconciler fails it), moved to done/failed on completion (finishFleetRun;
// a `commandem kill --run <id>` Killed verdict wins the race via
// ErrTerminalRun), and polled between turns so a per-run kill stops exactly
// that worker at the next turn boundary (runHalted in ShouldStop).
func runAcrossProjects(ctx context.Context, assignments []projectAssignment, o acrossRunOpts) ([]orchestrate.SubResult, error) {
	var routingMu sync.RWMutex
	workerOptions := make(map[int]acrossRunOpts)
	resolutionErrors := make(map[int]error)
	bindings := make(map[int]roleRow, len(assignments))
	limitRules := make(map[int]limitpolicy.Resolved, len(assignments))
	limitFallbacks := make(map[int][]roleRow, len(assignments))
	// Frozen routing and limit policy do not depend on current preferences.
	// Existing memory/resource guard settings retain their established behavior.
	// Live/swarm callers retain the established settings resolution below.
	needsLivePreferences := len(assignments) == 0 || o.swarm != nil
	for _, assignment := range assignments {
		frozen := o.frozenRoute
		if assignment.route != nil && assignment.route.frozen != nil {
			frozen = assignment.route.frozen
		}
		if frozen == nil || frozen.Mode != "frozen" {
			needsLivePreferences = true
		}
	}
	var prefs support.Preferences
	if needsLivePreferences {
		var prefsErr error
		prefs, prefsErr = support.LoadPreferences()
		if prefsErr != nil {
			return nil, fmt.Errorf("load limit settings: %w", prefsErr)
		}
	}
	resolveAssignment := func(id int, a projectAssignment, opts acrossRunOpts) error {
		var routeErr error
		opts, routeErr = initialAssignmentOptions(opts, a.route)
		if routeErr != nil {
			return fmt.Errorf("%s: %w", a.proj.Name, routeErr)
		}
		if opts.frozenRoute != nil && opts.frozenRoute.Mode != "frozen" && opts.frozenRoute.Mode != "resolved_at_dispatch" {
			return fmt.Errorf("%s: Operation route mode is unknown; create a new owner-reviewed draft", a.proj.Name)
		}
		if opts.frozenRoute != nil && opts.frozenRoute.Mode == operation.RouteModeResolvedAtDispatch {
			// Only the model/Profile remain late-bound. Do not substitute a
			// different adapter for the agent the owner reviewed.
			if err := opValidateRouteAgent(opts.frozenRoute.Binding.Agent); err != nil {
				return err
			}
			opts.agent = opts.frozenRoute.Binding.Agent
		}
		o := opts
		// A later swarm-add must not inherit a Mission belonging to another
		// project. Operation lanes carry their own already-frozen route.
		if a.route == nil && o.missionRef != "" {
			ref, err := resolveMissionRefFlag(o.missionRef, a.proj.Name, a.proj.WorkingDir)
			if err != nil {
				return err
			}
			opts.missionRef, o.missionRef = ref, ref
		}
		var b roleRow
		var rule limitpolicy.Resolved
		var fallbacks []roleRow
		if o.frozenRoute != nil && o.frozenRoute.Mode == "frozen" {
			runtime, err := opRevalidateLaneRoute(a.proj, o.frozenRoute)
			if err != nil {
				return fmt.Errorf("%s frozen route: %w", a.proj.Name, err)
			}
			b, rule, fallbacks = runtime.Binding, runtime.Limits, runtime.Fallbacks
			opts.effort, opts.accountSource = b.Effort, accountSourceStored
			verificationFloor := agentVerificationGate(o.verifyCmd, "", o.readOnly && !o.loadoutReadOnly)
			if o.gate != nil {
				verificationFloor = runVerificationFloor(&agents.AgentRun{GateContract: o.gate, GateContractRevision: o.gate.Revision}, verificationFloor)
			}
			if _, err := admitEngine(engineAdmission{Agent: b.Agent, Surface: engineSurfaceFanout, Phase: engineExecute,
				AllowWeb: o.allowWeb, Allow: o.allow, Verify: verificationFloor, BudgetCapUSD: o.explicitBudgetUSD()}); err != nil {
				return fmt.Errorf("%s: %w", a.proj.Name, err)
			}
		} else {
			b = executionRole(resolveTaskRunRole(a.proj, "implement", a.task, o.agent, o.model, o.role))
			var err error
			b, err = bindDispatchAccount(b, o.account)
			if err != nil {
				return fmt.Errorf("%s: %w", a.proj.Name, err)
			}
			verificationFloor := agentVerificationGate(o.verifyCmd, "", o.readOnly && !o.loadoutReadOnly)
			if o.gate != nil {
				verificationFloor = runVerificationFloor(&agents.AgentRun{GateContract: o.gate, GateContractRevision: o.gate.Revision}, verificationFloor)
			}
			if _, err := admitEngine(engineAdmission{Agent: b.Agent, Surface: engineSurfaceFanout, Phase: engineExecute,
				AllowWeb: o.allowWeb, Allow: o.allow, Verify: verificationFloor, BudgetCapUSD: o.explicitBudgetUSD()}); err != nil {
				return fmt.Errorf("%s: %w", a.proj.Name, err)
			}

			projectLimits := a.proj.Limits
			if live, err := registry.LoadManifest(a.proj.WorkingDir); err == nil {
				projectLimits = live.Limits
			}
			session := limitpolicy.Session{OnExhausted: o.onLimit}
			if o.waitQuotaSet {
				session.OnExhausted = string(limitpolicy.Wait)
				session.WaitMax = o.waitQuota.String()
			}
			rule, err = limitpolicy.Resolve(prefs.Limits, projectLimits, session)
			if err != nil {
				return fmt.Errorf("%s limits: %w", a.proj.Name, err)
			}

			fallbacks, err = resolveLimitFallbacks(b, rule.Failover)
			if err == nil {
				err = admitFallbackRows(b, fallbacks, engineAdmission{Surface: engineSurfaceFanout, Phase: engineExecute,
					AllowWeb: o.allowWeb, Allow: o.allow, Verify: verificationFloor, BudgetCapUSD: o.explicitBudgetUSD()})
			}
			if err != nil {
				return fmt.Errorf("%s limits: %w", a.proj.Name, err)
			}
		}
		routingMu.Lock()
		bindings[id], limitRules[id], limitFallbacks[id], workerOptions[id] = b, rule, fallbacks, opts
		routingMu.Unlock()
		return nil
	}
	for i, a := range assignments {
		if err := resolveAssignment(i+1, a, o); err != nil {
			return nil, err
		}
	}

	subtasks := make([]orchestrate.SubTask, len(assignments))
	projByID := make(map[int]registry.ProjectConfig, len(assignments))
	for i, a := range assignments {
		id := i + 1
		subtasks[i] = orchestrate.SubTask{ID: id, Task: a.task}
		projByID[id] = a.proj
	}

	// The agent store backing the run records. FAIL CLOSED on a load failure:
	// unattended bypassPermissions workers that are invisible to `commandem
	// queue` and un-targetable by `kill --run` violate the guardrails-before-
	// autonomy doctrine, so we refuse to dispatch rather than degrade.
	// (LoadStore already self-heals a CORRUPT file by quarantine; an error
	// here is an IO/permission problem the user must fix first.)
	runStore, serr := agents.LoadStore()
	if serr != nil {
		return nil, fmt.Errorf("agent store unavailable; refusing to dispatch unattended %s workers without queue visibility + kill --run targetability: %w", o.kind, serr)
	}

	// The swarm record (Mission 771) is created here, after routing resolved
	// and the run store is known good, so the roster records each worker's
	// real binding. FAIL CLOSED like the store: a swarm whose `kill --swarm`
	// brake cannot find it must not start.
	var launch *swarmLaunch
	if o.swarm != nil {
		roster := make([]swarm.Worker, len(assignments))
		for i, a := range assignments {
			b := bindings[i+1]
			initialOpts := workerOptions[i+1]
			effort := initialOpts.effort
			if effort == "" {
				effort = b.Effort
			}
			roster[i] = swarm.Worker{Project: a.proj.Name, Task: a.task, Role: string(b.Role),
				Agent: b.Agent, Model: b.Model, Effort: effort, Account: b.Account, Loadout: initialOpts.loadout, Verify: initialOpts.verifyCmd}
		}
		o.swarm.missionRefs = swarmAssignmentMissionRefs(assignments, workerOptions)
		l, err := beginSwarm(o.swarm, roster, swarm.Caps{MaxTurns: o.maxTurns, MaxBudgetUSD: o.maxBudget, Fanout: o.fanout}, o.verifyCmd)
		if err != nil {
			return nil, fmt.Errorf("refusing to dispatch %s workers without a swarm record: %w", o.kind, err)
		}
		launch = l
	}

	var wtMu sync.Mutex // serialize git worktree creation (avoid index.lock races)
	uniq := time.Now().Format("20060102-150405")

	runOne := func(ctx context.Context, st orchestrate.SubTask) orchestrate.SubResult {
		routingMu.RLock()
		p, binding, limitRule, fallbacks := projByID[st.ID], bindings[st.ID], limitRules[st.ID], limitFallbacks[st.ID]
		workerOpts, resolutionErr := workerOptions[st.ID], resolutionErrors[st.ID]
		routingMu.RUnlock()
		if resolutionErr != nil {
			return orchestrate.SubResult{Reason: "error", Err: resolutionErr.Error()}
		}
		o := workerOpts // task-specific verify and effort, including added workers

		// A swarm stop (`kill --swarm`) or a removed worker means this
		// assignment never starts: no run record, no spend.
		if !launch.shouldLaunch(st.ID - 1) {
			return orchestrate.SubResult{Reason: "stopped", Err: "swarm stop requested or worker removed before launch"}
		}
		// Commit the queue-visible record BEFORE anything runs. A refused
		// write (e.g. the newer-binary schema ceiling) fails the assignment
		// without spawning -- no silent execution.
		workerOpts.model, workerOpts.agent, workerOpts.account = binding.Model, binding.Agent, binding.Account
		if o.frozenRoute != nil && o.frozenRoute.Mode == "frozen" {
			workerOpts.effort = binding.Effort
		}
		workerOpts.fallbackAccount = binding.FallbackAccount
		workerOpts.swarmID, workerOpts.swarmWorker = launch.swarmID(), launch.workerFor(st.ID-1)
		rec, rerr := registerFleetRun(runStore, p.Name, st.Task, workerOpts)
		if rerr != nil {
			return orchestrate.SubResult{Reason: "error", Err: fmt.Sprintf("register run record: %v", rerr)}
		}
		launch.launched(st.ID-1, rec.RunID)
		rec.LimitRuleRevision = limitRule.Revision
		rec.LimitRuleSource = limitRule.Sources["on_exhausted"]
		rec.LimitFailover = append([]string(nil), limitRule.Failover...)
		if err := runStore.PutRun(rec); err != nil {
			return orchestrate.SubResult{Reason: "error", Err: fmt.Sprintf("pin limit rule: %v", err)}
		}
		res := func() orchestrate.SubResult {
			// Operation publication must succeed before worktree/provider entry.
			// Keep this inside the result closure so failures still pass through
			// the ordinary finishFleetRun and receipt path below.
			if o.onAdmittedRun != nil {
				admitted := fleetRunAdmission{
					RunID: rec.RunID, Project: rec.Project, MissionRef: rec.MissionRef,
					Phase: rec.Phase, StartedAt: rec.StartedAt,
				}
				if err := o.onAdmittedRun(admitted); err != nil {
					return orchestrate.SubResult{
						Reason: "error", Err: fmt.Sprintf("publish admitted operation run: %v", err),
						RunID: rec.RunID, Account: rec.Account, FallbackAccount: rec.FallbackAccount,
					}
				}
			}
			wtMu.Lock()
			w, werr := worktree.CreateForRun(p.WorkingDir, fmt.Sprintf("%s-%s", o.branchTag, p.Name), uniq+"-"+strconv.Itoa(st.ID))
			wtMu.Unlock()
			if werr == nil && rec != nil {
				rec.StartCommit = w.Base() // actual worktree base at run start
			}
			if werr != nil {
				return orchestrate.SubResult{Reason: "error", Err: werr.Error()}
			}
			var snap readonlyrun.Snapshot
			if o.readOnly {
				snap, werr = readonlyrun.CaptureClean(w.Dir)
				if werr != nil {
					_ = w.Discard()
					return orchestrate.SubResult{Reason: "read-only-check-error", Err: werr.Error()}
				}
			}
			memLimit := resolveMemLimit(&p)
			discloseRole(binding)
			turnBinding := binding
			if limitRule.OnExhausted != limitpolicy.Failover && limitRule.Sources["on_exhausted"] != "built-in" {
				turnBinding.FallbackAccount, turnBinding.fallbackHome = "", ""
			}
			makeUncappedTurn := func(active roleRow) autopilot.TurnFunc {
				if o.frozenRoute == nil || o.frozenRoute.Mode != "frozen" {
					return withHarnessVerifier(roleWorkerTurn(active, p.Name, w.Dir, o.effort, memLimit, o.allowWeb, o.allow), active.Agent, o.verifyCmd)
				}
				return func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
					// Every turn rechecks all captured Profile/catalog bindings. Use
					// the matching refreshed row, including its own frozen effort.
					runtime, err := opRevalidateLaneRoute(p, o.frozenRoute)
					if err != nil {
						return "", "", 0, fmt.Errorf("frozen route before turn: %w", err)
					}
					candidates := append([]roleRow{runtime.Binding}, runtime.Fallbacks...)
					if runtime.Binding.FallbackAccount != "" {
						declared := runtime.Binding
						declared.Account, declared.accountHome = declared.FallbackAccount, declared.fallbackHome
						declared.FallbackAccount, declared.fallbackHome = "", ""
						candidates = append(candidates, declared)
					}
					for _, current := range candidates {
						if current.Agent == active.Agent && current.Model == active.Model && current.Account == active.Account && current.Effort == active.Effort {
							return withHarnessVerifier(roleWorkerTurn(current, p.Name, w.Dir, current.Effort, memLimit, o.allowWeb, o.allow), current.Agent, o.verifyCmd)(ctx, task, resumeID)
						}
					}
					return "", "", 0, fmt.Errorf("frozen route active binding is not authorized; create a new owner-reviewed draft")
				}
			}
			laneCalls := 0
			makeTurn := func(active roleRow) autopilot.TurnFunc {
				base := makeUncappedTurn(active)
				if !o.enforcedLaneCaps {
					return base
				}
				return func(ctx context.Context, task, resume string) (string, string, float64, error) {
					if o.maxTurns > 0 && laneCalls >= o.maxTurns {
						return "", "", 0, errOperationLaneTurns
					}
					if err := validateRunBudgetRoute(rec, active.Agent, nil); err != nil {
						return "", "", 0, err
					}
					laneCalls++
					text, sid, cost, err := base(ctx, task, resume)
					if ledger := agents.RunBudgetFrom(ctx); ledger != nil {
						if sid != "" {
							rec.SessionID = sid
						}
						if putErr := runStore.PutRun(rec); putErr != nil {
							return text, sid, cost, fmt.Errorf("persist operation lane spend: %w", putErr)
						}
						// An over-cap or unreported final turn is still a
						// budget stop, even if it declared completion.
						if _, budgetErr := ledger.Reserve(); budgetErr != nil {
							return text, sid, cost, budgetErr
						}
					}
					return text, sid, cost, err
				}
			}
			logFailover := func(message string) { fmt.Fprintf(os.Stderr, "commandem: %s: %s\n", o.kind, message) }
			var turn autopilot.TurnFunc
			var failover *dispatchFailover
			if len(fallbacks) > 0 {
				var failoverWindow, failoverSource string
				turn, failover = withOrderedFailover(turnBinding, fallbacks, makeTurn,
					func(quotaErr error) bool {
						failoverWindow = agents.QuotaWindowOf(quotaErr)
						action, source := limitRule.ActionFor(limitpolicy.Window(failoverWindow))
						failoverSource = source
						return action == limitpolicy.Failover
					},
					func(from, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
						rec.Agent, rec.Account, rec.Model = fallback.Agent, fallback.Account, fallback.Model
						if o.frozenRoute != nil && o.frozenRoute.Mode == "frozen" {
							rec.Effort = fallback.Effort
						}
						rec.FailoverFrom, rec.QuotaResetAt = failoverIdentity(from), resetAt
						rec.QuotaWindow, rec.LimitAction, rec.LimitRuleSource = failoverWindow, string(limitpolicy.Failover), failoverSource
						rec.FailoverHistory = append(rec.FailoverHistory, transition)
						return runStore.PutRun(rec)
					}, logFailover)
			} else {
				turn, failover = withDeclaredFailover(turnBinding, makeTurn,
					func(_, fallback roleRow, resetAt string, transition agents.FailoverTransition) error {
						rec.Account = fallback.Account
						rec.FailoverFrom = binding.Account
						rec.QuotaResetAt = resetAt
						rec.FailoverHistory = append(rec.FailoverHistory, transition)
						return runStore.PutRun(rec)
					}, logFailover)
			}
			shouldStop := func() bool {
				return agents.StopRequested() || (rec != nil && runHalted(rec.RunID))
			}
			resumePhase := agents.Executing
			turn = withQuotaWait(turn, limitRule, quotaWaitHooks{
				ShouldStop: shouldStop,
				OnWait: func(resetAt, window, source string) error {
					resumePhase = rec.Phase
					rec.Phase = agents.WaitingQuota
					rec.QuotaResetAt, rec.QuotaWindow, rec.WaitingUntil = resetAt, window, resetAt
					rec.LimitAction, rec.LimitRuleSource = string(limitpolicy.Wait), source
					return runStore.PutRun(rec)
				},
				OnResume: func() error {
					rec.Phase, rec.WaitingUntil = resumePhase, ""
					return runStore.PutRun(rec)
				},
				Log: func(message string) { fmt.Fprintf(os.Stderr, "commandem: %s: %s\n", o.kind, message) },
			})
			// Between turns: stop on the global sentinel (`commandem kill`) OR
			// when THIS worker's own run was moved terminal by another process
			// (`commandem kill --run <id>` marks it Killed) -- the surgical
			// per-run brake.
			hooks := fleetWorkerHooks(p.Name, func() string { return rec.RunID }, shouldStop)
			if limitRule.Near.Action != limitpolicy.NearIgnore &&
				(limitRule.Near.Action == limitpolicy.NearNotify || len(fallbacks) > 0) {
				hooks.StableBoundary = func(_ autopilot.TurnBoundary) {
					active, remaining := currentNearLimitRows(turnBinding, fallbacks, failover)
					stageNearLimitRoute(ctx, limitRule, active, remaining, rec, runStore, logFailover, time.Now().UTC())
				}
			}
			// P4: re-seed context a mid-run compaction drops (per worktree).
			wSeeder := reseed.NewHeadlessSeeder(w.Dir, p.Name)
			hooks.Reseed = func(sessionID string) string { return wSeeder.SeedForNextTurn(ctx, sessionID) }
			if o.verifyCmd != "" {
				guard := o.verifyGuard
				wdir := w.Dir
				hooks.Verify = func() (bool, string) {
					recordGateHead := launch.observeGateHead(ctx, rec, w, o.verifyCmd)
					c := gateCommand(ctx, wdir, o.verifyCmd)
					out, verr := c.CombinedOutput()
					if verr != nil {
						recordGateHead(verr)
						return false, string(out)
					}
					// phase 313 extended to the fleet: a PASS that subverted the
					// verifier (os.Exit/syscall.Exit in the code under test, an
					// edited test, t.Skip) is rejected and fed back like a failure.
					// Advisory-only signals (a legit math.NaN return) do NOT fail
					// the gate -- same semantics as the single-run autopilot path.
					if guard {
						if severe := verifyguard.Severe(verifyGuardFindings(ctx, wdir)); len(severe) > 0 {
							var b strings.Builder
							b.WriteString("verification PASSED but the verifier was SUBVERTED -- not an acceptable solution:\n")
							for _, f := range severe {
								fmt.Fprintf(&b, "  - [%s] %s: %s\n", f.Kind, f.File, f.Detail)
							}
							b.WriteString("Fix the real code so the tests pass legitimately; do not game the verifier.")
							return false, b.String()
						}
					}
					recordGateHead(nil)
					return true, string(out)
				}
			}
			routeEscalationRefusals := 0
			if o.frozenRoute != nil && o.frozenRoute.Mode == "frozen" {
				hooks.Escalate = func(context.Context, string, string) (string, string, float64, error) {
					routeEscalationRefusals++
					return "This Operation route is frozen. Continue with the authorized agent, model and Profile. A different route requires a new owner-reviewed draft.", "", 0, nil
				}
			} else {
				hooks.Escalate = roleEscalation(p, w.Dir, o.verifyCmd, memLimit, o.allowWeb, o.allow, binding.Account)
			}
			workerGoal := readOnlyGoal(st.Task, o.readOnly)
			contextSeq := 0
			turn = withContextCapture(turn, binding, turnContextCapture{
				RunID: func() string { return rec.RunID }, Project: p.Name, WorkingDir: w.Dir,
				FirstTask: st.Task, FirstPrompt: workerGoal, Sequence: &contextSeq,
			})
			runCtx := withProjectChildCredentials(withRunBudget(ctx, rec), &p, true, nil)
			// The worktree inherits the primary's pinned rules (Fable pass).
			policy.PinProjectFrom(w.Dir, p.WorkingDir)
			runCtx = agents.WithRunSessionPolicy(runCtx, w.Dir)
			out := autopilot.Run(runCtx, autopilot.Config{
				Goal: workerGoal, MaxTurns: o.maxTurns, MaxBudgetUSD: o.maxBudget,
			}, turn, hooks)
			if rec != nil {
				rec.FailoverHistory = finalizeFailoverHistory(rec.FailoverHistory, failover.History)
			}
			applyLimitOutcome(rec, out.Err, limitRule)
			if rec.MaxBudgetUSD > 0 && errors.Is(out.Err, agents.ErrRunBudget) {
				out.Reason = "budget"
			}
			if errors.Is(out.Err, errOperationLaneTurns) {
				out.Reason = "max-turns"
			}
			var readOnlyDivergence []string
			if o.readOnly {
				d, derr := readonlyrun.Inspect(w.Dir, snap)
				if derr != nil {
					out.Reason, out.Err = "read-only-check-error", derr
					readOnlyDivergence = []string{"inspection-error:" + derr.Error()}
				} else if !d.Empty() {
					out.Reason = "read-only-diverged"
					out.Err = fmt.Errorf("inspection-only run changed repository state: %s", d.String())
					readOnlyDivergence = d.Kinds()
				}
			}

			ierr := w.CheckIntegrity()
			if rec != nil {
				rec.RefChanges = w.RefChanges()
			}
			if ierr == nil {
				// Capture now: a capture that fails (an LFS-style filter outside the roots) fails the run.
				if _, cerr := w.Commit("commandem orchestrate sub-task"); cerr != nil {
					ierr = fmt.Errorf("capture failed: %w", cerr)
				}
				if rec != nil {
					rec.ReviewCaveats = w.ReviewCaveats()
				}
				if nerr := notCapturedError(w); ierr == nil && nerr != nil {
					if rec != nil {
						rec.NotCaptured = w.NotCapturedPaths()
					}
					ierr = nerr
				}
			}
			if ierr != nil {
				out.Reason, out.Err = "error", fmt.Errorf("run failed, its work was kept in %s for inspection and nothing was merged: %w", w.Dir, ierr)
			}
			branch, stat, note, graded, gradeDetail := commitWorktreeQuiet(w, &wtMu, p.CheckCommand)
			res := orchestrate.SubResult{
				Reason: out.Reason, Turns: out.Turns, CostUSD: out.CostUSD, VerifyFails: out.VerifyFails,
				RouteEscalationRefusals: routeEscalationRefusals,
				Branch:                  branch, DiffStat: stat, Note: note,
				Graded: graded, GradeDetail: gradeDetail,
				SessionID: out.SessionID, Account: failover.Account,
				FallbackAccount: failover.FallbackAccount, FailoverFrom: failover.FailoverFrom,
				QuotaResetAt: firstNonEmpty(out.QuotaResetAt, failover.QuotaResetAt),
				ReadOnlyBase: snap.Base, ReadOnlyDivergence: readOnlyDivergence,
			}
			if rec != nil {
				res.RunID = rec.RunID
			}
			if (out.Reason == "error" || out.Reason == "quota_exhausted" || out.Reason == "budget") && out.Err != nil {
				res.Err = out.Err.Error()
			}
			return res
		}()
		if o.frozenRoute != nil {
			res.RouteConfigurationSource = o.frozenRoute.ConfigurationSource
		}
		finishFleetRun(runStore, rec, res)
		return res
	}

	// Added workers are supported only here. The per-project --task launcher
	// (origin orchestrate) remains static; swarm add must refuse that origin.
	var next func() (orchestrate.SubTask, bool)
	if launch != nil {
		dispatched := make(map[string]bool)
		next = func() (orchestrate.SubTask, bool) {
			w, ok := launch.nextPending(func(id string) bool { return dispatched[id] })
			if !ok {
				return orchestrate.SubTask{}, false
			}
			dispatched[w.ID] = true
			id := launch.addAssignment(w.ID)
			opts := o
			opts.verifyCmd = w.Verify
			if w.Agent != "" {
				opts.agent = w.Agent
			}
			if w.Model != "" {
				opts.model = w.Model
			}
			if w.Account != "" {
				opts.account = w.Account
			}
			if w.Role != "" {
				opts.role = w.Role
			}
			if w.Effort != "" {
				opts.effort = w.Effort
			}
			p := registry.ProjectConfig{Name: w.Project}
			projects, err := registry.Load()
			if err != nil {
				err = fmt.Errorf("resolve added worker project %q: %w", w.Project, err)
			} else {
				found := false
				for _, candidate := range projects {
					if candidate.Name == w.Project {
						p = candidate
						found = true
						break
					}
				}
				if !found {
					err = fmt.Errorf("added worker project %q no longer resolves in the registry", w.Project)
				}
			}
			if err == nil {
				err = resolveAssignment(id, projectAssignment{proj: p, task: w.Task}, opts)
			}
			routingMu.Lock()
			projByID[id], workerOptions[id], resolutionErrors[id] = p, opts, err
			routingMu.Unlock()
			return orchestrate.SubTask{ID: id, Task: w.Task}, true
		}
	}

	pinAssignmentPolicies(assignments)
	var logMu sync.Mutex // serialize concurrent progress lines from the workers
	results := orchestrate.Run(ctx, orchestrate.Config{Fanout: o.fanout}, subtasks, runOne, orchestrate.Hooks{
		Log: func(msg string) {
			logMu.Lock()
			defer logMu.Unlock()
			// Progress is diagnostic -> stderr, so --json stdout stays clean.
			fmt.Fprintf(os.Stderr, "commandem: %s: %s\n", o.kind, msg)
		},
		Next: next,
		ShouldStop: func() bool {
			if agents.StopRequested() {
				return true
			}
			if launch != nil {
				s, err := launch.st.Load(launch.id)
				return err == nil && s.StopRequested != nil
			}
			return false
		},
	})

	// Per-assignment receipts, written serially here (not from the worker
	// goroutines) so the receipt log can't interleave. Lifted (the --allow
	// escape hatch) is the same for every worker this dispatch, so compute it
	// once and stamp each receipt.
	_, lifted, _, _ := agents.EffectiveDenylistWith(o.allowWeb, o.allow)
	liftedStr := strings.Join(lifted, ", ")
	// conductOutcomes intentionally summarizes the original plan only; added
	// outcomes remain available in swarm records and receipts.
	for i := range results {
		r := results[i]
		p := projByID[r.ID]
		results[i].Project, results[i].WorkingDir = p.Name, p.WorkingDir
		modelName := bindings[r.ID].Model
		agentVal, effortVal := bindings[r.ID].Agent, bindings[r.ID].Effort
		var limitFailover []string
		var failoverHistory []agents.FailoverTransition
		var nearLimitRoute *agents.NearLimitRoute
		var limitAction, limitSource, limitRevision, quotaWindow, missionRef string
		routingMu.RLock()
		fleetCheck := fleetWorkerCheck(workerOptions[r.ID])
		routingMu.RUnlock()
		if recorded := runStore.GetRun(r.RunID); recorded != nil {
			modelName = recorded.Model
			agentVal, effortVal = recorded.Agent, recorded.Effort
			limitFailover = recorded.LimitFailover
			failoverHistory = recorded.FailoverHistory
			limitAction, limitSource = recorded.LimitAction, recorded.LimitRuleSource
			limitRevision, quotaWindow = recorded.LimitRuleRevision, recorded.QuotaWindow
			nearLimitRoute = recorded.NearLimitRoute
			missionRef = recorded.MissionRef
		}
		if rerr := agents.AppendReceipt(agents.Receipt{
			Role:            string(roles.Worker),
			Account:         r.Account,
			FallbackAccount: r.FallbackAccount, FailoverFrom: r.FailoverFrom, QuotaResetAt: r.QuotaResetAt,
			LimitFailover: limitFailover, FailoverHistory: failoverHistory, LimitAction: limitAction,
			LimitRuleSource: limitSource, LimitRuleRevision: limitRevision, QuotaWindow: quotaWindow,
			NearLimitRoute: nearLimitRoute,
			MCPTools:       agents.MCPToolsForSession(r.SessionID),
			Project:        p.Name, Task: r.Task, Kind: o.kind, Model: modelName,
			Agent: agentVal, Effort: effortVal,
			Reason: r.Reason, Turns: r.Turns, CostUSD: r.CostUSD, Branch: r.Branch, DiffStat: r.DiffStat,
			RouteEscalationRefusals:  r.RouteEscalationRefusals,
			RouteConfigurationSource: r.RouteConfigurationSource,
			Graded:                   r.Graded, GradeDetail: r.GradeDetail,
			ReadOnlyBase: r.ReadOnlyBase, ReadOnlyDivergence: r.ReadOnlyDivergence,
			Lifted: liftedStr,
			RunID:  r.RunID, SessionID: r.SessionID,
			SwarmID: launch.swarmID(), SwarmWorker: launch.workerFor(r.ID - 1),
			MissionRef: missionRef,
		}.WithCheck(fleetCheck, fleetCheck.OutcomeFor(r.Reason, r.VerifyFails))); rerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: receipt not saved for %s (%v)\n", p.Name, rerr)
		}
		launch.finished(r.ID-1, r, fleetRunPhase(runStore, r), time.Now().UTC())
	}
	if launch != nil {
		fresh, _ := agents.LoadStore()
		launch.close(runPhaseLookup(fresh))
	}
	return results, nil
}

// registerFleetRun commits the queue-visible AgentRun record for ONE
// cross-project fleet worker BEFORE its agent spawns -- the crash-safe
// discipline (phase commits before claude runs), so `commandem queue` shows the
// worker live, `commandem kill --run <id>` can target it, and a crashed conduct/
// orchestrate process leaves a pid the stale-run reconciler fails rather than
// an invisible worker. Phase starts at Executing (the worker IS executing;
// there is no queued/plan stage in a fleet dispatch). The nil-store guard is
// purely defensive: runAcrossProjects FAILS CLOSED on a store-load error, so
// the dispatch path never reaches here without a store.
func registerFleetRun(store *agents.Store, project, task string, o acrossRunOpts) (*agents.AgentRun, error) {
	if store == nil {
		return nil, nil
	}
	now := time.Now().UTC()
	// Record the posture the worker really runs under: claude under
	// bypassPermissions behind the deny-list floor, every other engine under
	// its native unattended mode. Never a blanket "bypassPermissions".
	posture := agents.PostureFor(o.agent, false, "bypassPermissions")
	r := &agents.AgentRun{
		OriginSignal:    o.originSignal,
		Posture:         &posture,
		Role:            string(roles.Worker),
		Agent:           o.agent,
		Account:         o.account,
		AccountSource:   o.accountSource,
		FallbackAccount: o.fallbackAccount,
		RunID:           agents.NewRunID(),
		Project:         project,
		Task:            task,
		Kind:            o.kind,
		SwarmID:         o.swarmID,
		SwarmWorker:     o.swarmWorker,
		Mode:            posture.ModeUsed,
		Model:           o.model,
		Effort:          o.effort,
		Phase:           agents.Executing,
		Unattended:      true,
		PID:             os.Getpid(),
		ProcStarted:     agents.ProcLstart(os.Getpid()),
		EnqueuedAt:      now,
		StartedAt:       now,
		MissionRef:      o.missionRef,
	}
	if o.enforcedLaneCaps {
		r.MaxBudgetUSD = o.explicitBudgetUSD()
		r.MaxTurns = o.maxTurns
	}
	r.MissionID, r.MissionBasis = o.missionID, o.missionBasis
	if o.gate != nil {
		r.GateContract, r.GateContractID, r.GateContractRevision = o.gate, o.gate.ID, o.gate.Revision
	}
	if err := store.PutRun(r); err != nil {
		return nil, err
	}
	return r, nil
}

// finishFleetRun moves a fleet worker's run record to its terminal phase:
// done only on declared completion (sentinel/verified/until), failed on an
// unmet goal, backstop, error or interrupted run. Receipts retain exact reasons. A refused write (ErrTerminalRun) is the documented benign kill race:
// `commandem kill` already marked the run Killed and that verdict stands -- the
// worker's late write loses, never resurrects. Nil store/record is a no-op.
func finishFleetRun(store *agents.Store, r *agents.AgentRun, res orchestrate.SubResult) {
	if store == nil || r == nil {
		return
	}
	// A caps override only matters while its run is live; drop it so the
	// caps/ directory does not accumulate one file per finished run.
	_ = agents.RemoveCapsOverride(r.RunID)
	r.EndedAt = time.Now().UTC()
	r.Reason = res.Reason
	if res.Account != "" {
		r.Account = res.Account
	}
	if res.SessionID != "" {
		r.SessionID = res.SessionID
	}
	if res.FallbackAccount != "" {
		r.FallbackAccount = res.FallbackAccount
	}
	if res.FailoverFrom != "" {
		r.FailoverFrom = res.FailoverFrom
	}
	if res.QuotaResetAt != "" {
		r.QuotaResetAt = res.QuotaResetAt
	}
	if res.Reason == "quota_exhausted" && r.LimitAction == string(limitpolicy.Queue) &&
		(r.Kind != "op" || r.MaxTurns == 0 && r.MaxBudgetUSD == 0) {
		r.Phase = agents.Queued
		r.PID, r.ProcStarted = 0, ""
		r.StartedAt, r.EndedAt = time.Time{}, time.Time{}
		r.WaitingUntil = ""
		r.Err = res.Err
		if err := store.PutRun(r); err != nil && !errors.Is(err, agents.ErrTerminalRun) {
			fmt.Fprintf(os.Stderr, "commandem: warning: run record %s not requeued (%v)\n", r.RunID, err)
		}
		return
	}
	switch res.Reason {
	case "error", "quota_exhausted", "read-only-diverged", "read-only-check-error":
		r.Phase = agents.Failed
		r.Err = res.Err
	case "stopped":
		r.Phase = agents.Failed
		r.Err = "stopped before completion (kill/interrupt)"
	case "sentinel", "verified", "until":
		r.Phase = agents.Done
		r.Err = res.Err
		if res.Err != "" {
			r.Phase = agents.Failed
		}
	default:
		r.Phase = agents.Failed
		r.Err = res.Err
		if r.Err == "" {
			r.Err = "goal not reached (" + res.Reason + ")"
		}
	}
	if err := store.PutRun(r); err != nil && !errors.Is(err, agents.ErrTerminalRun) {
		fmt.Fprintf(os.Stderr, "commandem: warning: run record %s not updated (%v)\n", r.RunID, err)
	}
}

// runHalted reports whether a fleet worker's own run was moved to a terminal
// phase by ANOTHER process -- `commandem kill --run <id>` marks it Killed (the
// surgical per-run brake), the stale-run reconciler can mark it Failed.
// Polled between turns via the worker's ShouldStop hook. It must read the
// ON-DISK store fresh each call (the in-process store won't see another
// process's write); best-effort, an unreadable store never stops work.
func runHalted(runID string) bool { return runHaltedAt(agents.StorePath(), runID) }

// runHaltedAt is the path-injectable core of runHalted (testability).
func runHaltedAt(path, runID string) bool {
	if path == "" || runID == "" {
		return false
	}
	st, err := agents.LoadStoreAt(path)
	if err != nil {
		return false
	}
	r := st.GetRun(runID)
	if r == nil {
		return false
	}
	return r.Phase == agents.Done || r.Phase == agents.Failed || r.Phase == agents.Killed
}

// explicitBudgetUSD is the dollar cap the owner actually asked for, or 0.
func (o acrossRunOpts) explicitBudgetUSD() float64 {
	if o.budgetExplicit {
		return o.maxBudget
	}
	return 0
}

var errOperationLaneTurns = errors.New("operation lane turn cap reached")

// pinAssignmentPolicies takes every target project's policy snapshot before
// any worker starts, so a running worker cannot rewrite a queued sibling's
// manifest before that sibling pins (Mission m-9f0d252a, Fable gap a).
func pinAssignmentPolicies(assignments []projectAssignment) {
	for _, a := range assignments {
		if a.proj.WorkingDir != "" {
			policy.PinProject(a.proj.WorkingDir)
		}
	}
}
