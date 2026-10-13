package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// queueTimeline renders run OBSERVABILITY (phase 382, the CLI/SSH twin of the
// app Run view): a run's lifecycle joined with its receipt -- decompose ->
// worker lanes (turns, cost, verify-fails, the phase-383 branch grade) ->
// outcome. With a run-id it shows that run's detail; bare, it groups recent
// runs by swarm, falling back to dispatch kind for unstamped history. All
// data already exists (agents.json phases + receipts.jsonl); this just draws
// it. --json for the machine twin.
func queueTimeline(runID string, jsonOut bool, swarmIDs ...string) int {
	st, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	runsP := st.ListRuns()
	runs := make([]agents.AgentRun, 0, len(runsP))
	for _, rp := range runsP {
		if rp != nil && matchesSwarmFacet(rp.SwarmID, swarmIDs) {
			runs = append(runs, *rp)
		}
	}
	receipts, _ := agents.RecentReceipts(200)
	byRun := map[string]agents.Receipt{}
	for _, r := range receipts {
		if r.RunID != "" {
			byRun[r.RunID] = r
		}
	}

	if runID != "" {
		var run *agents.AgentRun
		for i := range runs {
			if runs[i].RunID == runID {
				run = &runs[i]
				break
			}
		}
		if run == nil {
			fmt.Fprintf(os.Stderr, "commandem: no run %q in the queue.\n", runID)
			return 1
		}
		rc := byRun[runID]
		bus := busEventsFor(*run, a2a.Ledger(200))
		if jsonOut {
			return emitJSON(map[string]any{"run": run, "receipt": rc, "bus": bus})
		}
		fmt.Print(runTimelineDetail(*run, rc))
		fmt.Print(busLines(bus))
		return 0
	}

	// Bare: preserve the JSON envelope; text lanes use stamped swarm identity.
	if jsonOut {
		type row struct {
			Run     agents.AgentRun `json:"run"`
			Receipt agents.Receipt  `json:"receipt"`
		}
		out := make([]row, 0, len(runs))
		for _, r := range runs {
			out = append(out, row{Run: r, Receipt: byRun[r.RunID]})
		}
		// Phase 388.6: recent bus events ride along (additive) so the app's
		// timeline can draw the A2A lane next to the run lanes.
		return emitJSON(map[string]any{"timeline": out, "bus": a2a.Ledger(20)})
	}
	if len(runs) == 0 {
		fmt.Println("commandem: no runs to time-line (queue is empty).")
		return 0
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].EnqueuedAt.After(runs[j].EnqueuedAt) })
	lanes := map[string][]agents.AgentRun{}
	labels := map[string]string{}
	records, _ := swarm.Open().List()
	byID := map[string]*swarm.Swarm{}
	for _, s := range records {
		byID[s.ID] = s
	}
	var order []string
	for _, r := range runs {
		k := string(r.Kind)
		if k == "" {
			k = "single"
		}
		label := k
		if r.SwarmID != "" {
			k = "swarm:" + r.SwarmID
			label = r.SwarmID
			if s := byID[r.SwarmID]; s != nil {
				if s.Name != "" {
					// Names need not be unique; a short id keeps two
					// same-named swarms' lanes distinguishable.
					short := r.SwarmID
					if len(short) > 10 {
						short = short[len(short)-6:]
					}
					label = s.Name + " " + short
				}
				if s.Origin != "" {
					label += " (" + string(s.Origin) + ")"
				}
			}
		} else {
			k = "kind:" + k
		}
		labels[k] = label
		if _, ok := lanes[k]; !ok {
			order = append(order, k)
		}
		lanes[k] = append(lanes[k], r)
	}
	fmt.Println("Run timeline (newest first) -- `queue --timeline <run-id>` for detail:")
	for _, k := range order {
		fmt.Printf("\n%s lanes:\n", labels[k])
		for _, r := range lanes[k] {
			fmt.Println("  " + runTimelineLine(r, byRun[r.RunID]))
		}
	}
	return 0
}

// runTimelineLine is a compact one-line lane summary (pure; unit-tested).
func runTimelineLine(r agents.AgentRun, rc agents.Receipt) string {
	dur := runDuration(r, rc)
	turns := rc.Turns
	badge := gradeBadge(rc.Graded)
	vf := ""
	if rc.VerifyFails > 0 {
		vf = fmt.Sprintf(" %d↺verify", rc.VerifyFails)
	}
	cost := ""
	if rc.CostUSD > 0 {
		cost = fmt.Sprintf(" $%.2f", rc.CostUSD)
	}
	return fmt.Sprintf("%-14s %-16s %-11s %5s %2dt%s%s%s",
		shortRunID(r.RunID), truncTask(r.Project, 16), string(r.Phase), dur, turns, cost, vf, badge)
}

// runTimelineDetail is the multi-line per-run view (pure; unit-tested).
func runTimelineDetail(r agents.AgentRun, rc agents.Receipt) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Run %s  (%s", r.RunID, r.Project)
	if r.Kind != "" {
		fmt.Fprintf(&b, " · %s", r.Kind)
	}
	fmt.Fprintf(&b, ")\n")
	fmt.Fprintf(&b, "  task:   %s\n", r.Task)
	fmt.Fprintf(&b, "  phase:  %s\n", r.Phase)
	line := func(label string, t time.Time) {
		if !t.IsZero() {
			fmt.Fprintf(&b, "  %-7s %s\n", label+":", t.Local().Format("01-02 15:04:05"))
		}
	}
	line("queued", r.EnqueuedAt)
	line("started", r.StartedAt)
	line("ended", r.EndedAt)
	if d := runDuration(r, rc); d != "" {
		fmt.Fprintf(&b, "  dur:    %s\n", d)
	}
	if rc.Turns > 0 || rc.CostUSD > 0 {
		fmt.Fprintf(&b, "  work:   %d turns · $%.2f", rc.Turns, rc.CostUSD)
		if rc.VerifyFails > 0 {
			fmt.Fprintf(&b, " · %d verify-rejects", rc.VerifyFails)
		}
		fmt.Fprintln(&b)
	}
	if r.WorktreeBranch != "" || rc.Branch != "" {
		br := r.WorktreeBranch
		if br == "" {
			br = rc.Branch
		}
		fmt.Fprintf(&b, "  branch: %s%s\n", br, gradeBadge(rc.Graded))
		if rc.Graded == "fail" && rc.GradeDetail != "" {
			fmt.Fprintf(&b, "          check output: %s\n", rc.GradeDetail)
		}
	}
	if r.Err != "" {
		fmt.Fprintf(&b, "  error:  %s\n", r.Err)
	}
	return b.String()
}

// busEventsFor joins the A2A bus ledger onto one run (phase 388.6): events
// addressed to the run's PROJECT whose timestamp falls inside the run's
// [started, ended] window (with slack for staging just before launch). The
// ledger is project-keyed, not run-keyed -- delivery targets whatever run is
// live for the project -- so the window join is the honest correlation, and
// it is labeled as such in the render. Pure over injected events, testable.
func busEventsFor(r agents.AgentRun, ledger []a2a.LedgerEntry) []a2a.LedgerEntry {
	if r.StartedAt.IsZero() {
		return nil
	}
	start := r.StartedAt.Add(-15 * time.Minute) // staging usually precedes launch
	end := r.EndedAt
	if end.IsZero() {
		end = time.Now()
	}
	var out []a2a.LedgerEntry
	for _, e := range ledger {
		if e.ToProject != r.Project {
			continue
		}
		if e.TS.Before(start) || e.TS.After(end.Add(time.Minute)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func busLines(events []a2a.LedgerEntry) string {
	if len(events) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  bus:    %d A2A event(s) in this run's window (project-keyed join)\n", len(events))
	for _, e := range events {
		from := e.FromProject
		if from == "" {
			from = "operator"
		}
		fmt.Fprintf(&b, "          %s  %-9s from %s\n", e.TS.Local().Format("15:04:05"), e.Event, from)
	}
	return b.String()
}

func runDuration(r agents.AgentRun, rc agents.Receipt) string {
	if rc.DurationS > 0 {
		return fmt.Sprintf("%ds", rc.DurationS)
	}
	if !r.StartedAt.IsZero() {
		end := r.EndedAt
		if end.IsZero() {
			end = time.Now()
		}
		if s := int(end.Sub(r.StartedAt).Seconds()); s > 0 {
			return fmt.Sprintf("%ds", s)
		}
	}
	return ""
}

func gradeBadge(g string) string {
	switch g {
	case "pass":
		return "  ✓check"
	case "fail":
		return "  ✗check-FAILED"
	}
	return ""
}

func shortRunID(id string) string {
	if len(id) > 14 {
		return id[len(id)-14:]
	}
	return id
}
