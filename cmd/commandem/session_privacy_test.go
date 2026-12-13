package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// A run staged from an incognito session (assist, handoff) must record that
// privacy even when the staging process itself was launched without it (the
// app's helper calls carry no COMMANDEM_PRIVACY_MODE).
func TestAssistAndHandoffInheritSessionPrivacy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLastChatSessionPrivacy("Origin", "sess-1", agents.PrivacyIncognito); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "handoff", "--from", "Origin", "Target", "Do", "it"); code != 0 {
		t.Fatalf("handoff %d: %s", code, out)
	}
	if got := stagedRunFor(t, "Target").Privacy; got != agents.PrivacyIncognito {
		t.Fatalf("handoff run privacy = %q, want incognito", got)
	}
	if code, out := execVerb(t, "assist", "Origin", "help", "me"); code != 0 {
		t.Fatalf("assist %d: %s", code, out)
	}
	store, _ := agents.LoadStore()
	found := false
	for _, r := range store.ListRuns() {
		if r.Project == "Origin" && r.Kind == "help" {
			found = true
			if r.Privacy != agents.PrivacyIncognito {
				t.Fatalf("assist run privacy = %q, want incognito", r.Privacy)
			}
		}
	}
	if !found {
		t.Fatal("no assist run")
	}
}

func TestStricterPrivacy(t *testing.T) {
	cases := [][3]string{
		{"standard", "incognito", "incognito"},
		{"incognito", "standard", "incognito"},
		{"strict", "incognito", "strict"},
		{"standard", "", "standard"},
		{"standard", "unknown", "unknown"},
	}
	for _, c := range cases {
		if got := agents.StricterPrivacy(c[0], c[1]); got != c[2] {
			t.Errorf("Stricter(%q,%q)=%q want %q", c[0], c[1], got, c[2])
		}
	}
}

// Re-check item 9: ask --worktree and legacy approve must fail like the other
// callers when a nested repository was not captured or the no-child capture
// policy refuses its status helper, keep the worktree, and not print "agent made
// no changes".
func nestedRepoClaude(t *testing.T) {
	t.Helper()
	bin := os.Getenv("COMMANDEM_CLAUDE_BIN")
	script := "#!/bin/sh\nmkdir -p pkg && cd pkg && git init -q && git -c user.name=a -c user.email=a@a commit -q --allow-empty -m inner && echo work > w.txt && cd ..\n" +
		"echo ok > ok.txt\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"done\",\"session_id\":\"s1\",\"total_cost_usd\":0.01}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// The no-child policy stops before NotCaptured is known; accept only that named
// refusal or the original inspected-nested-repository failure, never any error.
func requireNestedRepoCaptureFailure(t *testing.T, code int, out string) {
	t.Helper()
	refused := strings.Contains(out, `git diff-files while inspecting submodules requires the helper "status"`) &&
		strings.Contains(out, "capture does not allow child processes or alternate executables") &&
		strings.Contains(out, "Capture refused and worktree kept")
	if code != 1 || (!refused && !strings.Contains(out, "not captured")) {
		t.Fatalf("code=%d out=%s", code, out)
	}
	_, kept, ok := strings.Cut(out, "its work was kept in ")
	treeDir, _, retained := strings.Cut(kept, " for inspection and nothing was merged:")
	if !ok || !retained || treeDir == "" {
		t.Fatalf("capture failure must identify the kept worktree and confirm nothing was merged: %s", out)
	}
	for path, want := range map[string]string{"pkg/w.txt": "work\n", "ok.txt": "ok\n"} {
		got, err := os.ReadFile(filepath.Join(treeDir, path))
		if err != nil || string(got) != want {
			t.Fatalf("failed capture must preserve %s: got %q, %v", path, got, err)
		}
	}
}

func TestAskWorktreeFailsAndKeepsTheWorktreeWhenANestedRepoIsNotCaptured(t *testing.T) {
	skipUnlessDarwin(t, "seatbelt-confined capture (nested-repo refusal)")
	approveFixture(t)
	nestedRepoClaude(t)
	code, out := execVerb(t, "ask", "--mode", "acceptEdits", "--worktree", "--force", "role-fixture", "do it")
	requireNestedRepoCaptureFailure(t, code, out)
	if strings.Contains(out, "made no changes") || strings.Contains(out, "discarded worktree") {
		t.Fatalf("a failed run must not say it made no changes: %s", out)
	}
	store, _ := agents.LoadStore()
	if st := store.Get("role-fixture"); st == nil || st.Phase != agents.Failed {
		t.Fatalf("the task must be recorded Failed, got %+v", st)
	}
}

func TestLegacyApproveFailsWhenANestedRepoIsNotCaptured(t *testing.T) {
	skipUnlessDarwin(t, "seatbelt-confined capture (nested-repo refusal)")
	approveFixture(t)
	nestedRepoClaude(t)
	store, _ := agents.LoadStore()
	if err := store.Set(&agents.State{Agent: "claude", Project: "role-fixture", Task: "t", Plan: "p", Phase: agents.Planned, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "approve", "--force", "role-fixture")
	requireNestedRepoCaptureFailure(t, code, out)
	if strings.Contains(out, "made no changes") || strings.Contains(out, "discarded worktree") {
		t.Fatalf("a failed run must not say it made no changes: %s", out)
	}
	if st := func() *agents.State { s2, _ := agents.LoadStore(); return s2.Get("role-fixture") }(); st == nil || st.Phase != agents.Failed {
		t.Fatalf("the task must be recorded Failed, got %+v", st)
	}
}

// Re-check item 10: a standard tab written AFTER an incognito one must not
// launder it. Without a known session the strictest recorded privacy wins;
// with a known session that session's own privacy is used.
func TestSessionPrivacyIsTheStrictestNotTheNewest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	registerHandoffProject(t, "Origin")
	registerHandoffProject(t, "Target")
	st, _ := agents.LoadStore()
	_ = st.SetLastChatSessionPrivacy("Origin", "s-incog", agents.PrivacyIncognito)
	time.Sleep(10 * time.Millisecond)
	_ = st.SetLastChatSessionPrivacy("Origin#agent:codex", "s-std", agents.PrivacyStandard)

	if got := st.InheritedPrivacy("Origin", ""); got != agents.PrivacyIncognito {
		t.Fatalf("no known session: strictest wins, got %q", got)
	}
	if got := st.InheritedPrivacy("Origin", "s-std"); got != agents.PrivacyStandard {
		t.Fatalf("a known standard session keeps its own privacy, got %q", got)
	}
	if got := st.InheritedPrivacy("Origin", "s-incog"); got != agents.PrivacyIncognito {
		t.Fatalf("a known incognito session, got %q", got)
	}
	if got := st.InheritedPrivacy("Origin", "never-recorded"); got != agents.PrivacyIncognito {
		t.Fatalf("an unrecorded session falls back to the strictest, got %q", got)
	}
	if code, out := execVerb(t, "handoff", "--from", "Origin", "Target", "Do", "it"); code != 0 {
		t.Fatalf("handoff %d: %s", code, out)
	}
	if got := stagedRunFor(t, "Target").Privacy; got != agents.PrivacyIncognito {
		t.Fatalf("handoff run privacy = %q, want incognito (the newer standard tab must not launder it)", got)
	}
}

func TestRenameCarriesRecordedSessionPrivacy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	st, _ := agents.LoadStore()
	_ = st.SetLastChatSessionPrivacy("OldName", "s1", agents.PrivacyIncognito)
	if err := st.CopyChatPrivacy("OldName", "NewName"); err != nil {
		t.Fatal(err)
	}
	st2, _ := agents.LoadStore()
	if got := st2.InheritedPrivacy("NewName", "s1"); got != agents.PrivacyIncognito {
		t.Fatalf("a renamed project forgot its incognito session: %q", got)
	}
}

// Re-check 2 item 5: the per-session list is capped FIFO; an evicted incognito
// session must not fall back to standard.
func TestEvictedIncognitoSessionNeverReadsAsStandard(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	st, _ := agents.LoadStore()
	_ = st.SetLastChatSessionPrivacy("P", "s-incog", agents.PrivacyIncognito)
	for i := 0; i < 150; i++ {
		_ = st.SetLastChatSessionPrivacy("P", "std-"+strconv.Itoa(i), agents.PrivacyStandard)
	}
	st2, _ := agents.LoadStore()
	if got := st2.InheritedPrivacy("P", "s-incog"); got == agents.PrivacyStandard {
		t.Fatalf("an evicted incognito session read as standard: %q", got)
	}
	if got := st2.InheritedPrivacy("P", ""); got != agents.PrivacyIncognito {
		t.Fatalf("the project floor must stay incognito, got %q", got)
	}
}
