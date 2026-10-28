package announce

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DefaultGateThreshold is the usedPercent ceiling a deferred note's target
// agent must stay strictly under, on EVERY window that agent reports,
// before the note releases -- the owner's "start when the allowance frees
// up" ask realized as a number: ready means genuinely free again, not merely
// at the provider's advertised ceiling.
const DefaultGateThreshold = 95.0

// GateMaxSignalAge bounds how old a usage observation may be and still
// count as known. Fails closed the same way internal/limitpolicy's own
// invalidSignalReason does for near-limit routing -- a different decision
// over the same raw evidence, so this constant is independent rather than
// shared: an observation older than this is treated exactly like no
// observation at all, never released on stale evidence.
const GateMaxSignalAge = 30 * time.Minute

// GateAgents is the closed set of usage sources `--when <agent>-available`
// can gate on today. Ordered deliberately (claude first) only for stable
// display in error messages; it carries no priority meaning.
var GateAgents = []string{"claude", "codex"}

// ValidGateAgent reports whether agent is one of GateAgents, exactly
// (case-sensitive, no surrounding whitespace) -- the same strictness the
// rest of the package's identity validators use.
func ValidGateAgent(agent string) bool {
	for _, a := range GateAgents {
		if a == agent {
			return true
		}
	}
	return false
}

// GateWindow is one observed subscription-usage window. It is agent-neutral
// so the same evaluator covers Claude's five_hour/seven_day pair and
// Codex's provider-declared window labels without either side needing to
// know the other's vocabulary. ResetsAt zero means the provider did not
// report a reset time for this window.
type GateWindow struct {
	Name        string
	UsedPercent float64
	ResetsAt    time.Time
}

// GateObservation is one point-in-time read of an agent/account's usage.
// GateClockSkew is how far a reading may be stamped after "now" and still
// count as fresh: readers that stamp their own read time run after the
// caller captured "now".
const GateClockSkew = 2 * time.Minute

// ObservedAt zero means "no observation" -- never treat a zero time as a
// real, very-old reading.
type GateObservation struct {
	Agent      string
	Account    string
	Windows    []GateWindow
	ObservedAt time.Time
}

// GateReader observes an agent/account's current usage. The production
// implementation (wired in cmd/commandem) reuses the EXISTING usage readers
// `commandem usage` and the near-limit router already trust --
// agents.LoadRealUsage for claude, agents.ReadCodexQuotaAt for codex --
// rather than forking a new probe. Tests inject a fake so EvaluateGate's
// callers are exercised without any real usage I/O.
type GateReader func(ctx context.Context, agent, account string) (GateObservation, error)

// EvaluateGate is pure (no I/O): given an already-observed GateObservation
// (or the error from trying to get one), it decides whether a deferred
// note's target agent allowance has freed up enough to release.
//
// It never releases on unknown or stale evidence -- both are reported as
// held, with a disclosed reason, same as a window that is still over
// threshold. maxAge<=0 falls back to GateMaxSignalAge.
func EvaluateGate(obs GateObservation, readErr error, threshold float64, now time.Time, maxAge time.Duration) (ready bool, reason string) {
	agent := strings.TrimSpace(obs.Agent)
	if agent == "" {
		agent = "agent"
	}
	if readErr != nil {
		return false, fmt.Sprintf("%s usage unknown (%v)", agent, readErr)
	}
	if obs.ObservedAt.IsZero() {
		return false, fmt.Sprintf("%s usage unknown (no observation yet)", agent)
	}
	if maxAge <= 0 {
		maxAge = GateMaxSignalAge
	}
	if obs.ObservedAt.Sub(now) > GateClockSkew {
		// A reading stamped well after "now" is exactly as untrustworthy as
		// one that is too old -- never release on either. A reading a few
		// moments ahead is normal: callers capture "now" before running the
		// reader, and Codex stamps its report with its own read time
		// (observed 2026-10-28: every live Codex reading was held as
		// "in the future" by sub-millisecond ordering alone).
		return false, fmt.Sprintf("%s usage unknown (observation is in the future)", agent)
	}
	if now.Sub(obs.ObservedAt) > maxAge {
		return false, fmt.Sprintf("%s usage stale (observed %s ago)", agent, now.Sub(obs.ObservedAt).Round(time.Second))
	}
	if len(obs.Windows) == 0 {
		return false, fmt.Sprintf("%s usage unknown (no windows reported)", agent)
	}
	highest := obs.Windows[0]
	for _, w := range obs.Windows[1:] {
		if w.UsedPercent > highest.UsedPercent {
			highest = w
		}
	}
	if highest.UsedPercent >= threshold {
		resetPart := "reset time unknown"
		if !highest.ResetsAt.IsZero() {
			resetPart = "resets " + highest.ResetsAt.UTC().Format("2006-01-02 15:04")
		}
		return false, fmt.Sprintf("%s usage %.0f%% (%s)", agent, highest.UsedPercent, resetPart)
	}
	return true, fmt.Sprintf("%s usage below threshold (highest window %.0f%%)", agent, highest.UsedPercent)
}
