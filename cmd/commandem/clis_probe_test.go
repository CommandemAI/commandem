package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestClassifyClaudeProbe(t *testing.T) {
	cases := []struct {
		name   string
		out    string
		runErr error
		ctxErr error
		want   string
	}{
		{"healthy", `{"type":"result","subtype":"success","is_error":false,"result":"ok"}`, nil, nil, ""},
		{"expired oauth on success subtype", `{"type":"result","subtype":"success","is_error":true,"result":"Failed to authenticate: OAuth session expired and could not be refreshed"}`, errors.New("exit status 1"), nil, "sign-in expired"},
		{"other error", `{"type":"result","is_error":true,"result":"API Error: 529 overloaded"}`, nil, nil, "live probe failed"},
		{"timeout", ``, errors.New("killed"), context.DeadlineExceeded, "timed out"},
		{"garbage", `not json`, nil, nil, "live probe failed"},
	}
	for _, c := range cases {
		got := classifyClaudeProbe([]byte(c.out), c.runErr, c.ctxErr)
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want containing %q", c.name, got, c.want)
		}
	}
}

// TestCliCanaryGeminiReportsIneligibleTierOverQuota pins two things about
// `commandem clis`'s gemini canary: a cached IneligibleTierError observation
// (a non-transient account-tier rejection, seen live 2026-10-13) is
// detected cheaply from the store -- no live gemini call, no quota spent --
// and it is reported ahead of, and distinctly from, plain quota exhaustion,
// since "retry later" is the wrong fix for this error class.
func TestCliCanaryGeminiReportsIneligibleTierOverQuota(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("GEMINI_API_KEY", "fixture-key") // keep the "no API key" branch out of the way

	if got := cliCanary("gemini"); got != "" {
		t.Fatalf("no observation yet, canary = %q, want empty", got)
	}

	agents.RecordGeminiQuotaObservation("429 Too Many Requests", false, time.Now())
	if got := cliCanary("gemini"); !strings.Contains(got, "429 exhaustion") {
		t.Fatalf("quota-only observation: canary = %q, want it to mention 429 exhaustion", got)
	}

	agents.RecordGeminiIneligibleObservation("IneligibleTierError: account not eligible for the free tier", time.Now())
	got := cliCanary("gemini")
	if !strings.Contains(got, "IneligibleTierError") {
		t.Fatalf("canary = %q, want it to name IneligibleTierError", got)
	}
	if strings.Contains(got, "429") {
		t.Fatalf("canary = %q, should report the non-transient tier error, not the transient quota one, when both are observed", got)
	}
	if !strings.Contains(got, "Antigravity") {
		t.Fatalf("canary = %q, want it to name the workaround", got)
	}
}
