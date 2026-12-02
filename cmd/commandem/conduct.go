package main

// commandem conduct -- stage 2 of the multi-agent conductor. One goal in, a
// coordinated fleet out: DECOMPOSE the goal into tailored per-project
// sub-tasks (internal/conductor, over a routed LLM), DISPATCH each as an
// isolated autopilot run in its own git worktree in its own repo (the SAME
// cross-project machinery `orchestrate --goal` uses -- runAcrossProjects --
// so every guardrail is inherited unchanged: RiskyToolDenylist floor, per-run
// turn/budget caps, `commandem kill`, receipts, branches you review before
// merge), then INTEGRATE the outcomes into a short synthesis.
//
// Honesty note (also in -h): the DEFAULT DRY-RUN already spends a small
// number of LLM tokens -- the plan IS model output. --execute is what
// dispatches the agent fleet.

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/conductor"
	"github.com/CommandemAI/commandem/internal/i18n"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/spf13/cobra"
)

func cmdConduct(cmd *cobra.Command, args []string) int {
	// AUTHORIZATION PIN (release gate H2): freeze the owner's global policy as
	// it stands NOW, so a run cannot rewrite policy.toml mid-flight and lift
	// the hard floor on itself next turn. See policy.PinGlobal.
	policy.PinGlobal()

	missionRaw, _ := cmd.Flags().GetString("mission")
	noMission, _ := cmd.Flags().GetBool("no-mission")
	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	projectsCSV, _ := cmd.Flags().GetString("projects")
	explicitProjects := splitProjectsList(projectsCSV)
	fanout, _ := cmd.Flags().GetInt("fanout")
	execute, _ := cmd.Flags().GetBool("execute")
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	readOnly, _ := cmd.Flags().GetBool("read-only")
	model, _ := cmd.Flags().GetString("model")
	agentName, _ := cmd.Flags().GetString("agent")
	accountName, _ := cmd.Flags().GetString("account")
	onLimit, _ := cmd.Flags().GetString("on-limit")
	waitQuota, _ := cmd.Flags().GetDuration("wait-quota")
	waitQuotaSet := cmd.Flags().Changed("wait-quota")
	effort, _ := cmd.Flags().GetString("effort")
	verifyGuard, _ := cmd.Flags().GetBool("verify-guard")
	allowStr, _ := cmd.Flags().GetString("allow")
	allowList := parseAllow(allowStr)
	yes, _ := cmd.Flags().GetBool("yes")
	force, _ := cmd.Flags().GetBool("force")
	jsonOut, _ := cmd.Flags().GetBool("json")
	swarmName, _ := cmd.Flags().GetString("name")
	swarmIDFlag, _ := cmd.Flags().GetString("swarm-id")
	assigns, _ := cmd.Flags().GetStringArray("assign")

	goal := strings.TrimSpace(strings.Join(args, " "))
	if goal == "" {
		fmt.Fprintln(os.Stderr, "commandem: conduct needs a goal: commandem conduct \"<goal>\" [--all|--group <g>|--tag <t>]")
		return 2
	}
	// JSON confirm rule: --execute --json REQUIRES --yes. Stricter than
	// exec's skip-the-prompt: conduct launches unattended agents, so the
	// confirmation may not be silently waived just because stdout is a
	// machine consumer. Checked before anything prints so stdout stays
	// completely empty on the usage error.
	if execute && jsonOut && !yes {
		fmt.Fprintln(os.Stderr, "commandem: conduct --execute --json needs --yes (JSON mode has no interactive confirm).")
		return 2
	}
	// Fail before the decomposition call spends tokens. Relative paths and
	// shell expressions are worktree-dependent and remain deferred; a
	// standalone absolute verifier is safe to validate here.
	if execute {
		if err := preflightVerifyCommand(verifyCmd); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
	}
	// Preserve ordinary no-Mission detach behavior. Explicit Mission flags
	// instead validate selected scope before the detached child can start.
	if execute && strings.TrimSpace(missionRaw) == "" {
		if handled, code := maybeDetach(cmd, "conduct"); handled {
			return code
		}
	}
	if fanout <= 0 {
		fanout = 3
	}
	if fanout > maxFanoutCeiling() {
		fmt.Fprintf(os.Stderr, "commandem: capping fan-out at %d (the bounded-orchestration ceiling).\n", maxFanoutCeiling())
		fanout = maxFanoutCeiling()
	}

	// Target set. An explicit selector narrows it; with none, every registered
	// project is a candidate (the decomposer assigns only the projects the
	// goal actually touches, so the default is a candidate pool, not a
	// broadcast). Resolved BEFORE the provider so a no-project invocation
	// never reaches (or spends) the model.
	selAll := all || (group == "" && tag == "" && len(explicitProjects) == 0)
	projects, err := selectExecProjectsList(selAll, tag, group, "", "", explicitProjects)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	missionRef, err := resolveDispatchMissionRefFlag(missionRaw, projects)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	missionID, missionBasis, berr := multiMissionBasis(missionRef, noMission, "conduct", execute)
	if berr != nil {
		fmt.Fprintln(os.Stderr, "commandem:", berr)
		return 2
	}
	// Background the whole conductor run (decompose + dispatch) if asked, so it
	// outlives this terminal / the menubar app. Only meaningful when executing;
	// the re-exec'd child does the LLM decompose + fleet dispatch under a log.
	if execute && strings.TrimSpace(missionRaw) != "" {
		if handled, code := maybeDetach(cmd, "conduct"); handled {
			return code
		}
	}
	// Per-project health gate: drop unhealthy candidates with a note (unless
	// --force) so one failing project can't block the fleet. Notes are
	// diagnostic -> stderr (in --json mode stdout carries only the payload).
	var targets []registry.ProjectConfig
	for _, p := range projects {
		if herr := checkHealthy(p.Name, force); herr != nil {
			fmt.Fprintf(os.Stderr, "commandem: skipping %s (%v)\n", p.Name, herr)
			continue
		}
		targets = append(targets, p)
	}
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no eligible projects (none registered/matching, or all filtered by health; --force to include).")
		return 1
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })
	byName := make(map[string]registry.ProjectConfig, len(targets))
	for _, p := range targets {
		byName[p.Name] = p
	}

	// The plan: either given verbatim via --assign (the app / scripts execute
	// a previously PREVIEWED plan byte-for-byte -- zero decompose LLM calls),
	// or DECOMPOSED via the routed model (default policy, the same router
	// behind `--model auto`). Decompose is the small LLM spend the dry-run
	// honesty note in -h is about: the plan is model output. The assignment
	// cap is the target count (one task per project at most); --fanout caps
	// CONCURRENCY below.
	superCfg := registry.ProjectConfig{}
	if len(targets) == 1 {
		superCfg = targets[0]
	}
	planRole := resolveTaskRole(superCfg, "plan")
	if explicit := explicitCommandRole(cmd); explicit != "" {
		planRole = roles.Role(explicit)
	}
	super := resolveRunRole(superCfg, planRole, agentName, model)
	single, skipDecompose := conductSimplePlan(goal, targets)
	tier := llm.EstimateComplexity(goal).Tier
	if len(assigns) == 0 && (tier == "trivial" || tier == "simple") && !skipDecompose {
		fmt.Fprintln(os.Stderr, "commandem: simple goal skips decomposition; select one target with --projects or name the project in the goal")
		return 2
	}
	workerRole := ""
	if skipDecompose {
		workerRole = "worker"
	}
	var plans []conductor.SubPlan
	var provider llm.Provider // resolved lazily on the --assign path (Integrate only)
	if len(assigns) > 0 {
		plans, err = parseAssignments(assigns, byName)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
	} else if skipDecompose {
		plans = []conductor.SubPlan{single}
		fmt.Fprintln(os.Stderr, "commandem: trivial/simple goal skips decomposition; dispatching one worker task.")
	} else {
		discloseRole(super)
		provider, err = routeRoleProvider(super)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: no LLM provider available: %v\n", err)
			return 1
		}
		briefs := make([]conductor.ProjectBrief, len(targets))
		for i, p := range targets {
			briefs[i] = conductorBrief(p)
		}
		plans, err = conductor.Decompose(goal, briefs, provider, len(targets))
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: decompose failed: %v\n", err)
			return 1
		}
	}

	// Plan view (human; this IS the dry-run output, and what --execute asks
	// you to confirm). Suppressed in --json mode so stdout carries only the
	// JSON payload.
	if !jsonOut {
		fmt.Println(i18n.T("conduct.plan_header", len(plans), len(targets), fanout))
		fmt.Printf("  goal: %s\n", goal)
		if missionRef != "" {
			fmt.Printf("  Mission: %s\n", missionRef)
		}
		for i, sp := range plans {
			fmt.Printf("  %d. %-24s %s\n", i+1, sp.Project, sp.Task)
		}
		caps := fmt.Sprintf("each: max %d turns", maxTurns)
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
	}

	if !execute {
		if jsonOut {
			return emitJSON(map[string]any{"plan": conductRolePlanWithOverride(plans, byName, agentName, model, workerRole), "decompose": super, "dry_run": true, "read_only": readOnly, "mission_ref": missionRef})
		}
		if len(assigns) > 0 || skipDecompose {
			fmt.Println("\ncommandem: dry run (plan given via --assign; no LLM spent). Re-run with --execute to dispatch the fleet (worktree-isolated; each engine runs under its own limits, named in the confirmation).")
		} else {
			fmt.Println("\ncommandem: dry run (the plan above already spent a small LLM call). Re-run with --execute to dispatch the fleet (worktree-isolated; each engine runs under its own limits, named in the confirmation).")
		}
		return 0
	}

	if agents.StopRequested() {
		fmt.Fprintln(os.Stderr, "commandem: a stop sentinel is set (`commandem kill`); clear it with `commandem kill --clear` first.")
		return 1
	}

	// --allow: per-run, LOGGED denylist escape hatch (applies to every dispatched
	// worker). Classify + log before dispatch; an unknown tool fails loudly
	// (exit 2). conduct has no --allow-web, so the web subset is never lifted here.
	allowLifted, allowOK := auditAllow(false, allowList)
	if !allowOK {
		return 2
	}

	if !yes {
		var rosterEngines []string
		for _, row := range conductRolePlanWithOverride(plans, byName, agentName, model, workerRole) {
			rosterEngines = append(rosterEngines, executionRole(row.roleRow).Agent)
		}
		printFanoutConfirm(rosterEngines, [3]string{
			"\n" + i18n.T("conduct.confirm_1", len(plans), fanout),
			i18n.T("conduct.confirm_2"),
			i18n.T("conduct.confirm_3"),
		}, len(plans), fanout, ", one per assignment")
		if len(allowLifted) > 0 {
			fmt.Printf("  --allow: %s LIFTED for every worker (escape hatch; hard floor stays denied).\n", strings.Join(allowLifted, ", "))
		}
		fmt.Print(i18n.T("confirm.proceed"))
		if !confirmYes() {
			fmt.Println("commandem: aborted.")
			return 0
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// DISPATCH through the shared cross-project core (one isolated worktree
	// autopilot run per assignment; receipts + kill-switch + denylist floor +
	// queue-visible run records inherited). Decompose/parseAssignments both
	// validated every plan project against the target set, so the byName
	// lookup always hits.
	assignments := make([]projectAssignment, len(plans))
	for i, sp := range plans {
		assignments[i] = projectAssignment{proj: byName[sp.Project], task: sp.Task}
	}
	if !jsonOut {
		fmt.Printf("\n%s\n", i18n.T("conduct.dispatching", len(assignments), fanout))
	}
	spec := newSwarmSpec(swarm.OriginConduct, swarmName, swarmIDFlag, goal)
	results, rerr := runAcrossProjects(ctx, assignments, acrossRunOpts{
		swarm:  spec,
		fanout: fanout, maxTurns: maxTurns, maxBudget: maxBudget, budgetExplicit: cmd.Flags().Changed("max-budget-usd"),
		agent: agentName, account: accountName, model: model, effort: effort, verifyCmd: verifyCmd, verifyGuard: verifyGuard,
		allow: allowList, kind: "conduct", branchTag: "conduct", role: workerRole, readOnly: readOnly, missionRef: missionRef, missionID: missionID, missionBasis: missionBasis,
		onLimit: onLimit, waitQuota: waitQuota, waitQuotaSet: waitQuotaSet,
	})
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", rerr)
		return 1
	}
	outcomes := conductOutcomes(plans, results)

	// INTEGRATE: synthesize the fleet's outcomes into a short review. A
	// synthesis failure is non-fatal -- the outcomes are already durable
	// (receipts + branches), so report them with an empty review. On the
	// --assign path the provider was never routed (zero decompose calls);
	// resolve it here, and a missing provider just skips the synthesis.
	if !skipDecompose {
		integration := resolveTaskRunRole(superCfg, "plan", goal, agentName, model, explicitCommandRole(cmd))
		if integration != super {
			provider = nil
			super = integration
		}
	}
	var review string
	if provider == nil && !skipDecompose {
		if p, rerr := routeRoleProvider(super); rerr == nil {
			provider = p
		} else {
			fmt.Fprintf(os.Stderr, "commandem: integrate skipped: no LLM provider available (%v)\n", rerr)
		}
	}
	if provider != nil {
		discloseRole(super)
		var ierr error
		review, ierr = conductor.Integrate(goal, outcomes, provider)
		if ierr != nil {
			fmt.Fprintf(os.Stderr, "commandem: integrate failed: %v\n", ierr)
		}
	}

	postSynthesisToBoard(goal, len(outcomes), review)
	spec.setSynthesis(review)

	if jsonOut {
		env := map[string]any{
			"goal": goal, "plan": plans, "outcomes": outcomes, "review": review,
		}
		if id := spec.swarmIDOf(); id != "" {
			env["swarm_id"] = id
		}
		return emitJSON(env)
	}

	var totalCost float64
	for _, r := range results {
		totalCost += r.CostUSD
	}
	fmt.Printf("\ncommandem: conduct complete -- %d project(s), ~$%.2f total.\n", len(results), totalCost)
	for i, o := range outcomes {
		fmt.Printf("  %-24s %s\n", o.Project, orchestrateStatus(results[i]))
		if o.Branch != "" {
			dir := byName[o.Project].WorkingDir
			if i >= len(plans) {
				dir = results[i].WorkingDir
			}
			fmt.Printf("       branch %s (%s) in %s\n", o.Branch, o.DiffStat, dir)
		}
		if results[i].Note != "" {
			fmt.Printf("       note: %s\n", results[i].Note)
		}
	}
	if review != "" {
		fmt.Printf("\ncommandem: synthesis:\n%s\n", review)
	}
	fmt.Println("\ncommandem: review each project's branch, then merge the ones you want (git -C <dir> merge <branch>).")
	return 0
}

// postSynthesisToBoard lands the Integrate synthesis where the OWNER will
// see it (phase 305's integration-summary leg). The app dispatches conduct
// with --detach, so the stdout copy goes to a log nobody reads; the message
// BOARD is the designed notes-to-the-owner substrate and the home Messages
// section already renders it -- route, never rebuild. Best-effort: a board
// write failure must not fail a fleet that already produced durable
// receipts.
func postSynthesisToBoard(goal string, projects int, review string) {
	if review == "" {
		return
	}
	st, err := board.Open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: synthesis board post skipped: %v\n", err)
		return
	}
	body := fmt.Sprintf("Conduct finished: %q (%d project(s)).\n\n%s", goal, projects, review)
	if _, err := st.Post(board.Message{From: "conductor", To: "all",
		Kind: board.KindStatus, Body: body}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: synthesis board post failed: %v\n", err)
	}
}

// parseAssignments turns repeatable --assign "<project>=<task>" values into
// an explicit SubPlan list -- the "execute a previously PREVIEWED plan
// verbatim" path the app and scripts use, which skips Decompose entirely.
// The task is everything after the FIRST '=' (tasks may contain '=').
// Every project must be in the resolved + health-gated target set
// (validTargets, keyed by exact registry name); an unknown/skipped project,
// a malformed entry, an empty task, or a duplicate project is a usage error.
func parseAssignments(values []string, validTargets map[string]registry.ProjectConfig) ([]conductor.SubPlan, error) {
	plans := make([]conductor.SubPlan, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		name, task, ok := strings.Cut(v, "=")
		name = strings.TrimSpace(name)
		task = strings.TrimSpace(task)
		if !ok || name == "" {
			return nil, fmt.Errorf("--assign %q must be \"<project>=<task>\"", v)
		}
		if _, exists := validTargets[name]; !exists {
			return nil, fmt.Errorf("--assign project %q is not an eligible target (not registered/matching the scope, or skipped by the health gate; --force to include unhealthy projects)", name)
		}
		if task == "" {
			return nil, fmt.Errorf("--assign project %q has an empty task", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("--assign project %q appears more than once", name)
		}
		seen[name] = true
		plans = append(plans, conductor.SubPlan{Project: name, Task: task})
	}
	return plans, nil
}

// conductorBrief renders one registered project as a cheap decomposition
// brief: name + check mode + tags, straight from the registry (no file reads,
// no model call).
func conductorBrief(p registry.ProjectConfig) conductor.ProjectBrief {
	var parts []string
	if p.IsPeriodic() {
		parts = append(parts, "periodic checks")
	}
	if p.IsLongRunning() {
		parts = append(parts, "long-running")
	}
	if len(p.Tags) > 0 {
		parts = append(parts, "tags: "+strings.Join(p.Tags, ", "))
	}
	return conductor.ProjectBrief{Name: p.Name, Context: strings.Join(parts, "; ")}
}

// conductOutcomes pairs each SubPlan with its fan-out result (results are in
// plan order: runAcrossProjects guarantees results[i] belongs to
// assignments[i]) and folds it into the conductor's Outcome shape for
// Integrate + the --json contract. A missing result (defensive; the fan-out
// always returns one per task, skipped ones included) degrades to a skipped
// outcome. A non-fatal worker note (e.g. a kept worktree after a commit
// failure) is appended to the reason so the synthesis and JSON consumers see
// it -- Outcome carries no separate note field.
// Added workers follow the original plan in results and carry their own
// project/task. Include them so rows, JSON and synthesis cover the same work
// as the completion count and total cost.
func conductOutcomes(plans []conductor.SubPlan, results []orchestrate.SubResult) []conductor.Outcome {
	count := max(len(plans), len(results))
	outcomes := make([]conductor.Outcome, 0, count)
	for i := 0; i < count; i++ {
		var sp conductor.SubPlan
		if i < len(plans) {
			sp = plans[i]
		} else {
			sp = conductor.SubPlan{Project: results[i].Project, Task: results[i].Task}
		}
		o := conductor.Outcome{Project: sp.Project, Task: sp.Task, Reason: "skipped"}
		if i < len(results) {
			r := results[i]
			o.Reason = r.Reason
			if r.Note != "" {
				o.Reason += "; " + r.Note
			}
			o.Branch = r.Branch
			o.DiffStat = r.DiffStat
			o.Err = r.Err
		}
		outcomes = append(outcomes, o)
	}
	return outcomes
}

type conductRoleSubPlan struct {
	conductor.SubPlan
	roleRow
}

// Preserve the plan's existing project/task keys while exposing each dispatch.
func conductRolePlan(plans []conductor.SubPlan, projects map[string]registry.ProjectConfig, agent, model string) []conductRoleSubPlan {
	return conductRolePlanWithOverride(plans, projects, agent, model, "")
}
func conductRolePlanWithOverride(plans []conductor.SubPlan, projects map[string]registry.ProjectConfig, agent, model, role string) []conductRoleSubPlan {
	rows := make([]conductRoleSubPlan, 0, len(plans))
	for _, p := range plans {
		rows = append(rows, conductRoleSubPlan{p, resolveTaskRunRole(projects[p.Project], "implement", p.Task, agent, model, role)})
	}
	return rows
}

func conductSimplePlan(goal string, targets []registry.ProjectConfig) (conductor.SubPlan, bool) {
	tier := llm.EstimateComplexity(goal).Tier
	if tier != "trivial" && tier != "simple" {
		return conductor.SubPlan{}, false
	}
	if len(targets) == 1 {
		return conductor.SubPlan{Project: targets[0].Name, Task: goal}, true
	}
	var match *registry.ProjectConfig
	for i := range targets {
		if strings.Contains(strings.ToLower(goal), strings.ToLower(targets[i].Name)) {
			if match != nil {
				return conductor.SubPlan{}, false
			}
			match = &targets[i]
		}
	}
	if match != nil {
		return conductor.SubPlan{Project: match.Name, Task: goal}, true
	}
	return conductor.SubPlan{}, false
}
