package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/support"
)

// The golden pins the byte-exact `usage --fleet --cached --json` report for a
// fixed fixture set (private HOME, no provider process, no network), so the
// fleet-usage logic can move packages without any wire change. Regenerate only
// for a deliberate, additive wire change: COMMANDEM_UPDATE_GOLDEN=1.
const fleetGoldenPath = "testdata/usage_fleet_cached.golden.json"

func fleetGoldenReport(t *testing.T) []byte {
	t.Helper()
	fleetCachedTestEnv(t)
	for _, name := range geminiKeyEnv {
		t.Setenv(name, "")
	}
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

	// Claude default: both windows, resets far in the future of any real clock.
	cpath := claudeUsageCachePath()
	if err := os.MkdirAll(filepath.Dir(cpath), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{
		"schema_version": 1, "captured_at": now.Add(-5 * time.Minute).Format(time.RFC3339), "profile": "default",
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 42.5, "resets_at": 4102444800},
			"seven_day": map[string]any{"used_percentage": 96, "resets_at": 4102531200},
		},
	})
	if err := os.WriteFile(cpath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	at := now.Add(-5 * time.Minute)
	if err := os.Chtimes(cpath, at, at); err != nil {
		t.Fatal(err)
	}

	// Codex default account: a snapshot bound to its real storage home.
	profiles, err := agentaccount.StorageProfiles("codex")
	if err != nil || len(profiles) == 0 {
		t.Fatalf("codex profiles: %v", err)
	}
	mins, reset := 300, int64(4102444800)
	wk, reset2 := 10080, int64(4102531200)
	snap, _ := json.Marshal(map[string]any{
		"schema_version": 1, "written_at": now.Add(-30 * time.Minute).Format(time.RFC3339),
		"accounts": []any{map[string]any{
			"name": profiles[0].Name, "source_home": profiles[0].Home,
			"report": map[string]any{"checkedAt": now.Add(-30 * time.Minute).Format(time.RFC3339),
				"rateLimits": map[string]any{"limitId": "codex",
					"primary":   map[string]any{"usedPercent": 12.0, "windowDurationMins": mins, "resetsAt": reset},
					"secondary": map[string]any{"usedPercent": 91.0, "windowDurationMins": wk, "resetsAt": reset2}}}}},
	})
	if err := os.MkdirAll(filepath.Dir(support.Path("x")), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(support.Path("usage_fleet_codex.json"), snap, 0o600); err != nil {
		t.Fatal(err)
	}

	// Token estimate cache and two role-labelled receipts for by_role.
	tok, _ := json.Marshal(map[string]any{"computed_at": now.Add(-10 * time.Minute).Format(time.RFC3339), "cost_usd": 12.34, "turns": 7})
	if err := os.WriteFile(support.Path("usage_fleet_tokens.json"), tok, 0o600); err != nil {
		t.Fatal(err)
	}
	var lines []byte
	for _, r := range []map[string]any{
		{"role": "builder", "cost_usd": 1.25, "finished_at": now.Add(-2 * time.Hour).Format(time.RFC3339)},
		{"role": "auditor", "cost_usd": 0.5, "finished_at": now.Add(-26 * time.Hour).Format(time.RFC3339)},
		{"role": "builder", "cost_usd": 2.0, "finished_at": now.Add(-48 * time.Hour).Format(time.RFC3339)},
	} {
		b, _ := json.Marshal(r)
		lines = append(append(lines, b...), '\n')
	}
	if err := os.WriteFile(support.Path("receipts.jsonl"), lines, 0o600); err != nil {
		t.Fatal(err)
	}

	report := readFleetUsageNoProbe(now)
	chats, lanesStatus, coverage := readFleetChatsOnAccountsWithCoverage(now)
	lanes := foldLanesAtLimit(report.Rows, chats)
	report.LanesAtLimit, report.LanesAtLimitStatus = &lanes, lanesStatus
	report.LanesAtLimitCoverage = fleetLanesAtLimitCoverage(report.Rows, chats, coverage, now)
	report.SameAccount = fleetSameAccount()
	b, err := json.MarshalIndent(fleetUsageWire(context.Background(), report), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

func TestFleetUsageCachedJSONGolden(t *testing.T) {
	got := fleetGoldenReport(t)
	if os.Getenv("COMMANDEM_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(fleetGoldenPath, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(fleetGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("usage --fleet --cached --json drifted from the golden.\n got: %s\nwant: %s", got, want)
	}
}
