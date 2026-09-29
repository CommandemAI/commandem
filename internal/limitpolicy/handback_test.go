package limitpolicy

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestEvaluateHandbackRequiresFreshBoundPostResetHeadroom(t *testing.T) {
	rule, err := Resolve(support.LimitsConfig{}, support.LimitsConfig{}, Session{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 29, 5, 1, 0, 0, time.UTC)
	reset := now.Add(-time.Minute)
	signal := UsageSignal{Identity: "claude@work", Revision: "sha256:fresh", Provenance: "claude_profile_event",
		Bound: true, ObservedAt: now, Windows: map[string]UsageWindow{"five_hour": {UsedPct: 4, ResetAt: now.Add(5 * time.Hour)}}}
	got := EvaluateHandback(rule, "claude@work", "five_hour", reset, signal, now)
	if got.State != "offer" || got.SignalRevision != signal.Revision || got.Reason != "fresh_post_reset_headroom" {
		t.Fatalf("decision = %+v", got)
	}
	signal.ObservedAt = reset.Add(-time.Second)
	if got := EvaluateHandback(rule, "claude@work", "five_hour", reset, signal, now); got.Reason != "reset_not_observed" {
		t.Fatalf("pre-reset signal = %+v", got)
	}
	signal.ObservedAt = now
	if got := EvaluateHandback(rule, "codex@work", "five_hour", reset, signal, now); got.Reason != "reset_signal_identity_changed" {
		t.Fatalf("wrong identity = %+v", got)
	}
}

func TestEvaluateHandbackNeverSilentlyAutos(t *testing.T) {
	rule, err := Resolve(support.LimitsConfig{}, support.LimitsConfig{Handback: support.HandbackConfig{Mode: "auto"}}, Session{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 29, 5, 1, 0, 0, time.UTC)
	signal := UsageSignal{Identity: "claude@work", Revision: "sha256:fresh", Provenance: "claude_profile_event",
		Bound: true, ObservedAt: now, Windows: map[string]UsageWindow{"five_hour": {UsedPct: 1, ResetAt: now.Add(time.Hour)}}}
	if got := EvaluateHandback(rule, signal.Identity, "five_hour", now.Add(-time.Minute), signal, now); got.State != "offer" {
		t.Fatalf("auto policy silently changed action: %+v", got)
	}
}
