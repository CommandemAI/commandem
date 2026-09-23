package agents

import (
	"errors"
	"testing"
	"time"
)

func TestClassifyQuotaError(t *testing.T) {
	err := ClassifyQuotaError("codex", "work", errors.New("You've hit your usage limit; resets at 2026-09-23T10:30:00-04:00"))
	provider, account, reset, ok := QuotaDetails(err)
	if !ok || provider != "codex" || account != "work" || reset != "2026-09-23T14:30:00Z" {
		t.Fatalf("quota details = %q %q %q %v", provider, account, reset, ok)
	}
	ordinary := errors.New("provider connection reset")
	if got := ClassifyQuotaError("codex", "work", ordinary); got != ordinary {
		t.Fatalf("ordinary error was reclassified: %v", got)
	}
}

func TestQuotaResetAtClockUsesNextOccurrence(t *testing.T) {
	now := time.Date(2026, 9, 23, 14, 0, 0, 0, time.FixedZone("EDT", -4*60*60))
	if got := quotaResetAt("No credits remaining; resets at 01:30.", now); got != "2026-09-24T05:30:00Z" {
		t.Fatalf("reset = %q", got)
	}
	if got := quotaResetAt(`quota exceeded, resetsAt: 1790157600`, now); got != "2026-09-23T10:00:00Z" {
		t.Fatalf("unix reset = %q", got)
	}
}
