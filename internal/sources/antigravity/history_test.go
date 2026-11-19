package antigravity

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureID = "11111111-2222-3333-4444-555555555555"

func writeStore(t *testing.T, lines ...string) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", fixtureID, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "transcript.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

const (
	userLine  = `{"step_index":0,"type":"USER_INPUT","status":"DONE","created_at":"2026-11-17T12:29:20Z","content":"<USER_REQUEST>\nhello there\n</USER_REQUEST>\n<ADDITIONAL_METADATA>x</ADDITIONAL_METADATA>"}`
	toolLine  = `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-17T12:29:21Z","tool_calls":[{"name":"read_file","args":{}}]}`
	genLine   = `{"step_index":2,"type":"GENERIC","status":"DONE","created_at":"2026-11-17T12:29:22Z","content":"tool output"}`
	answer    = `{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-17T12:29:30Z","content":"all done"}`
	sysLine   = `{"step_index":4,"type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-11-17T12:29:31Z","content":"reminder"}`
	errLine   = `{"step_index":6,"type":"ERROR_MESSAGE","status":"DONE","created_at":"2026-11-17T12:31:00Z","content":"boom","error":"x"}`
	user2Line = `{"step_index":5,"type":"USER_INPUT","status":"DONE","created_at":"2026-11-17T12:30:00Z","content":"plain text"}`
)

func TestReadsVisibleTurnsWithRecordedTimes(t *testing.T) {
	home := writeStore(t, userLine, toolLine, genLine, answer, sysLine)
	h, err := ReadHistoryAt(home, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Messages) != 2 {
		t.Fatalf("want 2 visible turns (tool steps, generic and system hidden), got %+v", h.Messages)
	}
	if m := h.Messages[0]; m.Role != "user" || m.Text != "hello there" || m.Timestamp != "2026-11-17T12:29:20Z" {
		t.Fatalf("user turn: %+v", m)
	}
	if m := h.Messages[1]; m.Role != "assistant" || m.Text != "all done" || m.Timestamp != "2026-11-17T12:29:30Z" {
		t.Fatalf("assistant turn: %+v", m)
	}
}

func TestFinishedOnlyWhenLastStepIsACompletedAnswer(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"answer last", []string{userLine, toolLine, genLine, answer}, true},
		{"system note after answer", []string{userLine, answer, sysLine}, true},
		{"tool call pending", []string{userLine, toolLine}, false},
		{"tool result pending", []string{userLine, toolLine, genLine}, false},
		{"user message unanswered", []string{userLine, answer, user2Line}, false},
	}
	for _, c := range cases {
		h, err := ReadHistoryAt(writeStore(t, c.lines...), fixtureID)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if h.Finished != c.want {
			t.Errorf("%s: Finished=%v want %v", c.name, h.Finished, c.want)
		}
	}
}

func TestMissingStoreAndBadIDsRefuse(t *testing.T) {
	home := t.TempDir()
	if _, err := ReadHistoryAt(home, fixtureID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing store: %v", err)
	}
	for _, id := range []string{"", "..", "../../etc/passwd", "a/b", "short"} {
		if _, err := ReadHistoryAt(home, id); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("id %q must be refused, got %v", id, err)
		}
	}
}

func TestMalformedLinesAreSkippedAndStoreIsNotModified(t *testing.T) {
	home := writeStore(t, "not json", userLine, `{"broken":`, answer)
	path := TranscriptPath(home, fixtureID)
	before, _ := os.ReadFile(path)
	h, err := ReadHistoryAt(home, fixtureID)
	if err != nil || len(h.Messages) != 2 || !h.Finished {
		t.Fatalf("got %+v err=%v", h, err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("reader modified the store")
	}
}

func TestEmptyStoreIsNotFinished(t *testing.T) {
	h, err := ReadHistoryAt(writeStore(t, ""), fixtureID)
	if err != nil || h.Finished || len(h.Messages) != 0 {
		t.Fatalf("got %+v err=%v", h, err)
	}
}

func TestTrailingErrorIsReportedNotTreatedAsFinishedOrCutOff(t *testing.T) {
	h, err := ReadHistoryAt(writeStore(t, userLine, answer, user2Line, errLine), fixtureID)
	if err != nil || h.Finished || !h.Errored {
		t.Fatalf("got %+v err=%v", h, err)
	}
	h, _ = ReadHistoryAt(writeStore(t, userLine, answer), fixtureID)
	if h.Errored {
		t.Fatal("a finished answer is not an error")
	}
}
