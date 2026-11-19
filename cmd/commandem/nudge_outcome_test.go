package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// seedOwnedSession makes commandem the OWNER of a claude session for the
// fixture project: a transcript on disk under the fake HOME whose basename is
// the session id, plus the agent store's LastChatSession pointing at it. That
// pair is the whole ownership rule (claude.OwnedSessionIDAt), so a nudge can
// resume it instead of refusing the session as external.
func seedOwnedSession(t *testing.T, home, workingDir, project, id, tail string) {
	t.Helper()
	dir := filepath.Join(home, ".claude", "projects", claude.EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	goalAt := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)
	replyAt := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	lines := []string{
		`{"type":"user","cwd":"` + workingDir + `","timestamp":"` + goalAt + `","uuid":"u1","message":{"role":"user","content":"finish the policy migration"}}`,
		`{"type":"assistant","timestamp":"` + replyAt + `","uuid":"a1","message":{"role":"assistant","model":"claude-sonnet-5","content":[{"type":"text","text":"` + tail + `"}]}}`,
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetLastChatSession(project, id); err != nil {
		t.Fatal(err)
	}
}

// The fixture must be discoverable through the same path and ownership
// contract as a real transcript, including adjacent punctuation in the cwd.
func TestSeedOwnedSessionUsesProductionPathEncoding(t *testing.T) {
	for _, tc := range []struct {
		name          string
		parent        string
		encodedSuffix string
	}{
		{"plain", "project", "-project-child"},
		{"punctuated", "project_", "-project--child"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workingDir := filepath.Join(roleFixture(t, ""), tc.parent, "child")
			if err := os.MkdirAll(workingDir, 0700); err != nil {
				t.Fatal(err)
			}
			home := t.TempDir()
			t.Setenv("HOME", home)
			if !strings.HasSuffix(claude.EncodePath(workingDir), tc.encodedSuffix) {
				t.Fatal("INSTRUMENT_INVALID: production encoding does not match the literal shape")
			}
			const id = "sess-owned"
			seedOwnedSession(t, home, workingDir, "role-fixture", id, "Fixture pending work.")
			files, err := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", id+".jsonl"))
			if err != nil || len(files) != 1 {
				t.Fatal("INSTRUMENT_INVALID: seed helper did not write exactly one transcript")
			}
			st, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			lastChat, ok := st.LastChatSession("role-fixture")
			if !ok || lastChat != id {
				t.Fatal("INSTRUMENT_INVALID: seed helper did not persist its ownership pointer")
			}
			t.Logf("FIXTURE_SETUP_ADMITTED shape=%s transcript_count=1 stored_pointer=true", tc.name)
			path, found := claude.SessionPathAt("", workingDir, id)
			wantPath := filepath.Join(home, ".claude", "projects", claude.EncodePath(workingDir), id+".jsonl")
			if !found || path != wantPath {
				t.Errorf("FIXTURE_SESSION_PATH_CONFORMANCE: shape=%s found=%t", tc.name, found)
			}
			if got := claude.OwnedSessionIDAt("", workingDir, lastChat); got != id {
				t.Errorf("FIXTURE_OWNED_SESSION_CONFORMANCE: shape=%s owned=%t", tc.name, got == id)
			}
		})
	}
}

// TestNudgeOutcomeLine pins the instrument, not the nudge: a `commandem nudge`
// that actually sends a turn must leave ONE outcome line behind describing what
// it decided and what the turn produced. Trigger (2026-09-23 audit): the CLI
// nudge and the GUI loop both spent quota and recorded nothing, so "did the
// nudge un-stick it" was unanswerable. Claude is a fixture binary pinned via
// COMMANDEM_CLAUDE_BIN, so this spends no quota.
func TestNudgeOutcomeLine(t *testing.T) {
	dir := roleFixture(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	seedOwnedSession(t, home, dir, "role-fixture", "sess-owned", "I moved the first three call sites onto the new matcher.")

	binDir := t.TempDir()
	bin := filepath.Join(binDir, "claude-fixture")
	script := "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"picked the work back up\",\"session_id\":\"sess-owned\",\"total_cost_usd\":0.01}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	if code, out, diag := roleVerb(t, "nudge", "role-fixture", "--yes", "--max-turns", "1"); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, diag)
	}

	got := readAutoContinueOutcomes(0)
	if len(got) != 1 {
		t.Fatalf("want exactly one outcome line, got %d: %+v", len(got), got)
	}
	o := got[0]
	if o.Source != "cli" {
		t.Errorf("source = %q, want cli", o.Source)
	}
	if o.Project != "role-fixture" {
		t.Errorf("project = %q", o.Project)
	}
	if o.Decision != "continue" {
		t.Errorf("decision = %q, want continue", o.Decision)
	}
	// Composer must name where the WORDS came from; with no explicit message
	// the continuation is composed, never "custom".
	if o.Composer != "composed" {
		t.Errorf("composer = %q, want composed", o.Composer)
	}
	// The state is what makes the line evidence rather than a bare timestamp:
	// an unclassified nudge cannot be judged later.
	if o.State == "" {
		t.Error("state is empty")
	}
	if o.TS == "" {
		t.Error("ts is empty")
	}
}

// A watched nudge advertises a six-hour quota wait by default. Before Mission
// 547's final slice that default was cosmetic: it applied only when the user
// explicitly repeated --wait-quota. This fixture refuses once with a near
// reset, succeeds on retry, and proves the shared outcome ledger records the
// pause and wake without touching a provider.
func TestNudgeWatchDefaultWaitResumesOnceAndRecordsCause(t *testing.T) {
	dir := roleFixture(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	seedOwnedSession(t, home, dir, "role-fixture", "sess-owned", "I was interrupted while applying the migration.")

	bin := filepath.Join(t.TempDir(), "claude-fixture")
	state := filepath.Join(home, "nudge-quota-once")
	argsLog := filepath.Join(home, "nudge-args")
	reset := time.Now().Add(2 * time.Second).UTC().Format(time.RFC3339Nano)
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> '" + argsLog + "'\n" +
		"case \" $* \" in *\" --resume sess-owned \"*) ;; *) printf '%s\\n' 'claude fixture 1.0'; exit 0;; esac\n" +
		"if [ ! -f '" + state + "' ]; then\n" +
		"  : > '" + state + "'\n" +
		"  printf '%s\\n' '{\"type\":\"result\",\"is_error\":true,\"result\":\"usage limit; resets at " + reset + "\"}'\n" +
		"else\n" +
		"  printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"continued after reset\",\"session_id\":\"sess-owned\"}'\n" +
		"fi\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	if code, out, diag := roleVerb(t, "nudge", "role-fixture", "--yes", "--watch", "--max-turns", "1"); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, diag)
	}
	got := readAutoContinueOutcomes(0)
	if len(got) != 3 {
		argv, _ := os.ReadFile(argsLog)
		t.Fatalf("want pause, wake, continuation; got %d: %+v\nargv:\n%s", len(got), got, argv)
	}
	if got[0].HaltReason != "quota" || got[0].Decision != "halt_waiting" {
		t.Fatalf("pause outcome = %+v", got[0])
	}
	if got[1].ResumedAfter != "quota" || got[1].Decision != "resume" {
		t.Fatalf("wake outcome = %+v", got[1])
	}
	if got[2].Decision != "continue" || got[2].HaltReason != "" {
		t.Fatalf("continuation outcome = %+v", got[2])
	}
}
