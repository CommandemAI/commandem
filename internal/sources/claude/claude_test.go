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
