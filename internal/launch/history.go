package launch

import (
	"math"

	"github.com/CommandemAI/commandem/internal/codexprice"
)

// ReceiptFact is the slice of a run receipt History reads. Keeping it a plain
// struct leaves this package free of the agent runtime.
type ReceiptFact struct {
	Project    string
	MissionRef string
	// Reason is the stop reason the run recorded (verified, until, sentinel,
	// budget, max-turns, error, blocked, done, ...).
	Reason string
	// GateStatus is the recorded gate result status ("" when no gate ran).
	GateStatus string
	CostUSD    float64
	// Agent/Model/tokens feed the Codex list-price estimate only.
	Agent               string
	Model               string
	InTokens, OutTokens int64
	InCachedTokens      *int64
	ActualModel         string
}

// Scope values for History.Scope.
const (
	ScopeMission = "mission"
	ScopeProject = "project"
)

// History summarises earlier runs. Receipts for this Mission are preferred;
// only when there are none does it fall back to the project's receipts, and
// Scope says which. It never extrapolates: counts and the observed cost range
// are all it reports.
func BuildHistory(project, missionRef string, receipts []ReceiptFact) History {
	var mission, proj []ReceiptFact
	for _, r := range receipts {
		if r.Project != project {
			continue
		}
		proj = append(proj, r)
		if missionRef != "" && r.MissionRef == missionRef {
			mission = append(mission, r)
		}
	}
	h := History{State: HistoryNone, Label: HistoryLabel, CostRangeUSD: nil}
	use := mission
	h.Scope = ScopeMission
	if len(use) == 0 {
		use = proj
		h.Scope = ScopeProject
	}
	if len(use) == 0 {
		h.Scope = ""
		return h
	}
	h.State = HistoryKnown
	h.Runs = len(use)
	lo, hi := math.Inf(1), math.Inf(-1)
	elo, ehi := math.Inf(1), math.Inf(-1)
	for _, r := range use {
		switch classify(r) {
		case outcomePassed:
			h.Passed++
		case outcomeFailed:
			h.Failed++
		default:
			h.Unchecked++
		}
		if r.CostUSD <= 0 {
			if est := codexprice.Estimate(r.Agent, r.Model, r.ActualModel, r.InTokens, r.InCachedTokens, r.OutTokens); est.USD != nil {
				h.EstCostRuns++
				elo, ehi = math.Min(elo, *est.USD), math.Max(ehi, *est.USD)
			}
		}
		if r.CostUSD > 0 {
			h.CostReportedRuns++
			lo, hi = math.Min(lo, r.CostUSD), math.Max(hi, r.CostUSD)
		}
	}
	if h.CostReportedRuns > 0 {
		h.CostRangeUSD = []float64{round4(lo), round4(hi)}
	}
	if h.EstCostRuns > 0 {
		h.EstCostRangeUSD = []float64{round4(elo), round4(ehi)}
	}
	return h
}

type outcome int

const (
	outcomeUnchecked outcome = iota
	outcomePassed
	outcomeFailed
)

// classify judges a run only by recorded evidence. A decisive gate result
// wins; otherwise the stop reason decides; a run the agent merely declared
// finished (sentinel, done) is unchecked, never a pass.
func classify(r ReceiptFact) outcome {
	switch r.GateStatus {
	case "passed":
		return outcomePassed
	case "rejected", "tampered", "vacuous":
		return outcomeFailed
	}
	switch r.Reason {
	case "verified", "until":
		return outcomePassed
	case "error", "quota_exhausted", "budget", "max-turns", "verify-failed",
		"read-only-diverged", "read-only-check-error", "blocked":
		return outcomeFailed
	}
	return outcomeUnchecked
}

func round4(f float64) float64 { return math.Round(f*10000) / 10000 }

// UnknownHistory is the history when receipts could not be read. It is not
// "none": absence of evidence is not evidence of absence.
func UnknownHistory() History {
	return History{State: HistoryUnknown, Label: HistoryLabel}
}
