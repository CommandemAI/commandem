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

// The exact refusal that stopped a --wait-quota autopilot on 2026-09-24
// instead of parking it: the marker was unknown AND the reset unparseable.
func TestClaudeSessionLimitIsQuotaWithReset(t *testing.T) {
	msg := "claude (bypassPermissions) failed: You've hit your session limit · resets 9am (America/New_York)"
	err := ClassifyQuotaError("claude", "default", errors.New(msg))
	var q *QuotaExhaustedError
	if !errors.As(err, &q) {
		t.Fatalf("session limit not classified as quota: %v", err)
	}
	if q.Window != "five_hour" {
		t.Fatalf("window = %q, want five_hour", q.Window)
	}
	ny, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 9, 24, 7, 18, 0, 0, ny)
	if got := quotaResetAt(msg, now); got != "2026-09-24T13:00:00Z" {
		t.Fatalf("reset = %q, want 9am New York today (13:00Z)", got)
	}
	// Past the stated time -> next day; minutes and pm; zone differs from now's.
	if got := quotaResetAt("session limit · resets 3:10pm (America/New_York)", time.Date(2026, 9, 24, 16, 0, 0, 0, ny)); got != "2026-09-25T19:10:00Z" {
		t.Fatalf("pm reset = %q", got)
	}
	if got := quotaResetAt("resets 9am (America/New_York)", now.In(time.UTC)); got != "2026-09-24T13:00:00Z" {
		t.Fatalf("zone must come from the message, not now: %q", got)
	}
	// Never a clock without am/pm.
	if got := quotaResetAt("usage limit; resets 5 times a day", now); got != "" {
		t.Fatalf("non-clock text parsed as reset: %q", got)
	}
}

// Codex words its refusal with a typographic apostrophe (observed 2026-11-30).
func TestClassifyQuotaErrorCurlyApostropheCodex(t *testing.T) {
	err := errors.New("Codex turn failed: You’ve hit your usage limit. Visit https://chatgpt.com/settings/usage to purchase more credits or try again later.")
	var q *QuotaExhaustedError
	if !errors.As(ClassifyQuotaError("codex", "default", err), &q) {
		t.Fatalf("curly-apostrophe usage limit not classified as quota")
	}
}
