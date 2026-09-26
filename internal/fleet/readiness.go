package fleet

import (
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

const (
	ReadinessUnknown = "unknown"
	ReadinessReady   = "ready"
	ReadinessBlocked = "blocked"
)

// Readiness is evidence-backed provider readiness for an Outpost node.
// Reachability is deliberately separate: a node can answer HTTP while its
// provider credential is unusable.
type Readiness struct {
	Status     string `json:"status"`
	Provider   string `json:"provider,omitempty"`
	Reason     string `json:"reason,omitempty"`
	ObservedAt string `json:"observed_at,omitempty"`
}

type readinessEvidence struct {
	status   string
	provider string
	reason   string
	at       time.Time
}

// EvaluateReadiness reduces durable terminal evidence without invoking a
// provider. Unknown is intentional: absence of a canary is not a failure.
func EvaluateReadiness(runs []*agents.AgentRun, receipts []agents.Receipt) Readiness {
	var newest readinessEvidence
	consider := func(e readinessEvidence) {
		if e.at.IsZero() || (!newest.at.IsZero() && !e.at.After(newest.at)) {
			return
		}
		newest = e
	}
	for _, run := range runs {
		if run == nil {
			continue
		}
		at := run.EndedAt
		if at.IsZero() {
			at = run.StartedAt
		}
		if agents.IsAuthFailure(run.Err + " " + run.Reason) {
			consider(readinessEvidence{
				status: ReadinessBlocked, provider: providerName(run.Agent, run.Err),
				reason: "latest provider run could not authenticate", at: at,
			})
		} else if run.Phase == agents.Done || run.Phase == agents.Executed {
			consider(readinessEvidence{status: ReadinessReady, provider: run.Agent, at: at})
		}
	}
	for _, receipt := range receipts {
		if agents.IsAuthFailure(receipt.Reason + " " + receipt.BlockedNote) {
			consider(readinessEvidence{
				status: ReadinessBlocked, provider: providerName(receipt.Agent, receipt.Reason),
				reason: "latest provider receipt could not authenticate", at: receipt.FinishedAt,
			})
		} else if receiptCompletedForReadiness(receipt.Reason) {
			consider(readinessEvidence{status: ReadinessReady, provider: receipt.Agent, at: receipt.FinishedAt})
		}
	}
	if newest.status == "" {
		return Readiness{Status: ReadinessUnknown}
	}
	ready := Readiness{Status: newest.status, Provider: newest.provider, Reason: newest.reason}
	if !newest.at.IsZero() {
		ready.ObservedAt = newest.at.UTC().Format(time.RFC3339)
	}
	return ready
}

func providerName(agent, detail string) string {
	if agent != "" {
		return agent
	}
	lower := strings.ToLower(detail)
	for _, provider := range []string{"claude", "codex", "gemini", "antigravity"} {
		if strings.Contains(lower, provider) {
			return provider
		}
	}
	return ""
}

func receiptCompletedForReadiness(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "done", "verified", "sentinel", "goal met", "until":
		return true
	default:
		return false
	}
}
