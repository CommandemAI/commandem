package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/nextitem"
	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

// The real Inbox failure row must stay visible through Next while the named
// source ledger reports that saved recovery coverage could not be checked.
func TestNextPrivacyRecoveryUnavailableKeepsWarningAndNamedFailure(t *testing.T) {
	rows, sourceErr := privacyRecoveryUnavailable()
	if sourceErr == nil || len(rows) != 1 || rows[0].PrivacyRecovery != nil || rows[0].Notify {
		t.Fatal("INSTRUMENT_INVALID: expected the existing generic recovery warning")
	}
	src := fakeSources(rows, map[string]error{"privacy_recovery": sourceErr}, emptySnap(), nil, nil)
	res := gatherWaiting(context.Background(), src, time.Now(), true)
	if len(res.Items) != 1 || res.Items[0].Kind != "blocked" ||
		res.Items[0].Ref != rows[0].Ref || res.Items[0].Project != "" ||
		!strings.Contains(res.Items[0].Reason, rows[0].Title) {
		t.Errorf("NEXT_RECOVERY_WARNING_LOST: %+v", res.Items)
	}
	health, exists := res.Sources["privacy_recovery"]
	if !exists || health.Status != nextitem.SourceError || health.Error != errText(sourceErr) {
		t.Errorf("NEXT_RECOVERY_HEALTH_MISSING: exists=%t health=%+v", exists, health)
	}
	if failed := strings.Join(nextitem.Failed(res.Sources), ","); failed != "privacy_recovery" {
		t.Errorf("NEXT_RECOVERY_FAILURE_NAME: %q", failed)
	}
	line, _ := nextPayload(res, "")["line"].(string)
	if strings.Contains(line, "Nothing is waiting") || !strings.Contains(line, "couldn't check: privacy_recovery") {
		t.Errorf("NEXT_RECOVERY_COVERAGE_LINE: %q", line)
	}
	t.Logf("NEXT_RECOVERY_UNAVAILABLE observed_status=%q source_present=%t warning_rows=%d failed=%v", health.Status, exists, len(res.Items), nextitem.Failed(res.Sources))
}

// A healthy empty recovery source must be distinguishable from an unavailable
// one: explicit available coverage, zero rows and the existing all-clear line.
func TestNextPrivacyRecoveryHealthyEmptyReportsAvailableCoverage(t *testing.T) {
	res := gatherWaiting(context.Background(), fakeSources(nil, nil, emptySnap(), nil, nil), time.Now(), true)
	health, exists := res.Sources["privacy_recovery"]
	if !exists || health.Status != nextitem.SourceOK || health.Count != 0 || health.Error != "" {
		t.Errorf("NEXT_RECOVERY_HEALTHY_COVERAGE_MISSING: exists=%t health=%+v", exists, health)
	}
	if len(res.Items) != 0 || len(nextitem.Failed(res.Sources)) != 0 {
		t.Errorf("NEXT_RECOVERY_FALSE_WARNING: items=%+v failed=%v", res.Items, nextitem.Failed(res.Sources))
	}
	if line := nextPayload(res, "")["line"]; line != "Nothing is waiting on you." {
		t.Errorf("NEXT_RECOVERY_HEALTHY_LINE: %v", line)
	}
	t.Logf("NEXT_RECOVERY_HEALTHY observed_status=%q source_present=%t warning_rows=%d failed=%v", health.Status, exists, len(res.Items), nextitem.Failed(res.Sources))
}

// The new source ledger counts typed recovery rows without changing the
// existing run ledger's inclusive plan/blocked/run/killed definition. The
// ordinary blocked opposite must not inflate privacy recovery's count.
func TestNextPrivacyRecoveryHealthyTypedRowCountsOnlyRecoveryAndPreservesRunLedger(t *testing.T) {
	episode := recoveryWireFixture(t, privacyrecovery.Standard)
	recovery, ok := privacyRecoveryInboxItem(episode)
	if !ok || recovery.PrivacyRecovery == nil || recovery.Notify || recovery.Ref != episode.Descriptor.ID {
		t.Fatal("INSTRUMENT_INVALID: canonical typed recovery row was not delivered")
	}
	ordinary := inboxItem{Kind: "blocked", Urgency: urgencyBlocked, Project: "other-fixture",
		Title: "Ordinary blocked work", Ref: "ordinary-blocker"}
	res := gatherWaiting(context.Background(), fakeSources([]inboxItem{recovery, ordinary}, nil, emptySnap(), nil, nil), time.Now(), true)
	health, exists := res.Sources["privacy_recovery"]
	if !exists || health.Status != nextitem.SourceOK || health.Count != 1 || health.Error != "" {
		t.Errorf("NEXT_RECOVERY_TYPED_COUNT_MISSING: exists=%t health=%+v", exists, health)
	}
	if runs := res.Sources["runs"]; runs.Status != nextitem.SourceOK || runs.Count != 2 || runs.Error != "" {
		t.Errorf("NEXT_RECOVERY_LEGACY_RUN_LEDGER_CHANGED: %+v", runs)
	}
	found := false
	for _, item := range res.Items {
		if item.Ref == recovery.Ref {
			found = true
		}
	}
	if len(res.Items) != 2 || !found || len(nextitem.Failed(res.Sources)) != 0 {
		t.Errorf("NEXT_RECOVERY_TYPED_ROWS_CHANGED: items=%+v failed=%v", res.Items, nextitem.Failed(res.Sources))
	}
	t.Logf("NEXT_RECOVERY_TYPED observed_status=%q source_present=%t recovery_count=%d runs_count=%d rows=%d failed=%v", health.Status, exists, health.Count, res.Sources["runs"].Count, len(res.Items), nextitem.Failed(res.Sources))
}
