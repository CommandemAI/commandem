package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestQuotaFromStall(t *testing.T) {
	now := time.Date(2026, 9, 27, 17, 0, 0, 0, time.UTC)
	stall := errors.New("claude (bypassPermissions) was killed after 20m0s with no output or error text (likely hung)")
	full := map[string]agents.RateWindowUsage{"five_hour": {UsedPercentage: 99, ResetsAt: now.Add(50 * time.Minute).Unix()}}

	fresh := now.Add(-10 * time.Minute)
	got := quotaFromStall(stall, "default", full, fresh, now, agents.WindowShape{})
	if _, _, resetAt, ok := agents.QuotaDetails(got); !ok || resetAt != now.Add(50*time.Minute).Format(time.RFC3339) {
		t.Fatalf("a stall at 99%% must become an exhaustion with the window's reset; got %v (ok=%v reset=%q)", got, ok, resetAt)
	}
	if agents.QuotaWindowOf(got) != "five_hour" {
		t.Fatalf("window = %q", agents.QuotaWindowOf(got))
	}
	half := map[string]agents.RateWindowUsage{"five_hour": {UsedPercentage: 50, ResetsAt: now.Add(time.Hour).Unix()}}
	if got := quotaFromStall(stall, "default", half, fresh, now, agents.WindowShape{}); got != stall {
		t.Fatalf("a stall at ordinary usage stays a stall: %v", got)
	}
	stale := map[string]agents.RateWindowUsage{"five_hour": {UsedPercentage: 100, ResetsAt: now.Add(-time.Minute).Unix()}}
	if got := quotaFromStall(stall, "default", stale, fresh, now, agents.WindowShape{}); got != stall {
		t.Fatalf("a reset already in the past cannot be waited for: %v", got)
	}
	other := errors.New("claude (bypassPermissions) failed: some tool error")
	if got := quotaFromStall(other, "default", full, fresh, now, agents.WindowShape{}); got != other {
		t.Fatalf("a non-stall error is untouched: %v", got)
	}
	if quotaFromStall(nil, "default", full, fresh, now, agents.WindowShape{}) != nil {
		t.Fatal("nil stays nil")
	}
	old := now.Add(-3 * time.Hour)
	if got := quotaFromStall(stall, "default", full, old, now, agents.WindowShape{}); got != stall {
		t.Fatalf("a 3h-old usage reading cannot vouch for this window: %v", got)
	}
	if got := quotaFromStall(stall, "default", full, time.Time{}, now, agents.WindowShape{}); got != stall {
		t.Fatalf("an undated reading cannot vouch for this window: %v", got)
	}
}

// Before this change only five_hour could recover a stall, so a weekly-only
// account hung at 99% of its week stayed an opaque 20-minute-kill failure.
func TestQuotaFromStallWeeklyAndShape(t *testing.T) {
	now := time.Date(2026, 11, 3, 17, 0, 0, 0, time.UTC)
	fresh := now.Add(-10 * time.Minute)
	stall := errors.New("claude (bypassPermissions) was killed after 20m0s with no output or error text (likely hung)")
	reset := now.Add(30 * time.Hour)
	weekly := map[string]agents.RateWindowUsage{"seven_day": {UsedPercentage: 100, ResetsAt: reset.Unix()}}

	got := quotaFromStall(stall, "default", weekly, fresh, now, agents.WindowShape{})
	if _, _, resetAt, ok := agents.QuotaDetails(got); !ok || resetAt != reset.Format(time.RFC3339) || agents.QuotaWindowOf(got) != "seven_day" {
		t.Fatalf("weekly exhaustion must recover a stall: %v (window %q)", got, agents.QuotaWindowOf(got))
	}

	// A ghost five_hour left in the cache of an account proven weekly-only
	// does not vouch for the stall; the real weekly window still does.
	ghost := map[string]agents.RateWindowUsage{
		"five_hour": {UsedPercentage: 99, ResetsAt: now.Add(time.Hour).Unix()},
		"seven_day": {UsedPercentage: 10, ResetsAt: reset.Unix()},
	}
	weeklyOnly := agents.WindowShape{Windows: map[string]agents.WindowVerdict{"five_hour": {State: agents.WindowNotApplicable}}}
	if got := quotaFromStall(stall, "default", ghost, fresh, now, weeklyOnly); got != stall {
		t.Fatalf("a not-applicable window must not reclassify a stall: %v", got)
	}
	if got := quotaFromStall(stall, "default", ghost, fresh, now, agents.WindowShape{}); agents.QuotaWindowOf(got) != "five_hour" {
		t.Fatalf("with no shape evidence the legacy five_hour reading still applies: %v", got)
	}
	// Both exhausted: wait for the later reset.
	both := map[string]agents.RateWindowUsage{
		"five_hour": {UsedPercentage: 100, ResetsAt: now.Add(time.Hour).Unix()},
		"seven_day": {UsedPercentage: 100, ResetsAt: reset.Unix()},
	}
	if got := quotaFromStall(stall, "default", both, fresh, now, agents.WindowShape{}); agents.QuotaWindowOf(got) != "seven_day" {
		t.Fatalf("binding window is the later reset: %v", got)
	}
}

// A hang at 99% weekly use, composed with the real wait policy. The default
// wait ceiling (6h) must stop a multi-day weekly reset from parking the run;
// only a reset inside the ceiling parks, and exactly once.
func TestStallAtWeeklyLimitHonorsTheWaitCeiling(t *testing.T) {
	now := time.Date(2026, 11, 3, 17, 0, 0, 0, time.UTC)
	stall := errors.New("claude (bypassPermissions) was killed after 20m0s with no output or error text (likely hung)")
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{}, limitpolicy.Session{})
	if err != nil {
		t.Fatal(err)
	}
	run := func(resetIn time.Duration) (waits []time.Duration, calls int, got error) {
		usage := map[string]agents.RateWindowUsage{"seven_day": {UsedPercentage: 99, ResetsAt: now.Add(resetIn).Unix()}}
		base := func(context.Context, string, string) (string, string, float64, error) {
			calls++
			if calls > 1 {
				return "ok", "", 0, nil
			}
			return "", "s", 0, quotaFromStall(stall, "default", usage, now.Add(-time.Minute), now, agents.WindowShape{})
		}
		wrapped := withQuotaWait(base, rule, quotaWaitHooks{
			Now:  func() time.Time { return now },
			Wait: func(_ context.Context, d time.Duration) bool { waits = append(waits, d); return true },
		})
		_, _, _, got = wrapped(context.Background(), "task", "")
		return
	}
	waits, calls, err := run(3 * 24 * time.Hour)
	if len(waits) != 0 || calls != 1 {
		t.Fatalf("a multi-day weekly reset parked the run: waits=%v calls=%d", waits, calls)
	}
	if agents.QuotaWindowOf(err) != "seven_day" || !strings.Contains(err.Error(), "no output or error text") {
		t.Fatalf("the failure must stay typed and keep the stall diagnostics: %v", err)
	}
	if waits, calls, err = run(2 * time.Hour); len(waits) != 1 || waits[0] != 2*time.Hour || calls != 2 || err != nil {
		t.Fatalf("a reset inside the ceiling parks once: waits=%v calls=%d err=%v", waits, calls, err)
	}
}
