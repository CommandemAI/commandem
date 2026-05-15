package actions

import "testing"

func TestShellQuote(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/simple/path", "'/simple/path'"},
		{"/has space/dir", "'/has space/dir'"},
		{"/it's/here", `'/it'\''s/here'`},
	}
	for _, tc := range tests {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEscapeForAppleScript(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{`a "quoted" b`, `a \"quoted\" b`},
		{`back\slash`, `back\\slash`},
		{`both \ and "`, `both \\ and \"`},
	}
	for _, tc := range tests {
		if got := escapeForAppleScript(tc.in); got != tc.want {
			t.Errorf("escapeForAppleScript(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
