package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/support"
)

// fleetHostileCodexEnv builds a temp HOME with a signed-in default home and a
// signed-in named account "team", a fake codex that reports 21 for any home
// and 67 for a home ending in "team", and an inherited CODEX_HOME that points
// at the NAMED home (the condition that mislabelled the default row).
func fleetHostileCodexEnv(t *testing.T) (defaultHome, teamHome string) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// The Codex fixture must never start the host's Antigravity CLI. It
	// can leave children writing under the test HOME after the quota read.
	if err := os.WriteFile(support.SettingsPath(), []byte("antigravity_usage_refresh = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	defaultHome = filepath.Join(home, ".codex")
	if err := os.MkdirAll(defaultHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultHome, "auth.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	team, err := agentaccount.Add("codex", "team")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(team.Home, "auth.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	wrapper := filepath.Join(t.TempDir(), "codex")
	body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestFleetCodexQuotaFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	t.Setenv("COMMANDEM_FLEET_QUOTA_FIXTURE", "1")
	t.Setenv("CODEX_HOME", team.Home) // inherited from a named-account tab
	return defaultHome, team.Home
}

func codexUsedByAccount(rep fleetUsageReport) map[string]float64 {
	got := map[string]float64{}
	for _, row := range rep.Rows {
		if row.Provider == "codex" && row.UsedPct != nil {
			got[row.Account] = *row.UsedPct
		}
	}
	return got
}

// (a) and (b): an inherited CODEX_HOME must not turn the default row into the
// named account's figure, and the named row keeps its own.
func TestFleetCodexDefaultRowIgnoresInheritedCodexHome(t *testing.T) {
	fleetHostileCodexEnv(t)
	got := codexUsedByAccount(readFleetUsageContext(context.Background(), time.Now()))
	if got["default"] != 21 {
		t.Fatalf("default row took another account's figure: %+v", got)
	}
	if got["team"] != 67 {
		t.Fatalf("named row lost its own figure: %+v", got)
	}
}

func writeRawFleetCodexSnapshot(t *testing.T, accounts string) {
	t.Helper()
	raw := `{"schema_version":1,"written_at":"2026-11-16T00:00:00Z","accounts":` + accounts + `}`
	if err := os.WriteFile(support.Path("usage_fleet_codex.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fleetCachedReport(codexPrimary int, home string) string {
	h := ""
	if home != "" {
		h = `"source_home":` + mustJSON(home) + `,`
	}
	return `{"name":"%NAME%",` + h + `"report":{"checkedAt":"2026-11-16T00:00:00Z","rateLimits":{"limitId":"codex","primary":{"usedPercent":` +
		itoa(codexPrimary) + `,"windowDurationMins":10080}}}}`
}

func mustJSON(s string) string { b, _ := json.Marshal(s); return string(b) }
func itoa(n int) string        { b, _ := json.Marshal(n); return string(b) }

// (c): a cached default entry read from the named home, and a pre-provenance
// default entry, are unknown until refreshed; a matching one is served.
func TestFleetCodexCachedDefaultFromWrongHomeIsNotServed(t *testing.T) {
	defaultHome, teamHome := fleetHostileCodexEnv(t)
	now := time.Date(2026, 11, 16, 0, 5, 0, 0, time.UTC)
	entry := func(name, home string, used int) string {
		return strings.Replace(fleetCachedReport(used, home), "%NAME%", name, 1)
	}
	cases := []struct {
		label   string
		entries string
		want    map[string]float64
	}{
		{"default read from named home", "[" + entry("default", teamHome, 79) + "," + entry("team", teamHome, 79) + "]", map[string]float64{"team": 79}},
		{"legacy default without provenance", "[" + entry("default", "", 79) + "]", map[string]float64{}},
		{"matching homes served", "[" + entry("default", defaultHome, 100) + "," + entry("team", teamHome, 67) + "]", map[string]float64{"default": 100, "team": 67}},
	}
	for _, c := range cases {
		writeRawFleetCodexSnapshot(t, c.entries)
		got := codexUsedByAccount(readFleetUsageNoProbe(now))
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v want %+v", c.label, got, c.want)
		}
	}
}

// A refresh records the home each figure was read from, and a failed refresh
// never carries a figure forward from a different home.
func TestFleetCodexSnapshotRecordsSourceHome(t *testing.T) {
	defaultHome, teamHome := fleetHostileCodexEnv(t)
	// Detect accidental launches of an unrelated provider without starting
	// the real agy binary against the fixture HOME.
	agy := filepath.Join(t.TempDir(), "agy")
	agyStarted := filepath.Join(t.TempDir(), "agy-started")
	if err := os.WriteFile(agy, []byte("#!/bin/sh\n: > \"$COMMANDEM_TEST_AGY_STARTED\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", agy)
	t.Setenv("COMMANDEM_TEST_AGY_STARTED", agyStarted)
	readFleetUsageContext(context.Background(), time.Now())
	if _, err := os.Stat(agyStarted); !os.IsNotExist(err) {
		t.Fatalf("Codex snapshot fixture must not launch Antigravity: marker check %v", err)
	}
	b, err := os.ReadFile(support.Path("usage_fleet_codex.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Accounts []struct {
			Name       string `json:"name"`
			SourceHome string `json:"source_home"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(b, &snap); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range snap.Accounts {
		got[a.Name] = a.SourceHome
	}
	if got["default"] != defaultHome || got["team"] != teamHome {
		t.Fatalf("source homes not recorded: %+v", got)
	}
}

// (d): the row wire shape keeps every existing key.
func TestFleetUsageRowKeepsFrozenKeys(t *testing.T) {
	f, i, s := 1.0, int64(1), "x"
	b, err := json.Marshal(fleetUsageRow{Provider: s, Account: s, Kind: s, Window: s, Evidence: s, UsedPct: &f, AmountUSD: &f, ResetsAt: s, AsOf: s, Freshness: &i, Source: s, ConsoleURL: s, LimitState: s, CacheState: s})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"account", "amount_usd", "as_of", "cache_state", "console_url", "evidence", "freshness", "kind", "limit_state", "provider", "resets_at", "source", "used_pct", "window"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("row keys changed: %v", keys)
	}
}
