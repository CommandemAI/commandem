package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func fleetCachedTestEnv(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	// Provider-home overrides inherited from a live tab must not escape HOME.
	providerHome := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(providerHome, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(providerHome, "codex"))
	t.Setenv("GROK_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(providerHome, "config"))
	t.Setenv("COMMANDEM_CLAUDE_BIN", filepath.Join(providerHome, "no-claude-probe"))
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(providerHome, "no-codex-probe"))
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_PROFILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_SHARED_CREDENTIALS_FILE"} {
		t.Setenv(k, "")
	}
}

func writeClaudeUsageFixture(t *testing.T, fivePct, weekPct float64, captured time.Time) {
	t.Helper()
	reset := captured.Add(4 * time.Hour).Unix()
	raw, _ := json.Marshal(map[string]any{
		"schema_version": 1, "captured_at": captured.UTC().Format(time.RFC3339), "profile": "default",
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": fivePct, "resets_at": reset},
			"seven_day": map[string]any{"used_percentage": weekPct, "resets_at": reset + 86400},
		},
	})
	path := claudeUsageCachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, captured, captured); err != nil {
		t.Fatal(err)
	}
}

func fleetRow(t *testing.T, rep fleetUsageReport, provider, window string) fleetUsageRow {
	t.Helper()
	for _, r := range rep.Rows {
		if r.Provider == provider && r.Window == window && r.Kind == "subscription" {
			return r
		}
	}
	t.Fatalf("no %s %s subscription row in %+v", provider, window, rep.Rows)
	return fleetUsageRow{}
}

func TestFleetLimitStateThresholds(t *testing.T) {
	pct := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		pct  *float64
		want string
	}{{nil, fleetLimitUnknown}, {pct(0), fleetLimitOK}, {pct(89.9), fleetLimitOK}, {pct(90), fleetLimitNear}, {pct(94.9), fleetLimitNear}, {pct(95), fleetLimitAt}, {pct(97), fleetLimitAt}, {pct(100), fleetLimitAt}} {
		if got := fleetLimitState(fleetUsageRow{UsedPct: tc.pct}); got != tc.want {
			t.Errorf("limit state for %v = %q, want %q", tc.pct, got, tc.want)
		}
	}
	// Every folded row carries a state; a row with no percentage is unknown,
	// never ok.
	for _, r := range foldFleetUsage(fleetUsageInputs{Now: time.Now()}) {
		if r.LimitState != fleetLimitUnknown {
			t.Errorf("row without evidence claimed %q: %+v", r.LimitState, r)
		}
	}
}

func TestFleetUsageNoProbeEmptyCacheIsLabelledNotZero(t *testing.T) {
	fleetCachedTestEnv(t)
	rep := readFleetUsageNoProbe(time.Now())
	if rep.Cache == nil || rep.Cache.State != fleetCacheEmpty || rep.Cache.AsOf != "" {
		t.Fatalf("empty cache not labelled: %+v", rep.Cache)
	}
	for _, r := range rep.Rows {
		if r.UsedPct != nil {
			t.Errorf("empty cache invented a percentage: %+v", r)
		}
		if (r.Provider == "claude" || r.Provider == "codex") && r.Kind == "subscription" && r.CacheState != fleetCacheEmpty {
			t.Errorf("row not labelled empty: %+v", r)
		}
	}
	if _, err := os.Stat(support.Path("usage_fleet_codex.json")); !os.IsNotExist(err) {
		t.Errorf("no-probe read wrote the codex snapshot: %v", err)
	}
}

func TestFleetUsageNoProbeFreshAndStaleClaudeRows(t *testing.T) {
	fleetCachedTestEnv(t)
	now := time.Now()
	writeClaudeUsageFixture(t, 62, 97, now.Add(-time.Minute))
	rep := readFleetUsageNoProbe(now)
	week := fleetRow(t, rep, "claude", "7d")
	if week.UsedPct == nil || *week.UsedPct != 97 || week.LimitState != fleetLimitAt || week.CacheState != fleetCacheFresh {
		t.Fatalf("fresh 97%% row: %+v", week)
	}
	if five := fleetRow(t, rep, "claude", "5h"); five.LimitState != fleetLimitOK {
		t.Fatalf("62%% row: %+v", five)
	}
	if rep.Cache == nil || rep.Cache.State != fleetCacheFresh || rep.Cache.AsOf == "" {
		t.Fatalf("fresh cache label: %+v", rep.Cache)
	}

	writeClaudeUsageFixture(t, 62, 97, now.Add(-40*time.Minute))
	rep = readFleetUsageNoProbe(now)
	week = fleetRow(t, rep, "claude", "7d")
	// A stale number is kept and labelled, never dropped and never current.
	if week.UsedPct == nil || *week.UsedPct != 97 || week.CacheState != fleetCacheStale || week.LimitState != fleetLimitAt {
		t.Fatalf("stale row: %+v", week)
	}
	if rep.Cache.State != fleetCacheStale {
		t.Fatalf("stale cache label: %+v", rep.Cache)
	}
}

func TestFleetUsageNoProbeNeverStartsCodexAndServesSnapshot(t *testing.T) {
	fleetCachedTestEnv(t)
	home := os.Getenv("HOME")
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "auth.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A codex binary that leaves a marker if anything starts it.
	marker := filepath.Join(t.TempDir(), "codex-started")
	wrapper := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho started > '"+marker+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	now := time.Now()
	rep := readFleetUsageNoProbe(now)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("no-probe read started the codex binary")
	}
	row := fleetRow(t, rep, "codex", "plan")
	if row.UsedPct != nil || row.CacheState != fleetCacheEmpty || !strings.Contains(row.Source, "usage --fleet") {
		t.Fatalf("codex without a snapshot: %+v", row)
	}

	mins, reset := 10080, now.Add(48*time.Hour).Unix()
	defaultHome := filepath.Join(os.Getenv("HOME"), ".codex")
	saveFleetCodexSnapshot([]fleetCodexAccount{{Name: "default", Home: defaultHome, Report: &agents.CodexQuotaReport{
		CheckedAt:  now.Add(-2 * time.Minute),
		RateLimits: &agents.CodexQuotaSnapshot{LimitID: "codex", Primary: &agents.CodexQuotaWindow{UsedPercent: 97, WindowDurationMins: &mins, ResetsAt: &reset}},
	}}}, now)
	rep = readFleetUsageNoProbe(now)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("no-probe read started the codex binary")
	}
	row = fleetRow(t, rep, "codex", "7d")
	if row.UsedPct == nil || *row.UsedPct != 97 || row.LimitState != fleetLimitAt || row.CacheState != fleetCacheFresh {
		t.Fatalf("codex snapshot row: %+v", row)
	}
	// A failed later probe keeps the last known report instead of wiping it.
	saveFleetCodexSnapshot([]fleetCodexAccount{{Name: "default", Home: defaultHome, Source: "quota read timed out"}}, now.Add(time.Hour))
	rep = readFleetUsageNoProbe(now.Add(time.Hour))
	row = fleetRow(t, rep, "codex", "7d")
	if row.UsedPct == nil || *row.UsedPct != 97 || row.CacheState != fleetCacheStale {
		t.Fatalf("stale codex snapshot row: %+v", row)
	}
}

func TestUsageFleetCachedFlagContract(t *testing.T) {
	fleetCachedTestEnv(t)
	if code, out := execVerb(t, "usage", "--cached", "--json"); code != 2 {
		t.Fatalf("--cached without --fleet: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "usage", "--fleet", "--cached", "--refresh-estimate", "--json"); code != 2 {
		t.Fatalf("--cached with --refresh-estimate: code=%d out=%s", code, out)
	}
	code, out := execVerb(t, "usage", "--fleet", "--cached", "--json")
	if code != 0 {
		t.Fatal(out)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err, out)
	}
	for _, key := range []string{"schema_version", "rows", "demotions", "escalations", "cache"} {
		if _, ok := wire[key]; !ok {
			t.Errorf("cached report lacks %q: %s", key, out)
		}
	}
	// The uncached verb keeps its frozen shape plus the additive row field.
	code, out = execVerb(t, "usage", "--fleet", "--json")
	var uncached struct {
		Rows []map[string]json.RawMessage `json:"rows"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &uncached) != nil || len(uncached.Rows) == 0 || strings.Contains(out, `"cache":`) || strings.Contains(out, `"cache_state"`) {
		t.Fatalf("uncached report shape: %s", out)
	}
	for _, row := range uncached.Rows {
		if string(row["limit_state"]) != `"unknown"` {
			t.Fatalf("uncached row limit_state = %s", row["limit_state"])
		}
	}
	if takesValue, ok := controlReadFlags["usage"]["--cached"]; !ok || takesValue {
		t.Fatal("--cached must be a reviewed boolean control flag")
	}
}

func TestFleetUsageNoProbeIncludesConfiguredGrokAccounts(t *testing.T) {
	fleetCachedTestEnv(t)
	defaultHome := filepath.Join(os.Getenv("HOME"), ".grok")
	if err := os.Mkdir(defaultHome, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultHome, "auth.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := agentaccount.Add("grok", "fixture"); err != nil {
		t.Fatal(err)
	}

	seen := make(map[string]string)
	for _, row := range readFleetUsageNoProbe(time.Now()).Rows {
		if row.Provider != "grok" {
			continue
		}
		if row.Kind != "subscription" || row.UsedPct != nil || row.Evidence != usagefleet.EvidenceUnavailable ||
			row.LimitState != fleetLimitUnknown || row.CacheState != fleetCacheEmpty {
			t.Errorf("Grok account has unsupported quota evidence: %+v", row)
		}
		if _, exists := seen[row.Account]; exists {
			t.Errorf("duplicate Grok account %q", row.Account)
		}
		seen[row.Account] = row.Source
	}
	if len(seen) != 2 || seen[agentaccount.DefaultName] != usagefleet.GrokReasonNoCommand ||
		seen["fixture"] != usagefleet.GrokReasonSignedOut {
		t.Fatalf("Grok fleet evidence = %v, want one unknown row for each configured account", seen)
	}
}
