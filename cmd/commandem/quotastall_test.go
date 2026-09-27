package main

import (
	"errors"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestQuotaFromStall(t *testing.T) {
	now := time.Date(2026, 9, 27, 17, 0, 0, 0, time.UTC)
	stall := errors.New("claude (bypassPermissions) was killed after 20m0s with no output or error text (likely hung)")
	full := map[string]agents.RateWindowUsage{"five_hour": {UsedPercentage: 99, ResetsAt: now.Add(50 * time.Minute).Unix()}}

	got := quotaFromStall(stall, "default", full, now)
	if _, _, resetAt, ok := agents.QuotaDetails(got); !ok || resetAt != now.Add(50*time.Minute).Format(time.RFC3339) {
		t.Fatalf("a stall at 99%% must become an exhaustion with the window's reset; got %v (ok=%v reset=%q)", got, ok, resetAt)
	}
	if agents.QuotaWindowOf(got) != "five_hour" {
		t.Fatalf("window = %q", agents.QuotaWindowOf(got))
	}
	half := map[string]agents.RateWindowUsage{"five_hour": {UsedPercentage: 50, ResetsAt: now.Add(time.Hour).Unix()}}
	if got := quotaFromStall(stall, "default", half, now); got != stall {
		t.Fatalf("a stall at ordinary usage stays a stall: %v", got)
	}
	stale := map[string]agents.RateWindowUsage{"five_hour": {UsedPercentage: 100, ResetsAt: now.Add(-time.Minute).Unix()}}
	if got := quotaFromStall(stall, "default", stale, now); got != stall {
		t.Fatalf("a reset already in the past cannot be waited for: %v", got)
	}
	other := errors.New("claude (bypassPermissions) failed: some tool error")
	if got := quotaFromStall(other, "default", full, now); got != other {
		t.Fatalf("a non-stall error is untouched: %v", got)
	}
	if quotaFromStall(nil, "default", full, now) != nil {
		t.Fatal("nil stays nil")
	}
}
