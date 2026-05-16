package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAggregateFrom(t *testing.T) {
	dir := t.TempDir()

	// Session 1: 1 user + 1 assistant (with usage).
	s1 := `{"type":"user","message":{"role":"user","content":"hi"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":100,"output_tokens":40,"cache_creation_input_tokens":10,"cache_read_input_tokens":5}}}
{"type":"system","subtype":"init"}`
	// Session 2: 2 user + 1 assistant; a noise line that must be ignored.
	s2 := `{"type":"user","message":{"role":"user","content":"a"}}
not json
{"type":"user","message":{"role":"user","content":"b"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"c"}],"usage":{"input_tokens":200,"output_tokens":60}}}`
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(s1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s2.jsonl"), []byte(s2), 0o644); err != nil {
		t.Fatal(err)
	}
	// A non-jsonl file must be skipped (not counted as a session).
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := AggregateFrom(dir)
	if err != nil {
		t.Fatalf("AggregateFrom: %v", err)
	}
	if got.Sessions != 2 {
		t.Errorf("Sessions = %d, want 2", got.Sessions)
	}
	if got.UserMessages != 3 {
		t.Errorf("UserMessages = %d, want 3", got.UserMessages)
	}
	if got.AssistantMessages != 2 {
		t.Errorf("AssistantMessages = %d, want 2", got.AssistantMessages)
	}
	// input folds in cache create/read: (100+10+5) + 200 = 315
	if got.InputTokens != 315 {
		t.Errorf("InputTokens = %d, want 315", got.InputTokens)
	}
	if got.OutputTokens != 100 { // 40 + 60
		t.Errorf("OutputTokens = %d, want 100", got.OutputTokens)
	}

	// A missing dir is "no sessions", not an error.
	z, err := AggregateFrom(filepath.Join(dir, "does-not-exist"))
	if err != nil || z.Sessions != 0 {
		t.Errorf("missing dir: got %+v err %v, want zero/no error", z, err)
	}
}

// TestEncodePath pins the working_dir -> ~/.claude/projects subdir
// rule. Derived empirically against real session dirs; a wrong rule
// means the source silently finds nothing, so this is the highest-
// value test in the package.
func TestEncodePath(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/Users/x/Documents/Shared/polaris",
			"-Users-x-Documents-Shared-polaris"},
		{"/Users/x/Documents/Shared/Stellar Research",
			"-Users-x-Documents-Shared-<redacted>-Research"},
		{"/Users/x/Library/Mobile Documents/com~apple~CloudDocs/Code/c",
			"-Users-x-Library-Mobile-Documents-com-apple-CloudDocs-Code-c"},
		{"/a.b/c", "-a-b-c"},       // dots are non-alnum too
		{"trailing ", "trailing-"}, // no trim
		{"a  b", "a--b"},           // no collapse
	}
	for _, tc := range tests {
		if got := EncodePath(tc.in); got != tc.want {
			t.Errorf("EncodePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestSessionsFiltersEmptyAndPrune covers the abandoned-proxy-spawn
// fix: Sessions() must hide a transcript with zero user/assistant
// turns (it shows as "0001-01-01T00:00:00 · 0 msgs" in the picker),
// and PruneIfEmpty must delete only such a transcript — never one
// with real content.
func TestSessionsFiltersEmptyAndPrune(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const workingDir = "/fake/proj"
	dir := filepath.Join(home, ".claude", "projects", EncodePath(workingDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	real := `{"type":"user","message":{"role":"user","content":"hi"},"timestamp":"2026-05-16T10:00:00Z"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"yo"}]},"timestamp":"2026-05-16T10:00:01Z"}`
	// An abandoned spawn: only claude's system/init line, no turns.
	empty := `{"type":"system","subtype":"init","session_id":"empty"}`
	for name, body := range map[string]string{"real": real, "empty": empty} {
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"),
			[]byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Sessions(workingDir)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(got) != 1 || got[0].ID != "real" {
		t.Fatalf("Sessions = %+v, want exactly the 'real' session", got)
	}

	if _, ok := SessionPath(workingDir, "missing"); ok {
		t.Error("SessionPath(missing) = ok, want not ok")
	}
	if p, ok := SessionPath(workingDir, "empty"); !ok ||
		filepath.Base(p) != "empty.jsonl" {
		t.Errorf("SessionPath(empty) = %q,%v", p, ok)
	}

	if !PruneIfEmpty(workingDir, "empty") {
		t.Error("PruneIfEmpty(empty) = false, want it removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "empty.jsonl")); !os.IsNotExist(err) {
		t.Error("empty.jsonl still present after prune")
	}
	// Safety net: a real conversation is never unlinked, even if asked.
	if PruneIfEmpty(workingDir, "real") {
		t.Error("PruneIfEmpty(real) = true, real history must survive")
	}
	if _, err := os.Stat(filepath.Join(dir, "real.jsonl")); err != nil {
		t.Errorf("real.jsonl missing after prune: %v", err)
	}
}

func TestFlatten(t *testing.T) {
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"plain string", "hello world", "hello world"},
		{"string trimmed + newlines", "  a\nb  ", "a b"},
		{"text blocks", []any{
			map[string]any{"type": "text", "text": "first"},
			map[string]any{"type": "text", "text": "second"},
		}, "first second"},
		{"tool_use collapses", []any{
			map[string]any{"type": "tool_use", "name": "Bash"},
		}, "[tool_use: Bash]"},
		{"mixed", []any{
			map[string]any{"type": "text", "text": "run it"},
			map[string]any{"type": "tool_use", "name": "Edit"},
			map[string]any{"type": "tool_result"},
		}, "run it [tool_use: Edit] [tool_result]"},
		{"unknown type", 42, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := flatten(tc.in); got != tc.want {
				t.Errorf("flatten() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOneLineTruncates(t *testing.T) {
	long := make([]byte, 300)
	for i := range long {
		long[i] = 'x'
	}
	got := oneLine(string(long))
	if len([]rune(got)) != 201 { // 200 chars + ellipsis rune
		t.Errorf("expected 200 chars + ellipsis, got %d runes", len([]rune(got)))
	}
}
