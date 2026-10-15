package main

import (
	"github.com/CommandemAI/commandem/internal/audit"
	"github.com/CommandemAI/commandem/internal/llm"
)

// Secondary providers retain exact panel-seat identity. A failed/skipped
// primary is never eligible, even when it was the cheapest available seat.
type auditSecondarySeat struct {
	label    string
	provider llm.Provider
}

type auditStageOutcome struct {
	Stage string `json:"stage"`
	Judge string `json:"judge"`
	audit.Outcome
	Err string `json:"err,omitempty"`
}

type auditSecondaryPanel struct {
	seats     []auditSecondarySeat
	completed map[string]bool
	blocked   map[string]error
	outcomes  []auditStageOutcome
}

func newAuditSecondaryPanel(seats []auditSecondarySeat, verdicts []audit.Verdict) *auditSecondaryPanel {
	p := &auditSecondaryPanel{seats: seats, completed: map[string]bool{}, blocked: map[string]error{}}
	for _, verdict := range verdicts {
		if verdict.Status == audit.StatusCompleted {
			p.completed[verdict.Judge] = true
		}
	}
	return p
}

func (p *auditSecondaryPanel) choose(freeOnly bool) *auditSecondarySeat {
	var chosen *auditSecondarySeat
	for i := range p.seats {
		seat := &p.seats[i]
		if !p.completed[seat.label] || p.blocked[seat.label] != nil {
			continue
		}
		if freeOnly && seat.provider.CostPerMillionTokens() != 0 {
			continue
		}
		if chosen == nil || seat.provider.CostPerMillionTokens() < chosen.provider.CostPerMillionTokens() {
			chosen = seat
		}
	}
	return chosen
}

func (p *auditSecondaryPanel) observed(stage string, seat *auditSecondarySeat) llm.Provider {
	return &auditStageProvider{panel: p, stage: stage, seat: *seat}
}

// Repeated scoring calls after one typed refusal return the retained refusal
// locally. They never repeat privacy checks or launch another provider, and
// only one stage disposition is emitted for that observed refusal.
type auditStageProvider struct {
	panel *auditSecondaryPanel
	stage string
	seat  auditSecondarySeat
}

func (p *auditStageProvider) Name() string    { return p.seat.provider.Name() }
func (p *auditStageProvider) Available() bool { return p.seat.provider.Available() }
func (p *auditStageProvider) CostPerMillionTokens() float64 {
	return p.seat.provider.CostPerMillionTokens()
}
func (p *auditStageProvider) Query(prompt string, maxTokens int) (string, error) {
	if err := p.panel.blocked[p.seat.label]; err != nil {
		return "", auditSafeQueryError{cause: err}
	}
	text, err := p.seat.provider.Query(prompt, maxTokens)
	outcome := audit.ClassifyQueryError(err)
	p.panel.outcomes = append(p.panel.outcomes, auditStageOutcome{
		Stage: p.stage, Judge: p.seat.label, Outcome: outcome, Err: audit.QueryErrorText(err),
	})
	if outcome.Status == audit.StatusSkipped {
		p.panel.blocked[p.seat.label] = err
	}
	if err != nil {
		return text, auditSafeQueryError{cause: err}
	}
	return text, nil
}

// Error is safe for existing lens/scorer consumers that print it; Unwrap
// retains exact typed refusal and cancellation classification internally.
type auditSafeQueryError struct{ cause error }

func (e auditSafeQueryError) Error() string { return audit.QueryErrorText(e.cause) }
func (e auditSafeQueryError) Unwrap() error { return e.cause }

func auditExecutionStatus(verdicts []audit.Verdict, stages []auditStageOutcome) string {
	completed, skipped := 0, 0
	for _, verdict := range verdicts {
		switch verdict.Status {
		case audit.StatusCompleted:
			completed++
		case audit.StatusSkipped:
			skipped++
		}
	}
	if completed == 0 {
		if len(verdicts) > 0 && skipped == len(verdicts) {
			return audit.StatusSkipped
		}
		return audit.StatusFailed
	}
	if completed != len(verdicts) {
		return "partial"
	}
	for _, stage := range stages {
		if stage.Status != audit.StatusCompleted {
			return "partial"
		}
	}
	return audit.StatusCompleted
}
