package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAntigravitySessionsViewReadsRecordedTimes(t *testing.T) {
	home := t.TempDir()
	id := "11111111-2222-3333-4444-555555555555"
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"USER_INPUT","status":"DONE","created_at":"2026-11-17T12:29:20Z","content":"<USER_REQUEST>hi</USER_REQUEST>"}` + "\n" +
		`{"type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-17T12:29:30Z","content":"hello"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "transcript.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out := sameAccountStdout(t, func() {
		if code := cmdAntigravitySessions(true, id, 0, true, home); code != 0 {
			t.Fatalf("exit %d", code)
		}
	})
	if !strings.Contains(out, `"ts":"2026-11-17T12:29:30Z"`) || !strings.Contains(out, `"text":"hi"`) {
		t.Fatalf("output %q", out)
	}
	if code := cmdAntigravitySessions(false, id, 0, true, home); code != 2 {
		t.Fatalf("listing must be refused, exit %d", code)
	}
	if code := cmdAntigravitySessions(true, "../x", 0, true, home); code != 1 {
		t.Fatalf("bad id must fail, exit %d", code)
	}
}

func TestCopilotSessionsViewReadsLocalStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COPILOT_HOME", home)
	id := "0b1c2d3e-aaaa-bbbb-cccc-000000000002"
	dir := filepath.Join(home, "session-state", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(version string) {
		body := `{"timestamp":"2026-11-17T12:00:00.000Z","type":"session.start","data":{"version":"` + version + `"}}` + "\n" +
			`{"timestamp":"2026-11-17T12:05:00.000Z","type":"user.message","data":{"content":"hi","transformedContent":"hi plus context"}}` + "\n" +
			`{"timestamp":"2026-11-17T12:05:01.000Z","type":"assistant.message","data":{"content":""}}` + "\n" +
			`{"timestamp":"2026-11-17T12:05:02.000Z","type":"assistant.message","data":{"content":"hello"}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("1")
	out := sameAccountStdout(t, func() {
		if code := cmdCopilotSessions(true, id, 0, true); code != 0 {
			t.Fatalf("exit %d", code)
		}
	})
	if !strings.Contains(out, `{"role":"user","text":"hi","ts":"2026-11-17T12:05:00.000Z"}`) ||
		!strings.Contains(out, `"role":"assistant","text":"hello"`) || strings.Contains(out, "context") || strings.Count(out, "\n") != 2 {
		t.Fatalf("output %q", out)
	}
	if code := cmdCopilotSessions(false, id, 0, true); code != 2 {
		t.Fatalf("listing must be refused, exit %d", code)
	}
	if code := cmdCopilotSessions(true, "../x", 0, true); code != 1 {
		t.Fatalf("bad id must fail, exit %d", code)
	}
	write("2")
	if code := cmdCopilotSessions(true, id, 0, true); code != 1 {
		t.Fatalf("unsupported version must fail, exit %d", code)
	}
}
