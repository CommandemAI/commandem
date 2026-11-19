package actions

import (
	"os"
	"path/filepath"
	"testing"
)

// Mission 1138: each ACP agent's sign-in opens that vendor's own login, found
// on PATH, and refuses honestly when the CLI is missing.
func TestACPAgentSignInCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for name, tc := range map[string]struct{ bin, suffix string }{
		"copilot":  {"copilot", " 'login'"},
		"opencode": {"opencode", " 'auth' 'login'"},
		"cursor":   {"cursor-agent", " 'login'"},
		"goose":    {"goose", " 'configure'"},
	} {
		if _, err := ProviderSignInCommand(name); err == nil {
			t.Fatalf("%s: sign-in resolved with no %s on PATH", name, tc.bin)
		}
		p := filepath.Join(dir, tc.bin)
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		got, err := ProviderSignInCommand(name)
		if err != nil || got != shellQuote(p)+tc.suffix {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
}
