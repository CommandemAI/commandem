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
