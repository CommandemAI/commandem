package usagefleet

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
)

// TestOneUsageNumberPerLogin pins the 2026-11-30 split: two profiles of one
// sign-in showed different quota ages (and, for Codex snapshots, different
// percents). The default Claude file froze at 100% on 2026-11-27 while the
// named profile kept receiving captures. Both members must show the fresher
// capture's percent, as-of and freshness. A different fingerprint keeps its
// own percent. A credit login never lends or borrows a subscription window.
func TestOneUsageNumberPerLogin(t *testing.T) {
	home := t.TempDir()
	supportDir := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("POLARIS_SUPPORT_DIR", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GROK_HOME", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_PROFILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_SHARED_CREDENTIALS_FILE"} {
		t.Setenv(k, "")
	}

	now := time.Date(2026, 11, 30, 15, 35, 0, 0, time.UTC)
	freshAt := time.Date(2026, 11, 30, 15, 33, 0, 0, time.UTC)  // 120s before now
	staleAt := time.Date(2026, 11, 27, 17, 17, 29, 0, time.UTC) // the frozen file
	otherAt := time.Date(2026, 11, 30, 15, 20, 0, 0, time.UTC)  // a different login
	creditAt := time.Date(2026, 11, 30, 15, 34, 0, 0, time.UTC) // newer, but prepaid

	work, err := agentaccount.Add("claude", "work")
	if err != nil {
		t.Fatal(err)
	}
	other, err := agentaccount.Add("claude", "other")
	if err != nil {
		t.Fatal(err)
	}
	pay, err := agentaccount.Add("claude", "pay")
	if err != nil {
		t.Fatal(err)
	}
	signClaude := func(dir, uuid, org, billing string) {
		t.Helper()
		path := filepath.Join(dir, ".claude.json")
		if filepath.Base(dir) == ".claude" {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		oauth := map[string]any{"accountUuid": uuid, "organizationUuid": org}
		if billing != "" {
			oauth["billingType"] = billing
		}
		b, _ := json.Marshal(map[string]any{"oauthAccount": oauth})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	signClaude(filepath.Join(home, ".claude"), "uuid-one-login", "org-sub", "stripe_subscription")
	signClaude(work.Home, "uuid-one-login", "org-sub", "stripe_subscription")
	signClaude(other.Home, "uuid-another-login", "org-other", "stripe_subscription")
	signClaude(pay.Home, "uuid-one-login", "org-sub", "prepaid")

	writeClaude := func(account string, at time.Time, pct float64, mtime time.Time) {
		t.Helper()
		path := agents.ClaudeRealUsagePath(account)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		limits, _ := json.Marshal(map[string]any{
			"seven_day": map[string]any{"used_percentage": pct, "resets_at": now.Add(7 * 24 * time.Hour).Unix()},
		})
		b, _ := json.Marshal(map[string]any{
			"schema_version": 2,
			"captured_at":    at.UTC().Format(time.RFC3339),
			"profile":        account,
			"rate_limits":    json.RawMessage(limits),
		})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	writeClaude(agentaccount.DefaultName, staleAt, 100, staleAt)
	writeClaude("work", freshAt, 11, freshAt)
	writeClaude("other", otherAt, 55, otherAt)
	writeClaude("pay", creditAt, 90, creditAt)

	team, err := agentaccount.Add("codex", "team")
	if err != nil {
		t.Fatal(err)
	}
	solo, err := agentaccount.Add("codex", "solo")
	if err != nil {
		t.Fatal(err)
	}
	blank, err := agentaccount.Add("codex", "blank")
	if err != nil {
		t.Fatal(err)
	}
	blankB, err := agentaccount.Add("codex", "blankb")
	if err != nil {
		t.Fatal(err)
	}
	quiet, err := agentaccount.Add("codex", "quiet")
	if err != nil {
		t.Fatal(err)
	}
	quietB, err := agentaccount.Add("codex", "quietb")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexID := func(dir, accountID string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := []byte(`{"tokens":{}}`)
		if accountID != "" {
			body, _ = json.Marshal(map[string]any{"tokens": map[string]any{"account_id": accountID}})
		}
		if err := os.WriteFile(filepath.Join(dir, "auth.json"), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	defaultCodex := filepath.Join(home, ".codex")
	writeCodexID(defaultCodex, "acct-shared")
	writeCodexID(team.Home, "acct-shared")
	writeCodexID(solo.Home, "acct-solo")
	writeCodexID(blank.Home, "")
	writeCodexID(blankB.Home, "")
	writeCodexID(quiet.Home, "acct-quiet")
	writeCodexID(quietB.Home, "acct-quiet")

	mins := 10080
	reset := now.Add(48 * time.Hour).Unix()
	codexReport := func(name string, pct float64, at time.Time) *agents.CodexQuotaReport {
		return &agents.CodexQuotaReport{
			Account:   name,
			CheckedAt: at,
			RateLimits: &agents.CodexQuotaSnapshot{
				LimitID: "codex",
				Primary: &agents.CodexQuotaWindow{UsedPercent: pct, WindowDurationMins: &mins, ResetsAt: &reset},
			},
		}
	}
	SaveCodexSnapshot([]CodexAccount{
		{Name: agentaccount.DefaultName, Home: defaultCodex, Report: codexReport(agentaccount.DefaultName, 11, freshAt)},
		{Name: "team", Home: team.Home, Report: codexReport("team", 4, staleAt)},
		{Name: "solo", Home: solo.Home, Report: codexReport("solo", 55, otherAt)},
		{Name: "blank", Home: blank.Home, Report: codexReport("blank", 7, staleAt)},
		{Name: "blankb", Home: blankB.Home, Report: codexReport("blankb", 9, freshAt)},
	}, now)

	claudeProfiles, err := agentaccount.StorageProfiles("claude")
	if err != nil {
		t.Fatal(err)
	}
	report := Read(context.Background(), now, true, true, Sources{ClaudeUsage: sharedClaudeUsage(claudeProfiles)})

	wantAsOf := freshAt.UTC().Format(time.RFC3339)
	for _, account := range []string{agentaccount.DefaultName, "work"} {
		row := findUsageRow(t, report.Rows, "claude", account, "7d")
		if row.UsedPct == nil || *row.UsedPct != 11 || row.AsOf != wantAsOf || row.Freshness == nil || *row.Freshness != 120 || row.CacheState != CacheFresh {
			staleAge := int64(-1)
			if age := Age(now, staleAt); age != nil {
				staleAge = *age
			}
			gotFresh := int64(-1)
			if row.Freshness != nil {
				gotFresh = *row.Freshness
			}
			gotPct := -1.0
			if row.UsedPct != nil {
				gotPct = *row.UsedPct
			}
			t.Errorf("%s must show the shared 11%% capture at %s (age 120s, fresh cache), not the November 27 file age %ds; got pct=%.0f asOf=%q freshness=%ds cache=%q",
				account, wantAsOf, staleAge, gotPct, row.AsOf, gotFresh, row.CacheState)
		}
	}
	otherRow := findUsageRow(t, report.Rows, "claude", "other", "7d")
	if otherRow.UsedPct == nil || *otherRow.UsedPct != 55 || otherRow.AsOf != otherAt.UTC().Format(time.RFC3339) {
		t.Fatalf("a different Claude fingerprint must keep its own 55%%, got %+v", otherRow)
	}
	for _, row := range report.Rows {
		if row.UsedPct != nil && *row.UsedPct == 90 {
			t.Fatalf("credit capture leaked into a fleet row: %+v", row)
		}
		if row.Account == "pay" && row.Kind == "subscription" && row.UsedPct != nil {
			t.Fatalf("credit profile must not show a subscription percent: %+v", row)
		}
	}

	for _, account := range []string{agentaccount.DefaultName, "team"} {
		row := findUsageRow(t, report.Rows, "codex", account, "7d")
		if row.UsedPct == nil || *row.UsedPct != 11 {
			t.Fatalf("%s must show the newer same-login Codex snapshot 11%%, got %+v", account, row)
		}
	}
	soloRow := findUsageRow(t, report.Rows, "codex", "solo", "7d")
	if soloRow.UsedPct == nil || *soloRow.UsedPct != 55 {
		t.Fatalf("a different Codex fingerprint must keep 55%%, got %+v", soloRow)
	}
	blankRow := findUsageRow(t, report.Rows, "codex", "blank", "7d")
	blankBRow := findUsageRow(t, report.Rows, "codex", "blankb", "7d")
	if blankRow.UsedPct == nil || *blankRow.UsedPct != 7 || blankBRow.UsedPct == nil || *blankBRow.UsedPct != 9 {
		t.Fatalf("unknown Codex fingerprints must not group: blank=%v blankb=%v", blankRow.UsedPct, blankBRow.UsedPct)
	}
	for _, account := range []string{"quiet", "quietb"} {
		for _, row := range report.Rows {
			if row.Provider == "codex" && row.Account == account && row.UsedPct != nil {
				t.Fatalf("%s has no snapshot and must not invent a percent, got %+v", account, row)
			}
		}
	}
}

func findUsageRow(t *testing.T, rows []Row, provider, account, window string) Row {
	t.Helper()
	for _, row := range rows {
		if row.Provider == provider && row.Account == account && row.Window == window {
			return row
		}
	}
	t.Fatalf("no %s/%s %s row in %d rows", provider, account, window, len(rows))
	return Row{}
}

// sharedClaudeUsage is the production rule the fleet loader already applies:
// the freshest subscription capture among one fingerprint, never a credit file.
func sharedClaudeUsage(profiles []agentaccount.Profile) func(string) *ClaudeUsage {
	type rec struct {
		usage  *ClaudeUsage
		at     time.Time
		fp     string
		known  bool
		credit bool
	}
	byName := map[string]rec{}
	for _, p := range profiles {
		fp, known := agentaccount.Fingerprint("claude", p.Home)
		usage := readClaudeUsageFile(agents.ClaudeRealUsagePath(p.Name))
		var at time.Time
		if usage != nil {
			at, _ = time.Parse(time.RFC3339, usage.CapturedAt)
		}
		byName[p.Name] = rec{
			usage:  usage,
			at:     at,
			fp:     fp,
			known:  known,
			credit: agentaccount.ClaudeHomeBillingKind(p.Home) == agentaccount.BillingAPICredits,
		}
	}
	best := map[string]*ClaudeUsage{}
	bestAt := map[string]time.Time{}
	count := map[string]int{}
	for _, r := range byName {
		if !r.known || r.credit {
			continue
		}
		count[r.fp]++
		if r.usage == nil {
			continue
		}
		if cur, ok := bestAt[r.fp]; !ok || r.at.After(cur) {
			best[r.fp] = r.usage
			bestAt[r.fp] = r.at
		}
	}
	return func(account string) *ClaudeUsage {
		r, ok := byName[account]
		if !ok || r.credit {
			return nil
		}
		if r.known && count[r.fp] >= 2 {
			return best[r.fp]
		}
		return r.usage
	}
}

func readClaudeUsageFile(path string) *ClaudeUsage {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var file struct {
		CapturedAt string          `json:"captured_at"`
		RateLimits json.RawMessage `json:"rate_limits"`
	}
	if json.Unmarshal(b, &file) != nil || len(file.RateLimits) == 0 {
		return nil
	}
	var limits struct {
		SevenDay *ClaudeWindow `json:"seven_day"`
	}
	if json.Unmarshal(file.RateLimits, &limits) != nil || limits.SevenDay == nil {
		return nil
	}
	return &ClaudeUsage{CapturedAt: file.CapturedAt, SevenDay: limits.SevenDay}
}
