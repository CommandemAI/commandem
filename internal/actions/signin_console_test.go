package actions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestClaudeConsoleSignInArgv pins the Console variant of the native login:
// Anthropic Console (API-credit) accounts sign in only through
// `claude auth login --console`; the bare flow lands on a subscription login.
func TestClaudeConsoleSignInArgv(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	_, args, err := providerSignInExecutable("claude", SignInOptions{Console: true})
	if err != nil || !reflect.DeepEqual(args, []string{"auth", "login", "--console"}) {
		t.Fatalf("console argv = %q, %v", args, err)
	}
	_, args, err = providerSignInExecutable("claude", SignInOptions{})
	if err != nil || !reflect.DeepEqual(args, []string{"auth", "login"}) {
		t.Fatalf("default argv = %q, %v", args, err)
	}
	got, err := ProviderSignInCommandWith("claude", "/tmp/profile", SignInOptions{Console: true})
	want := "env " + shellQuote("CLAUDE_CONFIG_DIR=/tmp/profile") + " " + shellQuote(bin) + " 'auth' 'login' '--console'"
	if err != nil || got != want {
		t.Fatalf("command = %q (%v), want %q", got, err, want)
	}
}

func TestConsoleSignInRefusedForOtherProviders(t *testing.T) {
	for _, provider := range []string{"codex", "gemini", "antigravity"} {
		_, _, err := providerSignInExecutable(provider, SignInOptions{Console: true})
		if err == nil || !strings.Contains(err.Error(), "only available for claude") {
			t.Errorf("%s --console err = %v, want a claude-only refusal", provider, err)
		}
	}
}
