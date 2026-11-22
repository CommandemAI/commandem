package grok

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fixtureID  = "019e0000-aaaa-bbbb-cccc-000000000001"
	fixtureCWD = "/work/demo project"
	encodedCWD = "%2Fwork%2Fdemo%20project"
	createdAt  = "2026-11-17T12:00:00Z"
)

const (
	sysLine    = `{"type":"system","content":"you are an agent"}`
	infoLine   = `{"type":"user","content":[{"type":"text","text":"<user_info>os: test</user_info>"}]}`
	userLine   = `{"type":"user","prompt_index":0,"content":[{"type":"text","text":"<user_query>\nhello there\n</user_query>"}]}`
	remindLine = `{"type":"user","synthetic_reason":"todo","content":[{"type":"text","text":"<system-reminder>x</system-reminder>"}]}`
	reasonLine = `{"type":"reasoning","encrypted_content":"abc","summary":[],"status":"done"}`
	toolOnly   = `{"type":"assistant","content":"","tool_calls":[{"id":"t1"}]}`
	toolResult = `{"type":"tool_result","tool_call_id":"t1","content":"output"}`
	answerLine = `{"type":"assistant","content":"all done","model_id":"m"}`
	user2Line  = `{"type":"user","prompt_index":1,"content":[{"type":"text","text":"<user_query>second</user_query>"}]}`
	answer2    = `{"type":"assistant","content":"second answer"}`
)

type store struct {
	home    string
	summary string
	chat    []string
	rewind  []string
	dirName string
}

func newStore(chat ...string) *store {
	return &store{summary: `{"info":{"id":"` + fixtureID + `","cwd":"` + fixtureCWD + `"},"created_at":"` + createdAt + `","chat_format_version":1}`,
		chat: chat, dirName: encodedCWD}
}

func (s *store) write(t *testing.T) string {
	t.Helper()
	if s.home == "" {
		s.home = t.TempDir()
	}
	dir := filepath.Join(s.home, "sessions", s.dirName, fixtureID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if s.summary != "" {
		put("summary.json", s.summary)
	}
	put("chat_history.jsonl", strings.Join(s.chat, "\n")+"\n")
	if s.rewind != nil {
		put("rewind_points.jsonl", strings.Join(s.rewind, "\n")+"\n")
	}
	return s.home
}

func TestReadsVisibleTurnsAndSkipsInjectedRecords(t *testing.T) {
	s := newStore(sysLine, infoLine, userLine, remindLine, reasonLine, toolOnly, toolResult, answerLine)
	s.rewind = []string{`{"prompt_index":0,"created_at":"2026-11-17T12:05:00Z"}`}
	h, err := ReadHistoryAt(s.write(t), fixtureCWD, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Messages) != 2 {
		t.Fatalf("want 2 visible turns, got %+v", h.Messages)
	}
	if m := h.Messages[0]; m.Role != "user" || m.Text != "hello there" || m.Timestamp != "2026-11-17T12:05:00Z" {
		t.Fatalf("user turn: %+v", m)
	}
	if m := h.Messages[1]; m.Role != "assistant" || m.Text != "all done" || m.Timestamp != "2026-11-17T12:05:00Z" {
		t.Fatalf("assistant turn: %+v", m)
	}
	if h.Truncated {
		t.Fatal("unexpected truncation")
	}
}

func TestTimeRules(t *testing.T) {
	// First message has no rewind point: falls back to summary created_at.
	s := newStore(userLine, answerLine, user2Line, answer2)
	s.rewind = []string{`{"prompt_index":1,"created_at":"2026-11-17T13:00:00Z"}`}
	h, err := ReadHistoryAt(s.write(t), fixtureCWD, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{createdAt, createdAt, "2026-11-17T13:00:00Z", "2026-11-17T13:00:00Z"}
	if len(h.Messages) != 4 {
		t.Fatalf("messages: %+v", h.Messages)
	}
	for i, m := range h.Messages {
		if m.Timestamp != want[i] {
			t.Fatalf("message %d time %q want %q", i, m.Timestamp, want[i])
		}
	}
}

func TestWrongCwdScanFindsSession(t *testing.T) {
	s := newStore(userLine, answerLine)
	s.dirName = "%2Felsewhere"
	h, err := ReadHistoryAt(s.write(t), "/not/the/cwd", fixtureID)
	if err != nil || len(h.Messages) != 2 {
		t.Fatalf("scan: %+v %v", h, err)
	}
}

func TestUnsupportedVersions(t *testing.T) {
	s := newStore(userLine)
	s.summary = `{"created_at":"` + createdAt + `","chat_format_version":2}`
	if _, err := ReadHistoryAt(s.write(t), fixtureCWD, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("version 2: %v", err)
	}
	s = newStore(userLine)
	s.summary = ""
	if _, err := ReadHistoryAt(s.write(t), fixtureCWD, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing summary: %v", err)
	}
	s = newStore(userLine)
	s.summary = `{"created_at":"` + createdAt + `"}`
	if _, err := ReadHistoryAt(s.write(t), fixtureCWD, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("no version: %v", err)
	}
}

func TestUnknownAndUnsafeIDs(t *testing.T) {
	home := newStore(userLine).write(t)
	for _, id := range []string{"../x", "", "a/b", "..", fixtureID + "/..", "x y", "019e0000-ffff-0000-0000-000000000009"} {
		if _, err := ReadHistoryAt(home, fixtureCWD, id); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("id %q: %v", id, err)
		}
	}
}

func TestTruncatesToBoundedTail(t *testing.T) {
	pad := `{"type":"assistant","content":"` + strings.Repeat("p", 1<<20) + `"}`
	lines := []string{userLine}
	for i := 0; i < 17; i++ {
		lines = append(lines, pad)
	}
	lines = append(lines, answer2)
	h, err := ReadHistoryAt(newStore(lines...).write(t), fixtureCWD, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Truncated {
		t.Fatal("expected Truncated")
	}
	if len(h.Messages) == 0 || h.Messages[len(h.Messages)-1].Text != "second answer" {
		t.Fatalf("tail lost: %d messages", len(h.Messages))
	}
	for _, m := range h.Messages {
		if m.Text == "hello there" {
			t.Fatal("head should have been cut")
		}
	}
}

func TestIgnoresMalformedAndHalfWrittenLines(t *testing.T) {
	s := newStore(userLine, `{not json`, answerLine, `{"type":"assistant","content":"par`)
	s.chat[len(s.chat)-1] += "" // keep half line last
	home := s.write(t)
	// Rewrite without the trailing newline so the last line is half-written.
	p := filepath.Join(home, "sessions", encodedCWD, fixtureID, "chat_history.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(s.chat, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHistoryAt(home, fixtureCWD, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Messages) != 2 || h.Messages[1].Text != "all done" {
		t.Fatalf("messages: %+v", h.Messages)
	}
}

func TestOversizedLineIsSkipped(t *testing.T) {
	huge := `{"type":"assistant","content":"` + strings.Repeat("h", 5<<20) + `"}`
	h, err := ReadHistoryAt(newStore(userLine, huge, answerLine).write(t), fixtureCWD, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Messages) != 2 || h.Messages[1].Text != "all done" {
		t.Fatalf("messages: %d", len(h.Messages))
	}
}

func TestRootFallsBackToGrokHomeThenHome(t *testing.T) {
	s := newStore(userLine, answerLine)
	s.home = t.TempDir()
	s.write(t)
	t.Setenv("GROK_HOME", s.home)
	if h, err := ReadHistoryAt("", fixtureCWD, fixtureID); err != nil || len(h.Messages) != 2 {
		t.Fatalf("GROK_HOME: %+v %v", h, err)
	}
	t.Setenv("GROK_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := ReadHistoryAt("", fixtureCWD, fixtureID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty ~/.grok: %v", err)
	}
	s2 := newStore(userLine, answerLine)
	s2.home = filepath.Join(home, ".grok")
	s2.write(t)
	if h, err := ReadHistoryAt("", fixtureCWD, fixtureID); err != nil || len(h.Messages) != 2 {
		t.Fatalf("~/.grok: %+v %v", h, err)
	}
}
