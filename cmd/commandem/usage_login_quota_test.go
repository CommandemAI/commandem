package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
)

// TestOneUsageNumberPerLogin is the production wiring for Mission 1270.
// The composer JSON reads loadClaudeRealUsageForAccount. The fleet rows read
// the same capture through usagefleet.Read. Both must show one current number
// per sign-in, and fleet freshness must follow that capture rather than a
// stale profile file.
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
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(home, "no-codex"))
	t.Setenv("COMMANDEM_CLAUDE_BIN", filepath.Join(home, "no-claude"))
	for _, k := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_PROFILE", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_SHARED_CREDENTIALS_FILE"} {
		t.Setenv(k, "")
	}

	now := time.Date(2026, 11, 30, 15, 35, 0, 0, time.UTC)
	freshAt := time.Date(2026, 11, 30, 15, 33, 0, 0, time.UTC)
	staleAt := time.Date(2026, 11, 27, 17, 17, 29, 0, time.UTC)
	otherAt := time.Date(2026, 11, 30, 15, 20, 0, 0, time.UTC)
	creditAt := time.Date(2026, 11, 30, 15, 34, 0, 0, time.UTC)
	resetsAt := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC).Unix()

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
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		oauth := map[string]any{"accountUuid": uuid, "organizationUuid": org, "billingType": billing}
		b, _ := json.Marshal(map[string]any{"oauthAccount": oauth})
		if err := os.WriteFile(filepath.Join(dir, ".claude.json"), b, 0o600); err != nil {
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
			"seven_day": map[string]any{"used_percentage": pct, "resets_at": resetsAt},
		})
		b, _ := json.Marshal(claudeUsageCache{SchemaVersion: claudeUsageCacheVersion, CapturedAt: at.UTC().Format(time.RFC3339),
			Profile: account, RateLimits: limits})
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

	wantCaptured := freshAt.UTC().Format(time.RFC3339)
	for _, account := range []string{agentaccount.DefaultName, "work"} {
		got := loadClaudeRealUsageForAccount(account)
		if got == nil || got.SevenDay == nil || got.SevenDay.UsedPercentage != 11 || got.CapturedAt != wantCaptured {
			t.Fatalf("%s composer source must be the shared 11%% at %s, got %+v", account, wantCaptured, got)
		}
	}
	if got := loadClaudeRealUsageForAccount("other"); got == nil || got.SevenDay == nil || got.SevenDay.UsedPercentage != 55 || got.CapturedAt != otherAt.UTC().Format(time.RFC3339) {
		t.Fatalf("a different Claude login must keep 55%%, got %+v", got)
	}
	if got := loadClaudeRealUsageForAccount("pay"); got != nil {
		t.Fatalf("a credit login must not borrow a subscription window, got %+v", got)
	}

	team, err := agentaccount.Add("codex", "team")
	if err != nil {
		t.Fatal(err)
	}
	solo, err := agentaccount.Add("codex", "solo")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexID := func(dir, accountID string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"tokens": map[string]any{"account_id": accountID}})
		if err := os.WriteFile(filepath.Join(dir, "auth.json"), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	defaultCodex := filepath.Join(home, ".codex")
	writeCodexID(defaultCodex, "acct-shared")
	writeCodexID(team.Home, "acct-shared")
	writeCodexID(solo.Home, "acct-solo")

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
	saveFleetCodexSnapshot([]fleetCodexAccount{
		{Name: agentaccount.DefaultName, Home: defaultCodex, Report: codexReport(agentaccount.DefaultName, 11, freshAt)},
		{Name: "team", Home: team.Home, Report: codexReport("team", 4, staleAt)},
		{Name: "solo", Home: solo.Home, Report: codexReport("solo", 55, otherAt)},
	}, now)

	report := readFleetUsageNoProbe(now)
	row := func(provider, account, window string) fleetUsageRow {
		t.Helper()
		for _, r := range report.Rows {
			if r.Provider == provider && r.Account == account && r.Window == window {
				return r
			}
		}
		t.Fatalf("no %s/%s %s row", provider, account, window)
		return fleetUsageRow{}
	}
	for _, account := range []string{agentaccount.DefaultName, "work"} {
		got := row("claude", account, "7d")
		if got.UsedPct == nil || *got.UsedPct != 11 || got.AsOf != wantCaptured || got.Freshness == nil || *got.Freshness != 120 || got.CacheState != fleetCacheFresh {
			fresh := int64(-1)
			if got.Freshness != nil {
				fresh = *got.Freshness
			}
			pct := -1.0
			if got.UsedPct != nil {
				pct = *got.UsedPct
			}
			t.Fatalf("%s fleet row must follow the shared capture (11%%, age 120s, fresh), got pct=%.0f asOf=%q freshness=%ds cache=%q",
				account, pct, got.AsOf, fresh, got.CacheState)
		}
	}
	otherRow := row("claude", "other", "7d")
	if otherRow.UsedPct == nil || *otherRow.UsedPct != 55 {
		t.Fatalf("different Claude fingerprint must keep 55%%, got %+v", otherRow.UsedPct)
	}
	for _, r := range report.Rows {
		if r.UsedPct != nil && *r.UsedPct == 90 {
			t.Fatalf("credit capture leaked into a fleet row: %+v", r)
		}
	}
	for _, account := range []string{agentaccount.DefaultName, "team"} {
		got := row("codex", account, "7d")
		if got.UsedPct == nil || *got.UsedPct != 11 {
			pct := -1.0
			if got.UsedPct != nil {
				pct = *got.UsedPct
			}
			t.Fatalf("%s must show the newer Codex snapshot 11%%, got %.0f asOf=%q", account, pct, got.AsOf)
		}
	}
	soloRow := row("codex", "solo", "7d")
	if soloRow.UsedPct == nil || *soloRow.UsedPct != 55 {
		t.Fatalf("different Codex fingerprint must keep 55%%, got %+v", soloRow.UsedPct)
	}
}
