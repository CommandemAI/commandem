package limitpolicy

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/wiretime"
)

// UsageWindow is one provider/Profile-bound quota observation. ResetAt is
// required when the provider reports it; an elapsed window is never routing
// evidence even if its old utilization was high or low.
type UsageWindow struct {
	UsedPct float64   `json:"used_pct"`
	ResetAt time.Time `json:"reset_at,omitempty"`
}

// MarshalJSON omits ResetAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (w UsageWindow) MarshalJSON() ([]byte, error) {
	type wire UsageWindow
	return json.Marshal(struct {
		wire
		ResetAt *time.Time `json:"reset_at,omitempty"`
	}{
		wire:    wire(w),
		ResetAt: wiretime.Ptr(w.ResetAt),
	})
}

// UsageSignal is deliberately content-free. Identity is the already-resolved
// provider/Profile label; Bound proves the observation came from that exact
// credential root rather than an aggregate log or token estimate.
type UsageSignal struct {
	Identity   string                 `json:"identity"`
	ObservedAt time.Time              `json:"observed_at"`
	Revision   string                 `json:"revision"`
	Provenance string                 `json:"provenance"`
	Bound      bool                   `json:"bound"`
	Windows    map[string]UsageWindow `json:"windows"`
	// NotApplicable names windows the producer has account-bound evidence
	// the account does not have (agents.LoadWindowShape). Only such a window
	// may be absent from Windows; otherwise absence is unknown.
	NotApplicable []string `json:"not_applicable,omitempty"`
	// NotApplicableAsOf is when that evidence was last refreshed by a complete
	// observation. It must be within NotApplicableMaxSkew of ObservedAt, or the
	// verdict may describe a plan the account no longer has.
	NotApplicableAsOf time.Time `json:"not_applicable_as_of,omitempty"`
}

// NotApplicableMaxSkew bounds how far the shape evidence may lag the signal it
// excuses. Past it the absent window is unknown and the destination is refused
// (the safe failure; an idle destination regains fresh evidence on next use).
const NotApplicableMaxSkew = 6 * time.Hour

type NearDecision struct {
	Action                    NearAction  `json:"action"`
	State                     string      `json:"state"`
	Reason                    string      `json:"reason"`
	Window                    string      `json:"window,omitempty"`
	UsedPct                   float64     `json:"used_pct,omitempty"`
	SourceIdentity            string      `json:"source_identity,omitempty"`
	SourceSignalRevision      string      `json:"source_signal_revision,omitempty"`
	DestinationIdentity       string      `json:"destination_identity,omitempty"`
	DestinationSignalRevision string      `json:"destination_signal_revision,omitempty"`
	RuleRevision              string      `json:"rule_revision"`
	EvaluatedAt               time.Time   `json:"evaluated_at"`
	SourceSignal              UsageSignal `json:"-"`
	DestinationSignal         UsageSignal `json:"-"`
}

// EvaluateNear makes a preparation decision at a caller-proven stable turn
// boundary. It never discovers identities: destinations must arrive in the
// declared failover order. Unknown, stale, aggregate, or reset evidence fails
// closed. The caller may persist the decision, but execution and context
// delivery remain separate reviewed transitions.
func EvaluateNear(rule Resolved, source UsageSignal, destinations []UsageSignal, now time.Time) NearDecision {
	d := NearDecision{Action: rule.Near.Action, RuleRevision: rule.Revision, EvaluatedAt: now.UTC()}
	if rule.Near.Action == NearIgnore {
		d.State, d.Reason = "ignored", "policy_ignore"
		return d
	}
	if reason := invalidSignalReason(source, rule.NearSignalAge(), now); reason != "" {
		d.State, d.Reason = "unavailable", "source_"+reason
		return d
	}
	window, used, crossed := crossedThreshold(rule.Near.Thresholds, source, now)
	if !crossed {
		d.State, d.Reason = "below_threshold", "source_below_threshold"
		return d
	}
	d.Window, d.UsedPct = window, used
	d.SourceIdentity, d.SourceSignalRevision = source.Identity, source.Revision
	d.SourceSignal = cloneUsageSignal(source)
	if rule.Near.Action == NearNotify {
		d.State, d.Reason = "notify", "source_near_limit"
		return d
	}
	if len(destinations) == 0 {
		d.State, d.Reason = "unavailable", "no_declared_destination"
		return d
	}
	for _, candidate := range destinations {
		if invalidSignalReason(candidate, rule.NearSignalAge(), now) != "" {
			continue
		}
		if destinationHasHeadroom(rule, candidate, now) {
			d.DestinationIdentity = candidate.Identity
			d.DestinationSignalRevision = candidate.Revision
			d.DestinationSignal = cloneUsageSignal(candidate)
			if rule.Near.Action == NearFailover {
				d.State, d.Reason = "ready_to_failover", "fresh_destination_headroom"
			} else {
				d.State, d.Reason = "prepared", "fresh_destination_headroom"
			}
			return d
		}
	}
	d.State, d.Reason = "unavailable", "destination_headroom_unknown"
	return d
}

func invalidSignalReason(signal UsageSignal, maxAge time.Duration, now time.Time) string {
	if !signal.Bound || strings.TrimSpace(signal.Identity) == "" ||
		strings.TrimSpace(signal.Provenance) == "" || strings.TrimSpace(signal.Revision) == "" {
		return "unbound"
	}
	if signal.ObservedAt.IsZero() || signal.ObservedAt.After(now.Add(time.Second)) || now.Sub(signal.ObservedAt) > maxAge {
		return "stale"
	}
	if len(signal.Windows) == 0 {
		return "unknown"
	}
	return ""
}

func crossedThreshold(thresholds map[string]int, signal UsageSignal, now time.Time) (string, float64, bool) {
	keys := sortedThresholds(thresholds)
	for _, window := range keys {
		usage, ok := signal.Windows[window]
		if !ok || usage.ResetAt.IsZero() || !usage.ResetAt.After(now) {
			continue
		}
		if usage.UsedPct >= float64(thresholds[window]) {
			return window, usage.UsedPct, true
		}
	}
	return "", 0, false
}

func (s UsageSignal) notApplicable(window string) bool {
	if s.NotApplicableAsOf.IsZero() {
		return false
	}
	skew := s.ObservedAt.Sub(s.NotApplicableAsOf)
	if skew < 0 {
		skew = -skew
	}
	if skew > NotApplicableMaxSkew {
		return false
	}
	for _, w := range s.NotApplicable {
		if w == window {
			return true
		}
	}
	return false
}

// destinationHasHeadroom evaluates the windows a destination actually
// reports. A window may be absent ONLY when the signal carries account-bound
// evidence that the account has no such window (NotApplicable, e.g. five_hour
// on a weekly-only plan). Any other absence is a partial or failed signal:
// unknown, refused. Absent is never 0% or 100%. Unevidenced windows stay
// required, so a signal that omits one is unknown and refused, as are stale or malformed (no live reset)
// windows and any reported window above the destination ceiling. At least one
// window must be evaluated, so absence alone never implies capacity.
func destinationHasHeadroom(rule Resolved, signal UsageSignal, now time.Time) bool {
	evaluated := 0
	for _, window := range sortedThresholds(rule.Near.Thresholds) {
		usage, ok := signal.Windows[window]
		if !ok {
			if signal.notApplicable(window) {
				continue
			}
			return false
		}
		if usage.ResetAt.IsZero() || !usage.ResetAt.After(now) ||
			usage.UsedPct > float64(rule.Near.DestinationMaxUsedPct) {
			return false
		}
		evaluated++
	}
	return evaluated > 0
}

func cloneUsageSignal(signal UsageSignal) UsageSignal {
	clone := signal
	clone.Windows = make(map[string]UsageWindow, len(signal.Windows))
	for key, window := range signal.Windows {
		clone.Windows[key] = window
	}
	return clone
}

func sortedThresholds(thresholds map[string]int) []string {
	keys := make([]string, 0, len(thresholds))
	for window := range thresholds {
		keys = append(keys, normalizeWindow(window))
	}
	sort.Strings(keys)
	return keys
}
