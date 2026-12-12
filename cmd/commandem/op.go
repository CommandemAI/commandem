package main

// op.go is the CLI surface over internal/operation: the durable record +
// pure planner (Mission 850 P1), real registry/roadmap/quota data wiring for
// `op plan` (opsource.go, P2), and -- as of task t-b7732e5f (P3) -- actual
// dispatch + integration. `op start` (no --execute) still VALIDATES and
// PERSISTS an approved plan (draft -> scheduled) without dispatching;
// `op start --execute` hands off to opDispatchExecute (op_execute.go), the
// synchronous stage-by-stage scheduler loop that dispatches
// (op_dispatch.go) and integrates (op_integrate.go) each ready stage in
// turn. `op adjust` edits a still-pending lane (drop or add); `op integrate`
// is the manual escape valve out of "awaiting_review". Every read action
// (ls/show/status/report) is a thin read over the Store, mirroring
// `swarm.go`'s action-map shape, so the two durable-record verbs stay
// recognizably siblings.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/support"
)

type opAction struct {
	run       func(cmd *cobra.Command, args []string) int
	selfGated bool
	usage     string
}

var opActions = map[string]opAction{}

func init() {
	opActions["plan"] = opAction{run: opPlan, usage: "op plan [--mission Project@m-id] [--tag T] [--theater NAME] [--budget USD] [--window week|<Nd>] [--stage] [--json]"}
	opActions["start"] = opAction{run: opStart, selfGated: true, usage: "op start <op> [--yes] [--json] [--node <name> --execute] [--detach]"}
	opActions["ls"] = opAction{run: opList, usage: "op [ls] [-n N] [--all] [--json]"}
	opActions["show"] = opAction{run: opShow, usage: "op show <op> [--json]"}
	opActions["status"] = opAction{run: opStatusCmd, usage: "op status <op> [--json]"}
	opActions["report"] = opAction{run: opReport, usage: "op report <op> [--json|--md] [--backfill-receipts [--apply]]"}
	opActions["pause"] = opAction{run: opPause, selfGated: true, usage: "op pause <op>"}
	opActions["resume"] = opAction{run: opResume, selfGated: true, usage: "op resume <op>"}
	opActions["stop"] = opAction{run: opStop, usage: "op stop <op>"} // a brake: never self-gated, mirrors `swarm stop`/`kill`
	opActions["adjust"] = opAction{run: opAdjust, selfGated: true, usage: "op adjust <op> [--drop-lane ID | --add-lane \"<project>=<task>\" --stage-index N] [--json]"}
	opActions["integrate"] = opAction{run: opIntegrateCmd, selfGated: true, usage: "op integrate <op> [--stage-index N] [--execute] [--json]"}
}

func cmdOp(cmd *cobra.Command, args []string) int {
	action := "ls"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	entry, ok := opActions[action]
	if !ok {
		names := make([]string, 0, len(opActions))
		for name := range opActions {
			names = append(names, name)
		}
		sort.Strings(names)
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: unknown op action %q; known actions: %s\n", action, strings.Join(names, ", "))
		return 2
	}
	if cmd.Flags().Changed("mission") && action != "plan" {
		return opError(cmd, fmt.Errorf("--mission is only valid for op plan; other actions use the saved operation"))
	}
	for _, name := range []string{"lane-max-usd", "lane-max-turns"} {
		if cmd.Flags().Changed(name) && action != "plan" && action != "adjust" {
			return opError(cmd, fmt.Errorf("--%s is only valid for op plan or adjust; start uses the saved cap", name))
		}
	}
	for _, name := range []string{"lane", "agent", "model", "account", "if-route-revision"} {
		if cmd.Flags().Changed(name) && action != "adjust" {
			return opError(cmd, fmt.Errorf("--%s is only valid for op adjust; start uses the saved route", name))
		}
	}
	for _, name := range []string{"node", "detach"} {
		if cmd.Flags().Changed(name) && action != "start" {
			return opError(cmd, fmt.Errorf("--%s is only valid for op start", name))
		}
	}
	backfill, _ := cmd.Flags().GetBool("backfill-receipts")
	apply, _ := cmd.Flags().GetBool("apply")
	if (backfill || apply) && (action != "report" || !backfill) {
		return opError(cmd, fmt.Errorf("--backfill-receipts and --apply are only valid for op report backfill"))
	}
	if apply && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		return opError(cmd, fmt.Errorf("op receipt backfill is refused inside an unattended agent or plugin invocation"))
	}
	if entry.selfGated && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: op %s is refused inside an unattended agent or plugin invocation\n", action)
		return 1
	}
	return entry.run(cmd, args)
}

func opError(cmd *cobra.Command, err error) int {
	fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %v\n", err)
	return 1
}

func opJSON(cmd *cobra.Command, key string, value any, studyWarnings ...[]operation.PlanWarning) int {
	envelope := map[string]any{key: value}
	if op, ok := value.(*operation.Operation); ok {
		if findings := operation.GateWarnings(op); len(findings) > 0 {
			envelope["gate_findings"] = findings
		}
	}
	if len(studyWarnings) > 0 && len(studyWarnings[0]) > 0 {
		envelope["study_warnings"] = studyWarnings[0]
	}
	data, err := json.Marshal(envelope)
	if err != nil {
		return opError(cmd, fmt.Errorf("encode op response: %w", err))
	}
	if _, err := fmt.Fprintln(cmd.OutOrStdout(), string(data)); err != nil {
		return opError(cmd, fmt.Errorf("write op response: %w", err))
	}
	return 0
}

func opUsage(cmd *cobra.Command, action string) int {
	fmt.Fprintln(cmd.ErrOrStderr(), "commandem: usage: "+opActions[action].usage)
	return 2
}

// opBudgetDescription words the operation-wide budget for the authorization
// prompt. TotalBudgetUSD is a PLANNING figure only: no code sums lane spend
// into it (Operation.SpentUSD is never written) or holds a stage at it (the
// budget_near_cap event is never emitted). Only the per-lane turn/USD caps
// are enforced, so the prompt must not read as a spending ceiling. Zero means
// no figure was declared, never "$0.00 allowed".
func opBudgetDescription(totalBudgetUSD float64) string {
	if totalBudgetUSD > 0 {
		return fmt.Sprintf("planning budget $%.2f, an estimate and not an enforced cap; per-run caps still apply to each lane", totalBudgetUSD)
	}
	return "no operation budget declared; per-run caps still apply to each lane"
}

// opPlan proposes a draft Operation from the real registry (eligibility +
// roadmap + tag filter, opsource.go) and the real claude weekly-headroom
// quota signal. Dry-run by default: it prints the preview and touches no
// store. `--stage` is the ONLY way this command writes anything, and what
// it writes is a Status=draft record -- never a dispatch, never a spend.
// There is no code path here that can call a runner/dispatch primitive;
// see TestOpPlanDispatchesNothing for the proof.
func opPlan(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		return opUsage(cmd, "plan")
	}
	tag, _ := cmd.Flags().GetString("tag")
	theater, _ := cmd.Flags().GetString("theater")
	avgCost, _ := cmd.Flags().GetFloat64("avg-cost")
	runsPerWeek, _ := cmd.Flags().GetInt("runs-per-week")
	fanout, _ := cmd.Flags().GetInt("fanout")
	budget, _ := cmd.Flags().GetFloat64("budget")
	window, _ := cmd.Flags().GetString("window")
	name, _ := cmd.Flags().GetString("name")
	stage, _ := cmd.Flags().GetBool("stage")
	asJSON, _ := cmd.Flags().GetBool("json")

	laneCaps, err := opLaneCapFlags(cmd)
	if err != nil {
		return opError(cmd, err)
	}
	selected := cmd.Flags().Changed("mission")
	var candidates []operation.Candidate
	var gateExcluded []opGateExclusion
	if selected {
		refs, _ := cmd.Flags().GetStringArray("mission")
		// Explicit selection stays a hard refuse on a broken/stale gate
		// (CLAUDE.md: "unknown, stale or ineligible refs refuse the
		// preview") -- the exclude-instead-of-fail fix below is for the
		// unscoped/tag/theater sweep only.
		candidates, err = opSelectedCandidates(refs, tag, theater, avgCost)
	} else {
		candidates, gateExcluded, err = opCandidates(tag, theater, avgCost)
	}
	if err != nil {
		return opError(cmd, err)
	}
	candidates, experimentWarnings, err := opPrepareExperimentCandidates(candidates)
	if err != nil {
		return opError(cmd, err)
	}
	for i := range candidates {
		c := &candidates[i]
		if laneCaps.MaxTurns > 0 && (c.MaxTurns == 0 || laneCaps.MaxTurns < c.MaxTurns) {
			c.MaxTurns = laneCaps.MaxTurns
		}
		if laneCaps.MaxBudgetUSD > 0 && (c.MaxBudgetUSD == 0 || laneCaps.MaxBudgetUSD < c.MaxBudgetUSD) {
			c.MaxBudgetUSD = laneCaps.MaxBudgetUSD
		}
	}
	now := time.Now()
	budgets := opBudgets(runsPerWeek)
	in := operation.PlanInput{
		Name: name, Week: opWindowLabel(window, now), Theater: strings.TrimSpace(theater),
		Candidates: candidates, Budgets: budgets, RequireSelectedDependencies: selected,
		RunsPerWindow: runsPerWeek, Fanout: fanout, Now: now,
	}
	pr := operation.Plan(in)
	pr.Warnings = append(pr.Warnings, experimentWarnings...)
	// Merge opCandidates' own gate exclusions (2026-10-29 fix) into the
	// SAME Excluded/Warnings vocabulary a dependency cycle or a quota cap
	// already use, so `op plan`'s preview discloses a stale/broken-gated
	// Mission instead of failing the whole fleet sweep over it.
	for _, excl := range gateExcluded {
		pr.Excluded = append(pr.Excluded, excl.Candidate)
		pr.Warnings = append(pr.Warnings, excl.Warning)
	}
	if budget > 0 {
		pr.Operation.TotalBudgetUSD = budget
	}

	opDecorateLaneRoutes(pr.Operation)
	staged := false
	if stage {
		if err := operation.Open().Create(pr.Operation); err != nil {
			return opError(cmd, fmt.Errorf("stage op: %w", err))
		}
		staged = true
	}

	if asJSON {
		return opJSON(cmd, "plan", map[string]any{
			"operation": pr.Operation, "warnings": pr.Warnings,
			"excluded": pr.Excluded, "deferred": pr.Deferred, "staged": staged,
			"theater": in.Theater,
			"sizing":  opPlanSizing(budgets, runsPerWeek, avgCost, pr.Operation.TotalBudgetUSD),
			"routing": opPlanRoutes(candidates),
		})
	}
	fmt.Fprint(cmd.OutOrStdout(), operation.Render(pr))
	if staged {
		fmt.Fprintf(cmd.OutOrStdout(), "\nStaged as %s (draft). Review with `commandem op show %s`; authorize with `commandem op start %s`.\n", pr.Operation.ID, pr.Operation.ID, pr.Operation.ID)
	} else {
		fmt.Fprintln(cmd.OutOrStdout(), "\nRe-run with --stage to persist this plan as a draft (still nothing authorized or spent).")
	}
	return 0
}

// opWindowLabel resolves --window into the record's Week/window label.
// "week" (the default) uses the existing ISO-week id `commandem week`
// already keys its own ledger by; any other value (e.g. "2d") is carried
// through verbatim as a free-form label -- the Operation.Week field was
// always documented as "ISO week id, IF planner-authored", not a hard
// format requirement.
func opWindowLabel(window string, now time.Time) string {
	if window == "" || window == "week" {
		return isoWeekID(now)
	}
	return window
}

// opList prints every durable Operation, newest first.
func opList(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		return opUsage(cmd, "ls")
	}
	n, _ := cmd.Flags().GetInt("n")
	all, _ := cmd.Flags().GetBool("all")
	asJSON, _ := cmd.Flags().GetBool("json")
	if n < 0 {
		return opError(cmd, fmt.Errorf("op ls: -n must be non-negative"))
	}
	records, err := operation.Open().List()
	if err != nil {
		return opError(cmd, err)
	}
	if !all && n > 0 && len(records) > n {
		records = records[:n]
	}
	type row struct {
		ID         string           `json:"id"`
		Name       string           `json:"name"`
		Week       string           `json:"week"`
		Status     operation.Status `json:"status"`
		StagesDone int              `json:"stages_done"`
		Stages     int              `json:"stages"`
		Lanes      int              `json:"lanes"`
		CreatedAt  time.Time        `json:"created_at"`
	}
	rows := make([]row, 0, len(records))
	for _, o := range records {
		status := operation.Derive(o, time.Now())
		done := 0
		for _, s := range operation.StageDisplayStatuses(o) {
			if s == operation.StageDone || s == operation.StageSkipped {
				done++
			}
		}
		rows = append(rows, row{ID: o.ID, Name: opDisplayName(o), Week: o.Week, Status: status, StagesDone: done, Stages: len(o.Stages), Lanes: o.LaneCount(), CreatedAt: o.CreatedAt})
	}
	if asJSON {
		return opJSON(cmd, "operations", rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "No operations yet. Propose one with `commandem op plan --stage`.")
		return 0
	}
	fmt.Fprintln(cmd.OutOrStdout(), "ID\tNAME\tWEEK\tSTATUS\tSTAGES\tLANES\tCREATED")
	for _, r := range rows {
		fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%s\t%d/%d\t%d\t%s\n", r.ID, r.Name, r.Week, r.Status, r.StagesDone, r.Stages, r.Lanes, r.CreatedAt.Format(time.RFC3339))
	}
	return 0
}

func opDisplayName(o *operation.Operation) string {
	if o.Name != "" {
		return o.Name
	}
	if o.Week != "" {
		return "Week of " + o.Week
	}
	return o.ID
}

func opResolve(cmd *cobra.Command, args []string, action string) (*operation.Operation, int) {
	if len(args) != 1 {
		return nil, opUsage(cmd, action)
	}
	o, err := operation.Open().Resolve(args[0])
	if err != nil {
		return nil, opError(cmd, err)
	}
	return o, 0
}

func opShow(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "show")
	if o == nil {
		return code
	}
	o.Status = operation.Derive(o, time.Now()) // the derived status, never the cached one
	opDecorateLaneRoutes(o)
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "operation", o)
	}
	fmt.Fprint(cmd.OutOrStdout(), operation.Render(operation.PlanResult{Operation: o}))
	return 0
}

// opStageVerdictSummary is the COMPACT per-stage evidence `op status` shows
// (task t-b7732e5f scope (d): "status/report show per-lane gate verdicts
// with evidence") -- `op show`/`op report` carry the full
// operation.Integration record (every LaneVerdict, suite output, notes);
// this is the at-a-glance counterpart: how many lanes were evaluated, how
// many were gate-honest, whether anything landed, and the named integration
// reason. Gate honesty alone does not imply the stack's source is admitted.
type opStageVerdictSummary struct {
	Integration string   `json:"integration,omitempty"` // operation.Integration.Status, "" if not yet attempted
	Lanes       int      `json:"lanes_evaluated,omitempty"`
	Eligible    int      `json:"lanes_eligible,omitempty"`
	Landed      []string `json:"landed,omitempty"`
	Conflicted  []string `json:"conflicted,omitempty"`
	Notes       []string `json:"notes,omitempty"`
}

func opStageVerdictSummaries(o *operation.Operation) []opStageVerdictSummary {
	out := make([]opStageVerdictSummary, len(o.Stages))
	for i, st := range o.Stages {
		if st.Integration == nil {
			continue
		}
		eligible := 0
		for _, v := range st.Integration.LaneVerdicts {
			if v.Eligible {
				eligible++
			}
		}
		out[i] = opStageVerdictSummary{
			Integration: st.Integration.Status, Lanes: len(st.Integration.LaneVerdicts), Eligible: eligible,
			Landed: st.Integration.Landed, Conflicted: st.Integration.Conflicted,
			Notes: append([]string(nil), st.Integration.Notes...),
		}
	}
	return out
}

func opStatusCmd(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "status")
	if o == nil {
		return code
	}
	status := operation.Derive(o, time.Now())
	stages := operation.StageDisplayStatuses(o)
	verdicts := opStageVerdictSummaries(o)
	gateFindings := operation.GateWarnings(o)
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "status", map[string]any{"id": o.ID, "status": status, "stages": stages, "ready_stages": operation.ReadyStages(o), "integration": verdicts, "gate_findings": gateFindings, "routes": opStatusRoutes(o)})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", o.ID, status)
	for i, s := range stages {
		fmt.Fprintf(cmd.OutOrStdout(), "  stage %d: %s", i, s)
		v := verdicts[i]
		if v.Integration != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "  (gate evidence: %d/%d lane(s) eligible, %d landed, %d conflicted -- `op show %s` for detail)",
				v.Eligible, v.Lanes, len(v.Landed), len(v.Conflicted), o.ID)
		}
		fmt.Fprintln(cmd.OutOrStdout())
		for _, note := range v.Notes {
			fmt.Fprintf(cmd.OutOrStdout(), "    %s\n", note)
		}
	}
	for _, route := range opStatusRoutes(o) {
		fmt.Fprintf(cmd.OutOrStdout(), "  lane %s: %s / %s / account %s (%s), configuration source=%s, super escalation refusals=%d\n", route["lane_id"], route["agent"], route["model"], route["account"], route["mode"], route["configuration_source"], route["route_escalation_refusals"])
	}
	for _, finding := range gateFindings {
		fmt.Fprintf(cmd.OutOrStdout(), "  [%s] %s: %s\n", finding.Kind, finding.MissionRef, finding.Detail)
	}
	return 0
}

// opReport renders the record itself -- stages, lanes, derived status, and
// (once a stage has run) each lane's dispatch outcome and the integrator's
// full per-lane gate verdicts + suite runs (operation.Render prints all of
// it; --json returns the whole Operation, unabridged). A richer
// `swarm.BuildReport`-shaped section (now that dispatch is literally
// unstamped runAcrossProjects workers rather than a swarm, see
// op_dispatch.go's own honest-limits note) remains a possible future
// refinement, not required for task t-b7732e5f's scope.
func opReport(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "report")
	if o == nil {
		return code
	}
	if backfill, _ := cmd.Flags().GetBool("backfill-receipts"); backfill {
		return opBackfillReceipts(cmd, o)
	}
	o.Status = operation.Derive(o, time.Now())
	opDecorateLaneRoutes(o)
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "report", o)
	}
	fmt.Fprint(cmd.OutOrStdout(), operation.Render(operation.PlanResult{Operation: o}))
	return 0
}

// opStart is the ONE authorization event (the operation runner design note (internal)
// section 6.5): for a still-draft op it confirms once (unless --yes), then
// VALIDATES (Store.Update's own schema-ceiling + Validate() checks) and
// PERSISTS the draft as scheduled, resolving and FREEZING AutoIntegrate (the
// same "frozen at authorization" discipline every other cap in this project
// holds -- see resolveAutoIntegrate). Without --execute that is the whole of
// it, unchanged from P2: nothing dispatches.
//
// --execute (Mission 850 P3, task t-b7732e5f) is what actually dispatches:
// after authorizing (or immediately, for an op already scheduled/paused --
// e.g. resuming after a prior `op start --execute` stopped at a stage that
// needed the owner, or after `op resume`), it confirms the WHOLE plan's
// scope once more (unless --yes) and hands off to opDispatchExecute, the
// synchronous stage-by-stage scheduler loop. A terminal op (finished/
// stopped) is refused outright -- nothing left to start.
func opStart(cmd *cobra.Command, args []string) int {
	// --node routes the whole dispatch to a REGISTERED FLEET NODE instead of
	// resolving/running anything locally (theater synergy #6, "Operations on
	// the Outpost", owner decision 2026-10-29). This never touches the local
	// operation store at all -- opStartRemote returns before opResolve runs.
	if nodeName, _ := cmd.Flags().GetString("node"); nodeName != "" {
		return opStartRemote(cmd, args, nodeName)
	}
	o, code := opResolve(cmd, args, "start")
	if o == nil {
		return code
	}
	if err := opCheckGateBindings(o, -1, time.Now()); err != nil {
		return opError(cmd, err)
	}
	execute, _ := cmd.Flags().GetBool("execute")
	yes, _ := cmd.Flags().GetBool("yes")
	asJSON, _ := cmd.Flags().GetBool("json")

	// Background the dispatch loop if asked (meaningful only when
	// executing): --detach re-execs this exact command decoupled from this
	// terminal, outliving an app quit/relaunch, same as autopilot/
	// orchestrate/conduct's --detach. A remote-origin op-start (the node's
	// own dispatch handler, web.go's "op-start" action) ALWAYS forces this
	// server-side on the NODE -- a multi-stage operation's real
	// dispatch+integrate loop (op_execute.go) runs far longer than the
	// dispatch endpoint's bounded HTTP timeout, and --detach is what makes
	// `op start` itself fork a background child and return almost
	// immediately instead of blocking past it.
	if execute {
		if handled, code := maybeDetach(cmd, "op"); handled {
			return code
		}
	}

	studyWarnings, err := opCheckExperimentIntents(o, -1)
	if err != nil {
		return opError(cmd, err)
	}

	if o.Status == operation.StatusDraft {
		prepared, err := opPrepareAuthorizationRoutes(o)
		if err != nil {
			return opError(cmd, err)
		}
		if !yes {
			for _, st := range o.Stages {
				for _, lane := range st.Lanes {
					if route := prepared[lane.ID]; route != nil {
						fmt.Fprintf(cmd.OutOrStdout(), "Lane %s: %s / %s / Profile %s (%s), %d frozen fallback(s).\n", lane.ID, route.Binding.Agent, route.Binding.Model, route.Binding.Account, route.Mode, len(route.Fallbacks))
					}
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Authorize %s (%d lane(s) in %d stage(s), %s)?", o.ID, o.LaneCount(), len(o.Stages), opBudgetDescription(o.TotalBudgetUSD))
			if execute {
				fmt.Fprint(cmd.OutOrStdout(), " This validates the plan AND BEGINS DISPATCHING it now. A landed stage fast-forwards each project's trunk in its primary checkout, which fires that repo's post-merge hook (e.g. `make install`).")
			} else {
				fmt.Fprint(cmd.OutOrStdout(), " This validates and persists the plan; nothing dispatches yet (pass --execute to also dispatch).")
			}
			fmt.Fprint(cmd.OutOrStdout(), "\n[y/N] ")
			line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Fprintln(cmd.OutOrStdout(), "Aborted.")
				return 0
			}
		}
		now := time.Now()
		autoIntegrate, aiErr := resolveAutoIntegrate(cmd)
		if aiErr != nil {
			return opError(cmd, aiErr)
		}
		err = operation.Open().Update(o.ID, func(op *operation.Operation) error {
			if op.Status != operation.StatusDraft {
				return fmt.Errorf("op %s is %s, not draft; nothing to start", op.ID, op.Status)
			}
			if err := opCheckGateBindings(op, -1, now); err != nil {
				return err
			}
			freshStudyWarnings, err := opCheckExperimentIntents(op, -1)
			if err != nil {
				return err
			}
			studyWarnings = freshStudyWarnings
			for gi := range op.Stages {
				for li := range op.Stages[gi].Lanes {
					lane := &op.Stages[gi].Lanes[li]
					if lane.State != operation.LanePlanned {
						continue
					}
					prior, route := opFindLane(o, lane.ID), prepared[lane.ID]
					if prior == nil || route == nil || operation.RouteSelectionRevision(*lane) != operation.RouteSelectionRevision(*prior) {
						return fmt.Errorf("operation route selection changed during authorization; review the current draft")
					}
					project, err := opResolveRegistryProject(lane.Project)
					if err != nil {
						return err
					}
					if route.Mode == operation.RouteModeFrozen {
						if _, err := opRevalidateLaneRoute(project, route); err != nil {
							return err
						}
					} else if err := opValidateRouteAgent(route.Binding.Agent); err != nil {
						return err
					}
					lane.AuthorizedRoute, lane.RouteMode = route, route.Mode
					lane.RouteRevision = operation.RouteSelectionRevision(*lane)
				}
			}
			op.RouteVersion = operation.RouteVersion
			op.Status = operation.StatusScheduled
			op.AutoIntegrate = autoIntegrate
			op.AppendEvent(operation.Event{At: now, Kind: operation.EventAuthorized, Actor: "owner",
				Detail: fmt.Sprintf("auto_integrate=%t", autoIntegrate)})
			return nil
		})
		if err != nil {
			return opError(cmd, err)
		}
		if !execute {
			if asJSON {
				return opJSON(cmd, "operation", map[string]any{"id": o.ID, "status": operation.StatusScheduled, "auto_integrate": autoIntegrate}, studyWarnings)
			}
			opPrintExperimentAdvisories(cmd.ErrOrStderr(), studyWarnings)
			fmt.Fprintf(cmd.OutOrStdout(), "commandem: %s authorized (scheduled, auto_integrate=%t). Pass --execute to dispatch it.\n", o.ID, autoIntegrate)
			return 0
		}
		o, err = operation.Open().Load(o.ID)
		if err != nil {
			return opError(cmd, err)
		}
	} else {
		// Resuming an ALREADY-authorized op (e.g. after `op resume`, or a
		// prior `op start --execute` that stopped for a stage needing the
		// owner). AutoIntegrate was frozen at authorization; audit finding #4
		// (2026-10-15) found this branch silently ignored --manual/
		// --auto-integrate entirely, so a flag the owner typed here had no
		// effect at all -- `op start <id> --execute --manual` on an
		// already-auto op still auto-merged.
		if !execute {
			return opError(cmd, fmt.Errorf("op %s is %s, not draft; nothing to start (pass --execute to resume dispatching it)", o.ID, o.Status))
		}
		if derived := operation.Derive(o, time.Now()); derived.Terminal() {
			return opError(cmd, fmt.Errorf("op %s is already %s; nothing to start", o.ID, derived))
		}
		// --auto-integrate WIDENS what a resume is allowed to merge, so it is
		// refused outright on a non-draft op: widening the merge policy is an
		// authorization-time decision (a fresh `op start` on a new draft),
		// never something a resume can grant itself.
		if v, _ := cmd.Flags().GetBool("auto-integrate"); cmd.Flags().Changed("auto-integrate") && v {
			return opError(cmd, fmt.Errorf("op %s is already authorized (auto_integrate=%t); --auto-integrate only applies at authorization (a fresh `op start` on a draft), never when resuming an already-scheduled op", o.ID, o.AutoIntegrate))
		}
		// --manual only ever NARROWS (turns auto-merge off), the safe
		// direction, so a resume may apply it -- honored and logged, never
		// silently dropped.
		if v, _ := cmd.Flags().GetBool("manual"); cmd.Flags().Changed("manual") && v && o.AutoIntegrate {
			now := time.Now()
			if err := operation.Open().Update(o.ID, func(op *operation.Operation) error {
				op.AutoIntegrate = false
				op.AppendEvent(operation.Event{At: now, Kind: operation.EventAuthorized, Actor: "owner",
					Detail: "auto_integrate=false (--manual applied on resume)"})
				return nil
			}); err != nil {
				return opError(cmd, err)
			}
			o.AutoIntegrate = false
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %s: --manual applied -- auto-merge is now off for the rest of this operation.\n", o.ID)
		}
		if err := opCheckRouteBindings(o, -1); err != nil {
			return opError(cmd, err)
		}
		if !yes {
			fmt.Fprintf(cmd.OutOrStdout(), "Resume dispatching %s (%d lane(s) in %d stage(s))? A landed stage fast-forwards each project's trunk in its primary checkout, which fires that repo's post-merge hook (e.g. `make install`).\n[y/N] ", o.ID, o.LaneCount(), len(o.Stages))
			line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Fprintln(cmd.OutOrStdout(), "Aborted.")
				return 0
			}
		}
	}

	return opDispatchExecute(cmd, o, studyWarnings)
}

// opStartRemote is the Mac-triggered remote op-start synergy (owner decision
// 2026-10-29, theater synergy #6 "Operations on the Outpost", DESIGN.md
// option B): `op start <id> --node <name> --execute` dispatches an ALREADY-
// STAGED operation on a registered fleet node instead of resolving/running
// it locally. This deliberately moves the line CLAUDE.md's "How Outpost
// fleet aggregation works" section previously drew ("What stays OUT is
// free-form EXECUTION from the Mac... immediate remote command execution IS
// the 'bearer token as remote shell' line, and it is held") -- see that
// doc's updated scope-evolution entry for the full record.
//
// Every guardrail that applied to the locally-resolved path still applies,
// relocated to where it is actually enforceable:
//   - EXPLICIT, OWNER-TYPED AUTHORIZATION: this function requires --execute
//     (there is nothing useful to authorize-only remotely -- the node
//     already holds the staged plan) and confirms once unless --yes,
//     mirroring the local branch's own prompt.
//   - REFUSED FOR UNATTENDED/PLUGIN CALLERS: cmdOp's existing selfGated
//     check for "start" runs BEFORE opStart (and therefore this function)
//     is ever reached, so a run or plugin invoking `op start --node` is
//     refused exactly like a local `op start` -- no separate check needed
//     here.
//   - THE NODE'S OWN --allow-dispatch GATE + BEARER TOKEN: enforced by the
//     node's /api/dispatch handler (web.go), same as kill --run/enqueue.
//     This function only ever learns "forbidden"/"unauthorized", never a
//     way around either.
//   - PLAN-BOUND, LIKE conduct/execute: op-start never carries a goal or
//     task string -- opID is the ONLY payload, and it must already resolve
//     to a staged operation ON THE NODE (`op plan --stage`, run there per
//     docs/node-deploy.md). There is no "bare goal" shape on this surface
//     to refuse; it is bound by construction, since nothing but an id ever
//     reaches the wire.
//   - THE NODE'S OWN DENYLIST/QUOTA/KILL SWITCH: unchanged -- the node's
//     own `op start --execute` (forced server-side) runs the SAME
//     op_execute.go dispatch loop a node operator's own local `op start`
//     would, under the same guardrails.
//   - VISIBILITY + STOP-THROUGH: unchanged -- the dispatched lanes register
//     as ordinary AgentRuns in the node's agents.Store, which the Mac's
//     EXISTING queue/fleet fold-in (internal/fleet.FetchRuns) already
//     surfaces namespaced `<node>:<run_id>`, and `commandem kill --run
//     <node>:<id>` already reaches them -- nothing new to build there.
func opStartRemote(cmd *cobra.Command, args []string, nodeName string) int {
	if len(args) != 1 {
		return opUsage(cmd, "start")
	}
	opID := strings.TrimSpace(args[0])
	// operation.IsID is the exact shape the store itself requires (and the
	// same check web.go's "op-start" dispatch action re-applies server-side
	// before building argv) -- checked here too so a typo is refused
	// locally, before ever contacting the node.
	if !operation.IsID(opID) {
		return opError(cmd, fmt.Errorf("%q is not a well-formed operation id (expected op-<unixseconds>-<12 hex chars>); op start --node needs the EXACT id of an operation already staged on the node", opID))
	}
	if detach, _ := cmd.Flags().GetBool("detach"); detach {
		return opError(cmd, fmt.Errorf("--detach is applied automatically on the node for a --node dispatch; drop it here (it would only detach the sender, not the node's own dispatch)"))
	}
	execute, _ := cmd.Flags().GetBool("execute")
	if !execute {
		return opError(cmd, fmt.Errorf("op start --node requires --execute: the node already holds the staged plan, so there is nothing to authorize-only remotely"))
	}
	yes, _ := cmd.Flags().GetBool("yes")
	asJSON, _ := cmd.Flags().GetBool("json")

	n, found := fleet.FindNode(nodeName)
	if !found {
		return opError(cmd, fmt.Errorf("no registered fleet node %q (see `commandem fleet`)", nodeName))
	}
	if n.IsManaged() {
		return opError(cmd, fmt.Errorf("fleet node %q is a Managed Agents surface, not an Outpost node; op start --node needs a node with its own operation store (op-start has no Managed Agents equivalent yet)", nodeName))
	}

	if !yes {
		fmt.Fprintf(cmd.OutOrStdout(), "Dispatch %s on fleet node %q now? This authorizes AND EXECUTES the staged operation there -- the node dispatches its stages under its own guardrails (denylist floor, quota, kill switch); from here the Mac only OBSERVES via `commandem queue`/`commandem fleet`.\n[y/N] ", opID, nodeName)
		line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(cmd.OutOrStdout(), "Aborted.")
			return 0
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := fleet.DispatchOpStart(ctx, n, opID); err != nil {
		return opError(cmd, fmt.Errorf("op-start on node %q: %w", nodeName, err))
	}
	if asJSON {
		return opJSON(cmd, "operation", map[string]any{"id": opID, "node": nodeName, "dispatched": true})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "commandem: dispatched %s on fleet node %q (the node runs it detached, under its own guardrails). Watch with `commandem queue`/`commandem fleet`; stop with `commandem kill --run %s:<run-id>` once lanes appear.\n", opID, nodeName, nodeName)
	return 0
}

// resolveAutoIntegrate resolves Operation.AutoIntegrate at authorization
// time, per the owner's resolved decision (the operation runner design note (internal),
// (owner request) item 2): AUTO-MERGE is the built-in default;
// a GLOBAL settings.toml preference (`op_auto_integrate = "manual"`) flips
// the default for every NEW operation; an explicit `--auto-integrate` or
// `--manual` flag at `op start` always wins over both. The result is frozen
// onto the record and never re-read mid-run.
func resolveAutoIntegrate(cmd *cobra.Command) (bool, error) {
	auto := true
	prefs, err := support.LoadPreferences()
	if err != nil {
		return false, fmt.Errorf("load preferences: %w", err)
	}
	if strings.EqualFold(strings.TrimSpace(prefs.OpAutoIntegrate), "manual") {
		auto = false
	}
	if v, _ := cmd.Flags().GetBool("auto-integrate"); v {
		auto = true
	}
	if v, _ := cmd.Flags().GetBool("manual"); v {
		auto = false
	}
	return auto, nil
}

// opMutate is the shared body for the promptless pause/resume/stop brakes:
// load, mutate under the store's own lock, report.
func opMutate(cmd *cobra.Command, args []string, action, verb string, mutate func(*operation.Operation, time.Time)) int {
	o, code := opResolve(cmd, args, action)
	if o == nil {
		return code
	}
	now := time.Now()
	err := operation.Open().Update(o.ID, func(op *operation.Operation) error {
		mutate(op, now)
		return nil
	})
	if err != nil {
		return opError(cmd, err)
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "operation", map[string]any{"id": o.ID, "action": action})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "commandem: %s %s.\n", o.ID, verb)
	return 0
}

func opPause(cmd *cobra.Command, args []string) int {
	return opMutate(cmd, args, "pause", "paused (future stages held; finish what's already active)", func(op *operation.Operation, now time.Time) {
		if op.PausedAt == nil {
			op.PausedAt = &now
			op.AppendEvent(operation.Event{At: now, Kind: operation.EventPaused, Actor: "owner"})
		}
	})
}

func opResume(cmd *cobra.Command, args []string) int {
	return opMutate(cmd, args, "resume", "resumed", func(op *operation.Operation, now time.Time) {
		if op.PausedAt != nil {
			op.PausedAt = nil
			op.AppendEvent(operation.Event{At: now, Kind: operation.EventResumed, Actor: "owner"})
		}
	})
}

// opStop is a BRAKE, never self-gated (the operation runner design note (internal)
// section 10: "a brake is never gated"), promptless like `kill`/`swarm
// stop`: it only ever reduces future spend, so it must never block.
func opStop(cmd *cobra.Command, args []string) int {
	return opMutate(cmd, args, "stop", "stopped", func(op *operation.Operation, now time.Time) {
		if op.StopRequested == nil {
			op.StopRequested = &now
			op.AppendEvent(operation.Event{At: now, Kind: operation.EventStopped, Actor: "owner"})
		}
	})
}

// opAdjust is the MINIMAL P3 adjust surface (task t-b7732e5f scope): drop a
// still-pending lane, or add one to a stage that has not dispatched yet.
// Rerouting an account, re-budgeting, or editing an already-dispatched lane
// is explicitly out of scope here (the full design's richer adjust is a
// later phase) -- adjust edits the PLAN, never evidence a dispatch or
// integration already produced.
func opAdjust(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "adjust")
	if o == nil {
		return code
	}
	dropLane, _ := cmd.Flags().GetString("drop-lane")
	addLane, _ := cmd.Flags().GetString("add-lane")
	caps, err := opLaneCapFlags(cmd)
	if err != nil {
		return opError(cmd, err)
	}
	if (caps.MaxTurns > 0 || caps.MaxBudgetUSD > 0) && addLane == "" {
		return opAdjustLaneCaps(cmd, o, caps)
	}
	routeEdit := false
	for _, name := range []string{"lane", "agent", "model", "account", "if-route-revision"} {
		routeEdit = routeEdit || cmd.Flags().Changed(name)
	}
	if routeEdit {
		if cmd.Flags().Changed("drop-lane") || cmd.Flags().Changed("add-lane") || cmd.Flags().Changed("stage-index") {
			return opError(cmd, fmt.Errorf("route edit is mutually exclusive with add/drop lane or stage-index"))
		}
		return opAdjustRoute(cmd, o)
	}
	asJSON, _ := cmd.Flags().GetBool("json")

	switch {
	case dropLane != "" && addLane != "":
		return opError(cmd, fmt.Errorf("op adjust: pass exactly one of --drop-lane or --add-lane"))
	case dropLane != "":
		return opAdjustDropLane(cmd, o, dropLane, asJSON)
	case addLane != "":
		if !cmd.Flags().Changed("stage-index") {
			return opError(cmd, fmt.Errorf("op adjust --add-lane needs an explicit --stage-index (which stage to add it to)"))
		}
		stageIndex, _ := cmd.Flags().GetInt("stage-index")
		return opAdjustAddLane(cmd, o, addLane, stageIndex, asJSON, caps)
	default:
		return opError(cmd, fmt.Errorf(`op adjust: pass --drop-lane ID or --add-lane "<project>=<task>" --stage-index N`))
	}
}

// opAdjustDropLane marks lane laneID LaneSkipped. Refused once the lane has
// moved past LanePlanned -- a dispatched/integrated lane carries real
// evidence (branch, verdicts, a receipt) that adjust must never discard.
func opAdjustDropLane(cmd *cobra.Command, o *operation.Operation, laneID string, asJSON bool) int {
	now := time.Now()
	err := operation.Open().Update(o.ID, func(op *operation.Operation) error {
		for gi := range op.Stages {
			for li := range op.Stages[gi].Lanes {
				lane := &op.Stages[gi].Lanes[li]
				if lane.ID != laneID {
					continue
				}
				if lane.State != operation.LanePlanned {
					return fmt.Errorf("lane %s is %s, not planned; adjust only edits a lane before it dispatches", laneID, lane.State)
				}
				lane.State = operation.LaneSkipped
				idx := op.Stages[gi].Index
				op.AppendEvent(operation.Event{At: now, Kind: operation.EventLaneAdjusted, StageIndex: &idx,
					Detail: fmt.Sprintf("lane %s dropped", laneID), Actor: "owner"})
				return nil
			}
		}
		return fmt.Errorf("lane %s not found in %s", laneID, op.ID)
	})
	if err != nil {
		return opError(cmd, err)
	}
	if asJSON {
		return opJSON(cmd, "operation", map[string]any{"id": o.ID, "dropped_lane": laneID})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "commandem: %s: dropped lane %s.\n", o.ID, laneID)
	return 0
}

// opAdjustAddLane appends a new LanePlanned lane ("<project>=<task>") to
// stage stageIndex. Refused unless that stage still derives StagePending
// (nothing in it has dispatched) and the project resolves in the registry --
// an adjust can never silently reference a project that does not exist.
func opAdjustAddLane(cmd *cobra.Command, o *operation.Operation, spec string, stageIndex int, asJSON bool, caps operation.Caps) int {
	projectName, task, ok := strings.Cut(spec, "=")
	projectName, task = strings.TrimSpace(projectName), strings.TrimSpace(task)
	if !ok || projectName == "" || task == "" {
		return opError(cmd, fmt.Errorf(`op adjust --add-lane wants "<project>=<task>"`))
	}
	if _, err := opResolveRegistryProject(projectName); err != nil {
		return opError(cmd, err)
	}
	now := time.Now()
	var newID string
	err := operation.Open().Update(o.ID, func(op *operation.Operation) error {
		if stageIndex < 0 || stageIndex >= len(op.Stages) {
			return fmt.Errorf("stage %d does not exist (operation has %d stage(s))", stageIndex, len(op.Stages))
		}
		stage := &op.Stages[stageIndex]
		if s := operation.DeriveStageStatus(stage); s != operation.StagePending {
			return fmt.Errorf("stage %d is %s, not pending; adjust only adds to a stage that has not dispatched yet", stageIndex, s)
		}
		newID = opNextLaneID(stage, stageIndex)
		stage.Lanes = append(stage.Lanes, operation.Lane{ID: newID, Project: projectName, Task: task, State: operation.LanePlanned,
			MaxTurns: caps.MaxTurns, MaxBudgetUSD: caps.MaxBudgetUSD})
		op.AppendEvent(operation.Event{At: now, Kind: operation.EventLaneAdjusted, StageIndex: &stageIndex,
			Detail: fmt.Sprintf("lane %s added (%s)", newID, projectName), Actor: "owner"})
		return nil
	})
	if err != nil {
		return opError(cmd, err)
	}
	if asJSON {
		return opJSON(cmd, "operation", map[string]any{"id": o.ID, "added_lane": newID, "stage_index": stageIndex})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "commandem: %s: added lane %s (%s) to stage %d.\n", o.ID, newID, projectName, stageIndex)
	return 0
}

// opNextLaneID mints a fresh, never-reused "s<stage>-l<n>" id for a new lane
// in stage (the same scheme the planner's buildStages already uses).
func opNextLaneID(stage *operation.Stage, stageIndex int) string {
	existing := make(map[string]bool, len(stage.Lanes))
	for _, l := range stage.Lanes {
		existing[l.ID] = true
	}
	for n := len(stage.Lanes) + 1; ; n++ {
		id := fmt.Sprintf("s%d-l%d", stageIndex, n)
		if !existing[id] {
			return id
		}
	}
}

// opIntegrateCmd is the manual escape valve out of "awaiting_review"
// (the operation runner design note (internal) section 10): preview (default) names
// which stage(s) have integratable lanes waiting; --execute actually runs
// the integrator, attempting the merge for this one explicit, owner-typed
// call regardless of the operation's own frozen AutoIntegrate preference --
// the same "an explicit --execute IS the authorization" rule `op start
// --execute` itself follows. Dry-run even when AutoIntegrate is already on,
// so a manual re-run after a fix is always inspectable first.
func opIntegrateCmd(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "integrate")
	if o == nil {
		return code
	}
	execute, _ := cmd.Flags().GetBool("execute")
	if execute {
		if err := operation.CheckExecutable(o); err != nil {
			return opError(cmd, err)
		}
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	stageSet := cmd.Flags().Changed("stage-index")
	var onlyStage int
	if stageSet {
		onlyStage, _ = cmd.Flags().GetInt("stage-index")
	}

	var idx []int
	for gi := range o.Stages {
		if stageSet && gi != onlyStage {
			continue
		}
		if len(opIntegratableLanes(o, gi)) > 0 {
			idx = append(idx, gi)
		}
	}
	sort.Ints(idx)

	if len(idx) == 0 {
		if asJSON {
			return opJSON(cmd, "operation", map[string]any{"id": o.ID, "stages_ready_to_integrate": []int{}})
		}
		fmt.Fprintf(cmd.OutOrStdout(), "commandem: %s: nothing awaiting integration.\n", o.ID)
		return 0
	}
	if !execute {
		if asJSON {
			return opJSON(cmd, "plan", map[string]any{"id": o.ID, "stages_ready_to_integrate": idx, "dry_run": true})
		}
		for _, gi := range idx {
			fmt.Fprintf(cmd.OutOrStdout(), "stage %d: %d lane(s) ready to integrate\n", gi, len(opIntegratableLanes(o, gi)))
		}
		fmt.Fprintln(cmd.OutOrStdout(), "\nDRY-RUN. Re-run with --execute to actually integrate (and attempt the merge).")
		return 0
	}

	ctx := context.Background()
	results := make(map[int]*operation.Integration, len(idx))
	for _, gi := range idx {
		res, err := opIntegrateStage(ctx, o.ID, gi, true)
		if err != nil {
			return opError(cmd, fmt.Errorf("integrate stage %d: %w", gi, err))
		}
		results[gi] = res
	}
	if asJSON {
		return opJSON(cmd, "report", results)
	}
	for _, gi := range idx {
		r := results[gi]
		if r == nil {
			continue
		}
		fmt.Fprintf(cmd.OutOrStdout(), "stage %d: %s (%d landed, %d conflicted)\n", gi, r.Status, len(r.Landed), len(r.Conflicted))
	}
	return 0
}

// Projection only: never resolve a provider, role, Profile or catalog on reads.
func opDecorateLaneRoutes(op *operation.Operation) {
	for gi := range op.Stages {
		for li := range op.Stages[gi].Lanes {
			lane := &op.Stages[gi].Lanes[li]
			lane.RouteRevision = operation.RouteSelectionRevision(*lane)
			lane.RouteMode = operation.RouteModeResolvedAtDispatch
			if lane.AuthorizedRoute != nil {
				lane.RouteMode = lane.AuthorizedRoute.Mode
			}
		}
	}
}

func opFindLane(op *operation.Operation, id string) *operation.Lane {
	for gi := range op.Stages {
		for li := range op.Stages[gi].Lanes {
			if op.Stages[gi].Lanes[li].ID == id {
				return &op.Stages[gi].Lanes[li]
			}
		}
	}
	return nil
}

func opPrepareAuthorizationRoutes(op *operation.Operation) (map[string]*operation.AuthorizedRoute, error) {
	out := make(map[string]*operation.AuthorizedRoute)
	for _, stage := range op.Stages {
		for _, lane := range stage.Lanes {
			if lane.State != operation.LanePlanned {
				continue
			}
			project, err := opResolveRegistryProject(lane.Project)
			if err != nil {
				return nil, err
			}
			route, err := opCaptureLaneRoute(project, lane)
			if err != nil {
				return nil, fmt.Errorf("lane %s: %w", lane.ID, err)
			}
			out[lane.ID] = route
		}
	}
	return out, nil
}

func opCheckRouteBindings(op *operation.Operation, stageIndex int) error {
	if op.RouteVersion != operation.RouteVersion {
		return fmt.Errorf("operation route authorization is missing; create and review a new draft, never recapture on resume")
	}
	if err := op.Validate(); err != nil {
		return err
	}
	for gi, stage := range op.Stages {
		if stageIndex >= 0 && gi != stageIndex {
			continue
		}
		for _, lane := range stage.Lanes {
			if lane.State != operation.LanePlanned {
				continue
			}
			if lane.AuthorizedRoute == nil || (lane.AuthorizedRoute.ConfigurationSource != "manifest" && lane.AuthorizedRoute.ConfigurationSource != "registry_only_no_manifest") || lane.RouteRevision != operation.RouteSelectionRevision(lane) {
				return fmt.Errorf("lane %s route binding is missing or stale; create a new reviewed draft", lane.ID)
			}
			project, err := opResolveRegistryProject(lane.Project)
			if err != nil {
				return err
			}
			if lane.AuthorizedRoute.Mode == operation.RouteModeFrozen {
				if _, err := opRevalidateLaneRoute(project, lane.AuthorizedRoute); err != nil {
					return fmt.Errorf("lane %s: %w", lane.ID, err)
				}
			} else if err := opValidateRouteAgent(lane.AuthorizedRoute.Binding.Agent); err != nil {
				return fmt.Errorf("lane %s: %w", lane.ID, err)
			}
		}
	}
	return nil
}

func opStatusRoutes(op *operation.Operation) []map[string]any {
	out := make([]map[string]any, 0)
	for _, st := range op.Stages {
		for _, lane := range st.Lanes {
			agent, model, account, mode := lane.Agent, lane.Model, lane.Account, operation.RouteModeResolvedAtDispatch
			configSource := "unresolved"
			if lane.AuthorizedRoute != nil {
				mode = lane.AuthorizedRoute.Mode
				configSource = lane.AuthorizedRoute.ConfigurationSource
				if configSource == "" {
					configSource = "unknown"
				}
				if mode == operation.RouteModeFrozen {
					agent, model, account = lane.AuthorizedRoute.Binding.Agent, lane.AuthorizedRoute.Binding.Model, lane.AuthorizedRoute.Binding.Account
				}
			}
			out = append(out, map[string]any{"lane_id": lane.ID, "stage_index": st.Index, "project": lane.Project, "mission_ref": lane.MissionRef, "agent": agent, "model": model, "account": account, "mode": mode, "configuration_source": configSource, "editable": op.Status == operation.StatusDraft && lane.State == operation.LanePlanned && operation.DeriveStageStatus(&st) == operation.StagePending && (agent == "" || opRouteEditable(strings.ToLower(agent))), "route_revision": operation.RouteSelectionRevision(lane), "authorized_route": lane.AuthorizedRoute, "route_escalation_refusals": lane.RouteEscalationRefusals})
		}
	}
	return out
}

func opAdjustRoute(cmd *cobra.Command, original *operation.Operation) int {
	id, _ := cmd.Flags().GetString("lane")
	expected, _ := cmd.Flags().GetString("if-route-revision")
	if strings.TrimSpace(id) == "" {
		return opError(cmd, fmt.Errorf("route edit requires an exact --lane ID"))
	}
	if strings.TrimSpace(expected) == "" {
		return opError(cmd, fmt.Errorf("route edit requires --if-route-revision from the current draft"))
	}
	if !cmd.Flags().Changed("agent") && !cmd.Flags().Changed("model") && !cmd.Flags().Changed("account") {
		return opError(cmd, fmt.Errorf("route edit requires at least one agent, model or account choice"))
	}
	err := operation.Open().Update(original.ID, func(op *operation.Operation) error {
		if op.Status != operation.StatusDraft {
			return fmt.Errorf("route edit requires a draft Operation; authorized routes require a new reviewed draft")
		}
		for gi := range op.Stages {
			for li := range op.Stages[gi].Lanes {
				lane := &op.Stages[gi].Lanes[li]
				if lane.ID != id {
					continue
				}
				if lane.State != operation.LanePlanned {
					return fmt.Errorf("route edit requires a planned lane")
				}
				if operation.DeriveStageStatus(&op.Stages[gi]) != operation.StagePending {
					return fmt.Errorf("route edit requires a pending stage")
				}
				if expected != operation.RouteSelectionRevision(*lane) {
					return fmt.Errorf("route revision is stale; reload the current draft")
				}
				if cmd.Flags().Changed("agent") {
					lane.Agent, _ = cmd.Flags().GetString("agent")
					lane.Agent = strings.ToLower(strings.TrimSpace(lane.Agent))
				}
				if cmd.Flags().Changed("model") {
					lane.Model, _ = cmd.Flags().GetString("model")
					lane.Model = strings.TrimSpace(lane.Model)
				}
				if cmd.Flags().Changed("account") {
					lane.Account, _ = cmd.Flags().GetString("account")
					lane.Account = strings.TrimSpace(lane.Account)
				}
				project, err := opResolveRegistryProject(lane.Project)
				if err != nil {
					return err
				}
				checked, err := opCaptureLaneRoute(project, *lane)
				if err != nil {
					return err
				}
				if checked.Mode != operation.RouteModeFrozen {
					return fmt.Errorf("route agent is not editable in v1; other agents remain resolved at dispatch")
				}
				lane.RouteRevision = operation.RouteSelectionRevision(*lane)
				op.AppendEvent(operation.Event{Kind: operation.EventLaneAdjusted, Actor: "owner", At: time.Now(), Detail: fmt.Sprintf("lane %s route edited", id)})
				return nil
			}
		}
		return fmt.Errorf("route lane %s not found", id)
	})
	if err != nil {
		return opError(cmd, err)
	}
	saved, err := operation.Open().Load(original.ID)
	if err != nil {
		return opError(cmd, err)
	}
	opDecorateLaneRoutes(saved)
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "operation", saved)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Operation %s draft route saved; review with op show before authorizing.\n", saved.ID)
	return 0
}

func opLaneCapFlags(cmd *cobra.Command) (caps operation.Caps, err error) {
	if cmd.Flags().Changed("lane-max-usd") {
		usd, _ := cmd.Flags().GetFloat64("lane-max-usd")
		caps.MaxBudgetUSD, err = validateRunBudgetUSD("--lane-max-usd", usd)
		if err != nil {
			return caps, err
		}
	}
	if cmd.Flags().Changed("lane-max-turns") {
		caps.MaxTurns, _ = cmd.Flags().GetInt("lane-max-turns")
		if caps.MaxTurns < 1 || caps.MaxTurns > autopilot.DefaultMaxTurns {
			return caps, fmt.Errorf("--lane-max-turns must be between 1 and %d", autopilot.DefaultMaxTurns)
		}
	}
	return caps, nil
}

func opAdjustLaneCaps(cmd *cobra.Command, original *operation.Operation, caps operation.Caps) int {
	laneID, _ := cmd.Flags().GetString("lane")
	if laneID == "" {
		return opError(cmd, fmt.Errorf("op adjust: lane caps require --lane ID or --add-lane"))
	}
	for _, flag := range []string{"drop-lane", "add-lane", "stage-index", "agent", "model", "account", "if-route-revision"} {
		if cmd.Flags().Changed(flag) {
			return opError(cmd, fmt.Errorf("op adjust: lane caps cannot be combined with --%s", flag))
		}
	}
	err := operation.Open().Update(original.ID, func(op *operation.Operation) error {
		if op.Status != operation.StatusDraft {
			return fmt.Errorf("op %s: lane caps can only be edited before authorization", op.ID)
		}
		for si := range op.Stages {
			for li := range op.Stages[si].Lanes {
				lane := &op.Stages[si].Lanes[li]
				if lane.ID != laneID {
					continue
				}
				if lane.State != operation.LanePlanned || lane.RunID != "" {
					return fmt.Errorf("lane %s is no longer pending", laneID)
				}
				if caps.MaxTurns > 0 {
					lane.MaxTurns = caps.MaxTurns
				}
				if caps.MaxBudgetUSD > 0 {
					lane.MaxBudgetUSD = caps.MaxBudgetUSD
				}
				op.AppendEvent(operation.Event{At: time.Now(), Kind: operation.EventLaneAdjusted, StageIndex: &si,
					Detail: fmt.Sprintf("lane %s caps updated", laneID), Actor: "owner"})
				return nil
			}
		}
		return fmt.Errorf("unknown lane %q", laneID)
	})
	if err != nil {
		return opError(cmd, err)
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "operation", map[string]any{"id": original.ID, "updated_lane": laneID})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "commandem: %s: updated caps for lane %s.\n", original.ID, laneID)
	return 0
}
