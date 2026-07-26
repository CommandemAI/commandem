package actions

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/claudebin"
)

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

func TestTerminalScript(t *testing.T) {
	s := terminalScript("commandem: app", "cd '/x' && exec claude")
	for _, want := range []string{
		`tell application "Terminal"`,
		`custom title of t is "commandem: app"`, // tag placed (match)
		`do script "cd '/x' && exec claude"`,    // doCmd placed
		`set custom title of selected tab of front window to "commandem: app"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("terminalScript missing %q in:\n%s", want, s)
		}
	}

	// Injection surface: a tag / cmd containing a double-quote MUST be
	// escaped so it can't terminate the AppleScript string literal early.
	evil := terminalScript(`a"b`, `c"d`)
	if strings.Contains(evil, `is "a"b"`) {
		t.Error("unescaped double-quote in tag breaks out of the literal")
	}
	if !strings.Contains(evil, `a\"b`) || !strings.Contains(evil, `c\"d`) {
		t.Errorf("quotes not escaped:\n%s", evil)
	}
}

func TestOpenTerminal(t *testing.T) {
	orig := runCombined
	defer func() { runCombined = orig }()

	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenTerminal("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenTerminal (ok) = %d, want 0", code)
	}
	want := []string{"open", "-a", "Terminal", "/my/dir"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenTerminal("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenTerminal (err) = %d, want 1", code)
	}
}

func TestOpenPathem(t *testing.T) {
	orig := runCombined
	defer func() { runCombined = orig }()

	var gotArgv []string
	runCombined = func(name string, args ...string) ([]byte, error) {
		gotArgv = append([]string{name}, args...)
		return nil, nil
	}
	if code := OpenPathem("/my/dir", "proj"); code != 0 {
		t.Errorf("OpenPathem (ok) = %d, want 0", code)
	}
	// Launch by bundle id so Pathem resolves wherever it's installed.
	want := []string{"open", "-b", "com.scarcrux.pathem", "/my/dir"}
	if !reflect.DeepEqual(gotArgv, want) {
		t.Errorf("argv = %v, want %v", gotArgv, want)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("boom"), errors.New("fail")
	}
	if code := OpenPathem("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenPathem (err) = %d, want 1", code)
	}
}

func TestClaudeAuthLogin(t *testing.T) {
	if claudebin.Path() == "" {
		t.Skip("claude not on PATH (the verb early-returns 1; nothing to assert)")
	}
	orig := runCombined
	defer func() { runCombined = orig }()

	var gotScript string
	runCombined = func(name string, args ...string) ([]byte, error) {
		if name == "osascript" && len(args) == 2 {
			gotScript = args[1] // the -e <script> arg
		}
		return nil, nil
	}
	if code := ClaudeAuthLogin(); code != 0 {
		t.Errorf("ClaudeAuthLogin (ok) = %d, want 0", code)
	}
	if !strings.Contains(gotScript, "exec claude auth login") {
		t.Errorf("script did not run `claude auth login`:\n%s", gotScript)
	}

	runCombined = func(name string, args ...string) ([]byte, error) {
		return []byte("nope"), errors.New("fail")
	}
	if code := ClaudeAuthLogin(); code != 1 {
		t.Errorf("ClaudeAuthLogin (err) = %d, want 1", code)
	}
}
