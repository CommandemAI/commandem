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
	t.Setenv("GROK_HOME", "")
	bin := filepath.Join(t.TempDir(), "provider ' cli")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ provider, env, suffix string }{
		{"claude", "COMMANDEM_CLAUDE_BIN", " 'auth' 'login'"},
		{"codex", "COMMANDEM_CODEX_BIN", " 'login'"},
		{"gemini", "COMMANDEM_GEMINI_BIN", ""},
		{"antigravity", "COMMANDEM_ANTIGRAVITY_BIN", ""},
		// EXPERIMENTAL: grok has no inherited default root, so with GROK_HOME
		// unset (and no profileHome passed -- ProviderSignInCommand, not
		// -At), the "env GROK_HOME=..." prefix is correctly absent -- grok
		// uses its own native ~/.grok state untouched.
		{"grok", "COMMANDEM_GROK_BIN", " 'login'"},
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

// EXPERIMENTAL: grok's sign-in profile key (GROK_HOME) is preserved the same
// way codex's (CODEX_HOME) is above -- an explicit profileHome (the -At
// variant) always wins, an ambient GROK_HOME is used only when no explicit
// one is passed, and with neither set the "env ..." prefix is correctly
// absent (grok's own native ~/.grok default, untouched).
func TestGrokSignInPreservesProfile(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", bin)
	t.Setenv("GROK_HOME", "/tmp/profile with ' quote")
	got, err := ProviderSignInCommand("grok")
	want := "env " + shellQuote("GROK_HOME=/tmp/profile with ' quote") + " " + shellQuote(bin) + " 'login'"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	got, err = ProviderSignInCommandAt("grok", "/explicit-owned-root")
	want = "env " + shellQuote("GROK_HOME=/explicit-owned-root") + " " + shellQuote(bin) + " 'login'"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	t.Setenv("GROK_HOME", "")
	got, err = ProviderSignInCommand("grok")
	want = shellQuote(bin) + " 'login'"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
}

// TestMuseSignInIsTheNativeLoginWithNoProfileEnv pins `muse login` (verified
// against the installed 1.4.15 --help) and that no profile variable is
// invented: Muse has no named-profile root Commandem supports.
func TestMuseSignInIsTheNativeLoginWithNoProfileEnv(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "muse")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_MUSE_BIN", bin)
	got, err := ProviderSignInCommand("muse")
	if want := shellQuote(bin) + " 'login'"; err != nil || got != want {
		t.Fatal(got, err)
	}
	t.Setenv("COMMANDEM_MUSE_BIN", filepath.Join(t.TempDir(), "absent"))
	if _, err := ProviderSignInCommand("muse"); err == nil {
		t.Fatal("a missing muse must be an error, not a guessed command")
	}
}

func TestAntigravitySignInCarriesOnlyAnExplicitProfileHome(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	t.Setenv("HOME", t.TempDir())
	// The default account must not gain an `env HOME=` prefix: it launches
	// exactly as it always has.
	def, err := ProviderSignInCommandAt("antigravity", "")
	if err != nil || def != shellQuote(bin) {
		t.Fatalf("default sign-in changed: %q %v", def, err)
	}
	home := filepath.Join(t.TempDir(), "work")
	named, err := ProviderSignInCommandAt("antigravity", home)
	want := "env " + shellQuote("HOME="+home) + " " + shellQuote(bin)
	if err != nil || named != want {
		t.Fatalf("named sign-in = %q, want %q (%v)", named, want, err)
	}
}
