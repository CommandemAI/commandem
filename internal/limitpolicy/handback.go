package limitpolicy

import (
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/wiretime"
)

// HandbackDecision is the content-free proof that the original provider
// Profile has a fresh post-reset quota observation. Even HandbackAuto returns
// an offer: reverse context still requires an explicit review.
type HandbackDecision struct {
	State          string    `json:"state"`
	Reason         string    `json:"reason"`
	Identity       string    `json:"identity,omitempty"`
	SignalRevision string    `json:"signal_revision,omitempty"`
	ObservedAt     time.Time `json:"observed_at,omitempty"`
	Window         string    `json:"window,omitempty"`
	UsedPct        float64   `json:"used_pct,omitempty"`
}

// MarshalJSON omits ObservedAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (d HandbackDecision) MarshalJSON() ([]byte, error) {
	type wire HandbackDecision
	return json.Marshal(struct {
		wire
		ObservedAt *time.Time `json:"observed_at,omitempty"`
	}{
		wire:       wire(d),
		ObservedAt: wiretime.Ptr(d.ObservedAt),
	})
}

func EvaluateHandback(rule Resolved, expectedIdentity, window string, resetAt time.Time,
	signal UsageSignal, now time.Time,
) HandbackDecision {
	decision := HandbackDecision{State: "unavailable"}
	if rule.Handback.Mode == HandbackOff {
		decision.State, decision.Reason = "disabled", "policy_off"
		return decision
	}
	if reason := invalidSignalReason(signal, rule.HandbackSignalAge(), now); reason != "" {
		decision.Reason = "reset_signal_" + reason
		return decision
	}
	if signal.Identity != expectedIdentity {
		decision.Reason = "reset_signal_identity_changed"
		return decision
	}
	if resetAt.IsZero() || signal.ObservedAt.Before(resetAt) {
		decision.Reason = "reset_not_observed"
		return decision
	}
	usage, ok := signal.Windows[normalizeWindow(window)]
	if !ok || usage.ResetAt.IsZero() || !usage.ResetAt.After(now) {
		decision.Reason = "reset_window_unknown"
		return decision
	}
	if usage.UsedPct > float64(rule.Near.DestinationMaxUsedPct) {
		decision.Reason = "original_identity_lacks_headroom"
		return decision
	}
	decision.State, decision.Reason = "offer", "fresh_post_reset_headroom"
	decision.Identity, decision.SignalRevision, decision.ObservedAt = signal.Identity, signal.Revision, signal.ObservedAt.UTC()
	decision.Window, decision.UsedPct = normalizeWindow(window), usage.UsedPct
	return decision
}
