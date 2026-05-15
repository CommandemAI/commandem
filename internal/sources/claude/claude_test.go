package claude

import "testing"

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
