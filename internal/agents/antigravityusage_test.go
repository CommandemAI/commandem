package agents

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestParseAntigravityUsage_TwoBucketsEpochZeroAndMissing(t *testing.T) {
	now := time.Date(2026, 12, 6, 7, 0, 0, 0, time.UTC)

	// Case 1 & 2: Two-bucket output ("Gemini Models" and "Claude and GPT models")
	// with epoch-0 resets ("1969-12-31 19:00 EST") on Claude and GPT models.
	sample := `Gemini Models
  Weekly: 94% (resets 2026-12-13 01:55 EST)
  5h: 81% (resets 2026-12-06 06:55 EST)

Claude and GPT models
  Weekly: 100% (resets 1969-12-31 19:00 EST)
  5h: 100% (resets 1969-12-31 19:00 EST)
`
	rep := ParseAntigravityUsage(sample, now)
	if rep == nil {
		t.Fatal("expected non-nil AntigravityQuotaReport")
	}
	if rep.Gemini.Family != AntigravityFamilyGemini {
		t.Fatalf("Gemini.Family = %q, want %q", rep.Gemini.Family, AntigravityFamilyGemini)
	}
	if rep.ClaudeGPT.Family != AntigravityFamilyClaudeGPT {
		t.Fatalf("ClaudeGPT.Family = %q, want %q", rep.ClaudeGPT.Family, AntigravityFamilyClaudeGPT)
	}

	if rep.Gemini.Weekly == nil || rep.Gemini.Weekly.UsedPct == nil || *rep.Gemini.Weekly.UsedPct != 94 {
		t.Fatalf("Gemini.Weekly = %+v, want 94%%", rep.Gemini.Weekly)
	}
	if rep.Gemini.Weekly.ResetsAt == "" || strings.Contains(rep.Gemini.Weekly.ResetsAt, "1969") {
		t.Fatalf("Gemini.Weekly.ResetsAt = %q, want valid 2026 reset", rep.Gemini.Weekly.ResetsAt)
	}
	if rep.Gemini.Weekly.Source != "agy usage" || rep.Gemini.Weekly.AsOf != "2026-12-06T07:00:00Z" {
		t.Fatalf("Gemini.Weekly provenance = (%q, %q)", rep.Gemini.Weekly.Source, rep.Gemini.Weekly.AsOf)
	}

	if rep.Gemini.FiveHour == nil || rep.Gemini.FiveHour.UsedPct == nil || *rep.Gemini.FiveHour.UsedPct != 81 {
		t.Fatalf("Gemini.FiveHour = %+v, want 81%%", rep.Gemini.FiveHour)
	}

	// Epoch-0 reset ("1969-12-31 19:00 EST") means no active window: render "--"/n/a,
	// never a 1969 date and never 0% (or 100%).
	for name, w := range map[string]*AntigravityQuotaWindow{
		"ClaudeGPT.Weekly":   rep.ClaudeGPT.Weekly,
		"ClaudeGPT.FiveHour": rep.ClaudeGPT.FiveHour,
	} {
		if w == nil {
			t.Fatalf("%s = nil, want NotApplicable window", name)
		}
		if !w.NotApplicable {
			t.Fatalf("%s.NotApplicable = false, want true for epoch-0 reset", name)
		}
		if w.UsedPct != nil {
			t.Fatalf("%s.UsedPct = %v, want nil (never 0%% or 100%% on epoch-0 inactive window)", name, *w.UsedPct)
		}
		if w.ResetsAt != "--" {
			t.Fatalf("%s.ResetsAt = %q, want \"--\" (never 1969)", name, w.ResetsAt)
		}
		if w.Source != "agy usage" || w.AsOf != "2026-12-06T07:00:00Z" {
			t.Fatalf("%s provenance = (%q, %q)", name, w.Source, w.AsOf)
		}
	}

	// Case 3: Missing field stays nil (unknown) while an active 0% field stays 0%.
	partial := `Gemini Models
  5h: 0% (resets 2026-12-06 06:55 EST)
`
	repPartial := ParseAntigravityUsage(partial, now)
	if repPartial.Gemini.FiveHour == nil || repPartial.Gemini.FiveHour.UsedPct == nil || *repPartial.Gemini.FiveHour.UsedPct != 0 {
		t.Fatalf("active 0%% window = %+v, want explicit 0%%", repPartial.Gemini.FiveHour)
	}
	if repPartial.Gemini.Weekly != nil {
		t.Fatalf("missing Gemini.Weekly = %+v, want nil (unknown)", repPartial.Gemini.Weekly)
	}
	if repPartial.ClaudeGPT.Weekly != nil || repPartial.ClaudeGPT.FiveHour != nil {
		t.Fatalf("missing ClaudeGPT windows = %+v, want nil (unknown)", repPartial.ClaudeGPT)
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
			return "Gemini Models\n  5h: 10% (resets in 1h)\n", nil
		}
		return "", errors.New("exit status 1")
	}

	rep, err := lim.read(context.Background(), "acct-a", t0, run)
	if err != nil || rep == nil || rep.Gemini.FiveHour == nil {
		t.Fatalf("first call = (%+v, %v), want success", rep, err)
	}
	rep2, err := lim.read(context.Background(), "acct-a", t0.Add(30*time.Second), run)
	if err != nil || rep2 == nil || calls != 1 {
		t.Fatalf("within cooldown: calls=%d err=%v, want cached with calls=1", calls, err)
	}
	if _, err := lim.read(context.Background(), "acct-a", t0.Add(3*time.Minute), run); err == nil {
		t.Fatal("expected error on failed refresh")
	}
	if _, err := lim.read(context.Background(), "acct-a", t0.Add(3*time.Minute+30*time.Second), run); err == nil {
		t.Fatal("expected backoff error")
	}
	if calls != 2 {
		t.Fatalf("during backoff: calls = %d, want 2", calls)
	}
}
