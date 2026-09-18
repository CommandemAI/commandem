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
	// API rows appear only with a configured key (a subscription-only
	// machine gets no empty "api" rows); the transcript figure is its own
	// "estimate" row, never labeled as API spend (2026-09-18 audit).
	in.AnthropicAPIKey, in.OpenAIAPIKey = true, true
	est := 12.5
	in.TokenCost, in.TokenCostAt = &est, now.Add(-10*time.Minute)
	rows := foldFleetUsage(in)
	if len(rows) != 7 {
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
	if rows[4].Provider != "claude" || rows[4].Kind != "estimate" || *rows[4].AmountUSD != 12.5 || *rows[4].Freshness != 600 || !strings.Contains(rows[4].Source, "NOT a bill") {
		t.Fatalf("estimate row: %+v", rows[4])
	}
	if rows[5].Provider != "anthropic" || rows[5].Kind != "api" || rows[5].AmountUSD != nil || *rows[6].AmountUSD != 1.5 {
		t.Fatal(rows[5:])
	}
	in.AWSConfigured = true
	rows = foldFleetUsage(in)
	if rows[7].AmountUSD != nil || rows[7].Source != "Cost Explorer lags ~24h; credits: Billing > Credits" {
		t.Fatal(rows[7])
	}
	in.AnthropicAPIKey, in.OpenAIAPIKey, in.TokenCost = false, false, nil
	if rows = foldFleetUsage(in); len(rows) != 5 {
		t.Fatalf("no keys, no estimate: want claude x2 + codex + gemini + aws, got %+v", rows)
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
	// A hermetic HOME has no API keys, no AWS creds and no transcripts:
	// exactly claude 5h + 7d + codex + gemini, and nothing invented.
	if err := json.Unmarshal([]byte(fleetCommand), &wire); err != nil || wire.SchemaVersion != 1 || len(wire.Rows) != 4 {
		t.Fatal(fleetCommand, err)
	}
	if wire.Demotions != 0 || wire.Escalations != 0 {
		t.Fatalf("empty audit history invented routing counts: %+v", wire)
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
	if got := keys(fleet); !reflect.DeepEqual(got, []string{"demotions", "escalations", "rows", "schema_version"}) {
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

func TestUsageFleetDelegatedEdits(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	var log strings.Builder
	for _, row := range []struct {
		age            time.Duration
		kind, decision string
	}{
		{0, "tier", "deny"}, {7 * 24 * time.Hour, "tier", "deny"}, {8 * 24 * time.Hour, "tier", "deny"},
		{-time.Hour, "tier", "deny"}, {0, "tier", "allow"}, {0, "policy", "deny"},
	} {
		b, _ := json.Marshal(map[string]any{"ts": now.Add(-row.age).Format(time.RFC3339), "kind": row.kind, "decision": row.decision})
		log.Write(b)
		log.WriteByte('\n')
	}
	log.WriteString("malformed\n")
	if err := os.WriteFile(support.Path("policy_audit.jsonl"), []byte(log.String()), 0600); err != nil {
		t.Fatal(err)
	}
	count := agents.DelegatedEdits(now)
	if count != 2 {
		t.Fatalf("delegated_edits=%d want 2", count)
	}
	b, err := json.Marshal(fleetUsageReport{DelegatedEdits: &count})
	if err != nil || !strings.Contains(string(b), `"delegated_edits":2`) {
		t.Fatalf("%s %v", b, err)
	}
	count = 0
	b, err = json.Marshal(fleetUsageReport{DelegatedEdits: &count})
	if err != nil || !strings.Contains(string(b), `"delegated_edits":0`) {
		t.Fatalf("%s %v", b, err)
	}
}

func TestUsageFleetDemotionCounts(t *testing.T) {
	roleFixture(t, "")
	now := time.Now().UTC()
	var log strings.Builder
	for _, row := range []struct {
		kind, decision, project string
		age                     time.Duration
	}{
		{"demote", "route", "role-fixture", 0}, {"escalate", "route", "role-fixture", 0},
		{"demote", "route", "role-fixture", 7 * 24 * time.Hour}, {"demote", "route", "role-fixture", 8 * 24 * time.Hour},
		{"escalate", "route", "role-fixture", -time.Hour}, {"demote", "deny", "role-fixture", 0},
		{"tier", "deny", "role-fixture", 0}, {"demote", "route", "another", 0},
	} {
		b, _ := json.Marshal(map[string]any{"ts": now.Add(-row.age).Format(time.RFC3339), "kind": row.kind, "decision": row.decision, "project": row.project})
		log.Write(b)
		log.WriteByte('\n')
	}
	log.WriteString("broken\n")
	// Use a second-aligned clock so the inclusive seven-day boundary is exact.
	now = now.Truncate(time.Second)
	d, e := agents.CountRoleRouting(strings.NewReader(log.String()), now, "")
	if d != 3 || e != 1 {
		t.Fatalf("counts %d %d", d, e)
	}
	d, e = agents.CountRoleRouting(strings.NewReader(log.String()), now, "role-fixture")
	if d != 2 || e != 1 {
		t.Fatalf("project counts %d %d", d, e)
	}
	if err := os.WriteFile(support.Path("policy_audit.jsonl"), []byte(log.String()), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, "usage", "--fleet", "--json")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, diag)
	}
	var payload struct{ Demotions, Escalations int }
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	// The exact seven-day entry has aged out by the live invocation.
	if payload.Demotions != 2 || payload.Escalations != 1 {
		t.Fatal(out)
	}
}
