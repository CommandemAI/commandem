package main

import (
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/rules"
)

const observeBridgeSchema = 1
const (
	bridgeWaiting = iota
	bridgeTrouble
	bridgeRunning
	bridgeQuiet
)

const (
	fixNone        = "none"
	fixStaged      = "staged"
	fixRunning     = "running"
	fixFailed      = "failed"
	fixResolved    = "resolved"
	fixUnconfirmed = "unconfirmed"
)

func observeFixStates() []string {
	return []string{fixNone, fixStaged, fixRunning, fixFailed, fixResolved, fixUnconfirmed}
}

type observeFix struct {
	State  string `json:"state"`
	RunID  string `json:"run_id,omitempty"`
	At     string `json:"at,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Tier is attention policy, owned by Go. Unknown observations stay quiet;
// raw severity/evidence remain available in All signals.
func observeBridgeTier(s observeSignal) int {
	if s.ReviewPending != nil {
		if *s.ReviewPending {
			return bridgeWaiting
		}
		return bridgeQuiet
	}
	if s.Kind == "project-health" {
		return bridgeQuiet
	}
	if s.Kind == "run" {
		// Pre-journal terminal observations keep legacy aging. An explicit
		// post-birth pending row already returned waiting above; do not revive
		// an old raw inventory signal just because its phase is still failed.
		phase := agents.Phase(s.State)
		if s.Stale && (phase == agents.Failed || phase == agents.Killed) {
			return bridgeQuiet
		}
		switch phase {
		case agents.Failed, agents.Killed, agents.AwaitingApproval, agents.AwaitingContextReview, agents.Planned:
			return bridgeWaiting
		case agents.Planning, agents.Executing, agents.Queued, agents.WaitingQuota:
			return bridgeRunning
		}
	}
	if s.Stale {
		return bridgeQuiet
	}
	switch s.Kind {
	case "approval":
		return bridgeWaiting
	case "privacy":
		if s.State == "block" || s.State == "purge_failed" || s.State == "blocked" || s.State == "refused" || s.State == "require_ack" {
			return bridgeWaiting
		}
	case "attention":
		if s.Reason == string(rules.ReasonFailingChecks) {
			return bridgeTrouble
		}
	case "service":
		if s.State == "down" && s.ConsecutiveFailures >= 3 {
			return bridgeTrouble
		}
	case "capacity", "quota":
		if s.State == "unknown" {
			return bridgeQuiet
		}
		if s.State == "limited" || s.State == "exhausted" || s.State == string(agents.WaitingQuota) || s.Reason == "quota_exhausted" || (s.UsedPct != nil && *s.UsedPct >= 85) {
			return bridgeTrouble
		}
	case "node":
		if s.State == "offline" && s.ConsecutiveFailures >= fleet.StaleFailureFloor {
			return bridgeTrouble
		}
	}
	return bridgeQuiet
}

func observeFixStamp(r *agents.AgentRun) time.Time {
	return signalTime(r.EndedAt, signalTime(r.StartedAt, r.EnqueuedAt))
}

func applyObserveBridge(snapshot *observeSnapshot) {
	snapshot.BridgeSchema = observeBridgeSchema
	store, err := agents.LoadStore()
	latest := map[string]*agents.AgentRun{}
	if err == nil {
		for _, r := range store.ListRuns() {
			if r == nil || r.OriginSignal == "" {
				continue
			}
			old := latest[r.OriginSignal]
			if old == nil || r.EnqueuedAt.After(old.EnqueuedAt) || (r.EnqueuedAt.Equal(old.EnqueuedAt) && r.RunID > old.RunID) {
				latest[r.OriginSignal] = r
			}
		}
	}
	for i := range snapshot.Signals {
		s := &snapshot.Signals[i]
		s.Tier = observeBridgeTier(*s)
		s.Fix = observeFix{State: fixNone}
		if err != nil {
			s.Fix = observeFix{State: fixUnconfirmed, Reason: "run store unavailable"}
			continue
		}
		r := latest[s.ID]
		if r == nil {
			continue
		}
		f := observeFix{RunID: r.RunID, State: fixUnconfirmed, Reason: "fix outcome has not been confirmed by a fresh condition sample"}
		if at := observeFixStamp(r); !at.IsZero() {
			f.At = at.UTC().Format(time.RFC3339Nano)
		}
		switch r.Phase {
		case agents.Queued, agents.Planned, agents.AwaitingApproval, agents.AwaitingContextReview, agents.WaitingQuota:
			f.State = fixStaged
		case agents.Planning, agents.Executing:
			f.State = fixRunning
		case agents.Failed, agents.Killed:
			f.State = fixFailed
		case agents.Done, agents.Executed:
			// A completed run is not proof of a repaired service/check. Require
			// a newer real observation, not collection time or stale old health.
			if !r.EndedAt.IsZero() && s.ObservedAt.After(r.EndedAt) && !s.Stale && !s.Unconfirmed && !s.AgeUnknown {
				if s.Severity == "healthy" {
					f.State = fixResolved
				} else if s.Severity == "critical" || s.Severity == "warning" {
					f.State = fixFailed
				}
			}
		}
		if f.State != fixUnconfirmed {
			f.Reason = ""
		}
		s.Fix = f
	}
}
