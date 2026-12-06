package agents

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestParseAntigravityUsage_FullMissingAndZero(t *testing.T) {
	now := time.Date(2026, 12, 6, 7, 0, 0, 0, time.UTC)

	sample := `Antigravity usage:
  Gemini 5h: 42% (resets in 2h30m)
  Gemini weekly: 18.5% (resets Dec 10 at 3:00 PM)
  Claude/GPT 5h: 0% (resets in 4h15m)
`
	rep := ParseAntigravityUsage(sample, now)
	if rep == nil {
		t.Fatal("expected non-nil AntigravityQuotaReport")
	}
	if rep.Source != "agy usage" || rep.AsOf != "2026-12-06T07:00:00Z" {
		t.Fatalf("provenance = (%q, %q)", rep.Source, rep.AsOf)
	}
	if rep.Gemini5h == nil || rep.Gemini5h.UsedPct == nil || *rep.Gemini5h.UsedPct != 42 {
		t.Fatalf("Gemini5h = %+v, want 42%%", rep.Gemini5h)
	}
	if rep.GeminiWeekly == nil || rep.GeminiWeekly.UsedPct == nil || *rep.GeminiWeekly.UsedPct != 18.5 {
		t.Fatalf("GeminiWeekly = %+v, want 18.5%%", rep.GeminiWeekly)
	}
	if rep.ClaudeGPT5h == nil || rep.ClaudeGPT5h.UsedPct == nil || *rep.ClaudeGPT5h.UsedPct != 0 {
		t.Fatalf("ClaudeGPT5h = %+v, want explicit 0%%", rep.ClaudeGPT5h)
	}
	if rep.ClaudeGPTWeekly != nil {
		t.Fatalf("ClaudeGPTWeekly = %+v, want nil for missing field", rep.ClaudeGPTWeekly)
	}
}

func TestAntigravityUsageOptInViaSettingsToml(t *testing.T) {
	sup := filepath.Join(t.TempDir(), "support")
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	if AntigravityUsageLookupEnabled() {
		t.Fatal("AntigravityUsageLookupEnabled() = true by default, want false")
	}
	if err := os.MkdirAll(sup, 0700); err != nil {
		t.Fatalf("mkdir support: %v", err)
	}
	if err := os.WriteFile(support.SettingsPath(), []byte("antigravity_usage_refresh = true\n"), 0600); err != nil {
		t.Fatalf("write settings.toml: %v", err)
	}
	if !AntigravityUsageLookupEnabled() {
		t.Fatal("AntigravityUsageLookupEnabled() = false after enabling antigravity_usage_refresh in settings.toml")
	}
}

func TestAntigravityUsageRateLimitAndBackoff(t *testing.T) {
	lim := newAntigravityUsageLimiter()
	t0 := time.Date(2026, 12, 6, 7, 0, 0, 0, time.UTC)
	calls := 0
	run := func(ctx context.Context, home string) (string, error) {
		calls++
		if calls == 1 {
			return "Gemini 5h: 10% (resets in 1h)\n", nil
		}
		return "", errors.New("exit status 1")
	}

	// First call succeeds.
	rep, err := lim.read(context.Background(), "acct-a", t0, run)
	if err != nil || rep == nil || rep.Gemini5h == nil {
		t.Fatalf("first call = (%+v, %v), want success", rep, err)
	}
	// Within cooldown (30s later), must return cached report without calling run again.
	rep2, err := lim.read(context.Background(), "acct-a", t0.Add(30*time.Second), run)
	if err != nil || rep2 == nil || calls != 1 {
		t.Fatalf("within cooldown: calls=%d err=%v, want cached with calls=1", calls, err)
	}
	// After cooldown (3m later), run fails -> triggers backoff.
	if _, err := lim.read(context.Background(), "acct-a", t0.Add(3*time.Minute), run); err == nil {
		t.Fatal("expected error on failed refresh")
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	// During backoff (30s after failure), must NOT call run again.
	if _, err := lim.read(context.Background(), "acct-a", t0.Add(3*time.Minute+30*time.Second), run); err == nil {
		t.Fatal("expected backoff error")
	}
	if calls != 2 {
		t.Fatalf("during backoff: calls = %d, want 2 (no retry during backoff)", calls)
	}
}
