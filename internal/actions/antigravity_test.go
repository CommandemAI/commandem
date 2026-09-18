//go:build darwin

package actions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAntigravitySignInUsesNativeTerminal(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "agy with ' quote")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	old := runCombined
	defer func() { runCombined = old }()
	called := false
	runCombined = func(name string, args ...string) ([]byte, error) {
		called = true
		if name != "osascript" || len(args) != 2 {
			t.Fatalf("unexpected dispatch: %s %v", name, args)
		}
		if !strings.Contains(args[1], escapeForAppleScript(shellQuote(bin))) {
			t.Fatal("executable not safely quoted")
		}
		if strings.Contains(args[1], "--print") || strings.Contains(args[1], "--conversation") {
			t.Fatal("sign-in must be independent interactive process")
		}
		return nil, nil
	}
	if got := OpenAntigravitySignIn(); got != 0 || !called {
		t.Fatal(got, called)
	}
}

func TestProviderSignInNativeCommands(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	bin := filepath.Join(t.TempDir(), "provider ' cli")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ provider, env, suffix string }{
		{"claude", "COMMANDEM_CLAUDE_BIN", " 'auth' 'login'"},
		{"codex", "COMMANDEM_CODEX_BIN", " 'login'"},
		{"gemini", "COMMANDEM_GEMINI_BIN", ""},
		{"antigravity", "COMMANDEM_ANTIGRAVITY_BIN", ""},
	} {
		t.Setenv(tc.env, bin)
		got, err := ProviderSignInCommand(tc.provider)
		if err != nil || got != shellQuote(bin)+tc.suffix {
			t.Fatalf("%s: %q %v", tc.provider, got, err)
		}
	}
	if _, err := ProviderSignInCommand("unknown"); err == nil {
		t.Fatal("unknown provider accepted")
	}
}

func TestProviderSignInPreservesProfile(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	t.Setenv("CODEX_HOME", "/tmp/profile with ' quote")
	got, err := ProviderSignInCommand("codex")
	want := "env " + shellQuote("CODEX_HOME=/tmp/profile with ' quote") + " " + shellQuote(bin) + " 'login'"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
}
