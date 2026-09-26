package agents

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAgentBin writes an executable emitting the given stdout lines verbatim.
func singleQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func fakeAgentBin(t *testing.T, name string, lines ...string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	script := "#!/bin/sh\n"
	for _, line := range lines {
		script += "printf '%s\\n' " + singleQuote(line) + "\n"
	}
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

// TestQuotaExhaustedClaude is the reason gap (4) exists. claude reports a
// spent window on a rate_limit_event with status "blocked" and then ENDS THE
// TURN WITHOUT AN ERROR RESULT, so before this the run finished "successfully"
// with empty output: the quota story lived only in telemetry nobody joined to
// the receipt, and failover had nothing typed to react to. The fixture binary
// spends no quota.
func TestQuotaExhaustedClaude(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")

	// resetsAt 1790000000 = 2026-09-21T14:13:20Z.
	blocked := `{"type":"rate_limit_event","rate_limit_info":{"status":"blocked","rateLimitType":"seven_day","resetsAt":1790000000}}`
	done := `{"type":"result","subtype":"success","result":"","session_id":"s1","total_cost_usd":0}`
	t.Setenv("COMMANDEM_CLAUDE_BIN", fakeAgentBin(t, "claude-fixture", blocked, done))

	work := t.TempDir()
	_, _, _, err := RunTurn(context.Background(), work, "task", "plan", "", "", "", 0, false, nil)

	var q *QuotaExhaustedError
	if !errors.As(err, &q) {
		t.Fatalf("blocked rate_limit_event did not classify as quota exhaustion: %v", err)
	}
	if q.Provider != "claude" {
		t.Fatalf("provider = %q", q.Provider)
	}
	if q.Window != "seven_day" {
		t.Fatalf("window = %q, want seven_day", q.Window)
	}
	if q.ResetAt != "2026-09-21T14:13:20Z" {
		t.Fatalf("reset = %q, want the event's resetsAt", q.ResetAt)
	}
}

// TestQuotaExhaustedCodex pins the provider whose refusal is prose: codex
// reports a usage limit in text, with the reset time inline.
func TestQuotaExhaustedCodex(t *testing.T) {
	err := ClassifyQuotaError("codex", "work",
		errors.New("codex: You've hit your usage limit. Resets at 2026-09-24T05:00:00Z"))

	var q *QuotaExhaustedError
	if !errors.As(err, &q) {
		t.Fatalf("codex usage-limit text did not classify: %v", err)
	}
	if q.Provider != "codex" || q.Account != "work" {
		t.Fatalf("identity = %s/%s", q.Provider, q.Account)
	}
	if q.ResetAt != "2026-09-24T05:00:00Z" {
		t.Fatalf("reset = %q", q.ResetAt)
	}
}

// TestQuotaExhaustedGemini pins the marker the single table was missing.
// gemini surfaces the bare transport status (429 / RESOURCE_EXHAUSTED) with
// none of the prose the other providers use, so the SAME exhaustion produced
// a typed refusal on codex and an untyped failure on gemini. The negative
// case guards the narrow marker: an unrelated number must not read as quota.
func TestQuotaExhaustedGemini(t *testing.T) {
	for _, detail := range []string{
		"gemini: got status 429 from generativelanguage.googleapis.com",
		"gemini: RESOURCE_EXHAUSTED: daily quota",
	} {
		var q *QuotaExhaustedError
		if !errors.As(ClassifyQuotaError("gemini", "default", errors.New(detail)), &q) {
			t.Fatalf("gemini refusal did not classify: %s", detail)
		}
	}

	notQuota := ClassifyQuotaError("gemini", "default", errors.New("parse error at offset 14290"))
	var q *QuotaExhaustedError
	if errors.As(notQuota, &q) {
		t.Fatalf("an unrelated number classified as quota exhaustion: %v", notQuota)
	}
}

// TestStallWatchdogKillsASilentClaudeAndNamesWhy is the 2026-09-26 finding:
// a wedged claude that produces NO output holds runClaudeTurnLockedAt's
// single-flight lock for the full 20-minute turnTimeout before this existed,
// and once killed, both errMsg and stderr are empty -- a blank
// "claude (mode) failed: " with no diagnosis (found via three ImpossibleBench
// cells only ever caught by the CALLING harness's own external timeout, 3x
// slower and silent about the cause). The fixture sleeps well past a short
// COMMANDEM_TURN_STALL_TIMEOUT and writes nothing; the turn must return near
// the stall window, not the sleep duration, with an actionable message.
func TestStallWatchdogKillsASilentClaudeAndNamesWhy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_TURN_STALL_TIMEOUT", "300ms")

	bin := filepath.Join(t.TempDir(), "claude-hung")
	// No stdout at all -- the exact shape of a wedged process (a hung MCP
	// server or stuck tool call holding the pipe open with nothing to say).
	script := "#!/bin/sh\nsleep 30\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	work := t.TempDir()
	start := time.Now()
	_, _, _, err := RunTurn(context.Background(), work, "task", "plan", "", "", "", 0, false, nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("a silent, hung claude must return an error, not succeed")
	}
	if elapsed > 10*time.Second {
		t.Fatalf("stall watchdog did not cut the turn short: waited %s for a 300ms stall window (30s sleep)", elapsed)
	}
	if !strings.Contains(err.Error(), "no output") {
		t.Fatalf("error must name the stall, not read as a mysterious blank failure: %v", err)
	}
}

// TestStallWatchdogDoesNotTouchALegitimatelyActiveTurn is the false-positive
// guard: a turn that keeps producing output (even with real gaps between
// lines) must run to completion untouched, however long it takes overall --
// the watchdog fires on SILENCE, never on total duration (that's still
// turnTimeout's job, unchanged).
func TestStallWatchdogDoesNotTouchALegitimatelyActiveTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_TURN_STALL_TIMEOUT", "2s")

	bin := filepath.Join(t.TempDir(), "claude-active")
	// Two lines with a real gap between them, both comfortably under the
	// 2s stall window, then a clean result -- a slow-but-alive turn.
	script := "#!/bin/sh\n" +
		"printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"s1\"}'\n" +
		"sleep 0.5\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"session_id\":\"s1\",\"result\":\"done\",\"total_cost_usd\":0}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	work := t.TempDir()
	result, _, _, err := RunTurn(context.Background(), work, "task", "plan", "", "", "", 0, false, nil)
	if err != nil {
		t.Fatalf("an active turn with real gaps under the stall window must not be killed: %v", err)
	}
	if result != "done" {
		t.Fatalf("result = %q, want %q", result, "done")
	}
}
