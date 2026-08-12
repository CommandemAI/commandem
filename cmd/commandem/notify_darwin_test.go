//go:build darwin

package main

import "testing"

// TestEscapeAppleScript covers the AppleScript string escaping.
func TestEscapeAppleScript(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"hello", "hello"},
		{`say "hi"`, `say \"hi\"`},
		{`path\to\file`, `path\\to\\file`},
		{`"quoted\\path"`, `\"quoted\\\\path\"`},
	}
	for _, tt := range tests {
		got := escapeAppleScript(tt.in)
		if got != tt.want {
			t.Errorf("escapeAppleScript(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
