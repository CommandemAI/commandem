package main

// `commandem deployment` -- Managed Deployments (hosted cron) for a linked
// Managed Agent (D5, design-agent-builder.md section 5.2, task t-cfd386c6,
// owner-decided 2026-10-15). internal/managedagents owns the transport
// (deployments.go) and the daily-cap guardrail bookkeeping
// (deploymentguard.go); this file is the thin CLI surface over it, matching
// the project's "verb file stays thin, logic lives in internal/" direction
// (CLAUDE.md "Project layout").
//
//	commandem deployment [ls]                     list deployments on the one registered Managed surface
//	commandem deployment show <id>                one deployment + today's daily-cap status
//	commandem deployment create --name N --message M --cron EXPR --timezone TZ \
//	    --budget-usd N --daily-budget-usd N [--agent ID] [--environment ID] [--execute] [--yes]
//	commandem deployment pause <id> [--yes]        suppress future firings (reversible)
//	commandem deployment resume <id> [--yes]       resume from the next scheduled occurrence
//	commandem deployment rm <id> [--yes]           ARCHIVE (terminal -- there is no delete; see below)
//
// GUARDRAILS (D5, honored precisely rather than weakened):
//   - `create` REFUSES (client-side, no network call) unless BOTH
//     --budget-usd (the per-run cap, which the real API supports natively)
//     AND --daily-budget-usd (which the real API has NO equivalent for at
//     all -- commandem tracks it itself; see deploymentguard.go) are set.
//   - `create --execute`, `pause`, `resume`, and `rm` are refused outright
//     inside an unattended agent run (COMMANDEM_AGENT_RUN=1) or a
//     plugin-invoked commandem (COMMANDEM_PLUGIN=1) -- deploymentSelfGate
//     below, mirroring agentDefSelfGateRefused's exact pattern. A bare
//     `create` preview (no --execute) is NOT gated: it makes no network
//     call and mints nothing.
//   - `create` is dry-run by default (CLAUDE.md's audit-shaped-verb
//     convention): it prints the exact request it WOULD send and stops.
//     `--execute` is required to actually call the API, and that call
//     confirms once (a y/N prompt showing the schedule + both caps) unless
//     `--yes`.
//   - `rm` (ArchiveDeployment) is IRREVERSIBLE -- there is no unarchive, and
//     the real Deployments API has no DELETE endpoint at all (see
//     deployments.go's package doc comment: this package never invented
//     one). Per CLAUDE.md's "a new destructive verb prompts... literal-'yes'
//     for irreversible" convention, `rm` requires typing the literal word
//     "yes" unless `--yes` is passed.
//   - `pause`/`resume` are reversible schedule-state changes; they confirm
//     with an ordinary y/N unless `--yes`.
//   - Every schedule is off by default: `create` never arms anything
//     without an explicit `--execute`, and nothing in this file or in
//     internal/managedagents ever calls UnpauseDeployment on its own --
//     only this file's own `resume` subcommand does, and only when a human
//     (or a script they explicitly run with --yes) typed it.
//   - ENFORCEMENT MUST BE LIVE (coordinator review, 2026-10-21): a daily
//     cap this package records but nothing ever checks is not a cap --
//     EnforceDailyCap (internal/managedagents/deploymentguard.go) only
//     has an effect when something calls it periodically, which is now
//     `commandem daemon` (deploymentenforce.go, an always-on subsystem,
//     never gated behind a flag). `create --execute` and `resume`
//     therefore REFUSE outright unless that daemon is installed and
//     running (deploymentEnforcementLive, checked the same way
//     automations.go checks "service-armed" -- except this is a hard
//     refusal, not a cosmetic label, so it requires a live PID, not
//     merely a loaded-but-not-running job). The refusal names the exact
//     fix: `commandem daemon --install`. `pause`/`show`/`ls` are
//     unaffected -- pausing, and reading state, never depend on
//     enforcement being live.
//
// SCOPE, DISCLOSED RATHER THAN SILENTLY NARROWED: this unit does not fold
// deployment-fired sessions into `commandem queue`/`status`/`activity`
// (the "namespaced into the existing surfaces" half of D5's guardrail
// text). That fold-in is a real, larger unit in its own right -- it would
// touch the shared, already-relied-on queue/attention/activity merge call
// sites (cmd/commandem/{fleet,agentq,activity}.go) this single task cannot
// safely validate without running the full test suite the lane rules
// restrict to the coordinator's push. What IS already true today, with
// zero new code, verified by inspection of managed_fleet.go's
// killManagedSession: `commandem kill --run <surface>:<session_id>` already
// reaches a deployment-fired session, because that path is a thin
// interrupt+archive pass-through keyed by whatever session id it is given
// -- it has no dependency on how the session came to exist. `deployment
// show <id>` lists the deployment's own recent runs (including a failed
// run's error and a successful run's session id) as the attention-
// equivalent visibility for THIS verb, pending that larger fold-in unit.

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/managedagents"
)

// deploymentSelfGate mirrors agentDefSelfGateRefused's pattern (cmd/
// commandem/agentsdef.go) exactly, for the Managed Deployments write
// operations named in D5's guardrail text: "creating or changing a
// schedule is refused inside an unattended run or a plugin". Best-effort,
// in the same honesty class as every self-gate in this project (the env is
// strippable); it raises the floor, it does not wall off a determined
// agent.
func deploymentSelfGate(action string) bool {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintf(os.Stderr, "commandem: `deployment %s` is refused inside an unattended agent run or a plugin-invoked commandem -- minting or changing a standing, Anthropic-scheduled spend commitment is not something a run may do to itself (D5). Run it yourself.\n", action)
		return true
	}
	return false
}

// deploymentDaemonStatus is a seam over launchd.Status (the daemon's own
// job -- it carries the always-on enforcement subsystem, deploymentenforce.go)
// so tests can simulate "daemon absent"/"daemon running" deterministically
// instead of depending on whatever is actually installed on the machine
// running the test. Production leaves this as launchd.Status; a test
// reassigns it and restores the original via t.Cleanup.
var deploymentDaemonStatus = launchd.Status

// deploymentEnforcementLive reports whether `commandem daemon` is both
// installed AND currently running -- the precondition for the daily-cap
// guardrail to mean anything (see this file's package doc comment, the
// "ENFORCEMENT MUST BE LIVE" bullet). Deliberately stricter than
// automations.go's "loaded" check: that one renders a cosmetic label,
// this one is a hard refusal gate, so a job that's loaded but between
// KeepAlive respawns (pid 0) does not count as live.
func deploymentEnforcementLive() bool {
	loaded, pid, err := deploymentDaemonStatus()
	return err == nil && loaded && pid > 0
}

// deploymentRequireLiveEnforcement is the shared refusal for `create
// --execute` and `resume`: both arm or re-arm a standing, Anthropic-
// scheduled spend commitment, so both require daily-cap enforcement to
// actually be running, not merely configured. action names the
// subcommand for the message (matching deploymentSelfGate's style).
func deploymentRequireLiveEnforcement(action string) bool {
	if deploymentEnforcementLive() {
		return false
	}
	fmt.Fprintf(os.Stderr, "commandem: `deployment %s` is refused -- the daily budget cap is tracked but NOTHING enforces it unless `commandem daemon` is installed and running (D5: a cap nothing enforces is not a cap). Fix: `commandem daemon --install`, then retry.\n", action)
	return true
}

func cmdDeployment(cmd *cobra.Command, args []string) int {
	if len(args) == 0 || args[0] == "ls" || args[0] == "list" {
		return deploymentLs(cmd)
	}
	switch args[0] {
	case "show":
		return deploymentShow(cmd, args[1:])
	case "create":
		return deploymentCreate(cmd, args[1:])
	case "pause":
		return deploymentPauseResume(cmd, args[1:], true)
	case "resume", "unpause":
		return deploymentPauseResume(cmd, args[1:], false)
	case "rm", "remove", "delete":
		return deploymentRm(cmd, args[1:])
	default:
		fmt.Fprintf(os.Stderr, "commandem: unknown deployment subcommand %q\n", args[0])
		deploymentUsage(os.Stderr)
		return 2
	}
}

func deploymentUsage(w *os.File) {
	fmt.Fprint(w, `usage: commandem deployment <subcommand>

  commandem deployment [ls]                 list deployments on the registered Managed surface
  commandem deployment show <id>            one deployment + today's daily-cap status
  commandem deployment create ...           preview (default) or --execute a new scheduled deployment
  commandem deployment pause <id>           suppress future firings (reversible)
  commandem deployment resume <id>          resume from the next scheduled occurrence
  commandem deployment rm <id>              ARCHIVE (terminal -- there is no delete)

Requires exactly one registered "commandem fleet add --kind managed-agents"
surface; see that verb's help for registration.
`)
}

// deploymentClient resolves the one registered Managed surface (the same
// resolver `agents --deploy --execute` uses) and returns its client plus
// the surface's own default agent/environment, for the create flow's
// --agent/--environment fallback.
func deploymentClient() (*managedagents.Client, *resolvedManagedSurfaceDefaults, int) {
	n, code := resolveSingleManagedSurface()
	if code != 0 {
		return nil, nil, code
	}
	return managedClientFor(*n), &resolvedManagedSurfaceDefaults{AgentID: n.AgentID, EnvironmentID: n.EnvironmentID}, 0
}

type resolvedManagedSurfaceDefaults struct {
	AgentID       string
	EnvironmentID string
}

func deploymentLs(cmd *cobra.Command) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	status, _ := cmd.Flags().GetString("status")
	includeArchived, _ := cmd.Flags().GetBool("include-archived")
	c, _, code := deploymentClient()
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	deployments, err := c.ListDeployments(ctx, managedagents.ListDeploymentsOptions{Status: status, IncludeArchived: includeArchived})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: list deployments: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"deployments": deployments})
	}
	if len(deployments) == 0 {
		fmt.Println("commandem: no scheduled deployments.")
		return 0
	}
	for _, d := range deployments {
		capLabel := "no daily cap tracked"
		if cents, ok := managedagents.DailyBudgetCentsOf(d); ok {
			capLabel = fmt.Sprintf("daily cap $%.2f", float64(cents)/100)
		}
		archived := ""
		if d.IsArchived() {
			archived = " [archived]"
		}
		fmt.Printf("%s  %-10s  %-24s  %s%s\n", d.ID, d.Status, d.Name, capLabel, archived)
	}
	return 0
}

func deploymentShow(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: deployment show needs <id>.")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	c, _, code := deploymentClient()
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d, err := c.GetDeployment(ctx, args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: get deployment: %v\n", err)
		return 1
	}
	runs, runsErr := c.ListDeploymentRuns(ctx, managedagents.ListDeploymentRunsOptions{DeploymentID: d.ID, Limit: 20})
	var dailySpent, dailyCap int64
	var dailyTripped bool
	var dailyErr error
	if cents, ok := managedagents.DailyBudgetCentsOf(*d); ok {
		dailyCap = cents
		dailySpent, dailyCap, dailyTripped, dailyErr = c.DailyCapStatus(ctx, *d, time.Now())
	} else {
		dailyErr = managedagents.ErrDeploymentDailyBudgetRequired
	}
	if jsonOut {
		out := map[string]any{"deployment": d}
		if runsErr == nil {
			out["runs"] = runs
		}
		if dailyErr == nil {
			out["daily_cap"] = map[string]any{"spent_cents": dailySpent, "cap_cents": dailyCap, "tripped": dailyTripped}
		} else {
			out["daily_cap_unknown"] = dailyErr.Error()
		}
		return emitJSON(out)
	}
	fmt.Printf("%s  %s  status=%s\n", d.ID, d.Name, d.Status)
	if d.Schedule != nil {
		fmt.Printf("  schedule: %s %s (next: %v)\n", d.Schedule.Expression, d.Schedule.Timezone, d.Schedule.UpcomingRunsAt)
	}
	if d.PausedReason != nil {
		fmt.Printf("  paused_reason: %s\n", d.PausedReason.Type)
	}
	if dailyErr != nil {
		fmt.Printf("  daily cap: unknown (%v)\n", dailyErr)
	} else {
		fmt.Printf("  daily cap: $%.2f spent of $%.2f (tripped=%v)\n", float64(dailySpent)/100, float64(dailyCap)/100, dailyTripped)
	}
	if runsErr != nil {
		fmt.Printf("  recent runs: unavailable (%v)\n", runsErr)
	} else {
		fmt.Printf("  recent runs (%d):\n", len(runs))
		for _, r := range runs {
			if r.Error != nil {
				fmt.Printf("    %s  %s  FAILED %s: %s\n", r.ID, r.CreatedAt.Format(time.RFC3339), r.Error.Type, r.Error.Message)
			} else {
				fmt.Printf("    %s  %s  session=%s\n", r.ID, r.CreatedAt.Format(time.RFC3339), r.SessionID)
			}
		}
	}
	return 0
}

func deploymentCreate(cmd *cobra.Command, _ []string) int {
	name, _ := cmd.Flags().GetString("name")
	message, _ := cmd.Flags().GetString("message")
	cron, _ := cmd.Flags().GetString("cron")
	timezone, _ := cmd.Flags().GetString("timezone")
	description, _ := cmd.Flags().GetString("description")
	agentID, _ := cmd.Flags().GetString("agent")
	environmentID, _ := cmd.Flags().GetString("environment")
	budgetUSD, _ := cmd.Flags().GetFloat64("budget-usd")
	dailyBudgetUSD, _ := cmd.Flags().GetFloat64("daily-budget-usd")
	execute, _ := cmd.Flags().GetBool("execute")
	yes, _ := cmd.Flags().GetBool("yes")
	jsonOut, _ := cmd.Flags().GetBool("json")

	if strings.TrimSpace(name) == "" {
		fmt.Fprintln(os.Stderr, "commandem: deployment create needs --name.")
		return 2
	}
	if strings.TrimSpace(message) == "" {
		fmt.Fprintln(os.Stderr, "commandem: deployment create needs --message (the user.message each fired session starts with).")
		return 2
	}
	if strings.TrimSpace(cron) == "" || strings.TrimSpace(timezone) == "" {
		fmt.Fprintln(os.Stderr, "commandem: deployment create needs both --cron and --timezone (D5 is specifically about hosted cron).")
		return 2
	}
	if budgetUSD <= 0 {
		fmt.Fprintln(os.Stderr, "commandem: deployment create needs --budget-usd > 0 (the per-run cap; D5 refuses an uncapped schedule).")
		return 2
	}
	if dailyBudgetUSD <= 0 {
		fmt.Fprintln(os.Stderr, "commandem: deployment create needs --daily-budget-usd > 0 (D5 refuses a schedule with no daily cap; the real API tracks no such cap itself, so commandem enforces it -- see `deployment show`).")
		return 2
	}

	// Self-gate BEFORE resolving any fleet surface or touching the
	// network: an unattended run or plugin must be refused regardless of
	// whether a Managed surface happens to be registered, matching
	// agentDefSelfGateRefused's own ordering ("gate first, resolve
	// later"). A bare preview (no --execute) is never gated.
	if execute && deploymentSelfGate("create --execute") {
		return 1
	}
	// Enforcement-liveness check, same ordering reason as the self-gate
	// above: cheap (one launchctl/systemctl status read), so it runs
	// before any fleet resolution rather than after building a request
	// that would only be refused at the end.
	if execute && deploymentRequireLiveEnforcement("create --execute") {
		return 1
	}

	c, defaults, code := deploymentClient()
	if code != 0 {
		return code
	}
	if agentID == "" {
		agentID = defaults.AgentID
	}
	if environmentID == "" {
		environmentID = defaults.EnvironmentID
	}
	if agentID == "" {
		fmt.Fprintln(os.Stderr, "commandem: no --agent given and the registered surface has no linked default agent; pass --agent, or link one via `fleet add --agent-id` or `agents --export --deploy --execute`.")
		return 2
	}
	if environmentID == "" {
		fmt.Fprintln(os.Stderr, "commandem: no --environment given and the registered surface has no default environment_id; pass --environment or re-register the surface with one.")
		return 2
	}

	budget := managedagents.NewUSDBudget(int64(budgetUSD*100 + 0.5))
	params := managedagents.CreateDeploymentParams{
		Name:          name,
		Agent:         agentID,
		EnvironmentID: environmentID,
		InitialEvents: []map[string]any{{
			"type":    "user.message",
			"content": []map[string]any{{"type": "text", "text": message}},
		}},
		Schedule:         &managedagents.ScheduleParams{Expression: cron, Timezone: timezone},
		Budget:           &budget,
		DailyBudgetCents: int64(dailyBudgetUSD*100 + 0.5),
		Description:      description,
	}

	overshootMinutes := defaultDeploymentEnforceInterval.Minutes()
	overshootUSD := overshootMinutes * budgetUSD

	if !execute {
		preview := map[string]any{
			"dry_run": true,
			"name":    name, "agent": agentID, "environment_id": environmentID,
			"message": message, "cron": cron, "timezone": timezone,
			"per_run_budget_usd": budgetUSD, "daily_budget_usd": dailyBudgetUSD,
			"worst_case_overshoot_usd":      overshootUSD,
			"enforcement_poll_interval_min": overshootMinutes,
		}
		if jsonOut {
			return emitJSON(preview)
		}
		fmt.Printf("commandem: DRY RUN -- would create deployment %q on agent %s, environment %s.\n", name, agentID, environmentID)
		fmt.Printf("  schedule: %s %s\n", cron, timezone)
		fmt.Printf("  per-run budget: $%.2f, daily cap: $%.2f\n", budgetUSD, dailyBudgetUSD)
		fmt.Printf("  starts each run with: %q\n", message)
		fmt.Printf("  daily-cap enforcement polls every %.0fm (commandem daemon); worst-case overshoot before a trip is caught: ~$%.2f (%.0f possible fires x the per-run cap -- Anthropic's cron minimum granularity is one minute).\n", overshootMinutes, overshootUSD, overshootMinutes)
		fmt.Println("commandem: pass --execute to actually create it.")
		return 0
	}

	if !yes {
		fmt.Printf("commandem: this will ARM a standing Anthropic-hosted schedule %q (%s %s), capped at $%.2f per run and $%.2f/day.\n", name, cron, timezone, budgetUSD, dailyBudgetUSD)
		fmt.Printf("  daily-cap enforcement is polled, not instant: worst-case overshoot before `commandem daemon` catches and pauses a trip is ~$%.2f (%.0f minutes x the per-run cap).\n", overshootUSD, overshootMinutes)
		fmt.Print("Proceed? [y/N] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
			fmt.Println("commandem: aborted.")
			return 0
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d, err := c.CreateDeployment(ctx, params)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create deployment: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"deployment": d})
	}
	fmt.Printf("commandem: created deployment %s (%s), status=%s.\n", d.ID, d.Name, d.Status)
	return 0
}

// deploymentPauseResume implements both `pause` and `resume`: pause=true
// calls PauseDeployment, pause=false calls UnpauseDeployment. Both are
// self-gated unconditionally (no --execute carve-out -- there is nothing
// to preview) and confirm with an ordinary y/N unless --yes, since both
// are reversible (pause<->resume) schedule-STATE changes, not the
// irreversible archive `rm` is.
func deploymentPauseResume(cmd *cobra.Command, args []string, pause bool) int {
	action := "resume"
	if pause {
		action = "pause"
	}
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "commandem: deployment %s needs <id>.\n", action)
		return 2
	}
	if deploymentSelfGate(action) {
		return 1
	}
	// `resume` only: re-arming a schedule without live enforcement would
	// silently drop the daily cap's protection. `pause` never needs this
	// -- pausing only removes exposure, it never (re-)creates it.
	if !pause && deploymentRequireLiveEnforcement(action) {
		return 1
	}
	yes, _ := cmd.Flags().GetBool("yes")
	id := args[0]
	if !yes {
		fmt.Printf("commandem: %s scheduled deployment %s? [y/N] ", action, id)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != "yes" {
			fmt.Println("commandem: aborted.")
			return 0
		}
	}
	c, _, code := deploymentClient()
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var d *managedagents.Deployment
	var err error
	if pause {
		d, err = c.PauseDeployment(ctx, id)
	} else {
		d, err = c.UnpauseDeployment(ctx, id)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %s deployment: %v\n", action, err)
		return 1
	}
	fmt.Printf("commandem: deployment %s is now %s.\n", d.ID, d.Status)
	return 0
}

// deploymentRm ARCHIVES a deployment (there is no delete -- see this
// file's and deployments.go's package doc comments). Irreversible, so per
// CLAUDE.md's destructive-verb convention it requires a LITERAL typed
// "yes" (not just y/N) unless --yes is passed.
func deploymentRm(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: deployment rm needs <id>.")
		return 2
	}
	if deploymentSelfGate("rm") {
		return 1
	}
	yes, _ := cmd.Flags().GetBool("yes")
	id := args[0]
	if !yes {
		fmt.Printf("commandem: this ARCHIVES deployment %s PERMANENTLY -- there is no unarchive and no delete, only archive. Type \"yes\" to confirm: ", id)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if strings.TrimSpace(line) != "yes" {
			fmt.Println("commandem: aborted.")
			return 0
		}
	}
	c, _, code := deploymentClient()
	if code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d, err := c.ArchiveDeployment(ctx, id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: archive deployment: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: deployment %s archived.\n", d.ID)
	return 0
}
