package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// runDirectiveHook feeds payload to `__chat-permission-hook --directives` and
// returns what it printed.
func runDirectiveHook(t *testing.T, payload string) string {
	t.Helper()
	origIn, origOut := os.Stdin, os.Stdout
	rIn, wIn, _ := os.Pipe()
	_, _ = wIn.WriteString(payload)
	wIn.Close()
	os.Stdin = rIn
	r, w, _ := os.Pipe()
	os.Stdout = w
	code := cmdChatPermissionHook([]string{"--directives"})
	w.Close()
	os.Stdin, os.Stdout = origIn, origOut
	if code != 0 {
		t.Fatalf("hook exit %d, want 0", code)
	}
	b, _ := io.ReadAll(r)
	return string(b)
}

func directiveContext(t *testing.T, out string) (event, ctx string) {
	t.Helper()
	if strings.TrimSpace(out) == "" {
		return "", ""
	}
	var v struct {
		HSO struct {
			Event string `json:"hookEventName"`
			Ctx   string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return v.HSO.Event, v.HSO.Ctx
}

// Trigger: persona and chat directives rode only --append-system-prompt, so a
// Task subagent started with none of them (owner rule 2026-11-17, "chat
// directives reach all agents").
func TestDirectiveHookSubagentStartInjectsDigest(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	out := runDirectiveHook(t, `{"hook_event_name":"SubagentStart","session_id":"s1","agent_type":"general-purpose"}`)
	ev, ctx := directiveContext(t, out)
	if ev != "SubagentStart" || !strings.Contains(ctx, "Standing chat directives from the owner") {
		t.Fatalf("subagent start got no directive digest: %q", out)
	}
	if !strings.Contains(ctx, "options") {
		t.Errorf("digest lacks the ask-with-options directive: %q", ctx)
	}
}

// A resumed or raw session gets the digest on its first prompt, once.
func TestDirectiveHookUserPromptSubmitOncePerSession(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	p := `{"hook_event_name":"UserPromptSubmit","session_id":"sess-a","prompt":"hi"}`
	if ev, ctx := directiveContext(t, runDirectiveHook(t, p)); ev != "UserPromptSubmit" || ctx == "" {
		t.Fatalf("first prompt got no digest (event %q)", ev)
	}
	if out := runDirectiveHook(t, p); strings.TrimSpace(out) != "" {
		t.Errorf("second prompt of the same session repeated the digest: %q", out)
	}
	other := `{"hook_event_name":"UserPromptSubmit","session_id":"sess-b","prompt":"hi"}`
	if _, ctx := directiveContext(t, runDirectiveHook(t, other)); ctx == "" {
		t.Errorf("a different session must get its own digest")
	}
}

// Fail open: bad input never blocks the turn or emits a deny.
func TestDirectiveHookFailsOpen(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if out := runDirectiveHook(t, `not json`); strings.TrimSpace(out) != "" {
		t.Errorf("malformed payload produced output: %q", out)
	}
	if out := runDirectiveHook(t, `{"hook_event_name":"Stop"}`); strings.TrimSpace(out) != "" {
		t.Errorf("unrelated event produced output: %q", out)
	}
}

func TestReconcileInstallsDirectiveHooksAndUninstallRemovesThem(t *testing.T) {
	out, _, err := reconcileTierHook([]byte(`{"hooks":{"SubagentStart":[{"hooks":[{"type":"command","command":"keep-me"}]}]}}`), tierHookCommand("/bin/commandem"), true)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"SubagentStart", "UserPromptSubmit", "__chat-permission-hook --directives", "keep-me"} {
		if !strings.Contains(s, want) {
			t.Errorf("install missing %q:\n%s", want, s)
		}
	}
	again, _, _ := reconcileTierHook(out, tierHookCommand("/bin/commandem"), true)
	if string(again) != s {
		t.Errorf("install not idempotent")
	}
	gone, _, _ := reconcileTierHook(out, "", false)
	if strings.Contains(string(gone), "--directives") || !strings.Contains(string(gone), "keep-me") {
		t.Errorf("uninstall must drop ours and keep others:\n%s", gone)
	}
}
