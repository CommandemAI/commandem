package swarm

import (
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Report is a pure, point-in-time view. Outcome snapshots keep old reports
// meaningful after the bounded receipt log rolls over.
type Report struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Origin        Origin         `json:"origin"`
	Template      *TemplateRef   `json:"template,omitempty"`
	Goal          string         `json:"goal"`
	Status        Status         `json:"status"`
	Verdict       Verdict        `json:"verdict"`
	CreatedAt     time.Time      `json:"created_at"`
	EndedAt       *time.Time     `json:"ended_at,omitempty"`
	WallTimeS     int            `json:"wall_time_s"`
	PlanRevision  string         `json:"plan_revision,omitempty"`
	StopRequested *time.Time     `json:"stop_requested,omitempty"`
	Notes         []string       `json:"notes"`
	Totals        ReportTotals   `json:"totals"`
	Workers       []ReportWorker `json:"workers"`
	Items         []string       `json:"items"`
	Synthesis     string         `json:"synthesis,omitempty"`
	Events        []Event        `json:"events"`
}

type ReportTotals struct {
	ByState  map[WorkerState]int `json:"by_state"`
	ByPhase  map[string]int      `json:"by_phase"`
	Passed   int                 `json:"passed"`
	Failed   int                 `json:"failed"`
	Killed   int                 `json:"killed"`
	Pending  int                 `json:"pending"`
	Removed  int                 `json:"removed"`
	Ungraded int                 `json:"ungraded"`
	// Unverified counts launched workers whose run is done but with no
	// recorded evidence of an accepted completion (no outcome snapshot, no
	// stop reason): neither a pass nor a proven failure.
	Unverified int     `json:"unverified"`
	CostUSD    float64 `json:"cost_usd"`
	CostLabel  string  `json:"cost_label"`
	Turns      int     `json:"turns"`
	InTokens   int64   `json:"in_tokens"`
	OutTokens  int64   `json:"out_tokens"`
	DurationS  int     `json:"duration_s"`
}

// ReportWorker embeds the routing/roster fields and the chosen outcome data.
// Phase is overridden with the live phase when a run is still available.
type ReportWorker struct {
	Worker
	Outcome
	Passed     bool `json:"passed"`
	Ungraded   bool `json:"ungraded"`
	Unverified bool `json:"unverified"`
}

// BuildReport does no IO and never consults a clock. Wall time is bounded by
// recorded endpoints, so repeated reports of the same evidence are identical.
func BuildReport(s *Swarm, runs []agents.AgentRun, receipts []agents.Receipt, launcherAlive bool) Report {
	runByID := make(map[string]agents.AgentRun, len(runs))
	for _, run := range runs {
		if run.RunID != "" {
			runByID[run.RunID] = run
		}
	}
	receiptByID := make(map[string]agents.Receipt, len(receipts))
	for _, receipt := range receipts {
		if receipt.RunID == "" {
			continue
		}
		old, ok := receiptByID[receipt.RunID]
		if !ok || receipt.FinishedAt.After(old.FinishedAt) {
			receiptByID[receipt.RunID] = receipt
		}
	}
	lookup := func(id string) (string, bool) { run, ok := runByID[id]; return string(run.Phase), ok }
	// Enrich a copy, never persist derived data or mutate the caller's record.
	joined := *s
	joined.Workers = append([]Worker(nil), s.Workers...)
	for i := range joined.Workers {
		w := &joined.Workers[i]
		run, hasRun := runByID[w.RunID]
		receipt, hasReceipt := receiptByID[w.RunID]
		if w.Outcome == nil && (hasRun || hasReceipt) {
			o := Outcome{Phase: string(run.Phase), Reason: run.Reason, Err: run.Err, InTokens: run.InTokens, OutTokens: run.OutTokens, FinishedAt: run.EndedAt}
			if !run.StartedAt.IsZero() && run.EndedAt.After(run.StartedAt) {
				o.DurationS = int(run.EndedAt.Sub(run.StartedAt).Seconds())
			}
			if hasReceipt {
				if receipt.Reason != "" {
					o.Reason = receipt.Reason
				}
				o.CostUSD = receipt.CostUSD
				o.Turns = receipt.Turns
				o.DurationS = receipt.DurationS
				o.InTokens = receipt.InTokens
				o.OutTokens = receipt.OutTokens
				o.Graded = receipt.Graded
				o.GradeDetail = receipt.GradeDetail
				o.DiffStat = receipt.DiffStat
				o.VerifyFails = receipt.VerifyFails
				o.VacuousVerify = receipt.VacuousVerify
				if !receipt.FinishedAt.IsZero() {
					o.FinishedAt = receipt.FinishedAt
				}
			}
			w.Outcome = &o
		}
		if w.Branch == "" {
			w.Branch = receipt.Branch
			if w.Branch == "" {
				w.Branch = run.WorktreeBranch
			}
		}
		if w.Verify == "" {
			w.Verify = s.Verify
			if w.Verify == "" {
				w.Verify = run.VerifyCmd
			}
		}
	}
	r := Report{ID: s.ID, Name: s.Name, Origin: s.Origin, Template: s.Template, Goal: s.Goal, CreatedAt: s.CreatedAt, EndedAt: s.EndedAt, PlanRevision: s.PlanRevision, StopRequested: s.StopRequested, Synthesis: s.Synthesis, Notes: []string{}, Items: []string{}, Workers: []ReportWorker{}, Events: []Event{}, Totals: ReportTotals{CostLabel: "estimate", ByState: map[WorkerState]int{WorkerPending: 0, WorkerLaunched: 0, WorkerRemoved: 0}, ByPhase: map[string]int{}}}
	r.Status = Derive(&joined, lookup, launcherAlive)
	r.Verdict = ComputeVerdict(&joined, r.Status, lookup)
	if s.StopRequested != nil {
		r.Notes = append(r.Notes, "Stop requested at "+s.StopRequested.Format(time.RFC3339))
	}
	if r.Status == StatusAbandoned {
		r.Notes = append(r.Notes, "Launcher is gone; pending workers cannot start.")
	}
	latest := s.CreatedAt
	for _, w := range joined.Workers {
		row := ReportWorker{Worker: w}
		row.Task = reportSlice(w.Task, 280)
		if w.Outcome != nil {
			row.Outcome = *w.Outcome
		}
		// The outcome is flattened into the row; the nested copy would
		// repeat every field in each worker's JSON.
		row.Worker.Outcome = nil
		phase, terminal := workerPhase(w, lookup)
		row.Phase = phase
		row.Passed = WorkerPassed(w, phase)
		row.Ungraded = row.Passed && row.Graded == ""
		row.Unverified = w.State == WorkerLaunched && !row.Passed && phase == string(agents.Done) &&
			row.Reason == "" && row.Graded != "fail" && !row.VacuousVerify
		r.Totals.ByState[w.State]++
		switch w.State {
		case WorkerPending:
			r.Totals.Pending++
			if r.Status.Terminal() {
				r.Items = append(r.Items, w.ID+": pending worker never launched ("+string(r.Status)+")")
			}
		case WorkerRemoved:
			r.Totals.Removed++
		case WorkerLaunched:
			r.Totals.ByPhase[phase]++
			switch {
			case row.Passed:
				r.Totals.Passed++
			case phase == string(agents.Killed):
				r.Totals.Killed++
			case row.Unverified:
				r.Totals.Unverified++
				r.Items = append(r.Items, w.ID+": unverified: run finished with no recorded acceptance (no outcome snapshot or stop reason); check its receipt and branch")
			case terminal:
				r.Totals.Failed++
			}
		}
		if row.Ungraded {
			r.Totals.Ungraded++
		}
		r.Totals.CostUSD += row.CostUSD
		r.Totals.Turns += row.Turns
		r.Totals.InTokens += row.InTokens
		r.Totals.OutTokens += row.OutTokens
		r.Totals.DurationS += row.DurationS
		if row.FinishedAt.After(latest) {
			latest = row.FinishedAt
		}
		if row.VacuousVerify {
			r.Items = append(r.Items, w.ID+": vacuous verify accepted no changes")
		}
		if row.Graded == "fail" || (row.VerifyFails > 0 && !row.Passed) {
			r.Items = append(r.Items, fmt.Sprintf("%s: gate needs review (grade %s, verify failures %d)", w.ID, row.Graded, row.VerifyFails))
		}
		if strings.Contains(row.Reason, "budget") {
			r.Items = append(r.Items, w.ID+": budget stop: "+row.Reason)
		}
		if w.State == WorkerLaunched && terminal && !row.Passed && !row.Unverified && phase != string(agents.Killed) {
			r.Items = append(r.Items, w.ID+": undelivered work: "+row.Reason+" "+row.Err)
		}
		r.Workers = append(r.Workers, row)
	}
	// A later landed event resolves that worker's earlier merge conflict.
	conflicts := map[string]Event{}
	for _, event := range s.Events {
		switch event.Kind {
		case EventMergeConflict:
			conflicts[event.Worker] = event
		case EventMergeLanded:
			delete(conflicts, event.Worker)
		}
	}
	for _, event := range s.Events {
		if pending, ok := conflicts[event.Worker]; ok && pending == event {
			r.Items = append(r.Items, event.Worker+": unresolved merge: "+event.Detail)
			delete(conflicts, event.Worker)
		}
	}
	if s.EndedAt != nil {
		latest = *s.EndedAt
	}
	if latest.After(s.CreatedAt) {
		r.WallTimeS = int(latest.Sub(s.CreatedAt).Seconds())
	}
	start := len(s.Events) - 50
	if start < 0 {
		start = 0
	}
	r.Events = append(r.Events, s.Events[start:]...)
	return r
}

func reportSlice(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Text and Markdown expose the same evidence with format-specific headings.
func (r Report) Text() string     { return r.render(false) }
func (r Report) Markdown() string { return r.render(true) }
func (r Report) render(md bool) string {
	var b strings.Builder
	heading := func(title string) {
		fmt.Fprintln(&b)
		if md {
			b.WriteString("## ")
		}
		fmt.Fprintln(&b, title)
		fmt.Fprintln(&b)
	}
	name := r.Name
	if name == "" {
		name = r.ID
	}
	if md {
		b.WriteString("# ")
	}
	fmt.Fprintln(&b, name)
	fmt.Fprintf(&b, "\nID: %s\nOrigin: %s\nGoal: %s\nStatus: %s\nVerdict: %s\nWall time: %ds\nPlan revision: %s\n", r.ID, r.Origin, r.Goal, r.Status, r.Verdict, r.WallTimeS, r.PlanRevision)
	if r.Template != nil {
		fmt.Fprintf(&b, "Template: %s v%d (%s)\n", r.Template.Name, r.Template.Version, r.Template.Revision)
	}
	for _, note := range r.Notes {
		fmt.Fprintln(&b, note)
	}
	heading("Totals")
	t := r.Totals
	fmt.Fprintf(&b, "Passed: %d; failed: %d; killed: %d; unverified: %d; pending: %d; removed: %d; ungraded passes: %d\nCost (estimate): $%.4f; turns: %d; tokens: %d in / %d out; summed duration: %ds\n", t.Passed, t.Failed, t.Killed, t.Unverified, t.Pending, t.Removed, t.Ungraded, t.CostUSD, t.Turns, t.InTokens, t.OutTokens, t.DurationS)
	heading("Workers")
	for _, w := range r.Workers {
		route := w.Agent + "/" + w.Model
		if w.Effort != "" {
			route += "@" + w.Effort
		}
		grade := w.Graded
		if w.Ungraded {
			grade = "ungraded"
		}
		fmt.Fprintf(&b, "\n%s: %s (%s), %s / %s\nRole: %s; routing: %s; account: %s\nTask: %s\nGate: %s; verify failures: %d; grade: %s; passed: %t\nReason: %s; failure: %s; grade detail: %s\nCost (estimate): $%.4f; turns: %d; tokens: %d in / %d out; duration: %ds\nDiffstat: %s\nBranch: %s; run: %s\n", w.ID, w.Project, w.Surface, w.State, w.Phase, w.Role, route, w.Account, w.Task, w.Verify, w.VerifyFails, grade, w.Passed, w.Reason, w.Err, w.GradeDetail, w.CostUSD, w.Turns, w.InTokens, w.OutTokens, w.DurationS, w.DiffStat, w.Branch, w.RunID)
	}
	heading("Needs owner")
	if len(r.Items) == 0 {
		fmt.Fprintln(&b, "None.")
	}
	for _, item := range r.Items {
		fmt.Fprintln(&b, "- "+item)
	}
	if r.Synthesis != "" {
		heading("Synthesis")
		if md {
			fmt.Fprint(&b, "<details><summary>Integration output</summary>\n\n")
		}
		fmt.Fprintln(&b, reportSlice(r.Synthesis, 6000))
		if len([]rune(r.Synthesis)) > 6000 {
			fmt.Fprintln(&b, "(truncated; see --json)")
		}
		if md {
			fmt.Fprintln(&b, "</details>")
		}
	}
	heading("Events (last 50)")
	for _, event := range r.Events {
		fmt.Fprintf(&b, "- %s %s %s: %s (%s)\n", event.At.Format(time.RFC3339), event.Kind, event.Worker, event.Detail, event.Actor)
	}
	return strings.ReplaceAll(b.String(), "—", "-")
}
