package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

func TestResolveDispatchAccountRefusesUnknownBeforeSpawn(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := resolveDispatchAccount("codex", "missing"); err == nil {
		t.Fatal("unknown account accepted")
	}
}

func TestOrderedFailoverSkipsPrivacyRefusalAndPersistsEverySwitch(t *testing.T) {
	primary := roleRow{Agent: "codex", Account: "work", Model: "primary"}
	fallbacks := []roleRow{
		{Agent: "codex", Account: "work", Model: "smaller"},
		{Agent: "gemini", Account: "paid", Model: "flash"},
	}
	var calls, persisted []string
	makeTurn := func(row roleRow) autopilot.TurnFunc {
		identity := failoverIdentity(row)
		return func(context.Context, string, string) (string, string, float64, error) {
			calls = append(calls, identity)
			switch len(calls) {
			case 1:
				return "", "", .1, agents.ClassifyQuotaError("codex", "work", errors.New("usage limit"))
			case 2:
				return "", "", .2, &privacygate.Refusal{Result: privacygate.Result{
					Decision: privacydata.Decision{Decision: privacydata.DecisionBlock},
				}}
			default:
				return "done", "session", .3, nil
			}
		}
	}
	turn, state := withOrderedFailover(primary, fallbacks, makeTurn, nil,
		func(from, to roleRow, _ string, _ agents.FailoverTransition) error {
			persisted = append(persisted, failoverIdentity(from)+"->"+failoverIdentity(to))
			return nil
		}, nil)
	result, session, cost, err := turn(t.Context(), "task", "")
	if err != nil || result != "done" || session != "session" || cost < .599 || cost > .601 {
		t.Fatalf("result=%q session=%q cost=%v err=%v", result, session, cost, err)
	}
	if got := strings.Join(calls, ","); got != "codex/primary@work,codex/smaller@work,gemini/flash@paid" {
		t.Fatalf("call order = %s", got)
	}
	if len(persisted) != 2 || len(state.History) != 2 || state.Agent != "gemini" || state.Account != "paid" {
		t.Fatalf("persisted=%v state=%+v", persisted, state)
	}
	if state.History[0].Reason != "quota_exhausted" || state.History[1].Reason != "privacy_refused" {
		t.Fatalf("transition causes = %+v", state.History)
	}
}

func TestOrderedFailoverReturnsQuotaOutcomeWhenEveryLinkIsPrivacyRefused(t *testing.T) {
	primary := roleRow{Agent: "codex", Account: "work", Model: "primary"}
	fallback := roleRow{Agent: "gemini", Account: "paid", Model: "flash"}
	makeTurn := func(row roleRow) autopilot.TurnFunc {
		return func(context.Context, string, string) (string, string, float64, error) {
			if row.Agent == "codex" {
				return "", "", 0, agents.ClassifyQuotaError("codex", "work", errors.New("usage limit"))
			}
			return "", "", 0, &privacygate.Refusal{Result: privacygate.Result{
				Decision: privacydata.Decision{Decision: privacydata.DecisionBlock},
			}}
		}
	}
	turn, _ := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil)
	_, _, _, err := turn(t.Context(), "task", "")
	if _, _, _, exhausted := agents.QuotaDetails(err); !exhausted {
		t.Fatalf("terminal error = %v, want original quota outcome so limits.then can apply", err)
	}
}

func TestResolveLimitFallbacksIsCumulativeAndRefusesRepeatedIdentity(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := agentaccount.Add("codex", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := agentaccount.Add("codex", "personal"); err != nil {
		t.Fatal(err)
	}
	primary, err := bindDispatchAccount(roleRow{Agent: "codex", Model: "primary", Account: "work"}, "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := resolveLimitFallbacks(primary, []string{"model:smaller", "account:personal"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if rows[1].Model != "smaller" || rows[1].Account != "personal" || rows[1].accountHome == "" {
		t.Fatalf("chain was not cumulative: %+v", rows[1])
	}
	if _, err := resolveLimitFallbacks(primary, []string{"model:primary"}); err == nil {
		t.Fatal("repeated active identity accepted")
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

// A limit that lands mid-turn leaves a session holding the task and the
// agent's partial work; the retry must resume THAT session with a
// continuation, not re-send the task into a fresh one.
func TestQuotaWaitResumesTheRefusedSession(t *testing.T) {
	base := time.Date(2026, 9, 24, 18, 40, 0, 0, time.UTC)
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{}, limitpolicy.Session{OnExhausted: "wait", WaitMax: "6h"})
	if err != nil {
		t.Fatal(err)
	}
	type call struct{ task, resume string }
	var calls []call
	turn := func(_ context.Context, task, resume string) (string, string, float64, error) {
		calls = append(calls, call{task, resume})
		if len(calls) == 1 {
			return "", "refused-session", .5, agents.ClassifyQuotaError("claude", "", errors.New("You've hit your session limit; resets at 2026-09-24T19:10:00Z"))
		}
		return "done", "refused-session", .2, nil
	}
	wrapped := withQuotaWait(turn, rule, quotaWaitHooks{
		Now:  func() time.Time { return base },
		Wait: func(context.Context, time.Duration) bool { return true },
	})
	if _, _, _, err := wrapped(context.Background(), "original task", ""); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %+v", calls)
	}
	if calls[1].resume != "refused-session" {
		t.Fatalf("retry resumed %q, want the refused turn's session", calls[1].resume)
	}
	if calls[1].task != quotaResumePrompt {
		t.Fatalf("retry re-sent %q, want the continuation prompt", calls[1].task)
	}
}

func TestApplyLimitOutcomeFallsThroughToThenAfterWaitCannotComplete(t *testing.T) {
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{
		OnExhausted: "wait", Then: "queue", Windows: map[string]string{"seven_day": "failover"},
	}, limitpolicy.Session{})
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{}
	quotaErr := agents.ClassifyQuotaError("claude", "work", errors.New("7-day usage limit; resets at 2026-09-30T10:00:00Z"))
	applyLimitOutcome(run, quotaErr, rule)
	if run.LimitAction != "queue" || run.LimitRuleSource != "project" || run.QuotaWindow != "seven_day" {
		t.Fatalf("terminal action = %+v", run)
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
		receipt.FailoverFrom != "work" || receipt.QuotaResetAt != "2026-09-23T14:30:00Z" || receipt.Reason != "sentinel" ||
		len(receipt.FailoverHistory) != 1 || receipt.FailoverHistory[0].ContextState != continuationrelay.StateNotNeeded ||
		receipt.FailoverHistory[0].DestinationSessionID != "fallback-session" {
		t.Fatalf("failover receipt = %+v", receipt)
	}
}

func TestAutopilotExecutesFrozenOrderedModelAndAccountFallbacks(t *testing.T) {
	roleFixture(t, `[roles]
worker = "codex;account=work"
[roles.tasks]
implement = "worker"
[limits]
on_exhausted = "failover"
failover = ["model:smaller", "account:personal"]
`)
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
printf '%s\n' '{"type":"thread.started","thread_id":"chain-session"}'
printf '%s\n' '{"type":"item.completed","item":{"id":"i","type":"agent_message","text":"AUTOPILOT_DONE"}}'
printf '%s\n' '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'
`
	if err := os.WriteFile(provider, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", provider)
	code, out := execVerb(t, "autopilot", "--yes", "--force", "--max-turns", "1",
		"role-fixture", "inspect")
	if code != 0 || !strings.Contains(out, "codex/smaller@work") ||
		!strings.Contains(out, "codex/smaller@personal") {
		t.Fatalf("exit %d output %q", code, out)
	}
	receipts, err := agents.RecentReceipts(10)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("receipts = %+v, err = %v", receipts, err)
	}
	receipt := receipts[0]
	if receipt.Account != "personal" || receipt.Model != "smaller" || receipt.Reason != "sentinel" ||
		len(receipt.FailoverHistory) != 2 || len(receipt.LimitFailover) != 2 {
		t.Fatalf("ordered failover receipt = %+v", receipt)
	}
	if receipt.FailoverHistory[0].ToModel != "smaller" || receipt.FailoverHistory[1].ToAccount != "personal" {
		t.Fatalf("ordered transitions = %+v", receipt.FailoverHistory)
	}
	if receipt.FailoverHistory[1].ContextPolicy != continuationrelay.PolicyTaskOnly ||
		receipt.FailoverHistory[1].ContextState != continuationrelay.StateNotNeeded ||
		receipt.FailoverHistory[1].DestinationSessionID != "chain-session" {
		t.Fatalf("ordered relay evidence = %+v", receipt.FailoverHistory)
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

func TestDeclaredFailoverRetriesOnceAndPersistsBeforeSpawn(t *testing.T) {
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
		func(from, to roleRow, reset string, transition agents.FailoverTransition) error {
			persisted = true
			if from.Account != "work" || to.Account != "personal" || reset != "2026-09-23T14:30:00Z" {
				t.Fatalf("switch = %q -> %q reset %q", from.Account, to.Account, reset)
			}
			if transition.ContextPolicy != continuationrelay.PolicyTaskOnly || transition.ContextState != continuationrelay.StateNotNeeded {
				t.Fatalf("turn-one relay = %+v", transition)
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
		t.Fatalf("fallback re-attempted after the one allowed switch: %s", got)
	}
}

// TestAccountSourceEnv pins the attribution answer for an omitted --account.
// The inherited "default" Profile is not evidence of the provider default: a
// parent that exported the provider's home variable already chose a credential
// namespace, and when that home is one commandem manages, the honest record is
// that Profile's name with source "env".
func TestAccountSourceEnv(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	work, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}

	// No provider home exported: the run really is the provider default.
	t.Setenv("CODEX_HOME", "")
	plain, err := bindDispatchAccount(roleRow{Agent: "codex"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if plain.Account != agentaccount.DefaultName || plain.AccountSource != accountSourceDefault {
		t.Fatalf("unbound env = %q/%q, want default/default", plain.Account, plain.AccountSource)
	}

	// The parent env names a managed profile home: record that profile.
	t.Setenv("CODEX_HOME", work.Home)
	inherited, err := bindDispatchAccount(roleRow{Agent: "codex"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if inherited.Account != "work" || inherited.AccountSource != accountSourceEnv {
		t.Fatalf("inherited = %q/%q, want work/env", inherited.Account, inherited.AccountSource)
	}

	// An explicit flag still outranks the inherited environment.
	flagged, err := bindDispatchAccount(roleRow{Agent: "codex"}, "work")
	if err != nil {
		t.Fatal(err)
	}
	if flagged.Account != "work" || flagged.AccountSource != accountSourceFlag {
		t.Fatalf("flagged = %q/%q, want work/flag", flagged.Account, flagged.AccountSource)
	}
}

// TestFailoverMidRun pins the boundary the declared fallback is allowed to
// cross. Trigger (2026-09-23 audit): both wrappers bailed whenever resumeID
// was non-empty, so a fallback Profile was reachable ONLY if the very first
// turn exhausted -- exhaustion at turn 12, the common case for a long run,
// killed the run with a pre-authorized identity sitting unused. Mechanism: a
// session id belongs to the exhausted Profile and cannot be resumed by
// another, so the switch rebinds and the retried turn starts fresh; that cost
// is disclosed, not hidden. The once-per-run cap is unchanged.
func TestFailoverMidRun(t *testing.T) {
	row := roleRow{Agent: "codex", Account: "work", accountHome: "/work",
		FallbackAccount: "personal", fallbackHome: "/personal"}
	var calls, resumes, logs []string
	makeTurn := func(active roleRow) autopilot.TurnFunc {
		return func(_ context.Context, _, resumeID string) (string, string, float64, error) {
			calls = append(calls, active.Account)
			resumes = append(resumes, resumeID)
			if active.Account == "work" {
				return "", "", 0.1, agents.ClassifyQuotaError("codex", "work",
					errors.New("usage limit; resets at 2026-09-23T10:30:00-04:00"))
			}
			return "carried on", "fresh-session", 0.2, nil
		}
	}
	switched := 0
	turn, state := withDeclaredFailover(row, makeTurn,
		func(from, to roleRow, _ string, transition agents.FailoverTransition) error {
			switched++
			if from.Account != "work" || to.Account != "personal" {
				t.Fatalf("switch = %q -> %q", from.Account, to.Account)
			}
			if transition.ContextState != continuationrelay.StateNotTransferred || transition.SourceSessionID != "turn-11-session" || transition.HandbackAfter == "" {
				t.Fatalf("mid-run relay = %+v", transition)
			}
			return nil
		}, func(msg string) { logs = append(logs, msg) })

	// Turn 12: the loop resumes an existing session and the Profile is spent.
	result, session, cost, err := turn(context.Background(), "continue", "turn-11-session")
	if err != nil || result != "carried on" || session != "fresh-session" || cost < 0.29 || cost > 0.31 {
		t.Fatalf("mid-run turn = %q %q %.2f %v", result, session, cost, err)
	}
	if switched != 1 || state.FailoverFrom != "work" || state.Account != "personal" {
		t.Fatalf("switch not recorded: switched=%d state=%+v", switched, state)
	}
	if len(state.History) != 1 || state.History[0].DestinationSessionID != "fresh-session" {
		t.Fatalf("destination session not finalized: %+v", state.History)
	}
	if got := strings.Join(calls, ","); got != "work,personal" {
		t.Fatalf("calls = %s", got)
	}
	// The fallback must NOT be handed the exhausted Profile's session id.
	if resumes[0] != "turn-11-session" || resumes[1] != "" {
		t.Fatalf("resume ids = %q (the fallback cannot resume the spent session)", resumes)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "cannot resume") {
		t.Fatalf("the context loss was not disclosed: %q", logs)
	}
}

// TestOrderedFailoverMidRun is the same boundary for the frozen limit chain.
func TestOrderedFailoverMidRun(t *testing.T) {
	primary := roleRow{Agent: "claude", Model: "opus", Account: "default"}
	fallback := roleRow{Agent: "codex", Model: "gpt-5-codex", Account: "work"}
	var calls []string
	makeTurn := func(active roleRow) autopilot.TurnFunc {
		return func(context.Context, string, string) (string, string, float64, error) {
			calls = append(calls, failoverIdentity(active))
			if active.Agent == "claude" {
				return "", "", 0, agents.ClassifyQuotaError("claude", "default",
					errors.New("usage limit reached (7-day window)"))
			}
			return "ok", "s2", 0, nil
		}
	}
	turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil)
	if result, _, _, err := turn(context.Background(), "continue", "mid-run-session"); err != nil || result != "ok" {
		t.Fatalf("ordered mid-run = %q %v", result, err)
	}
	if len(state.History) != 1 || state.History[0].Reason != "quota_exhausted" {
		t.Fatalf("history = %+v", state.History)
	}
	if state.FailoverFrom != "claude/opus@default" || len(calls) != 2 {
		t.Fatalf("state = %+v calls = %v", state, calls)
	}
}

func TestOrderedFailoverSealsReviewedRelayOnlyAfterFallbackAcceptance(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	primary := roleRow{Agent: "claude", Model: "opus", Account: "work"}
	fallback := roleRow{Agent: "codex", Model: "gpt", Account: "backup"}
	const payload = "<commandem_matrix_bridge>PRIVATE-SENTINEL</commandem_matrix_bridge>"
	var fallbackTask string
	makeTurn := func(active roleRow) autopilot.TurnFunc {
		return func(ctx context.Context, task, _ string) (string, string, float64, error) {
			if active.Agent == "claude" {
				return "", "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
			}
			fallbackTask = task
			if err := agents.ProviderRequestWritten(ctx); err != nil {
				return "", "", 0, err
			}
			return "continued", "destination-native", 0, nil
		}
	}
	var before, after agents.FailoverTransition
	hooks := relayDeliveryHooks{
		Prepare: func(transition agents.FailoverTransition, from, to roleRow) (*reviewedRelayDispatch, error) {
			prepared := reviewedRelayDispatchFixture(transition, from, to, payload)
			return &prepared, nil
		},
		Persist: func(sealed continuationrelay.DeliveryResolution) error {
			_, err := continuationrelay.WriteDelivery(sealed)
			return err
		},
		OnSealed: func(transition agents.FailoverTransition) error { after = transition; return nil },
		Now:      func() time.Time { return time.Date(2026, 9, 29, 4, 30, 0, 0, time.UTC) },
	}
	turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil,
		func(_, _ roleRow, _ string, transition agents.FailoverTransition) error {
			before = transition
			return nil
		}, nil, hooks)
	result, session, _, err := turn(t.Context(), "continue the task", "source-native")
	if err != nil || result != "continued" || session != "destination-native" {
		t.Fatalf("relay turn = %q %q err=%v", result, session, err)
	}
	if fallbackTask != "continue the task\n\n"+payload {
		t.Fatalf("fallback request did not append exact reviewed payload: %q", fallbackTask)
	}
	if before.ContextState != continuationrelay.StateDeliveryUncertain || before.ContextReason != "provider_request_dispatching" || before.ManifestID != "" ||
		after.ContextState != continuationrelay.StateDelivered || after.ManifestID == "" ||
		after.DestinationSessionID != "destination-native" {
		t.Fatalf("delivery boundary before=%+v after=%+v", before, after)
	}
	if len(state.History) != 1 || state.History[0] != after {
		t.Fatalf("final relay history = %+v", state.History)
	}
	reloaded, err := continuationrelay.ReadDelivery(after.RelayID)
	if err != nil || reloaded.Route.ManifestID != after.ManifestID || reloaded.Manifest.SessionID != "destination-native" {
		t.Fatalf("relaunch evidence = %+v err=%v", reloaded, err)
	}
	encoded, _ := json.Marshal(reloaded)
	if strings.Contains(string(encoded), "PRIVATE-SENTINEL") {
		t.Fatalf("delivery record retained reviewed payload: %s", encoded)
	}
	recovered, changed, err := recoverDeliveredRelayHistory("Commandem", []agents.FailoverTransition{before})
	if err != nil || !changed || len(recovered) != 1 || recovered[0] != after {
		t.Fatalf("relaunch recovery = %+v changed=%v err=%v", recovered, changed, err)
	}
	if _, _, err := recoverDeliveredRelayHistory("Other", []agents.FailoverTransition{before}); err == nil {
		t.Fatal("relaunch recovery accepted a delivery from another project")
	}
}

func reviewedRelayDispatchFixture(transition agents.FailoverTransition, from, to roleRow, payload string) reviewedRelayDispatch {
	workspace := transitionplan.Workspace{Kind: "main", ID: "Commandem"}
	source := transitionplan.Identity{ProjectID: "Commandem", Provider: from.Agent, Account: from.Account,
		RequestedModel: from.Model, Workspace: workspace,
		Session: transitionplan.SessionIdentity{Kind: "native", MatrixNodeID: "matrix-source", NativeSessionID: transition.SourceSessionID}}
	destination := transitionplan.Identity{ProjectID: "Commandem", Provider: to.Agent, Account: to.Account,
		RequestedModel: to.Model, Workspace: workspace, Session: transitionplan.SessionIdentity{Kind: "fresh"}}
	payloadRevision := revision([]byte(payload))
	manifest := contextmanifest.NewDraft(to.Agent, to.Model, to.Effort, "Commandem", to.Account)
	manifest.RequestBytes = len([]byte(payload))
	manifest.TokenEstimate = (manifest.RequestBytes + 3) / 4
	manifest.Transition = &contextmanifest.TransitionRef{TransitionID: "transition:relay", PlanRevision: "sha256:plan",
		PreviewRevision: "sha256:preview", PayloadRevision: payloadRevision, MatrixRevision: "sha256:matrix"}
	manifest.Entries = append(manifest.Entries, contextmanifest.IdentityEntry("selected", "session", "candidate:source",
		"sha256:source", "Commandem", from.Account, "allowed", "matrix", "", 100, nil, nil))
	return reviewedRelayDispatch{Route: continuationrelay.Route{SchemaVersion: continuationrelay.SchemaVersion,
		RelayID: transition.RelayID, Status: "ready", Trigger: "quota_exhausted", Source: source, Destination: destination,
		ContextPolicy: continuationrelay.PolicyReviewedMatrix, ContextState: continuationrelay.StateReviewed,
		ContextReason: "exact_reviewed_matrix_bridge", TransitionID: "transition:relay", PlanRevision: "sha256:plan",
		PreviewRevision: "sha256:preview", PayloadRevision: payloadRevision,
		Handback: continuationrelay.Handback{State: "eligible_after_reset", EligibleAt: "2026-09-29T05:00:00Z"}},
		Bridge: transitionplan.ReviewedBridge{Status: "ready", Payload: payload, PayloadRevision: payloadRevision,
			PayloadBytes: len([]byte(payload)), TokenEstimate: (len([]byte(payload)) + 3) / 4, ManifestDraft: &manifest},
		RunID: "run:relay", TurnSequence: 4, ReviewRevision: "sha256:review"}
}

func TestReviewedRelayRefusesMissingSessionAndFailedPersistence(t *testing.T) {
	primary := roleRow{Agent: "claude", Model: "opus", Account: "work"}
	fallback := roleRow{Agent: "codex", Model: "gpt", Account: "backup"}
	makeHooks := func() relayDeliveryHooks {
		return relayDeliveryHooks{Prepare: func(transition agents.FailoverTransition, from, to roleRow) (*reviewedRelayDispatch, error) {
			prepared := reviewedRelayDispatchFixture(transition, from, to, "bridge")
			return &prepared, nil
		}, Now: func() time.Time { return time.Date(2026, 9, 29, 4, 30, 0, 0, time.UTC) }}
	}
	t.Run("missing destination session", func(t *testing.T) {
		persisted := false
		hooks := makeHooks()
		hooks.Persist = func(continuationrelay.DeliveryResolution) error { persisted = true; return nil }
		makeTurn := func(active roleRow) autopilot.TurnFunc {
			return func(ctx context.Context, _ string, _ string) (string, string, float64, error) {
				if active.Agent == "claude" {
					return "", "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
				}
				if err := agents.ProviderRequestWritten(ctx); err != nil {
					return "", "", 0, err
				}
				return "provider omitted session", "", 0, nil
			}
		}
		turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil, hooks)
		_, _, _, err := turn(t.Context(), "task", "source-native")
		if err == nil || !strings.Contains(err.Error(), "delivery is uncertain") || persisted ||
			len(state.History) != 1 || state.History[0].ContextState != continuationrelay.StateDeliveryUncertain {
			t.Fatalf("missing-session outcome err=%v persisted=%v history=%+v", err, persisted, state.History)
		}
	})
	t.Run("atomic record failure", func(t *testing.T) {
		hooks := makeHooks()
		hooks.Persist = func(continuationrelay.DeliveryResolution) error { return errors.New("disk unavailable") }
		makeTurn := func(active roleRow) autopilot.TurnFunc {
			return func(ctx context.Context, _ string, _ string) (string, string, float64, error) {
				if active.Agent == "claude" {
					return "", "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
				}
				if err := agents.ProviderRequestWritten(ctx); err != nil {
					return "", "", 0, err
				}
				return "accepted", "destination-native", 0, nil
			}
		}
		turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil, hooks)
		_, _, _, err := turn(t.Context(), "task", "source-native")
		if err == nil || !strings.Contains(err.Error(), "disk unavailable") ||
			len(state.History) != 1 || state.History[0].ContextState != continuationrelay.StateDeliveryUncertain ||
			state.History[0].ManifestID != "" {
			t.Fatalf("failed-persistence outcome err=%v history=%+v", err, state.History)
		}
	})
}

func TestReviewedRelayDistinguishesPreWriteFailureFromPostWriteUncertainty(t *testing.T) {
	primary := roleRow{Agent: "claude", Model: "opus", Account: "work"}
	fallback := roleRow{Agent: "codex", Model: "gpt", Account: "backup"}
	makeHooks := func() relayDeliveryHooks {
		return relayDeliveryHooks{
			Prepare: func(transition agents.FailoverTransition, from, to roleRow) (*reviewedRelayDispatch, error) {
				prepared := reviewedRelayDispatchFixture(transition, from, to, "bridge")
				return &prepared, nil
			},
			Now: func() time.Time { return time.Date(2026, 9, 29, 7, 0, 0, 0, time.UTC) },
		}
	}

	t.Run("process start failed before write", func(t *testing.T) {
		hooks := makeHooks()
		var projected agents.FailoverTransition
		hooks.OnState = func(transition agents.FailoverTransition) error { projected = transition; return nil }
		makeTurn := func(active roleRow) autopilot.TurnFunc {
			return func(context.Context, string, string) (string, string, float64, error) {
				if active.Agent == "claude" {
					return "", "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
				}
				return "", "", 0, errors.New("exec start failed")
			}
		}
		turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil, hooks)
		_, _, _, err := turn(t.Context(), "task", "source-native")
		if err == nil || !strings.Contains(err.Error(), "exec start failed") ||
			len(state.History) != 1 || state.History[0].ContextState != continuationrelay.StateReviewed ||
			state.History[0].RequestWrittenAt != "" || projected.ContextState != continuationrelay.StateReviewed {
			t.Fatalf("pre-write err=%v history=%+v projected=%+v", err, state.History, projected)
		}
	})

	t.Run("write observed but no provider acceptance", func(t *testing.T) {
		hooks := makeHooks()
		var projected agents.FailoverTransition
		hooks.OnState = func(transition agents.FailoverTransition) error { projected = transition; return nil }
		hooks.OnUncertain = func(transition agents.FailoverTransition) error {
			return requireContextReview("provider request acceptance unknown", transition.ReviewRevision)
		}
		makeTurn := func(active roleRow) autopilot.TurnFunc {
			return func(ctx context.Context, _ string, _ string) (string, string, float64, error) {
				if active.Agent == "claude" {
					return "", "source-native", 0, agents.ClassifyQuotaError("claude", "work", errors.New("usage limit"))
				}
				if err := agents.ProviderRequestWritten(ctx); err != nil {
					return "", "", 0, err
				}
				return "", "", 0, errors.New("transport EOF")
			}
		}
		turn, state := withOrderedFailover(primary, []roleRow{fallback}, makeTurn, nil, nil, nil, hooks)
		_, _, _, err := turn(t.Context(), "task", "source-native")
		var reviewErr *contextReviewRequiredError
		if !errors.As(err, &reviewErr) || reviewErr.ReviewRevision != "sha256:review" ||
			len(state.History) != 1 || state.History[0].ContextState != continuationrelay.StateDeliveryUncertain ||
			state.History[0].RequestWrittenAt == "" || projected.ContextState != continuationrelay.StateDeliveryUncertain {
			t.Fatalf("post-write err=%v history=%+v projected=%+v", err, state.History, projected)
		}
	})
}

// Owner 2026-09-27: one turn queues through SEVERAL 5-hour windows -- a
// resumed turn that exhausts the next window waits again, resuming the
// same session each time; a limit that never clears stops after the cap.
func TestQuotaWaitSpansConsecutiveWindows(t *testing.T) {
	base := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{}, limitpolicy.Session{})
	if err != nil {
		t.Fatal(err)
	}
	if rule.OnExhausted != limitpolicy.Wait {
		t.Fatalf("built-in default should wait, got %s", rule.OnExhausted)
	}
	now := base
	calls := 0
	var resumes []string
	turn := func(_ context.Context, _ string, resume string) (string, string, float64, error) {
		calls++
		resumes = append(resumes, resume)
		switch calls {
		case 1:
			return "", "s1", .1, agents.ClassifyQuotaError("claude", "default", errors.New("5-hour usage limit; resets at 2026-09-27T15:00:00Z"))
		case 2:
			return "", "s1", .1, agents.ClassifyQuotaError("claude", "default", errors.New("5-hour usage limit; resets at 2026-09-27T20:00:00Z"))
		}
		return "done", "s1", .2, nil
	}
	waits := 0
	wrapped := withQuotaWait(turn, rule, quotaWaitHooks{
		Now:  func() time.Time { return now },
		Wait: func(_ context.Context, d time.Duration) bool { waits++; now = now.Add(d); return true },
	})
	result, session, cost, err := wrapped(context.Background(), "task", "")
	if err != nil || result != "done" || session != "s1" {
		t.Fatalf("result=%q session=%q err=%v", result, session, err)
	}
	if waits != 2 || calls != 3 {
		t.Fatalf("waits=%d calls=%d, want 2 waits across 3 attempts", waits, calls)
	}
	if resumes[1] != "s1" || resumes[2] != "s1" {
		t.Fatalf("resumes = %v, want the refused session both times", resumes)
	}
	if cost < .39 || cost > .41 {
		t.Fatalf("cost = %v, want every attempt billed", cost)
	}
}

func TestQuotaWaitStopsAfterTheConsecutiveCap(t *testing.T) {
	rule, _ := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{}, limitpolicy.Session{})
	now := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	calls := 0
	turn := func(context.Context, string, string) (string, string, float64, error) {
		calls++
		reset := now.Add(time.Hour).Format(time.RFC3339)
		return "", "s", 0, agents.ClassifyQuotaError("claude", "default", errors.New("5-hour usage limit; resets at "+reset))
	}
	wrapped := withQuotaWait(turn, rule, quotaWaitHooks{
		Now:  func() time.Time { return now },
		Wait: func(_ context.Context, d time.Duration) bool { now = now.Add(d); return true },
	})
	_, _, _, err := wrapped(context.Background(), "task", "")
	if _, _, _, exhausted := agents.QuotaDetails(err); !exhausted {
		t.Fatalf("a limit that never clears must surface as exhausted, got %v", err)
	}
	if calls != maxConsecutiveQuotaWaits+1 {
		t.Fatalf("calls = %d, want the first attempt plus %d bounded retries", calls, maxConsecutiveQuotaWaits)
	}
}

// TestCapacityFallbackOnlyWhenOptedIn is unit G6's dispatch-surface
// acceptance test: a turn refused because the provider's model backend is
// "at capacity" must come back TYPED as a CapacityError (so a future, opted
// -in fallback has something to key on -- the accounts wizard design note (internal)
// D4), but this quick win adds NO automatic fallback/wait/retry behavior.
// base() must be called exactly once, agents.QuotaDetails must never treat
// it as quota-exhausted, and the wrapped turn returns the capacity error
// straight through -- the SAME shape an unclassified error always had,
// just now with a name.
func TestCapacityFallbackOnlyWhenOptedIn(t *testing.T) {
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{}, limitpolicy.Session{})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	turn := func(context.Context, string, string) (string, string, float64, error) {
		calls++
		return "", "", 0, errors.New("Selected model is at capacity. Please try a different model.")
	}
	wrapped := withQuotaWait(turn, rule, quotaWaitHooks{
		Wait: func(context.Context, time.Duration) bool {
			t.Fatal("a capacity refusal must never enter the quota wait loop in this unit")
			return false
		},
	})
	_, _, _, gotErr := wrapped(context.Background(), "task", "")

	var capacityErr *agents.CapacityError
	if !errors.As(gotErr, &capacityErr) {
		t.Fatalf("err = %v, want a *agents.CapacityError", gotErr)
	}
	if _, _, _, exhausted := agents.QuotaDetails(gotErr); exhausted {
		t.Fatal("a capacity refusal must never read as quota-exhausted")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want exactly 1 (no automatic fallback/retry yet)", calls)
	}
}
