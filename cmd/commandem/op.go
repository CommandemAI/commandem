package main

// op.go is the P2 CLI surface over internal/operation: the durable record +
// pure planner Mission 850 P1 shipped. `op plan` wires the planner to real
// registry/roadmap/quota data (opsource.go); `op start` VALIDATES and
// PERSISTS an approved plan (draft -> scheduled) but dispatches nothing --
// that is P3's job, same as the original design's `campaign start --execute`
// split between authorization and execution. Every other action
// (ls/show/status/report/pause/resume/stop) is a thin read or a promptless
// state transition over the Store, mirroring `swarm.go`'s action-map shape
// exactly (ls [default]/show/report), so the two durable-record verbs stay
// recognizably siblings.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/operation"
)

type opAction struct {
	run       func(cmd *cobra.Command, args []string) int
	selfGated bool
	usage     string
}

var opActions = map[string]opAction{}

func init() {
	opActions["plan"] = opAction{run: opPlan, usage: "op plan [--tag T] [--budget USD] [--window week|<Nd>] [--stage] [--json]"}
	opActions["start"] = opAction{run: opStart, selfGated: true, usage: "op start <op> [--yes] [--json]"}
	opActions["ls"] = opAction{run: opList, usage: "op [ls] [-n N] [--all] [--json]"}
	opActions["show"] = opAction{run: opShow, usage: "op show <op> [--json]"}
	opActions["status"] = opAction{run: opStatusCmd, usage: "op status <op> [--json]"}
	opActions["report"] = opAction{run: opReport, usage: "op report <op> [--json|--md]"}
	opActions["pause"] = opAction{run: opPause, selfGated: true, usage: "op pause <op>"}
	opActions["resume"] = opAction{run: opResume, selfGated: true, usage: "op resume <op>"}
	opActions["stop"] = opAction{run: opStop, usage: "op stop <op>"} // a brake: never self-gated, mirrors `swarm stop`/`kill`
	opActions["adjust"] = opAction{run: opAdjust, selfGated: true, usage: "op adjust <op> ..."}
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

func opJSON(cmd *cobra.Command, key string, value any) int {
	data, err := json.Marshal(map[string]any{key: value})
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
	avgCost, _ := cmd.Flags().GetFloat64("avg-cost")
	runsPerWeek, _ := cmd.Flags().GetInt("runs-per-week")
	fanout, _ := cmd.Flags().GetInt("fanout")
	budget, _ := cmd.Flags().GetFloat64("budget")
	window, _ := cmd.Flags().GetString("window")
	name, _ := cmd.Flags().GetString("name")
	stage, _ := cmd.Flags().GetBool("stage")
	asJSON, _ := cmd.Flags().GetBool("json")

	candidates, err := opCandidates(tag, avgCost)
	if err != nil {
		return opError(cmd, err)
	}
	now := time.Now()
	in := operation.PlanInput{
		Name: name, Week: opWindowLabel(window, now),
		Candidates: candidates, Budgets: opBudgets(runsPerWeek),
		RunsPerWindow: runsPerWeek, Fanout: fanout, Now: now,
	}
	pr := operation.Plan(in)
	if budget > 0 {
		pr.Operation.TotalBudgetUSD = budget
	}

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
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "operation", o)
	}
	fmt.Fprint(cmd.OutOrStdout(), operation.Render(operation.PlanResult{Operation: o}))
	return 0
}

func opStatusCmd(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "status")
	if o == nil {
		return code
	}
	status := operation.Derive(o, time.Now())
	stages := operation.StageDisplayStatuses(o)
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "status", map[string]any{"id": o.ID, "status": status, "stages": stages, "ready_stages": operation.ReadyStages(o)})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", o.ID, status)
	for i, s := range stages {
		fmt.Fprintf(cmd.OutOrStdout(), "  stage %d: %s\n", i, s)
	}
	return 0
}

// opReport is intentionally thin in P2: there is no integrator or dispatch
// yet, so the only real evidence a report can show is the record itself --
// its stages, lanes, and derived status. It will grow a `swarm.BuildReport`
// -shaped section per stage once P3 (dispatch) and the integrator exist, the
// same way `swarm report` grew from `swarm show` once workers existed to
// report on.
func opReport(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "report")
	if o == nil {
		return code
	}
	o.Status = operation.Derive(o, time.Now())
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return opJSON(cmd, "report", o)
	}
	fmt.Fprint(cmd.OutOrStdout(), operation.Render(operation.PlanResult{Operation: o}))
	return 0
}

// opStart is the ONE authorization event (docs/design-operation-runner.md
// section 6.5, carried into P2 unchanged in intent): it confirms once
// (unless --yes), then VALIDATES (Store.Update's own schema-ceiling +
// Validate() checks) and PERSISTS the draft as scheduled. It dispatches
// NOTHING -- P3 is what wires a scheduler to a `scheduled` record.
func opStart(cmd *cobra.Command, args []string) int {
	o, code := opResolve(cmd, args, "start")
	if o == nil {
		return code
	}
	if o.Status != operation.StatusDraft {
		return opError(cmd, fmt.Errorf("op %s is %s, not draft; nothing to start", o.ID, o.Status))
	}
	yes, _ := cmd.Flags().GetBool("yes")
	asJSON, _ := cmd.Flags().GetBool("json")
	if !yes {
		fmt.Fprintf(cmd.OutOrStdout(), "Authorize %s (%d lane(s) in %d stage(s), up to $%.2f)? This validates and persists the plan; nothing dispatches yet (P3).\n[y/N] ", o.ID, o.LaneCount(), len(o.Stages), o.TotalBudgetUSD)
		line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(cmd.OutOrStdout(), "Aborted.")
			return 0
		}
	}
	now := time.Now()
	err := operation.Open().Update(o.ID, func(op *operation.Operation) error {
		if op.Status != operation.StatusDraft {
			return fmt.Errorf("op %s is %s, not draft; nothing to start", op.ID, op.Status)
		}
		op.Status = operation.StatusScheduled
		op.AppendEvent(operation.Event{At: now, Kind: operation.EventAuthorized, Actor: "owner"})
		return nil
	})
	if err != nil {
		return opError(cmd, err)
	}
	if asJSON {
		return opJSON(cmd, "operation", map[string]any{"id": o.ID, "status": operation.StatusScheduled})
	}
	fmt.Fprintf(cmd.OutOrStdout(), "commandem: %s authorized (scheduled). Dispatch lands in a later phase; nothing runs yet.\n", o.ID)
	return 0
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

// opStop is a BRAKE, never self-gated (docs/design-operation-runner.md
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

// opAdjust is a named stub: changing a RUNNING op (reroute a stage,
// re-budget, swap an account) needs the P3 scheduler to exist first. It
// errors rather than silently no-op'ing so a caller never mistakes "not
// implemented" for "nothing to adjust".
func opAdjust(cmd *cobra.Command, args []string) int {
	return opError(cmd, fmt.Errorf("op adjust is not implemented yet (P3)"))
}
