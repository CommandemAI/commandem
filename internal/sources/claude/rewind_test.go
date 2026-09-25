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

// writeToolSession seeds a session where tools ran between prompts: the
// tool_result records are `"type":"user"` on disk but are not prompts.
func writeToolSession(t *testing.T) (wd, dir, id string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd = "/Users/dev/proj"
	dir = filepath.Join(home, ".claude", "projects", EncodePath(wd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	id = "tool-session-id"
	rec := func(typ, uuid, content string) string {
		return `{"type":"` + typ + `","sessionId":"tool-session-id","uuid":"` + uuid + `","message":{"role":"` + typ + `","content":` + content + `}}`
	}
	lines := []string{
		rec("user", "p1", `"first prompt"`),
		rec("assistant", "a1", `[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]`),
		rec("user", "r1", `[{"type":"tool_result","tool_use_id":"t1","content":"out"}]`),
		rec("user", "r2", `[{"type":"tool_result","tool_use_id":"t2","content":"out"}]`),
		rec("assistant", "a2", `[{"type":"text","text":"done"}]`),
		rec("user", "p2", `[{"type":"text","text":"second prompt"}]`),
		rec("assistant", "a3", `[{"type":"tool_use","id":"t3","name":"Read","input":{}}]`),
		rec("user", "r3", `[{"type":"tool_result","tool_use_id":"t3","content":"out"}]`),
		rec("user", "p3", `"Build it: remember the selection"`),
		rec("assistant", "a4", `[{"type":"text","text":"You've hit your session limit"}]`),
		"",
	}
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return wd, dir, id
}

func keptUUIDs(t *testing.T, dir, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, id+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		i := strings.Index(ln, `"uuid":"`)
		out = append(out, strings.SplitN(ln[i+8:], `"`, 2)[0])
	}
	return strings.Join(out, ",")
}

// Tool results are not user messages: before=2 means before "second prompt",
// not before the first tool_result (the pre-fix cut).
func TestRewindSessionSkipsToolResults(t *testing.T) {
	wd, dir, id := writeToolSession(t)
	newID, err := RewindSession(wd, id, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := keptUUIDs(t, dir, newID), "p1,a1,r1,r2,a2"; got != want {
		t.Fatalf("kept %s, want %s", got, want)
	}
}

// The chat pane's form: re-send the LAST prompt after a limit. Only the last
// prompt and its synthetic limit reply are dropped.
func TestRewindSessionFromEndKeepsHistory(t *testing.T) {
	wd, dir, id := writeToolSession(t)
	newID, err := RewindSessionFromEnd(wd, id, 1, "Build it: remember the selection")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := keptUUIDs(t, dir, newID), "p1,a1,r1,r2,a2,p2,a3,r3"; got != want {
		t.Fatalf("kept %s, want %s", got, want)
	}
}

// A stale or mismatched index must refuse, never branch at the wrong place.
func TestRewindSessionFromEndRefusesMismatch(t *testing.T) {
	wd, dir, id := writeToolSession(t)
	if _, err := RewindSessionFromEnd(wd, id, 2, "Build it: remember the selection"); err == nil {
		t.Fatal("expected a mismatch error when the target prompt is not the edited message")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("a refused rewind must not write a session; dir has %d files", len(entries))
	}
}
