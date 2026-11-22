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

// TestModelSignInConsoleArgv covers the app's sign-in path, `model --agent
// claude --sign-in --embedded [--account N] --console`: the embedded runner
// receives the Console flow, plain --sign-in keeps the subscription flow,
// and --console is refused (with no sign-in started) for other agents or
// without --sign-in.
func TestModelSignInConsoleArgv(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	fakeClaudeAuthStatus(t, `{}`)
	var embedded, opened []string
	record := func(dst *[]string) func(string, string, actions.SignInOptions) int {
		return func(provider, profileHome string, opts actions.SignInOptions) int {
			command, err := actions.ProviderSignInCommandWith(provider, profileHome, opts)
			if err != nil {
				t.Fatal(err)
			}
			*dst = append(*dst, command)
			return 0
		}
	}
	origRun, origOpen := runProviderSignIn, openProviderSignIn
	runProviderSignIn, openProviderSignIn = record(&embedded), record(&opened)
	t.Cleanup(func() { runProviderSignIn, openProviderSignIn = origRun, origOpen })

	if code, out := execVerb(t, "account", "--agent", "claude", "add", "api"); code != 0 {
		t.Fatalf("add: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "model", "--agent", "claude", "--sign-in", "--embedded", "--account", "api", "--console"); code != 0 {
		t.Fatalf("embedded --console: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "model", "--agent", "claude", "--sign-in", "--embedded", "--account", "api"); code != 0 {
		t.Fatalf("embedded: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "model", "--agent", "claude", "--sign-in", "--console"); code != 0 {
		t.Fatalf("terminal --console: code=%d out=%s", code, out)
	}
	if len(embedded) != 2 ||
		!strings.HasSuffix(embedded[0], " 'auth' 'login' '--console'") ||
		!strings.HasSuffix(embedded[1], " 'auth' 'login'") {
		t.Fatalf("embedded sign-in commands = %q", embedded)
	}
	if !strings.Contains(embedded[0], "api") {
		t.Errorf("embedded --console did not use the api profile home: %q", embedded[0])
	}
	if len(opened) != 1 || !strings.HasSuffix(opened[0], " 'auth' 'login' '--console'") {
		t.Fatalf("terminal sign-in commands = %q", opened)
	}

	for _, agent := range []string{"codex", "gemini"} {
		code, out := execVerb(t, "model", "--agent", agent, "--sign-in", "--embedded", "--console")
		if code != 2 || !strings.Contains(out, "only available for --agent claude") {
			t.Errorf("%s --console: code=%d out=%s, want a claude-only refusal", agent, code, out)
		}
	}
	if code, out := execVerb(t, "model", "--agent", "claude", "--console"); code != 2 || !strings.Contains(out, "applies only to --sign-in") {
		t.Errorf("--console without --sign-in: code=%d out=%s, want a refusal", code, out)
	}
	if len(embedded) != 2 || len(opened) != 1 {
		t.Fatalf("a refused --console still started sign-in: %q %q", embedded, opened)
	}
}
