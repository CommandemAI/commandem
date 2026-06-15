package main

import (
	"encoding/json"
	"os"
	"testing"
)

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
