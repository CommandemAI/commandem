// Package swarmmerge provides integration planning and explicit committed-source
// guards. BuildPlan does no IO: it neither executes gates nor certifies that
// supplied Git facts remain live.
package swarmmerge

import (
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// BranchFact is a caller's point-in-time observation, not live Git verification.
// GateRunnable and DiffKnown deliberately distinguish missing evidence from a
// nonempty command or a zero-line diff. Gate must match the report's Verify.
// ProjectCheck is a separately observed fallback, used only without Verify.
type BranchFact struct {
	Project              string `json:"project"`
	WorkerID             string `json:"worker_id"`
	Branch               string `json:"branch"`
	Head                 string `json:"head"`
	Gate                 string `json:"gate"`
	GateRunnable         bool   `json:"gate_runnable"`
	DiffKnown            bool   `json:"diff_known"`
	DiffLines            int64  `json:"diff_lines"`
	ProjectCheck         string `json:"project_check"`
	ProjectCheckRunnable bool   `json:"project_check_runnable"`
}

// Candidate contains scalar copies only; mutating a plan cannot change evidence.
type Candidate struct {
	Project   string `json:"project"`
	WorkerID  string `json:"worker_id"`
	Branch    string `json:"branch"`
	Head      string `json:"head"`
	Gate      string `json:"gate"`
	Grade     string `json:"grade"`
	DiffLines int64  `json:"diff_lines"`
}

type Exclusion struct {
	Project  string   `json:"project"`
	WorkerID string   `json:"worker_id"`
	Branch   string   `json:"branch"`
	Reasons  []string `json:"reasons"`
}

type Plan struct {
	Eligible []Candidate `json:"eligible"`
	Excluded []Exclusion `json:"excluded"`
	Findings []string    `json:"findings"`
}

// BuildPlan produces only a plan; execution, scratch rebase, gate and land are
// separate work. No command text is executed or parsed as a shell command here.
func BuildPlan(s *swarm.Swarm, runs []agents.AgentRun, receipts []agents.Receipt, facts []BranchFact) Plan {
	p := Plan{Eligible: []Candidate{}, Excluded: []Exclusion{}, Findings: []string{}}
	if s == nil {
		p.Findings = append(p.Findings, "missing_swarm")
		return p
	}
	// A future/invalid record is not evidence for an old planner to interpret.
	if s.SchemaVersion < 0 || s.SchemaVersion > swarm.CurrentSchemaVersion {
		p.Findings = append(p.Findings, "unsupported_schema")
		for _, w := range s.Workers {
			p.Excluded = append(p.Excluded, Exclusion{w.Project, w.ID, w.Branch, []string{"unsupported_schema"}})
		}
		sortPlan(&p)
		return p
	}
	safeRuns, safeReceipts, ambiguousRuns, ambiguousReceipts := unambiguousEvidence(runs, receipts)
	report := swarm.BuildReport(s, safeRuns, safeReceipts, false)
	type key struct{ project, value string }
	workers := make(map[string]int, len(report.Workers))
	branches := make(map[key]int, len(report.Workers))
	observations := make(map[key][]BranchFact, len(facts))
	for _, row := range report.Workers {
		workers[row.ID]++
		if strings.TrimSpace(row.Branch) != "" {
			branches[key{row.Project, row.Branch}]++
		}
	}
	for _, f := range facts {
		k := key{f.Project, f.WorkerID}
		observations[k] = append(observations[k], f)
	}
	for _, row := range report.Workers {
		reasons := []string{}
		if ambiguousRuns[row.RunID] {
			reasons = append(reasons, "ambiguous_run")
		}
		if ambiguousReceipts[row.RunID] {
			reasons = append(reasons, "ambiguous_receipt")
		}
		if !row.Passed {
			reasons = append(reasons, "completion_not_accepted")
		}
		if row.Graded != "" && row.Graded != "pass" && row.Graded != "fail" {
			reasons = append(reasons, "unsupported_grade")
		}
		if strings.TrimSpace(row.Project) == "" || strings.TrimSpace(row.ID) == "" {
			reasons = append(reasons, "missing_identity")
		}
		if workers[row.ID] > 1 {
			reasons = append(reasons, "duplicate_worker")
		}
		if strings.TrimSpace(row.Branch) == "" {
			reasons = append(reasons, "missing_branch")
		}
		if branches[key{row.Project, row.Branch}] > 1 {
			reasons = append(reasons, "duplicate_branch")
		}
		observed := observations[key{row.Project, row.ID}]
		var f BranchFact
		gate := row.Verify
		runnable := false
		switch len(observed) {
		case 0:
			reasons = append(reasons, "missing_branch_fact")
		case 1:
			f = observed[0]
			if f.Branch != row.Branch {
				reasons = append(reasons, "branch_fact_mismatch")
			}
			if !objectID(f.Head) {
				reasons = append(reasons, "invalid_head")
			}
			if strings.TrimSpace(gate) == "" {
				gate = f.ProjectCheck
				runnable = f.ProjectCheckRunnable
			} else {
				runnable = f.GateRunnable && f.Gate == gate
			}
			if !f.DiffKnown {
				reasons = append(reasons, "missing_diff")
			} else if f.DiffLines < 0 {
				reasons = append(reasons, "invalid_diff")
			}
		default:
			reasons = append(reasons, "ambiguous_branch_fact")
		}
		if strings.TrimSpace(gate) == "" {
			reasons = append(reasons, "missing_gate")
		} else if len(observed) == 1 && !runnable {
			reasons = append(reasons, "gate_not_observed_runnable")
		}
		if len(reasons) > 0 {
			p.Excluded = append(p.Excluded, Exclusion{row.Project, row.ID, row.Branch, reasons})
			continue
		}
		p.Eligible = append(p.Eligible, Candidate{row.Project, row.ID, row.Branch, f.Head, gate, row.Graded, f.DiffLines})
	}
	sortPlan(&p)
	return p
}

// unambiguousEvidence prevents order-dependent report joins from deciding
// eligibility. Equal latest receipt timestamps have no supported tie breaker.
// Refuse even identical duplicate payloads; this does not authenticate input.
func unambiguousEvidence(runs []agents.AgentRun, receipts []agents.Receipt) ([]agents.AgentRun, []agents.Receipt, map[string]bool, map[string]bool) {
	counts := map[string]int{}
	for _, r := range runs {
		if r.RunID != "" {
			counts[r.RunID]++
		}
	}
	ambiguousRuns := map[string]bool{}
	for id, n := range counts {
		if n > 1 {
			ambiguousRuns[id] = true
		}
	}
	type latest struct {
		at    time.Time
		count int
	}
	times := map[string]latest{}
	for _, r := range receipts {
		if r.RunID == "" {
			continue
		}
		old, ok := times[r.RunID]
		if !ok || r.FinishedAt.After(old.at) {
			times[r.RunID] = latest{r.FinishedAt, 1}
		} else if r.FinishedAt.Equal(old.at) {
			old.count++
			times[r.RunID] = old
		}
	}
	ambiguousReceipts := map[string]bool{}
	for id, l := range times {
		if l.count > 1 {
			ambiguousReceipts[id] = true
		}
	}
	safeRuns := make([]agents.AgentRun, 0, len(runs))
	for _, r := range runs {
		if !ambiguousRuns[r.RunID] {
			safeRuns = append(safeRuns, r)
		}
	}
	safeReceipts := make([]agents.Receipt, 0, len(receipts))
	for _, r := range receipts {
		if !ambiguousReceipts[r.RunID] {
			safeReceipts = append(safeReceipts, r)
		}
	}
	return safeRuns, safeReceipts, ambiguousRuns, ambiguousReceipts
}

// objectID validates observed syntax only. It never resolves a Git object.
func objectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func sortPlan(p *Plan) {
	sort.Slice(p.Eligible, func(i, j int) bool {
		a, b := p.Eligible[i], p.Eligible[j]
		if a.Grade != b.Grade {
			return a.Grade == "pass"
		}
		if a.DiffLines != b.DiffLines {
			return a.DiffLines < b.DiffLines
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.WorkerID < b.WorkerID
	})
	sort.Slice(p.Excluded, func(i, j int) bool {
		a, b := p.Excluded[i], p.Excluded[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.WorkerID != b.WorkerID {
			return a.WorkerID < b.WorkerID
		}
		if a.Branch != b.Branch {
			return a.Branch < b.Branch
		}
		return strings.Join(a.Reasons, "\x00") < strings.Join(b.Reasons, "\x00")
	})
}
