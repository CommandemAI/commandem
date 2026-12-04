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
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tokens"
)

func TestFleetCodexQuotaFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_FLEET_QUOTA_FIXTURE") != "1" {
		return
	}
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if dec.Decode(&req) != nil {
			return
		}
		switch req.Method {
		case "initialize":
			_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{}})
		case "initialized":
		case "account/rateLimits/read":
			used := 21
			if strings.HasSuffix(os.Getenv("CODEX_HOME"), "team") {
				used = 67
			}
			_ = enc.Encode(map[string]any{"id": req.ID, "result": map[string]any{"rateLimitsByLimitId": map[string]any{"codex": map[string]any{"primary": map[string]any{"usedPercent": used, "windowDurationMins": 300, "resetsAt": 2000000000}}}}})
		default:
			os.Exit(9)
		}
	}
}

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
	in := fleetUsageInputs{
		Now:             now,
		ClaudeAccounts:  []fleetClaudeAccount{{Name: "default", Usage: loadClaudeRealUsage(), Written: now.Add(-time.Minute)}},
		CodexAccounts:   []fleetCodexAccount{{Name: "default", Source: "not logged in"}},
		GeminiAccounts:  []fleetGeminiAccount{{Name: "default", Source: "no API key"}},
		GeminiExhausted: true, GeminiObserved: now.Add(-time.Minute),
		Receipts: []agents.Receipt{{Model: "gemini", Turns: 3, FinishedAt: now}, {Model: "gpt-5", CostUSD: 1.5, FinishedAt: now}, {Model: "gpt-5", CostUSD: 99, FinishedAt: now.AddDate(0, 0, -8)}},
	}
	// API rows appear only with a configured key (a subscription-only
	// machine gets no empty "api" rows); the transcript figure is its own
	// "estimate" row, never labeled as API spend (2026-09-18 audit).
	in.AnthropicAPIKey, in.OpenAIAPIKey = true, true
	est := 12.5
	in.TokenCost, in.TokenCostAt = &est, now.Add(-10*time.Minute)
	rows := foldFleetUsage(in)
	if len(rows) != 9 {
		t.Fatalf("rows = %+v", rows)
	}
	if *rows[0].UsedPct != 37 || *rows[1].UsedPct != 62 || *rows[0].Freshness != 60 || rows[0].Evidence != fleetEvidenceReported {
		t.Fatal(rows[:2])
	}
	if rows[2].UsedPct != nil || rows[2].Account != "default" || rows[2].Evidence != fleetEvidenceUnavailable || !strings.Contains(rows[2].Source, "not logged in") {
		t.Fatal(rows[2])
	}
	findRow := func(provider, kind string) (int, fleetUsageRow) {
		for i, r := range rows {
			if r.Provider == provider && (kind == "" || r.Kind == kind) {
				return i, r
			}
		}
		t.Fatalf("missing row for provider=%q kind=%q in %+v", provider, kind, rows)
		return -1, fleetUsageRow{}
	}
	agyIdx, agyRow := findRow("antigravity", "subscription")
	if agyRow.Evidence != fleetEvidenceUnreported || agyRow.UsedPct != nil {
		t.Fatalf("antigravity row: %+v", agyRow)
	}
	gemIdx, gemRow := findRow("gemini", "subscription")
	if gemRow.UsedPct == nil || *gemRow.UsedPct != 100 || gemRow.Evidence != fleetEvidenceObserved || !strings.Contains(gemRow.Source, "3 requests") {
		t.Fatalf("gemini row: %+v", gemRow)
	}
	if agyIdx >= gemIdx {
		t.Fatalf("expected antigravity (%d) before gemini (%d)", agyIdx, gemIdx)
	}
	_, localRow := findRow("local", "capacity")
	if localRow.Evidence != fleetEvidenceNotApplicable || localRow.UsedPct != nil {
		t.Fatalf("local row: %+v", localRow)
	}
	_, estRow := findRow("claude", "estimate")
	if estRow.Evidence != fleetEvidenceEstimated || *estRow.AmountUSD != 12.5 || *estRow.Freshness != 600 || !strings.Contains(estRow.Source, "NOT a bill") {
		t.Fatalf("estimate row: %+v", estRow)
	}
	_, anthRow := findRow("anthropic", "api")
	_, oaiRow := findRow("openai", "api")
	if anthRow.Evidence != fleetEvidenceUnreported || anthRow.AmountUSD != nil || oaiRow.Evidence != fleetEvidenceReported || *oaiRow.AmountUSD != 1.5 {
		t.Fatalf("api rows: anthropic=%+v openai=%+v", anthRow, oaiRow)
	}
	in.AWSConfigured = true
	rows = foldFleetUsage(in)
	if rows[9].AmountUSD != nil || rows[9].Evidence != fleetEvidenceUnavailable || rows[9].Source != "Cost Explorer lags ~24h; credits: Billing > Credits" {
		t.Fatal(rows[9])
	}
	in.AnthropicAPIKey, in.OpenAIAPIKey, in.TokenCost = false, false, nil
	if rows = foldFleetUsage(in); len(rows) != 7 {
		t.Fatalf("no keys, no estimate: want claude x2 + codex + gemini + local + antigravity + aws, got %+v", rows)
	}
	in.Now = time.Unix(4103000000, 0)
	rows = foldFleetUsage(in)
	if rows[0].UsedPct != nil || rows[1].UsedPct != nil {
		t.Fatal("expired windows survived")
	}
}

func TestUsageFleetSeparatesConfiguredAccounts(t *testing.T) {
	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	reset := now.Add(2 * time.Hour).Unix()
	fiveHours, sevenDays := 300, 10080
	report := func(primary, secondary float64) *agents.CodexQuotaReport {
		return &agents.CodexQuotaReport{
			CheckedAt: now.Add(-5 * time.Second),
			RateLimitsByLimitID: map[string]agents.CodexQuotaSnapshot{"codex": {
				Primary:   &agents.CodexQuotaWindow{UsedPercent: primary, WindowDurationMins: &fiveHours, ResetsAt: &reset},
				Secondary: &agents.CodexQuotaWindow{UsedPercent: secondary, WindowDurationMins: &sevenDays, ResetsAt: &reset},
			}},
		}
	}
	rows := foldFleetUsage(fleetUsageInputs{
		Now:            now,
		ClaudeAccounts: []fleetClaudeAccount{{Name: "default"}, {Name: "team"}},
		CodexAccounts:  []fleetCodexAccount{{Name: "default", Report: report(12, 34)}, {Name: "team", Report: report(56, 78)}},
		GeminiAccounts: []fleetGeminiAccount{{Name: "default", Source: "configured"}, {Name: "team", Source: "configured"}},
		Receipts:       []agents.Receipt{{Model: "gemini-2.5-pro", Turns: 2, FinishedAt: now}},
	})
	if len(rows) != 13 { // Claude 4 + Codex 4 + Antigravity 1 + Gemini 2 + aggregate activity 1 + local 1.
		t.Fatalf("rows=%d %+v", len(rows), rows)
	}
	wantAccounts := []string{"default", "default", "team", "team", "default", "default", "team", "team", "default", "default", "team", ""}
	for i, want := range wantAccounts {
		if rows[i].Account != want {
			t.Fatalf("row %d account=%q want %q: %+v", i, rows[i].Account, want, rows[i])
		}
	}
	if rows[4].Window != "5h" || *rows[4].UsedPct != 12 || rows[7].Window != "7d" || *rows[7].UsedPct != 78 {
		t.Fatalf("Codex windows crossed accounts: %+v", rows[4:8])
	}
	if rows[8].Provider != "antigravity" || rows[8].Evidence != fleetEvidenceUnreported {
		t.Fatalf("Antigravity row: %+v", rows[8])
	}
	if rows[9].Provider != "gemini" || rows[9].UsedPct != nil || rows[10].UsedPct != nil || !strings.Contains(rows[11].Source, "across configured profiles") {
		t.Fatalf("Gemini aggregate was copied into account rows: %+v", rows[8:])
	}
	if rows[9].Evidence != fleetEvidenceUnreported || rows[11].Evidence != fleetEvidenceUnreported || rows[12].Provider != "local" || rows[12].Evidence != fleetEvidenceNotApplicable {
		t.Fatalf("provider evidence states collapsed: %+v", rows[8:])
	}
}

func TestUsageFleetEvidenceSeparatesZeroUnreportedUnavailableAndNotApplicable(t *testing.T) {
	now := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	fiveHours := 300
	report := &agents.CodexQuotaReport{CheckedAt: now, RateLimitsByLimitID: map[string]agents.CodexQuotaSnapshot{
		"codex": {Primary: &agents.CodexQuotaWindow{UsedPercent: 0, WindowDurationMins: &fiveHours}},
	}}
	rows := foldFleetUsage(fleetUsageInputs{
		Now:            now,
		ClaudeAccounts: []fleetClaudeAccount{{Name: "default"}},
		CodexAccounts: []fleetCodexAccount{
			{Name: "default", Report: report},
			{Name: "signed-out", Source: "not logged in"},
		},
		GeminiAccounts: []fleetGeminiAccount{{Name: "default", Source: "configured"}},
	})
	byProviderAccount := map[string]fleetUsageRow{}
	for _, row := range rows {
		byProviderAccount[row.Provider+"/"+row.Account] = row
	}
	zero := byProviderAccount["codex/default"]
	if zero.UsedPct == nil || *zero.UsedPct != 0 || zero.Evidence != fleetEvidenceReported {
		t.Fatalf("reported zero collapsed: %+v", zero)
	}
	if got := byProviderAccount["codex/signed-out"]; got.UsedPct != nil || got.Evidence != fleetEvidenceUnavailable {
		t.Fatalf("unavailable Codex quota collapsed: %+v", got)
	}
	if got := byProviderAccount["gemini/default"]; got.UsedPct != nil || got.Evidence != fleetEvidenceUnreported {
		t.Fatalf("unreported Gemini quota collapsed: %+v", got)
	}
	if got := byProviderAccount["local/default"]; got.UsedPct != nil || got.Evidence != fleetEvidenceNotApplicable {
		t.Fatalf("local quota applicability collapsed: %+v", got)
	}
	if got := byProviderAccount["antigravity/default"]; got.UsedPct != nil || got.Evidence != fleetEvidenceUnreported {
		t.Fatalf("Antigravity quota evidence collapsed: %+v", got)
	}
}

func TestReadFleetUsageQueriesEachCodexProfile(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	defaultHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(defaultHome, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defaultHome, "auth.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	team, err := agentaccount.Add("codex", "team")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(team.Home, "auth.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	wrapper := filepath.Join(t.TempDir(), "codex")
	body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestFleetCodexQuotaFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	t.Setenv("COMMANDEM_FLEET_QUOTA_FIXTURE", "1")
	report := readFleetUsageContext(context.Background(), time.Now())
	got := map[string]float64{}
	for _, row := range report.Rows {
		if row.Provider == "codex" && row.UsedPct != nil {
			got[row.Account] = *row.UsedPct
		}
	}
	if got["default"] != 21 || got["team"] != 67 {
		t.Fatalf("profile quota crossed account boundaries: %+v", got)
	}
}

func TestFleetGeminiLimitOnlyAppliesToObservedAccount(t *testing.T) {
	now := time.Date(2026, 11, 23, 14, 0, 0, 0, time.UTC)
	limitedAt := now.Add(-time.Minute)
	rows := foldFleetUsage(fleetUsageInputs{Now: now, GeminiAccounts: []fleetGeminiAccount{
		{Name: "default", Source: "configured"},
		{Name: "work", Source: "configured", LimitAt: limitedAt},
	}})
	gemini := make(map[string]fleetUsageRow)
	for _, row := range rows {
		if row.Provider == "gemini" && row.Kind == "subscription" {
			gemini[row.Account] = row
		}
	}
	limited := gemini["work"]
	if limited.LimitState != fleetLimitAt || limited.AsOf != fleetStamp(limitedAt) ||
		limited.Evidence != fleetEvidenceObserved || limited.UsedPct != nil || limited.ResetsAt != "" {
		t.Fatalf("want observed account limit without invented percentage or reset: %+v", limited)
	}
	defaultRow := gemini["default"]
	if defaultRow.LimitState != fleetLimitUnknown || defaultRow.UsedPct != nil {
		t.Fatalf("the other account must remain unknown: %+v", defaultRow)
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
	// Hermetic against ambient AWS credentials (cloud runners and containers
	// often export them), which would add the aws bedrock row.
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_PROFILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_SHARED_CREDENTIALS_FILE"} {
		t.Setenv(k, "")
	}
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
	// exactly claude 5h + 7d + codex + gemini + local + Antigravity,
	// with no invented percentage or spend.
	if err := json.Unmarshal([]byte(fleetCommand), &wire); err != nil || wire.SchemaVersion != 1 || len(wire.Rows) != 6 {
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
	if !strings.Contains(string(b), `"evidence":"unavailable"`) || !strings.Contains(string(b), `"used_pct":null`) || !strings.Contains(string(b), `"amount_usd":null`) {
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

func TestUsageFleetClaudeFiveHourRowFollowsWindowShape(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	weeklyUsage := &claudeRealUsage{SevenDay: &claudeRealWindow{UsedPercentage: 3, ResetsAt: now.Add(48 * time.Hour).Unix()}}
	bothUsage := &claudeRealUsage{SevenDay: weeklyUsage.SevenDay, FiveHour: &claudeRealWindow{UsedPercentage: 40, ResetsAt: now.Add(time.Hour).Unix()}}
	shape := func(five agents.WindowApplicability) agents.WindowShape {
		return agents.WindowShape{Windows: map[string]agents.WindowVerdict{
			"five_hour": {State: five, Reason: "absent from 12 consecutive complete observations over 44h"},
			"seven_day": {State: agents.WindowApplicable}}}
	}
	row5h := func(a fleetClaudeAccount) fleetUsageRow {
		a.Name, a.Written = "default", now.Add(-time.Minute)
		return foldFleetUsage(fleetUsageInputs{Now: now, ClaudeAccounts: []fleetClaudeAccount{a}})[0]
	}
	cases := []struct {
		name     string
		acct     fleetClaudeAccount
		evidence string
		pctNil   bool
	}{
		{"weekly-only proven: not applicable", fleetClaudeAccount{Usage: weeklyUsage, Shape: shape(agents.WindowNotApplicable)}, fleetEvidenceNotApplicable, true},
		{"weekly-only, no shape evidence: unreported (as before)", fleetClaudeAccount{Usage: weeklyUsage}, fleetEvidenceUnreported, true},
		{"not seen yet stays unreported", fleetClaudeAccount{Usage: weeklyUsage, Shape: shape(agents.WindowNotSeenYet)}, fleetEvidenceUnreported, true},
		{"no usage at all, proven weekly-only: not applicable", fleetClaudeAccount{Shape: shape(agents.WindowNotApplicable)}, fleetEvidenceNotApplicable, true},
		{"reported window beats a stale not-applicable verdict", fleetClaudeAccount{Usage: bothUsage, Shape: shape(agents.WindowNotApplicable)}, fleetEvidenceReported, false},
	}
	for _, c := range cases {
		r := row5h(c.acct)
		if r.Window != "5h" || r.Evidence != c.evidence || (r.UsedPct == nil) != c.pctNil {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	// JSON stays additive: no new field, the existing evidence vocabulary.
	b, _ := json.Marshal(row5h(cases[0].acct))
	if !strings.Contains(string(b), `"evidence":"not_applicable"`) || !strings.Contains(string(b), `"used_pct":null`) {
		t.Fatalf("%s", b)
	}
}

// The real receipt reader must carry a gap through to both API meters.
func TestFleetReceiptGapDoesNotReportCompleteAPISpend(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	t.Setenv("ANTHROPIC_API_KEY", "synthetic")
	t.Setenv("OPENAI_API_KEY", "synthetic")
	fake := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", fake)
	now := time.Now()
	b, _ := json.Marshal(agents.Receipt{Model: "claude", CostUSD: 1.25, FinishedAt: now})
	path := support.Path("receipts.jsonl")
	if err := os.WriteFile(path, append(b, []byte("\ninvalid\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(gap bool) {
		t.Helper()
		n := 0
		for _, row := range readFleetUsageMode(context.Background(), now, true).Rows {
			if row.Kind != "api" {
				continue
			}
			n++
			if gap && (row.Evidence != fleetEvidenceUnavailable || !strings.Contains(row.Source, "incomplete") || strings.Contains(row.Source, "no metered cost")) {
				t.Errorf("gap presented as complete: %+v", row)
			}
			if row.Provider == "anthropic" && (row.AmountUSD == nil || *row.AmountUSD != 1.25) {
				t.Errorf("known spend lost: %+v", row)
			}
			if !gap && row.Provider == "anthropic" && row.Evidence != fleetEvidenceReported {
				t.Errorf("healthy spend unavailable: %+v", row)
			}
			if !gap && row.Provider == "openai" && row.Evidence != fleetEvidenceUnreported {
				t.Errorf("healthy absence unavailable: %+v", row)
			}
		}
		if n != 2 {
			t.Fatalf("API rows=%d", n)
		}
	}
	check(true)
	if err := os.WriteFile(path, append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestFleetAntigravityRowsAreOnePerAccountWithObservedActivity(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	in := fleetUsageInputs{Now: now, AntigravityAccounts: []fleetAntigravityAccount{
		{Name: "default", Summary: tokens.AntigravitySummary{Evidence: "observed", Steps: 12, Conversations: 2, InputTokens: 4000, CacheReadTokens: 9000, OutputTokens: 700}},
		{Name: "work", Summary: tokens.AntigravitySummary{Evidence: "unavailable", Gap: "no Antigravity transcripts found for this account"}},
	}}
	got := map[string]fleetUsageRow{}
	for _, r := range foldFleetUsage(in) {
		if r.Provider == "antigravity" {
			got[r.Account] = r
		}
	}
	if len(got) != 2 {
		t.Fatalf("want one antigravity row per account, got %+v", got)
	}
	d := got["default"]
	for _, want := range []string{"12 model steps", "4,000 input", "9,000 cached", "700 output", "quota percentage and reset are not reported"} {
		if !strings.Contains(d.Source, want) {
			t.Errorf("default row source missing %q: %s", want, d.Source)
		}
	}
	if d.UsedPct != nil || d.LimitState != fleetLimitUnknown {
		t.Errorf("activity must never become a quota percentage: %+v", d)
	}
	w := got["work"]
	if w.UsedPct != nil || !strings.Contains(w.Source, "no Antigravity transcripts found") || strings.Contains(w.Source, "0 model steps") {
		t.Errorf("an unreadable account is unknown, never zero: %+v", w)
	}
}

func TestFleetAntigravityRecordedLimitShowsLimitedUntilReset(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	future := now.Add(161 * time.Hour).Format(time.RFC3339)
	past := now.Add(-time.Minute).Format(time.RFC3339)
	in := fleetUsageInputs{Now: now, AntigravityAccounts: []fleetAntigravityAccount{
		{Name: "gmail", Summary: tokens.AntigravitySummary{Evidence: "unavailable", Gap: "x"},
			Limit: &agents.AntigravityLimit{Account: "gmail", ResetsAt: future, Source: "Individual quota reached."}},
		{Name: "old", Summary: tokens.AntigravitySummary{Evidence: "unavailable", Gap: "x"},
			Limit: &agents.AntigravityLimit{Account: "old", ResetsAt: past}},
		{Name: "unk", Summary: tokens.AntigravitySummary{Evidence: "unavailable", Gap: "x"},
			Limit: &agents.AntigravityLimit{Account: "unk", ResetsAt: "unknown"}},
	}}
	got := map[string]fleetUsageRow{}
	for _, r := range foldFleetUsage(in) {
		if r.Provider == "antigravity" {
			got[r.Account] = r
		}
	}
	g := got["gmail"]
	if g.LimitState != fleetLimitAt || g.ResetsAt != future || g.Evidence != fleetEvidenceReported || g.UsedPct != nil ||
		!strings.Contains(g.Source, "Antigravity reported 'quota reached'; resets ") {
		t.Fatalf("active limit row: %+v", g)
	}
	for _, name := range []string{"old", "unk"} {
		r := got[name]
		if r.LimitState != fleetLimitUnknown || r.Evidence != fleetEvidenceUnreported || r.ResetsAt != "" {
			t.Fatalf("%s: expired or unknown record must read unreported: %+v", name, r)
		}
	}
}
