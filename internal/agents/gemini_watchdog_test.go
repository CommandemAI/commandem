package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// geminiACPModeBin returns a fake `gemini --acp` that runs the shared ACP
// fixture in one of the failure modes (see TestGeminiACPFixture).
func geminiACPModeBin(t *testing.T, home, mode string, extraEnv ...string) {
	t.Helper()
	exe, _ := os.Executable()
	wrapper := filepath.Join(home, "gemini-"+mode)
	env := "COMMANDEM_GEMINI_ACP_MODE=" + mode + " " + strings.Join(extraEnv, " ")
	body := "#!/bin/sh\n" + env + " COMMANDEM_GEMINI_ACP_FIXTURE=1 COMMANDEM_GEMINI_ACP_ARGS=\"$*\" exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestGeminiACPFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", wrapper)
}

func geminiACPOpts() ChatOpts {
	return ChatOpts{Project: "fixture", WorkingDir: "", Mode: "default", InteractiveApproval: true,
		approvalConversation: "wd", approvalDecisions: make(chan decisionLine)}
}

func assertNoStderrNoise(t *testing.T, err error) {
	t.Helper()
	for _, noise := range []string{"256-color", "YOLO mode", "Ripgrep is not available", "file:///"} {
		if strings.Contains(err.Error(), noise) {
			t.Errorf("error carries stderr noise %q: %v", noise, err)
		}
	}
}

// (a) Real gemini 0.66 sends available_commands_update right after session/new.
// Counting that as a model response disarmed the ACP watchdog, so the watched
// turn hung silently (live check 2026-11-11b). Stderr shows the failing call.
func TestGeminiACPStartupChatterDoesNotDisarmWatchdog(t *testing.T) {
	home := geminiACPFixture(t)
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "3")
	geminiACPModeBin(t, home, "chatter")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	opts := geminiACPOpts()
	opts.WorkingDir = t.TempDir()
	start := time.Now()
	_, err := runGeminiApprovalTurn(ctx, opts, "", "hi", func(ChatEvent) {})
	if err == nil || ctx.Err() != nil {
		t.Fatalf("watched turn with only startup chatter must end in a Gemini error, got err=%v ctx=%v", err, ctx.Err())
	}
	if time.Since(start) > 15*time.Second {
		t.Fatalf("not bounded: %v", time.Since(start))
	}
	if !strings.Contains(err.Error(), "calls to the Gemini API failed") ||
		strings.Contains(err.Error(), "The CLI printed no error") {
		t.Fatalf("error did not classify the captured fetch failure: %v", err)
	}
	assertNoStderrNoise(t, err)
}

// (b) ACP: a retired model arrives as a JSON-RPC error on the prompt.
func TestGeminiACPRetiredModelErrorIsPlainWithReplacement(t *testing.T) {
	home := geminiACPFixture(t)
	geminiACPModeBin(t, home, "retired")
	opts := geminiACPOpts()
	opts.WorkingDir = t.TempDir()
	_, err := runGeminiApprovalTurn(t.Context(), opts, "", "hi", func(ChatEvent) {})
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"gemini-2.5-flash", "no longer available", "--model gemini-3.8-flash"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
}

// (b) headless: the retired-model API error is the process exit text.
func TestGeminiHeadlessRetiredModelErrorIsPlainWithReplacement(t *testing.T) {
	_, bin := keyRouteFixture(t)
	script := "#!/bin/sh\necho '{\"type\":\"init\",\"session_id\":\"s1\"}'\necho 'YOLO mode is enabled. All tool calls will be automatically approved.' >&2\necho '[API Error: This model models/gemini-2.5-flash is no longer available to new users. Please update your code to use models/gemini-3.8-flash for the latest features and improvements.]' >&2\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a, _ := LookupTurnAgent("gemini")
	_, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, "", "hi", func(ChatEvent) {})
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"gemini-2.5-flash", "no longer available", "--model gemini-3.8-flash"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
	assertNoStderrNoise(t, err)
}

// (c) The CLI loops on "fetch failed" retries. Repeated failed attempts are
// not slowness: stop early, name the network/endpoint cause, do not blame quota.
func TestGeminiHeadlessFetchFailedLoopStopsEarlyWithAccurateHint(t *testing.T) {
	_, bin := keyRouteFixture(t)
	attempt := "Attempt %d failed. Retrying with backoff... Error: exception TypeError: fetch failed sending request\\n    at file:///opt/homebrew/lib/node_modules/@google/gemini-cli/bundle/chunk.js:267760:13"
	script := "#!/bin/sh\necho '{\"type\":\"init\",\"session_id\":\"s1\"}'\n" +
		"echo 'Warning: 256-color support not detected. Using a terminal with at least 256-color support is recommended for a better visual experience.' >&2\n" +
		"echo 'YOLO mode is enabled. All tool calls will be automatically approved.' >&2\n" +
		"for i in 1 2 3; do printf '" + attempt + "\\n' $i >&2; done\nsleep 60\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "30")
	a, _ := LookupTurnAgent("gemini")
	start := time.Now()
	_, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, "", "hi", func(ChatEvent) {})
	if err == nil {
		t.Fatal("expected an error")
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("a failing retry loop must not wait out the full budget: %v", time.Since(start))
	}
	msg := err.Error()
	if !strings.Contains(msg, "fetch failed") || strings.Contains(msg, "429") || strings.Contains(msg, "check the key's quota") {
		t.Fatalf("hint must reflect the fetch-failed stderr, not blame quota: %v", err)
	}
	assertNoStderrNoise(t, err)
}

// (c) ACP flavour of the same loop: it must not be classed as quota either.
func TestGeminiNoResponseHintFollowsStderr(t *testing.T) {
	cases := []struct {
		stderr, want, notWant string
	}{
		{"Attempt 1 failed. Retrying with backoff... Error: exception TypeError: fetch failed", "fetch failed", "429"},
		{"Error 429 RESOURCE_EXHAUSTED quota exceeded", "quota", ""},
		{"", "printed no error", "429"},
	}
	for _, c := range cases {
		msg := geminiNoResponseError(90*time.Second, "", c.stderr).Error()
		if !strings.Contains(msg, c.want) || (c.notWant != "" && strings.Contains(msg, c.notWant)) {
			t.Errorf("stderr %q: want %q not %q in %q", c.stderr, c.want, c.notWant, msg)
		}
	}
}

// (d) First token for a working model took ~89s live (gemini-3.8-flash, n=1).
// The default budget must leave real headroom over that.
func TestGeminiFirstResponseBudgetClearsObservedSlowFirstToken(t *testing.T) {
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "")
	if got := geminiFirstResponseTimeout(); got < 150*time.Second {
		t.Fatalf("default budget %v leaves under 1.7x headroom over the observed 89s first token", got)
	}
}

// (d) control: a slow-but-working headless turn whose stderr shows one or two
// failed attempts (the CLI retrying) is not a failing loop and must complete.
func TestGeminiHeadlessSlowFirstTokenAfterRetriesSucceeds(t *testing.T) {
	_, bin := keyRouteFixture(t)
	script := "#!/bin/sh\necho '{\"type\":\"init\",\"session_id\":\"s1\"}'\necho 'Attempt 1 failed. Retrying with backoff... Error: exception TypeError: fetch failed' >&2\necho 'Attempt 2 failed. Retrying with backoff... Error: exception TypeError: fetch failed' >&2\nsleep 2\necho '{\"type\":\"message\",\"role\":\"assistant\",\"content\":\"PONG\",\"delta\":true}'\necho '{\"type\":\"result\",\"status\":\"success\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "30")
	a, _ := LookupTurnAgent("gemini")
	if _, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, "", "hi", func(ChatEvent) {}); err != nil {
		t.Fatalf("slow but progressing turn was stopped: %v", err)
	}
}

// (d) control, ACP: startup chatter then a slow first token inside the budget
// completes (the fix must key on model progress, not disable the watchdog).
func TestGeminiACPSlowFirstTokenInsideBudgetSucceeds(t *testing.T) {
	home := geminiACPFixture(t)
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "30")
	geminiACPModeBin(t, home, "slow", "COMMANDEM_GEMINI_ACP_DELAY=2s")
	opts := geminiACPOpts()
	opts.WorkingDir = t.TempDir()
	var text strings.Builder
	if _, err := runGeminiApprovalTurn(t.Context(), opts, "", "hi", func(e ChatEvent) {
		if e.Event == "delta" {
			text.WriteString(e.Text)
		}
	}); err != nil || text.String() != "PONG" {
		t.Fatalf("err=%v text=%q", err, text.String())
	}
}
