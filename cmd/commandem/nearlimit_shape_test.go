package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
)

// A signal without a not-applicable claim must hash exactly as it did before
// the claim existed, so a revision persisted by an older build still equals
// what a newer build derives for the same evidence.
func TestQuotaSignalRevisionUnchangedWithoutNotApplicable(t *testing.T) {
	at := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	signal := limitpolicy.UsageSignal{Identity: "claude@work", ObservedAt: at, Provenance: "claude_profile_event", Bound: true,
		Windows: map[string]limitpolicy.UsageWindow{"seven_day": {UsedPct: 3, ResetAt: at.Add(time.Hour)}}}
	legacy, _ := json.Marshal(struct {
		Identity   string
		ObservedAt time.Time
		Provenance string
		Windows    map[string]limitpolicy.UsageWindow
	}{signal.Identity, signal.ObservedAt.UTC(), signal.Provenance, signal.Windows})
	sum := sha256.Sum256(legacy)
	if got, want := quotaSignalRevision(signal), "sha256:"+hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("revision drifted for a signal with no claim: %s != %s", got, want)
	}
	withClaim := signal
	withClaim.NotApplicable = []string{"five_hour"}
	withClaim.NotApplicableAsOf = at
	if quotaSignalRevision(withClaim) == quotaSignalRevision(signal) {
		t.Fatal("a not-applicable claim must change the evidence revision")
	}
	later := withClaim
	later.NotApplicableAsOf = at.Add(time.Hour)
	if quotaSignalRevision(later) != quotaSignalRevision(withClaim) {
		t.Fatal("refreshing the as-of time alone must not churn the revision")
	}
}
