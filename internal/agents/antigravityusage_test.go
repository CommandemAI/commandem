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
	if !AntigravityUsageLookupEnabled() {
		t.Fatal("AntigravityUsageLookupEnabled() = false by default, want true")
	}
	if err := os.MkdirAll(sup, 0700); err != nil {
		t.Fatalf("mkdir support: %v", err)
	}
	if err := os.WriteFile(support.SettingsPath(), []byte("antigravity_usage_refresh = false\n"), 0600); err != nil {
		t.Fatalf("write settings.toml: %v", err)
	}
	if AntigravityUsageLookupEnabled() {
		t.Fatal("AntigravityUsageLookupEnabled() = true after antigravity_usage_refresh = false in settings.toml")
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

// The real `agy usage` output (owner report, 2026-12-08): tab-separated,
// "Remaining" percentages, "Five Hour" spelled out, a disabled window and an
// epoch reset for an unused window.
const agyUsageRealTable = "Gemini Models\tWeekly Limit Remaining\t0%\t2026-12-13T06:55:20Z\n" +
	"Gemini Models\tFive Hour Limit Remaining\tdisabled\t\n" +
	"Claude and GPT models\tWeekly Limit Remaining\t50%\t2026-12-13T12:39:25Z\n" +
	"Claude and GPT models\tFive Hour Limit Remaining\t100%\t1970-01-01T00:00:00Z\n"

func TestParseAntigravityUsage_RealTableEveryBucket(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	rep := ParseAntigravityUsage(agyUsageRealTable, now)

	gw := rep.Gemini.Weekly
	if gw == nil || gw.UsedPct == nil || *gw.UsedPct != 100 || gw.RemainingPct == nil || *gw.RemainingPct != 0 || gw.ResetsAt != "2026-12-13T06:55:20Z" {
		t.Fatalf("Gemini weekly = %+v, want 0%% remaining (100%% used), reset 2026-12-13T06:55:20Z", gw)
	}
	g5 := rep.Gemini.FiveHour
	if g5 == nil || !g5.Disabled || g5.UsedPct != nil {
		t.Fatalf("Gemini 5h = %+v, want a disabled window", g5)
	}
	cw := rep.ClaudeGPT.Weekly
	if cw == nil || cw.UsedPct == nil || *cw.UsedPct != 50 || cw.RemainingPct == nil || *cw.RemainingPct != 50 || cw.ResetsAt != "2026-12-13T12:39:25Z" {
		t.Fatalf("Claude/GPT weekly = %+v, want 50%% remaining", cw)
	}
	c5 := rep.ClaudeGPT.FiveHour
	if c5 == nil || !c5.NotApplicable || c5.UsedPct != nil || c5.ResetsAt != "--" {
		t.Fatalf("Claude/GPT 5h = %+v, want epoch reset as not applicable", c5)
	}
}

const agyUsageRealJSON = `{"conversation_id":"","status":"SUCCESS","response":"x","command":{"name":"usage","data":{"groups":[` +
	`{"name":"Gemini Models","buckets":[{"window":"weekly","remaining_fraction":0,"reset_time":"2026-12-13T06:55:20Z"},{"window":"5h","disabled":true,"remaining_fraction":1}]},` +
	`{"name":"Claude and GPT models","buckets":[{"window":"weekly","remaining_fraction":0.5,"reset_time":"2026-12-13T12:39:25Z"},{"window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}]}]}}}`

func TestParseAntigravityUsage_JSONEnvelope(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	rep := ParseAntigravityUsage(agyUsageRealJSON, now)
	if rep.Gemini.Weekly == nil || *rep.Gemini.Weekly.UsedPct != 100 || rep.Gemini.Weekly.ResetsAt != "2026-12-13T06:55:20Z" {
		t.Fatalf("gemini weekly = %+v", rep.Gemini.Weekly)
	}
	if rep.Gemini.FiveHour == nil || !rep.Gemini.FiveHour.Disabled {
		t.Fatalf("gemini 5h = %+v", rep.Gemini.FiveHour)
	}
	if rep.ClaudeGPT.Weekly == nil || *rep.ClaudeGPT.Weekly.RemainingPct != 50 {
		t.Fatalf("claude weekly = %+v", rep.ClaudeGPT.Weekly)
	}
	if rep.ClaudeGPT.FiveHour == nil || !rep.ClaudeGPT.FiveHour.NotApplicable {
		t.Fatalf("claude 5h = %+v", rep.ClaudeGPT.FiveHour)
	}
	if a, b := rep.Fingerprint(), ParseAntigravityUsage(agyUsageRealTable, now).Fingerprint(); a == "" || a != b {
		t.Fatalf("JSON and table are one quota; fingerprints differ: %q vs %q", a, b)
	}
	if hit, w, _ := rep.FamilyExhausted(AntigravityFamilyGemini); !hit || w != "weekly" {
		t.Fatal("gemini must read as exhausted")
	}
	if hit, _, _ := rep.FamilyExhausted(AntigravityFamilyClaudeGPT); hit {
		t.Fatal("claude/gpt has 50% left")
	}
}

func TestAntigravityUsageIsKeyedPerAccountAndKeepsLastGood(t *testing.T) {
	lim := newAntigravityUsageLimiter()
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	calls := map[string]int{}
	fail := map[string]bool{}
	run := func(_ context.Context, home string) (string, error) {
		calls[home]++
		if fail[home] {
			return "", errors.New("exit status 1")
		}
		return agyUsageRealJSON, nil
	}
	for _, h := range []string{"/h/default", "/h/gmail"} {
		if rep, err := lim.readOrStale(context.Background(), h, t0, run); err != nil || !rep.HasAnyWindow() {
			t.Fatalf("%s: %v", h, err)
		}
	}
	if calls["/h/default"] != 1 || calls["/h/gmail"] != 1 {
		t.Fatalf("each account is polled with its own home: %v", calls)
	}
	fail["/h/gmail"] = true
	rep, err := lim.readOrStale(context.Background(), "/h/gmail", t0.Add(3*time.Minute), run)
	if err != nil || !rep.HasAnyWindow() || rep.Gap == "" {
		t.Fatalf("failed refresh should serve the last good report with a gap: %+v %v", rep, err)
	}
	if rep, err := lim.readOrStale(context.Background(), "/h/default", t0.Add(3*time.Minute), run); err != nil || rep.Gap != "" {
		t.Fatalf("default unaffected: %+v %v", rep, err)
	}
}
