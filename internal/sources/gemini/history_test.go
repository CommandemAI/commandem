package gemini

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryCurrentRecordsAndLegacyJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GEMINI_CLI_HOME", home)
	cwd := t.TempDir()
	dir := filepath.Join(home, ".gemini", "tmp", "project")
	if err := os.MkdirAll(filepath.Join(dir, "chats"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".project_root"), []byte(cwd), 0600); err != nil {
		t.Fatal(err)
	}
	current := `{"sessionId":"owned"}
{"id":"u1","type":"user","content":"first prompt"}
{"id":"a1","type":"gemini","content":[{"text":"old reply"}]}
{"id":"a1","type":"gemini","content":[{"text":"updated reply"}]}
{"id":"u2","type":"user","content":"removed"}
{"$rewindTo":"u2"}
`
	legacy := `{"sessionId":"legacy","messages":[{"id":"u","type":"user","content":"older JSON"}]}`
	for name, data := range map[string]string{"session-current.jsonl": current, "session-old.json": legacy, "session-subagent.json": `{"sessionId":"internal","kind":"subagent","messages":[{"id":"u","type":"user","content":"hidden"}]}`} {
		if err := os.WriteFile(filepath.Join(dir, "chats", name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := ListSessions(cwd)
	if err != nil || len(rows) != 2 {
		t.Fatalf("list %v %v", rows, err)
	}
	h, err := ReadHistory(cwd, "owned")
	if err != nil || len(h.Messages) != 2 || h.Messages[1].Text != "updated reply" {
		t.Fatalf("history %+v %v", h, err)
	}
	if _, err := ReadHistory(t.TempDir(), "owned"); err == nil {
		t.Fatal("cross-project history exposed")
	}
	if _, err := ReadHistory(cwd, "missing"); err == nil {
		t.Fatal("missing ID fell back")
	}
	if err := os.WriteFile(filepath.Join(dir, "chats", "session-current.jsonl"), []byte(current+`{"$set":{"messages":[{"id":"new","type":"user","content":"`+strings.Repeat("x", 9000)+`"}]}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err = ReadHistory(cwd, "owned")
	if err != nil || len(h.Messages) != 1 || !h.Truncated || len(h.Messages[0].Text) > 8100 {
		t.Fatalf("bounded snapshot %+v %v", len(h.Messages), err)
	}
}

// TestSessionContextInjectionIsNotResumableContent is a RED-first regression
// test for the "Gemini resume missing transcript" bug (Mission m-ac920c5c,
// task t-e7e59015, open since 2026-09-13). Mechanism, convicted against the
// installed gemini-cli 0.59.0 bundle (chunk-YSBB75DZ.js, isIgnoredUserContent
// + isResumableMessageRecord + hasResumableConversationContent): a session
// whose only "user" turn is the `<session_context>...` setup injection Gemini
// writes at the start of every session has NO resumable content by Gemini's
// OWN definition -- SessionSelector.listSessions() (shared verbatim by the
// headless `--resume` flag and the ACP `session/load` method,
// gemini-LLTPU73C.js:15986-15994) excludes it from the candidate pool
// entirely. Before this fix, `displayMessage` had no equivalent filter, so
// ListSessionsAt/ReadHistoryAt counted the session_context message as real
// content: a content-less session could be listed as "most recent" (and
// picked by `commandem sessions --view` / the History UI's resume default)
// even though Gemini's own CLI can never resume it, and a REAL session's
// history replay showed the giant internal setup blob as if it were the
// user's own first message, burying their actual exchange. Reproduced from a
// real on-disk shape: ~/.gemini/tmp/<project>/chats/session-*.jsonl written
// by gemini-cli 0.59.0 opens every session with exactly this header +
// `$set` pair before any real turn.
func TestSessionContextInjectionIsNotResumableContent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GEMINI_CLI_HOME", home)
	cwd := t.TempDir()
	dir := filepath.Join(home, ".gemini", "tmp", "project")
	if err := os.MkdirAll(filepath.Join(dir, "chats"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".project_root"), []byte(cwd), 0600); err != nil {
		t.Fatal(err)
	}

	// contextOnly mirrors a real gemini-cli session file abandoned right
	// after setup: header line, then one $set snapshot holding ONLY the
	// <session_context> injection. Gemini's own hasResumableContent is
	// false for this file; it never appears in --list-sessions.
	contextOnly := `{"sessionId":"empty-session","projectHash":"x","startTime":"2026-09-15T00:00:00.000Z","lastUpdated":"2026-09-15T00:00:00.000Z","kind":"main"}
{"$set":{"messages":[{"id":"ctx","timestamp":"2026-09-15T00:00:00.000Z","type":"user","content":[{"text":"<session_context>\nThis is the Gemini CLI. We are setting up the context for our chat.\n...\n</session_context>"}]}]}}
`
	// realExchange mirrors the SAME opener followed by a genuine turn, the
	// shape every normal gemini session has: context $set, then bare
	// append records for the real user prompt and the model's reply.
	realExchange := `{"sessionId":"real-session","projectHash":"x","startTime":"2026-09-15T01:00:00.000Z","lastUpdated":"2026-09-15T01:00:05.000Z","kind":"main"}
{"$set":{"messages":[{"id":"ctx2","timestamp":"2026-09-15T01:00:00.000Z","type":"user","content":[{"text":"<session_context>\nThis is the Gemini CLI. We are setting up the context for our chat.\n...\n</session_context>"}]}]}}
{"id":"u1","timestamp":"2026-09-15T01:00:03.000Z","type":"user","content":[{"text":"what does this repo do"}]}
{"$set":{"lastUpdated":"2026-09-15T01:00:03.000Z"}}
{"id":"a1","timestamp":"2026-09-15T01:00:05.000Z","type":"gemini","content":"It's a command center."}
{"$set":{"lastUpdated":"2026-09-15T01:00:05.000Z"}}
`
	for name, data := range map[string]string{
		"session-empty.jsonl": contextOnly,
		"session-real.jsonl":  realExchange,
	} {
		if err := os.WriteFile(filepath.Join(dir, "chats", name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := ListSessions(cwd)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	// Gemini's own session list would show exactly ONE session here (the
	// real exchange); the context-only session has no resumable content.
	if len(rows) != 1 {
		t.Fatalf("ListSessions returned %d sessions, want 1 (the context-only session must be excluded, matching gemini-cli's own hasResumableContent): %+v", len(rows), rows)
	}
	if rows[0].ID != "real-session" {
		t.Fatalf("ListSessions kept the wrong session: %+v", rows[0])
	}

	if _, err := ReadHistory(cwd, "empty-session"); err == nil {
		t.Fatal("ReadHistory resolved a session gemini-cli itself could never resume (no resumable content)")
	}

	h, err := ReadHistory(cwd, "real-session")
	if err != nil {
		t.Fatalf("ReadHistory(real-session): %v", err)
	}
	if len(h.Messages) != 2 {
		t.Fatalf("got %d messages, want 2 (the session_context injection must not appear as a message): %+v", len(h.Messages), h.Messages)
	}
	if strings.Contains(h.Messages[0].Text, "session_context") {
		t.Fatalf("history replay leaked the session_context injection as a user message: %+v", h.Messages[0])
	}
	if h.Messages[0].Text != "what does this repo do" || h.Messages[1].Text != "It's a command center." {
		t.Fatalf("unexpected message content: %+v", h.Messages)
	}
}

func TestHistoryAtKeepsAccountRootsSeparate(t *testing.T) {
	cwd := t.TempDir()
	write := func(home, project, id, text string) {
		t.Helper()
		dir := filepath.Join(home, ".gemini", "tmp", project)
		if err := os.MkdirAll(filepath.Join(dir, "chats"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".project_root"), []byte(cwd), 0600); err != nil {
			t.Fatal(err)
		}
		body := `{"sessionId":"` + id + `","messages":[{"id":"u","type":"user","content":"` + text + `"}]}`
		if err := os.WriteFile(filepath.Join(dir, "chats", "session-"+id+".json"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	first, second := t.TempDir(), t.TempDir()
	write(first, "one", "first", "first account")
	write(second, "two", "second", "second account")
	rows, err := ListSessionsAt(first, cwd)
	if err != nil || len(rows) != 1 || rows[0].ID != "first" {
		t.Fatalf("first: %+v %v", rows, err)
	}
	rows, err = ListSessionsAt(second, cwd)
	if err != nil || len(rows) != 1 || rows[0].ID != "second" {
		t.Fatalf("second: %+v %v", rows, err)
	}
	if _, err := ReadHistoryAt(first, cwd, "second"); err == nil {
		t.Fatal("second account history leaked")
	}
}
