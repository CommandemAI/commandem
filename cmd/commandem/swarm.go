package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/spf13/cobra"
)

// Later units register controls/templates in their own init functions, keeping
// flag registration and the unattended/plugin guard in one place.
type swarmAction struct {
	run       func(cmd *cobra.Command, args []string) int
	selfGated bool
	usage     string
}

var swarmActions = map[string]swarmAction{}

func init() {
	swarmActions["ls"] = swarmAction{run: swarmList, usage: "swarm [ls] [-n N] [--all] [--json]"}
	swarmActions["show"] = swarmAction{run: swarmShow, usage: "swarm show <swarm> [--json]"}
	swarmActions["report"] = swarmAction{run: swarmReport, usage: "swarm report <swarm> [--json|--md]"}
}

func cmdSwarm(cmd *cobra.Command, args []string) int {
	action := "ls"
	if len(args) > 0 {
		action, args = args[0], args[1:]
	}
	entry, ok := swarmActions[action]
	if !ok {
		names := make([]string, 0, len(swarmActions))
		for name := range swarmActions {
			names = append(names, name)
		}
		sort.Strings(names)
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: unknown swarm action %q; known actions: %s\n", action, strings.Join(names, ", "))
		return 2
	}
	if entry.selfGated && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: swarm %s is refused inside an unattended agent or plugin invocation\n", action)
		return 1
	}
	return entry.run(cmd, args)
}

func swarmLauncherAlive(s *swarm.Swarm) bool {
	return s.Launcher != nil && s.Launcher.ProcStarted != "" && agents.ProcLstart(s.Launcher.PID) == s.Launcher.ProcStarted
}

func swarmError(cmd *cobra.Command, err error) int {
	fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %v\n", err)
	return 1
}
func swarmJSON(cmd *cobra.Command, key string, value any) int {
	// Marshal before writing so even encoding errors leave stdout clean.
	data, err := json.Marshal(map[string]any{key: value})
	if err != nil {
		return swarmError(cmd, fmt.Errorf("encode swarm response: %w", err))
	}
	if _, err = fmt.Fprintln(cmd.OutOrStdout(), string(data)); err != nil {
		return swarmError(cmd, fmt.Errorf("write swarm response: %w", err))
	}
	return 0
}
func swarmUsage(cmd *cobra.Command, action string) int {
	fmt.Fprintln(cmd.ErrOrStderr(), "commandem: usage: "+swarmActions[action].usage)
	return 2
}

type swarmListRow struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Origin       swarm.Origin       `json:"origin"`
	Status       swarm.Status       `json:"status"`
	Verdict      swarm.Verdict      `json:"verdict"`
	WorkerCounts swarm.ReportTotals `json:"worker_counts"`
	CreatedAt    time.Time          `json:"created_at"`
	EndedAt      *time.Time         `json:"ended_at,omitempty"`
	Goal         string             `json:"goal"`
}

// Reads are shared by all views. Receipt failures are surfaced rather than
// silently turning missing evidence into zero totals or a successful verdict.
func swarmReadEvidence() (*agents.Store, []agents.AgentRun, []agents.Receipt, error) {
	store, err := agents.LoadStore()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load swarm runs: %w", err)
	}
	runs := []agents.AgentRun{}
	for _, run := range store.ListRuns() {
		runs = append(runs, *run)
	}
	receipts, err := agents.RecentReceipts(500)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load swarm receipts: %w", err)
	}
	return store, runs, receipts, nil
}
func swarmReceipts(id string, receipts []agents.Receipt) []agents.Receipt {
	result := []agents.Receipt{}
	for _, r := range receipts {
		if r.SwarmID == id {
			result = append(result, r)
		}
	}
	return result
}

func swarmList(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		return swarmUsage(cmd, "ls")
	}
	n, _ := cmd.Flags().GetInt("n")
	all, _ := cmd.Flags().GetBool("all")
	asJSON, _ := cmd.Flags().GetBool("json")
	if n < 0 {
		return swarmError(cmd, fmt.Errorf("swarm ls: -n must be non-negative"))
	}
	records, err := swarm.Open().List()
	if err != nil {
		return swarmError(cmd, err)
	}
	if !all && n > 0 && len(records) > n {
		records = records[:n]
	}
	_, runs, receipts, err := swarmReadEvidence()
	if err != nil {
		return swarmError(cmd, err)
	}
	rows := make([]swarmListRow, 0, len(records))
	for _, s := range records {
		rows = append(rows, swarmListRowFor(s, runs, receipts))
	}
	if asJSON {
		return swarmJSON(cmd, "swarms", rows)
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tORIGIN\tSTATUS\tVERDICT\tPASS/FAIL/PENDING\tCREATED\tGOAL")
	for _, r := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d/%d/%d\t%s\t%s\n", r.ID, swarmSingleLine(r.Name), r.Origin, r.Status, r.Verdict, r.WorkerCounts.Passed, r.WorkerCounts.Failed, r.WorkerCounts.Pending, r.CreatedAt.Format(time.RFC3339), swarmSingleLine(r.Goal))
	}
	if err := w.Flush(); err != nil {
		return swarmError(cmd, err)
	}
	return 0
}

// swarmListRowFor is one `swarm ls` row, shared with the MCP commandem_swarms
// tool. Status and verdict come from ONE derivation (the report's joined
// view), so a row can never pair one source's status with another's verdict.
func swarmListRowFor(s *swarm.Swarm, runs []agents.AgentRun, receipts []agents.Receipt) swarmListRow {
	r := swarm.BuildReport(s, runs, swarmReceipts(s.ID, receipts), swarmLauncherAlive(s))
	return swarmListRow{ID: s.ID, Name: s.Name, Origin: s.Origin, Status: r.Status, Verdict: r.Verdict, WorkerCounts: r.Totals, CreatedAt: s.CreatedAt, EndedAt: s.EndedAt, Goal: swarmGoalCut(s.Goal)}
}

// swarmGoalMaxRunes bounds the goal a list row carries.
const swarmGoalMaxRunes = 280

// swarmGoalCut keeps at most swarmGoalMaxRunes runes, never splitting one. A
// caller that redacts must redact BEFORE cutting: cutting first can leave a
// credential straddling the boundary too short for its pattern to match.
func swarmGoalCut(goal string) string {
	r := []rune(goal)
	if len(r) > swarmGoalMaxRunes {
		r = r[:swarmGoalMaxRunes]
	}
	return string(r)
}

func swarmSingleLine(s string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "—", "-")
}

func swarmReadReport(ref string) (*swarm.Swarm, swarm.Report, error) {
	s, err := swarm.Open().Resolve(ref)
	if err != nil {
		return nil, swarm.Report{}, err
	}
	_, runs, receipts, err := swarmReadEvidence()
	if err != nil {
		return nil, swarm.Report{}, err
	}
	r := swarm.BuildReport(s, runs, swarmReceipts(s.ID, receipts), swarmLauncherAlive(s))
	s.Status = r.Status // the derived status, never the cached one
	return s, r, nil
}
func swarmShow(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		return swarmUsage(cmd, "show")
	}
	s, r, err := swarmReadReport(args[0])
	if err != nil {
		return swarmError(cmd, err)
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return swarmJSON(cmd, "swarm", struct {
			*swarm.Swarm
			Verdict     swarm.Verdict        `json:"verdict"`
			LiveWorkers []swarm.ReportWorker `json:"live_workers"`
		}{s, r.Verdict, r.Workers})
	}
	fmt.Fprint(cmd.OutOrStdout(), r.Text())
	return 0
}
func swarmReport(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		return swarmUsage(cmd, "report")
	}
	_, r, err := swarmReadReport(args[0])
	if err != nil {
		return swarmError(cmd, err)
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	md, _ := cmd.Flags().GetBool("md")
	if asJSON {
		return swarmJSON(cmd, "report", r)
	}
	if md {
		fmt.Fprint(cmd.OutOrStdout(), r.Markdown())
	} else {
		fmt.Fprint(cmd.OutOrStdout(), r.Text())
	}
	return 0
}
