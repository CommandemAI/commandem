package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func TestLoadClaudeRealUsageDropsStaleWindow(t *testing.T) {
	// A window whose reset has PASSED since capture is stale-across-reset and
	// must be dropped (the 73%-shown-when-actually-27% bug); a still-open
	// window survives.
	past := time.Now().Add(-24 * time.Hour).Unix()
	future := time.Now().Add(24 * time.Hour).Unix()
	var in statusLineInput
	in.RateLimits = json.RawMessage(fmt.Sprintf(
		`{"five_hour":{"used_percentage":12,"resets_at":%d},"seven_day":{"used_percentage":73,"resets_at":%d}}`,
		future, past))
	if err := writeClaudeUsageCache(in); err != nil {
		t.Fatalf("write: %v", err)
	}
	defer func() { _ = os.Remove(claudeUsageCachePath()) }()
	r := loadClaudeRealUsage()
	if r == nil {
		t.Fatal("nil: the fresh five_hour window should keep the report alive")
	}
	if r.SevenDay != nil {
		t.Errorf("stale seven_day (reset in the past) should be dropped, got %+v", r.SevenDay)
	}
	if r.FiveHour == nil || r.FiveHour.UsedPercentage != 12 {
		t.Errorf("fresh five_hour should survive, got %+v", r.FiveHour)
	}
}

func TestFormatStatusLine(t *testing.T) {
	var in statusLineInput
	in.Model.DisplayName = "Opus 4.8"
	in.Cost.TotalCostUSD = 0.42
	in.RateLimits = json.RawMessage(`{"five_hour":{"used_percentage":37.5},"seven_day":{"used_percentage":62.1}}`)
	got := formatStatusLine(in)
	want := "Opus 4.8 · 5h:38% · 7d:62% · $0.42"
	if got != want {
		t.Errorf("formatStatusLine = %q, want %q", got, want)
	}

	// No rate_limits (non-subscriber / cold start): model + cost only.
	var bare statusLineInput
	bare.Model.DisplayName = "Sonnet 4.6"
	if g := formatStatusLine(bare); g != "Sonnet 4.6" {
		t.Errorf("bare = %q, want %q", g, "Sonnet 4.6")
	}

	// Nothing at all -> never empty (an empty status line looks broken).
	if g := formatStatusLine(statusLineInput{}); g != "polaris" {
		t.Errorf("empty = %q, want polaris", g)
	}
}

func TestClaudeUsageCacheFollowsNamedProfile(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	profile, err := agentaccount.Add("claude", "team")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", profile.Home)
	if got := currentClaudeUsageAccount(); got != "team" {
		t.Fatalf("selected usage account=%q want team", got)
	}
	in := statusLineInput{RateLimits: json.RawMessage(`{"five_hour":{"used_percentage":42}}`)}
	if err := writeClaudeUsageCacheForAccount(in, currentClaudeUsageAccount()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(claudeUsageCachePath()); !os.IsNotExist(err) {
		t.Fatalf("named statusline contaminated default cache: %v", err)
	}
	if got := loadClaudeRealUsageForAccount("team"); got == nil || got.FiveHour == nil || got.FiveHour.UsedPercentage != 42 {
		t.Fatalf("named statusline usage missing: %+v", got)
	}
}

func TestClaudeUsageCacheRejectsUnmanagedConfigRoot(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "unmanaged"))
	if got := currentClaudeUsageAccount(); got != accountSourceEnv {
		t.Fatalf("unmanaged root account=%q want %q", got, accountSourceEnv)
	}
	in := statusLineInput{RateLimits: json.RawMessage(`{"five_hour":{"used_percentage":42}}`)}
	cacheClaudeStatusLineUsage(in)
	if _, err := os.Stat(claudeUsageCachePath()); !os.IsNotExist(err) {
		t.Fatalf("unmanaged root wrote default cache: %v", err)
	}
}

func TestLoadClaudeRealUsageRoundTrip(t *testing.T) {
	// Write a payload through the same path the command uses, then load it.
	var in statusLineInput
	in.Model.DisplayName = "Opus 4.8"
	in.RateLimits = json.RawMessage(`{"five_hour":{"used_percentage":40,"status":"allowed"},"seven_day":{"used_percentage":55},"seven_day_opus":{"used_percentage":70}}`)
	if err := writeClaudeUsageCache(in); err != nil {
		t.Fatalf("writeClaudeUsageCache: %v", err)
	}
	defer func() { _ = os.Remove(claudeUsageCachePath()) }()

	r := loadClaudeRealUsage()
	if r == nil {
		t.Fatal("loadClaudeRealUsage returned nil after a write")
	}
	if r.Model != "Opus 4.8" {
		t.Errorf("model = %q", r.Model)
	}
	if r.FiveHour == nil || r.FiveHour.UsedPercentage != 40 {
		t.Errorf("five_hour = %+v", r.FiveHour)
	}
	if r.FiveHour.Status != "allowed" {
		t.Errorf("five_hour status = %q", r.FiveHour.Status)
	}
	if r.SevenDay == nil || r.SevenDay.UsedPercentage != 55 {
		t.Errorf("seven_day = %+v", r.SevenDay)
	}
	if r.SevenDayOpus == nil || r.SevenDayOpus.UsedPercentage != 70 {
		t.Errorf("seven_day_opus = %+v", r.SevenDayOpus)
	}
}

func TestLoadClaudeRealUsageAbsent(t *testing.T) {
	// A cache with no rate_limits windows yields nil (callers fall back).
	var in statusLineInput
	in.RateLimits = json.RawMessage(`{}`)
	if err := writeClaudeUsageCache(in); err != nil {
		t.Fatalf("write: %v", err)
	}
	defer func() { _ = os.Remove(claudeUsageCachePath()) }()
	if r := loadClaudeRealUsage(); r != nil {
		t.Errorf("expected nil for empty rate_limits, got %+v", r)
	}
}

func TestHarvestedUsageSummaryOmitsAbsentWindows(t *testing.T) {
	w := func(p float64) *claudeRealWindow { return &claudeRealWindow{UsedPercentage: p} }
	cases := []struct {
		name string
		u    *claudeRealUsage
		want string
	}{
		{"weekly only", &claudeRealUsage{SevenDay: w(33)}, "7d 33%"},
		{"both", &claudeRealUsage{FiveHour: w(12), SevenDay: w(33)}, "5h 12%, 7d 33%"},
		{"reported zero stays", &claudeRealUsage{FiveHour: w(0), SevenDay: w(0)}, "5h 0%, 7d 0%"},
		{"full stays", &claudeRealUsage{SevenDay: w(100)}, "7d 100%"},
		{"no evidence", &claudeRealUsage{}, "no windows reported"},
		{"nil", nil, "no windows reported"},
	}
	for _, tc := range cases {
		if got := harvestedUsageSummary(tc.u); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDefaultClaudeUsageUsesPhysicalBillingHomeInManagedLane(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	profile, err := agentaccount.Add("claude", "console")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(profile.Home, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile.Home, ".claude.json"), []byte(`{"oauthAccount":{"billingType":"prepaid"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	defaultConfig := filepath.Join(os.Getenv("HOME"), ".claude.json")
	if err := os.WriteFile(defaultConfig, []byte(`{"oauthAccount":{"billingType":"stripe_subscription"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	in := statusLineInput{RateLimits: json.RawMessage(`{"five_hour":{"used_percentage":32}}`)}
	if err := writeClaudeUsageCacheForAccount(in, "default"); err != nil {
		t.Fatal(err)
	}
	if got := loadClaudeRealUsageForAccount("default"); got == nil || got.FiveHour == nil || got.FiveHour.UsedPercentage != 32 {
		t.Fatalf("fixture did not record the default subscription window: %+v", got)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", profile.Home)
	if err := writeClaudeUsageCacheForAccount(in, "console"); err != nil {
		t.Fatal(err)
	}
	if got := loadClaudeRealUsageForAccount("default"); got == nil || got.FiveHour == nil || got.FiveHour.UsedPercentage != 32 {
		t.Errorf("physical default subscription window missing from managed Console lane: %+v", got)
	}
	if got := loadClaudeRealUsageForAccount("console"); got != nil {
		t.Errorf("named Console account displayed a subscription window: %+v", got)
	}
}
