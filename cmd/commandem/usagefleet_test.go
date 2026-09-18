package main

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestUsageFleetFold(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	fixture, err := os.ReadFile("testdata/usagefleet/claude_usage.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeUsageCachePath(), fixture, 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 18, 12, 1, 0, 0, time.UTC)
	in := fleetUsageInputs{Now: now, Claude: loadClaudeRealUsage(), ClaudeWritten: now.Add(-time.Minute), CodexAuth: "not logged in", GeminiExhausted: true, GeminiObserved: now.Add(-time.Minute), Receipts: []agents.Receipt{{Model: "gemini", Turns: 3, FinishedAt: now}, {Model: "gpt-5", CostUSD: 1.5, FinishedAt: now}, {Model: "gpt-5", CostUSD: 99, FinishedAt: now.AddDate(0, 0, -8)}}}
	rows := foldFleetUsage(in)
	if len(rows) != 6 {
		t.Fatalf("rows = %+v", rows)
	}
	if *rows[0].UsedPct != 37 || *rows[1].UsedPct != 62 || *rows[0].Freshness != 60 {
		t.Fatal(rows[:2])
	}
	if rows[2].UsedPct != nil || !strings.Contains(rows[2].Source, "not reported by codex; not logged in") {
		t.Fatal(rows[2])
	}
	if *rows[3].UsedPct != 100 || !strings.Contains(rows[3].Source, "3 requests") {
		t.Fatal(rows[3])
	}
	if rows[4].AmountUSD != nil || *rows[5].AmountUSD != 1.5 {
		t.Fatal(rows[4:])
	}
	in.AWSConfigured = true
	rows = foldFleetUsage(in)
	if rows[6].AmountUSD != nil || rows[6].Source != "Cost Explorer lags ~24h; credits: Billing > Credits" {
		t.Fatal(rows[6])
	}
	in.Now = time.Unix(4103000000, 0)
	rows = foldFleetUsage(in)
	if rows[0].UsedPct != nil || rows[1].UsedPct != nil {
		t.Fatal("expired windows survived")
	}
}
func TestUsageFleetGeminiObservation(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().Truncate(time.Second)
	agents.RecordGeminiQuotaObservation("HTTP 429 RESOURCE_EXHAUSTED", false, now)
	exhausted, at := agents.GeminiQuotaObservation()
	if !exhausted || !at.Equal(now) || !strings.Contains(cliCanary("gemini"), "429") {
		t.Fatal(exhausted, at)
	}
	agents.RecordGeminiQuotaObservation("", true, now.Add(time.Minute))
	if exhausted, _ := agents.GeminiQuotaObservation(); exhausted {
		t.Fatal("success did not clear observation")
	}
	if st, err := os.Stat(support.Path("gemini_quota_observation")); err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("observation permissions", err)
	}
}
func TestUsageFleetJSONAdditive(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANTHROPIC_ADMIN_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	code, beforeCommand := execVerb(t, "usage", "--json")
	if code != 0 {
		t.Fatal(beforeCommand)
	}
	code, fleetCommand := execVerb(t, "usage", "--fleet", "--json")
	if code != 0 {
		t.Fatal(fleetCommand)
	}
	var wire fleetUsageReport
	if err := json.Unmarshal([]byte(fleetCommand), &wire); err != nil || wire.SchemaVersion != 1 || len(wire.Rows) < 6 {
		t.Fatal(fleetCommand, err)
	}
	code, afterCommand := execVerb(t, "usage", "--json")
	if code != 0 || beforeCommand != afterCommand {
		t.Fatalf("legacy command changed: before=%s after=%s", beforeCommand, afterCommand)
	}

	// Pin ALL optional legacy keys, then verify a fleet serialization cannot
	// change that frozen wire shape or leak fleet fields into the old report.
	old := usageReport{Window: &windowReport{}, Windows: []windowLight{{}}, Real: &claudeRealUsage{}, Activity: &activityReport{}, Org: &orgUsageReport{}}
	keys := func(v any) []string {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		var m map[string]json.RawMessage
		if e = json.Unmarshal(b, &m); e != nil {
			t.Fatal(e)
		}
		out := []string{}
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	before := keys(old)
	want := []string{"activity", "claude", "org", "projects", "total", "window", "windows"}
	if !reflect.DeepEqual(before, want) {
		t.Fatalf("legacy keys %v", before)
	}
	fleet := fleetUsageReport{SchemaVersion: 1, Rows: foldFleetUsage(fleetUsageInputs{Now: time.Now()})}
	if got := keys(fleet); !reflect.DeepEqual(got, []string{"rows", "schema_version"}) {
		t.Fatal(got)
	}
	if after := keys(old); !reflect.DeepEqual(before, after) {
		t.Fatal(after)
	}
	b, _ := json.Marshal(fleet.Rows[2])
	if !strings.Contains(string(b), `"used_pct":null`) || !strings.Contains(string(b), `"amount_usd":null`) {
		t.Fatal(string(b))
	}
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"usage"})
	if err != nil || cmd.Flags().Lookup("fleet") == nil {
		t.Fatal("fleet flag missing", err)
	}
	if err := cmd.Flags().Parse([]string{"--fleet", "--refresh"}); err != nil {
		t.Fatal(err)
	}
	if code := cmdUsage(cmd, nil); code != 2 {
		t.Fatal("fleet allowed a spending refresh", code)
	}
}
