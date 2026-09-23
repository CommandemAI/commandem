package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestResolveDispatchAccountRefusesUnknownBeforeSpawn(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := resolveDispatchAccount("codex", "missing"); err == nil {
		t.Fatal("unknown account accepted")
	}
}

func TestQuotaWaitPersistsBeforeWaitingAndResumesOnce(t *testing.T) {
	base := time.Date(2026, 9, 23, 10, 0, 0, 0, time.UTC)
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{}, limitpolicy.Session{OnExhausted: "wait", WaitMax: "2h"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	turn := func(context.Context, string, string) (string, string, float64, error) {
		calls++
		if calls == 1 {
			return "", "", .1, agents.ClassifyQuotaError("codex", "work", errors.New("5-hour usage limit; resets at 2026-09-23T11:00:00Z"))
		}
		return "done", "session", .2, nil
	}
	var events []string
	wrapped := withQuotaWait(turn, rule, quotaWaitHooks{
		Now: func() time.Time { return base },
		Wait: func(_ context.Context, d time.Duration) bool {
			events = append(events, "wait:"+d.String())
			return true
		},
		OnWait: func(reset, window, source string) error {
			events = append(events, "park:"+window+":"+source+":"+reset)
			return nil
		},
		OnResume: func() error { events = append(events, "resume"); return nil },
	})
	result, session, cost, err := wrapped(context.Background(), "task", "")
	if err != nil || result != "done" || session != "session" || cost < .299 || cost > .301 {
		t.Fatalf("result = %q %q %.1f %v", result, session, cost, err)
	}
	want := "park:five_hour:session:2026-09-23T11:00:00Z,wait:1h0m0s,resume"
	if got := strings.Join(events, ","); got != want {
		t.Fatalf("events = %s, want %s", got, want)
	}
}

func TestAutopilotUnknownAccountRefusedBeforeProviderSpawn(t *testing.T) {
	roleFixture(t, "")
	marker := filepath.Join(t.TempDir(), "spawned")
	provider := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(provider, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", provider)

	code, out := execVerb(t, "autopilot", "--agent", "codex", "--account", "missing", "--yes", "role-fixture", "inspect")
	if code != 2 || !strings.Contains(out, "account") {
		t.Fatalf("exit %d output %q, want account refusal", code, out)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("provider spawned before account validation: stat error %v", err)
	}
}

func TestAutopilotQuotaExhaustionIsReceiptedWithReset(t *testing.T) {
	roleFixture(t, "")
	provider := filepath.Join(t.TempDir(), "codex")
	script := `#!/bin/sh
printf '%s\n' '{"type":"error","message":"You have hit your usage limit; resets at 2026-09-23T10:30:00-04:00"}'
exit 1
`
	if err := os.WriteFile(provider, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", provider)
	code, out := execVerb(t, "autopilot", "--agent", "codex", "--yes", "--force", "--max-turns", "1",
		"role-fixture", "inspect")
	if code != 1 || !strings.Contains(out, "quota exhausted") {
		t.Fatalf("exit %d output %q", code, out)
	}
	receipts, err := agents.RecentReceipts(10)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("receipts = %+v, err = %v", receipts, err)
	}
	if receipt := receipts[0]; receipt.Reason != "quota_exhausted" || receipt.Account != "default" ||
		receipt.QuotaResetAt != "2026-09-23T14:30:00Z" {
		t.Fatalf("quota receipt = %+v", receipt)
	}
}

func TestAutopilotUsesOnlyDeclaredFallbackAndReceiptsSwitch(t *testing.T) {
	roleFixture(t, "[roles]\nworker = \"codex;account=work;fallback=personal\"\n[roles.tasks]\nimplement = \"worker\"\n")
	work, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agentaccount.Add("codex", "personal"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work.Home, "quota-fixture"), []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	provider := filepath.Join(t.TempDir(), "codex")
	script := `#!/bin/sh
if [ -f "$CODEX_HOME/quota-fixture" ]; then
  printf '%s\n' '{"type":"error","message":"usage limit; resets at 2026-09-23T10:30:00-04:00"}'
  exit 1
fi
printf '%s\n' '{"type":"thread.started","thread_id":"fallback-session"}'
printf '%s\n' '{"type":"item.completed","item":{"id":"i","type":"agent_message","text":"AUTOPILOT_DONE"}}'
printf '%s\n' '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'
`
	if err := os.WriteFile(provider, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", provider)
	code, out := execVerb(t, "autopilot", "--yes", "--force", "--max-turns", "1",
		"role-fixture", "inspect")
	if code != 0 || !strings.Contains(out, "declared fallback personal") {
		t.Fatalf("exit %d output %q", code, out)
	}
	receipts, err := agents.RecentReceipts(10)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("receipts = %+v, err = %v", receipts, err)
	}
	if receipt := receipts[0]; receipt.Account != "personal" || receipt.FallbackAccount != "personal" ||
		receipt.FailoverFrom != "work" || receipt.QuotaResetAt != "2026-09-23T14:30:00Z" || receipt.Reason != "sentinel" {
		t.Fatalf("failover receipt = %+v", receipt)
	}
}

func TestResolveDispatchAccountReturnsNamedRuntimeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	profile, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveDispatchAccount("codex", "WORK")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "work" || filepath.Clean(got.Home) != filepath.Clean(profile.Home) {
		t.Fatalf("resolved = %+v, want work at %s", got, profile.Home)
	}
}

func TestResolveDispatchAccountRejectsNamedProfileForUnsupportedAgent(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if got, err := resolveDispatchAccount("local", "default"); err != nil || got != (dispatchAccount{}) {
		t.Fatalf("local default = %+v, %v", got, err)
	}
	if _, err := resolveDispatchAccount("local", "work"); err == nil {
		t.Fatal("named local account accepted")
	}
}

func TestRoleBindingSuppliesPrimaryAndFallbackProfiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	for _, name := range []string{"work", "personal"} {
		if _, err := agentaccount.Add("codex", name); err != nil {
			t.Fatal(err)
		}
	}
	row, err := bindDispatchAccount(roleRow{
		Agent: "codex", Account: "work", FallbackAccount: "personal",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if row.Account != "work" || row.FallbackAccount != "personal" || row.accountHome == "" || row.fallbackHome == "" {
		t.Fatalf("binding = %+v", row)
	}
	overridden, err := bindDispatchAccount(row, "personal")
	if err != nil || overridden.Account != "personal" || overridden.FallbackAccount != "" {
		t.Fatalf("explicit primary did not supersede matching fallback: %+v, %v", overridden, err)
	}
}

func TestDeclaredFailoverRetriesOnlyTurnOneAndPersistsBeforeSpawn(t *testing.T) {
	row := roleRow{Agent: "codex", Account: "work", accountHome: "/work",
		FallbackAccount: "personal", fallbackHome: "/personal"}
	var calls []string
	persisted := false
	makeTurn := func(active roleRow) autopilot.TurnFunc {
		return func(context.Context, string, string) (string, string, float64, error) {
			calls = append(calls, active.Account)
			if active.Account == "work" {
				return "", "", 0.2, agents.ClassifyQuotaError("codex", "work",
					errors.New("usage limit; resets at 2026-09-23T10:30:00-04:00"))
			}
			if !persisted {
				t.Fatal("fallback spawned before identity transition persisted")
			}
			return "done", "fallback-session", 0.3, nil
		}
	}
	turn, state := withDeclaredFailover(row, makeTurn,
		func(from, to roleRow, reset string) error {
			persisted = true
			if from.Account != "work" || to.Account != "personal" || reset != "2026-09-23T14:30:00Z" {
				t.Fatalf("switch = %q -> %q reset %q", from.Account, to.Account, reset)
			}
			return nil
		}, nil)
	result, session, cost, err := turn(context.Background(), "task", "")
	if err != nil || result != "done" || session != "fallback-session" || cost != 0.5 {
		t.Fatalf("turn = %q %q %.1f %v", result, session, cost, err)
	}
	if got := strings.Join(calls, ","); got != "work,personal" {
		t.Fatalf("calls = %s", got)
	}
	if state.Account != "personal" || state.FailoverFrom != "work" || state.QuotaResetAt != "2026-09-23T14:30:00Z" {
		t.Fatalf("state = %+v", state)
	}
	_, _, _, _ = turn(context.Background(), "continue", "fallback-session")
	if got := strings.Join(calls, ","); got != "work,personal,personal" {
		t.Fatalf("fallback retried after turn one: %s", got)
	}
}
