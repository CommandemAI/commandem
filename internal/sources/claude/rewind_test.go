package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRewindSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := "/Users/dev/proj"
	dir := filepath.Join(home, ".claude", "projects", EncodePath(wd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const old = "old-session-id"
	transcript := strings.Join([]string{
		`{"type":"user","sessionId":"old-session-id","uuid":"u1","message":{"role":"user","content":"first"}}`,
		`{"type":"assistant","sessionId":"old-session-id","uuid":"a1","parentUuid":"u1","message":{"role":"assistant"}}`,
		`{"type":"user","sessionId":"old-session-id","uuid":"u2","parentUuid":"a1","message":{"role":"user","content":"second"}}`,
		`{"type":"assistant","sessionId":"old-session-id","uuid":"a2","parentUuid":"u2","message":{"role":"assistant"}}`,
		"",
	}, "\n")
	srcPath := filepath.Join(dir, old+".jsonl")
	if err := os.WriteFile(srcPath, []byte(transcript), 0o644); err != nil {
		t.Fatal(err)
	}

	// Rewind to before the 2nd user message: keep the first turn (user "first"
	// + its assistant), drop everything from "second" on.
	newID, err := RewindSession(wd, old, 2)
	if err != nil {
		t.Fatalf("RewindSession: %v", err)
	}
	if newID == old || newID == "" {
		t.Fatalf("new id must differ from old and be non-empty: %q", newID)
	}

	out, err := os.ReadFile(filepath.Join(dir, newID+".jsonl"))
	if err != nil {
		t.Fatalf("new session not written: %v", err)
	}
	got := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(got) != 2 {
		t.Fatalf("rewound session has %d lines, want 2 (the first turn): %q", len(got), got)
	}
	if strings.Contains(string(out), old) {
		t.Error("rewound session still references the old session id")
	}
	if !strings.Contains(string(out), newID) {
		t.Error("rewound session does not carry the new session id")
	}
	if !strings.Contains(string(out), "first") || strings.Contains(string(out), "second") {
		t.Errorf("rewound content wrong: %q", string(out))
	}

	// The ORIGINAL session is untouched (non-destructive).
	orig, _ := os.ReadFile(srcPath)
	if !strings.Contains(string(orig), old) || !strings.Contains(string(orig), "second") {
		t.Error("original session was modified -- rewind must be non-destructive")
	}

	// Out-of-range index errors instead of writing a partial session.
	if _, err := RewindSession(wd, old, 99); err == nil {
		t.Error("expected an error rewinding past the last user message")
	}
}
