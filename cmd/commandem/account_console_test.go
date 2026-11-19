package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/actions"
)

// TestAccountLoginConsoleArgv asserts the native argv the Terminal hand-off
// receives for `account --agent claude login <name> --console`, and that the
// flag is refused for every other agent instead of being silently dropped.
func TestAccountLoginConsoleArgv(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	fakeClaudeAuthStatus(t, `{}`)
	var commands []string
	orig := openProviderSignIn
	openProviderSignIn = func(provider, profileHome string, opts actions.SignInOptions) int {
		command, err := actions.ProviderSignInCommandWith(provider, profileHome, opts)
		if err != nil {
			t.Fatal(err)
		}
		commands = append(commands, command)
		return 0
	}
	t.Cleanup(func() { openProviderSignIn = orig })

	if code, out := execVerb(t, "account", "--agent", "claude", "add", "api"); code != 0 {
		t.Fatalf("add: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "account", "--agent", "claude", "login", "api", "--console"); code != 0 {
		t.Fatalf("login --console: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "account", "--agent", "claude", "login", "api"); code != 0 {
		t.Fatalf("login: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "account", "login", "--console"); code != 0 {
		t.Fatalf("legacy login --console: code=%d out=%s", code, out)
	}
	if len(commands) != 3 ||
		!strings.HasSuffix(commands[0], " 'auth' 'login' '--console'") ||
		!strings.HasSuffix(commands[1], " 'auth' 'login'") ||
		!strings.HasSuffix(commands[2], " 'auth' 'login' '--console'") {
		t.Fatalf("sign-in commands = %q", commands)
	}

	for _, agent := range []string{"codex", "gemini"} {
		code, out := execVerb(t, "account", "--agent", agent, "login", "--console")
		if code != 2 || !strings.Contains(out, "only available for --agent claude") {
			t.Errorf("%s login --console: code=%d out=%s, want a claude-only refusal", agent, code, out)
		}
	}
	if code, out := execVerb(t, "account", "--agent", "claude", "status", "--console"); code != 2 || !strings.Contains(out, "applies only to") {
		t.Errorf("status --console: code=%d out=%s, want a login-only refusal", code, out)
	}
	if len(commands) != 3 {
		t.Fatalf("a refused --console still opened sign-in: %q", commands)
	}
}
