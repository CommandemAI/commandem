package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const geminiQuotaFixtureText = "You exceeded your current quota, please check your plan and billing details"

func TestGeminiACPQuotaPromptErrorIsUsageLimit(t *testing.T) {
	home := geminiACPFixture(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "commandem"))
	geminiACPModeBin(t, home, "quota")
	opts := geminiACPOpts()
	opts.Account = "fixture-work"
	opts.WorkingDir = t.TempDir()
	_, err := runGeminiApprovalTurn(t.Context(), opts, "", "hi", func(ChatEvent) {})
	provider, account, reset, ok := QuotaDetails(err)
	if !ok || provider != "gemini" || account != opts.Account || reset != "" {
		t.Fatalf("want account-attributed usage limit with unknown reset, got %T: %v", err, err)
	}
	assertGeminiAccountLimit(t, opts.Account)
}

func assertGeminiAccountLimit(t *testing.T, account string) {
	t.Helper()
	if GeminiLimitAt(account).IsZero() || !GeminiLimitAt("default").IsZero() {
		t.Fatal("expected a durable limit only for the selected account")
	}
}

func TestGeminiFullQuotaStopsRetryEarly(t *testing.T) {
	home, bin := keyRouteFixture(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "30")
	script := "#!/bin/sh\necho '{\"type\":\"init\",\"session_id\":\"s1\"}'\necho 'Attempt 1 failed. Retrying with backoff... " + geminiQuotaFixtureText + "' >&2\nexec /bin/sleep 30\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	agent, _ := LookupTurnAgent("gemini")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	opts := ChatOpts{WorkingDir: t.TempDir(), Project: "fixture", Account: "fixture-full", Mode: "bypassPermissions"}
	_, err := runAgentTurn(ctx, agent, opts, "", "hi", func(ChatEvent) {})
	provider, account, _, ok := QuotaDetails(err)
	if ctx.Err() != nil || !ok || provider != "gemini" || account != opts.Account || !strings.Contains(err.Error(), "usage limit reached") {
		t.Fatalf("want plain usage limit before caller deadline, got context=%v and %T: %v", ctx.Err(), err, err)
	}
	assertGeminiAccountLimit(t, opts.Account)
}

func TestGeminiQuotaClearsOnlyOnSuccessfulAccountTurn(t *testing.T) {
	home, bin := keyRouteFixture(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "commandem"))
	for _, account := range []string{"fixture-full", "fixture-other"} {
		err := finishGeminiQuotaTurn(account, nativeProviderFailure(context.DeadlineExceeded, geminiQuotaFixtureText))
		if _, _, _, ok := QuotaDetails(err); !ok {
			t.Fatalf("expected a usage limit: %v", err)
		}
	}
	agent, _ := LookupTurnAgent("gemini")
	opts := ChatOpts{WorkingDir: t.TempDir(), Project: "fixture", Account: "fixture-full", Mode: "bypassPermissions"}
	run := func(result string) {
		t.Helper()
		script := "#!/bin/sh\necho '" + result + "'\n"
		if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := runAgentTurn(t.Context(), agent, opts, "", "hi", func(ChatEvent) {}); err != nil {
			t.Fatal(err)
		}
	}
	run(`{"type":"error","message":"unrelated provider failure"}`)
	assertGeminiAccountLimit(t, opts.Account)
	run(`{"type":"result","status":"success"}`)
	if !GeminiLimitAt(opts.Account).IsZero() || GeminiLimitAt("fixture-other").IsZero() {
		t.Fatal("successful turn should clear only its own account's limit")
	}
}
