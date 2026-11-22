package copilot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureID = "0b1c2d3e-aaaa-bbbb-cccc-000000000001"

const (
	startLine   = `{"id":"e1","parentId":null,"timestamp":"2026-11-17T12:00:00.000Z","type":"session.start","data":{"version":1,"copilotVersion":"1.0.114"}}`
	modelLine   = `{"id":"e2","timestamp":"2026-11-17T12:00:01.000Z","type":"session.model_change","data":{"newModel":"m"}}`
	userLine    = `{"id":"e3","timestamp":"2026-11-17T12:00:02.000Z","type":"user.message","data":{"content":"typed text","transformedContent":"typed text plus injected context","messageId":"m1"}}`
	turnStart   = `{"id":"e4","timestamp":"2026-11-17T12:00:03.000Z","type":"assistant.turn_start","data":{}}`
	emptyAsst   = `{"id":"e5","timestamp":"2026-11-17T12:00:04.000Z","type":"assistant.message","data":{"content":"","toolRequests":[{"id":"t"}],"messageId":"m2"}}`
	toolStart   = `{"id":"e6","timestamp":"2026-11-17T12:00:05.000Z","type":"tool.execution_start","data":{"toolCallId":"t"}}`
	permLine    = `{"id":"e7","timestamp":"2026-11-17T12:00:06.000Z","type":"permission.requested","data":{}}`
	toolDone    = `{"id":"e8","timestamp":"2026-11-17T12:00:07.000Z","type":"tool.execution_complete","data":{"result":"tool output"}}`
	commentary  = `{"id":"e9","timestamp":"2026-11-17T12:00:08.000Z","type":"assistant.message","data":{"content":"working on it","phase":"commentary","messageId":"m3"}}`
	finalAnswer = `{"id":"e10","timestamp":"2026-11-17T12:00:09.000Z","type":"assistant.message","data":{"content":"all done","phase":"final_answer","messageId":"m4"}}`
	futureLine  = `{"id":"e11","timestamp":"2026-11-17T12:00:10.000Z","type":"brand.new_event","data":{"content":"must not show"}}`
)

func writeLog(t *testing.T, root, id string, lines ...string) {
	t.Helper()
	dir := filepath.Join(root, "session-state", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := strings.Join(lines, "\n")
	if len(lines) > 0 {
		body += "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadsVisibleTurnsAndIgnoresOtherEvents(t *testing.T) {
	root := t.TempDir()
	writeLog(t, root, fixtureID, startLine, modelLine, userLine, turnStart, emptyAsst, toolStart, permLine, toolDone, commentary, finalAnswer, futureLine)
	h, err := ReadHistoryAt(root, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	want := []HistoryMessage{
		{"user", "typed text", "2026-11-17T12:00:02.000Z"},
		{"assistant", "working on it", "2026-11-17T12:00:08.000Z"},
		{"assistant", "all done", "2026-11-17T12:00:09.000Z"},
	}
	if len(h.Messages) != len(want) || h.Truncated {
		t.Fatalf("got %+v truncated=%t", h.Messages, h.Truncated)
	}
	for i, w := range want {
		if h.Messages[i] != w {
			t.Fatalf("message %d: %+v want %+v", i, h.Messages[i], w)
		}
	}
	for _, m := range h.Messages {
		if strings.Contains(m.Text, "injected") || strings.Contains(m.Text, "tool output") {
			t.Fatalf("leaked text: %+v", m)
		}
	}
}

func TestUnsupportedVersionAndMissingStart(t *testing.T) {
	root := t.TempDir()
	writeLog(t, root, fixtureID, strings.Replace(startLine, `"version":1`, `"version":2`, 1), userLine)
	if _, err := ReadHistoryAt(root, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("version 2: %v", err)
	}
	writeLog(t, root, fixtureID, userLine, finalAnswer)
	if _, err := ReadHistoryAt(root, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("no session.start: %v", err)
	}
	writeLog(t, root, fixtureID, strings.Replace(startLine, `"version":1`, `"version":"1"`, 1), userLine)
	if _, err := ReadHistoryAt(root, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("string version: %v", err)
	}
}

func TestNotFoundCases(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"../x", "..", "a/b", "", ".hidden", fixtureID + "/../x", "x y"} {
		if _, err := ReadHistoryAt(root, id); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("id %q: %v", id, err)
		}
	}
	if _, err := ReadHistoryAt(root, fixtureID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing session: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "session-state", fixtureID), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadHistoryAt(root, fixtureID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing events.jsonl: %v", err)
	}
}

func TestMalformedAndHalfWrittenLinesAreIgnored(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "session-state", fixtureID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := strings.Join([]string{startLine, "not json at all", `{"type":`, userLine, `[1,2]`, finalAnswer}, "\n") +
		"\n" + `{"id":"e12","timestamp":"2026-11-17T12:00:11.000Z","type":"assistant.message","data":{"content":"half wri`
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHistoryAt(root, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Messages) != 2 || h.Messages[0].Text != "typed text" || h.Messages[1].Text != "all done" {
		t.Fatalf("got %+v", h.Messages)
	}
}

func bigPadding(n int) string {
	return `{"id":"p","timestamp":"2026-11-17T12:00:00.000Z","type":"tool.execution_complete","data":{"result":"` + strings.Repeat("x", n) + `"}}`
}

func TestTailCapDropsPartialFirstLineAndSetsTruncated(t *testing.T) {
	root := t.TempDir()
	// session.start and an old user message sit before the cap; the newest turns
	// are inside it.
	old := strings.Replace(userLine, "typed text", "ancient", 1)
	var lines []string
	lines = append(lines, startLine, old)
	for i := 0; i < 20; i++ {
		lines = append(lines, bigPadding(1<<20))
	}
	lines = append(lines, userLine, finalAnswer)
	writeLog(t, root, fixtureID, lines...)
	h, err := ReadHistoryAt(root, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Truncated || len(h.Messages) != 2 || h.Messages[0].Text != "typed text" || h.Messages[1].Text != "all done" {
		t.Fatalf("truncated=%t messages=%+v", h.Truncated, h.Messages)
	}
}

func TestTruncatedTailStillRejectsAnExplicitlyDifferentVersion(t *testing.T) {
	root := t.TempDir()
	v2 := strings.Replace(startLine, `"version":1`, `"version":2`, 1)
	lines := []string{startLine}
	for i := 0; i < 20; i++ {
		lines = append(lines, bigPadding(1<<20))
	}
	lines = append(lines, v2, userLine)
	writeLog(t, root, fixtureID, lines...)
	if _, err := ReadHistoryAt(root, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("tail with version 2: %v", err)
	}
}

func TestHomeResolution(t *testing.T) {
	explicit, env, def := t.TempDir(), t.TempDir(), t.TempDir()
	writeLog(t, explicit, fixtureID, startLine, strings.Replace(userLine, "typed text", "from explicit", 1))
	writeLog(t, env, fixtureID, startLine, strings.Replace(userLine, "typed text", "from env", 1))
	writeLog(t, filepath.Join(def, ".copilot"), fixtureID, startLine, strings.Replace(userLine, "typed text", "from default", 1))
	t.Setenv("HOME", def)
	t.Setenv("COPILOT_HOME", env)
	for home, want := range map[string]string{explicit: "from explicit", "": "from env"} {
		h, err := ReadHistoryAt(home, fixtureID)
		if err != nil || len(h.Messages) != 1 || h.Messages[0].Text != want {
			t.Fatalf("home %q: %+v %v", home, h, err)
		}
	}
	t.Setenv("COPILOT_HOME", "")
	h, err := ReadHistoryAt("", fixtureID)
	if err != nil || len(h.Messages) != 1 || h.Messages[0].Text != "from default" {
		t.Fatalf("default: %+v %v", h, err)
	}
}

// realStartLine has the exact shape of a real session.start record, as read from
// real Copilot sessions by structure and types only: the keys are sessionId,
// version, producer, copilotVersion, startTime, contextTier, context,
// remoteSteerable, alreadyInUse and providerRouting, and version is the JSON
// NUMBER 1, not a string. Values here are synthetic. An earlier fixture used the
// string "1", a guess, and the reader accepted only that, so every real session
// read as unsupported.
const realStartLine = `{"id":"e1","parentId":null,"timestamp":"2026-11-17T12:00:00.000Z","type":"session.start","data":` +
	`{"sessionId":"0b1c2d3e-aaaa-bbbb-cccc-000000000001","version":1,"producer":"copilot-agent","copilotVersion":"1.0.114",` +
	`"startTime":"2026-11-17T12:00:00.000Z","contextTier":null,` +
	`"context":{"cwd":"/work/demo","gitRoot":"/work/demo","branch":"main","hostType":"local"},` +
	`"remoteSteerable":false,"alreadyInUse":false,"providerRouting":{"capiEnabled":true}}}`

func TestRealSessionStartShapeIsAccepted(t *testing.T) {
	root := t.TempDir()
	writeLog(t, root, fixtureID, realStartLine, userLine, finalAnswer)
	h, err := ReadHistoryAt(root, fixtureID)
	if err != nil {
		t.Fatalf("a real-shaped session.start was refused: %v", err)
	}
	if len(h.Messages) != 2 || h.Messages[0].Text != "typed text" || h.Messages[1].Text != "all done" {
		t.Fatalf("messages: %+v", h.Messages)
	}
}

// A session folder Copilot created but never ran a turn in has a workspace.yaml
// and no events.jsonl (26 of 33 real folders). It has no history, which is not
// the same as history that cannot be read: it reads as empty, not as missing.
func TestFolderWithWorkspaceButNoEventsIsEmpty(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "session-state", fixtureID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workspace.yaml"), []byte("id: "+fixtureID+"\ncwd: /work/demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHistoryAt(root, fixtureID)
	if err != nil || len(h.Messages) != 0 || h.Truncated {
		t.Fatalf("empty session: %+v, %v", h, err)
	}
	// A folder with neither file is still not a session.
	other := "0b1c2d3e-aaaa-bbbb-cccc-000000000009"
	if err := os.MkdirAll(filepath.Join(root, "session-state", other), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadHistoryAt(root, other); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder with no workspace.yaml and no events: %v", err)
	}
}

func TestOnlyTheNumberOneIsASupportedVersion(t *testing.T) {
	for raw, ok := range map[string]bool{
		`1`: true, `"1"`: false, `1.0`: false, `2`: false, `0`: false, `true`: false, `null`: false, `[1]`: false,
	} {
		root := t.TempDir()
		line := strings.Replace(realStartLine, `"version":1,`, `"version":`+raw+`,`, 1)
		writeLog(t, root, fixtureID, line, userLine)
		_, err := ReadHistoryAt(root, fixtureID)
		if ok && err != nil {
			t.Errorf("version %s must be accepted: %v", raw, err)
		}
		if !ok && !errors.Is(err, ErrUnsupported) {
			t.Errorf("version %s must be refused as unsupported, got %v", raw, err)
		}
	}
	// A start record with no version at all.
	root := t.TempDir()
	writeLog(t, root, fixtureID, strings.Replace(realStartLine, `"version":1,`, ``, 1), userLine)
	if _, err := ReadHistoryAt(root, fixtureID); !errors.Is(err, ErrUnsupported) {
		t.Errorf("missing version must be refused: %v", err)
	}
}
