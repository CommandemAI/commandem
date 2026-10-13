package agents

import (
	"testing"
	"time"
)

// TestGeminiIneligibleObservationRoundTrips pins a distinct, non-transient
// gemini failure class: Google rejecting a consumer OAuth login as
// ineligible for the CLI's free tier ("IneligibleTierError"), observed live
// 2026-10-13. Unlike RecordGeminiQuotaObservation's 429/resource_exhausted
// check, this does NOT clear on retry (it needs a different account/auth
// path, not a wait), so it is stored separately and only on an explicit
// match -- a generic failure message must not be mistaken for this class.
func TestGeminiIneligibleObservationRoundTrips(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	if ineligible, at := GeminiIneligibleObservation(); ineligible || !at.IsZero() {
		t.Fatalf("no observation yet, got ineligible=%v at=%v", ineligible, at)
	}

	// An unrelated failure (e.g. a transient network error) must not be
	// mistaken for this specific, non-transient account-tier failure.
	RecordGeminiIneligibleObservation("ECONNRESET: socket hang up", time.Now())
	if ineligible, _ := GeminiIneligibleObservation(); ineligible {
		t.Fatal("an unrelated failure message was recorded as IneligibleTierError")
	}

	now := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	RecordGeminiIneligibleObservation(
		`IneligibleTierError: This CLI only supports eligible accounts for the free tier.`, now)
	ineligible, at := GeminiIneligibleObservation()
	if !ineligible {
		t.Fatal("matching IneligibleTierError message was not recorded")
	}
	if !at.Equal(now) {
		t.Fatalf("observation time = %v, want %v", at, now)
	}
}
