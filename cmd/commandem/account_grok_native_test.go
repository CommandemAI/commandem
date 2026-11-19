//go:build darwin || linux

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// Named Grok accounts: each profile is its own GROK_HOME, sign-in opens
// `grok login` under that home, and the status check says what it can prove
// (a credential file exists) and no more.

func TestGrokNamedAccountLoginTargetsItsOwnHome(t *testing.T) {
	cmdGrokPrepR1New(t)
	if code, out := execVerb(t, "account", "--agent", "grok", "add", "Work"); code != 0 {
		t.Fatalf("add: %d %q", code, out)
	}
	want, err := agentaccount.Resolve("grok", "Work")
	if err != nil {
		t.Fatal(err)
	}
	original := openProviderSignIn
	var gotProvider, gotHome string
	openProviderSignIn = func(provider, home string, _ actions.SignInOptions) int {
		gotProvider, gotHome = provider, home
		return 0
	}
	t.Cleanup(func() { openProviderSignIn = original })
	if code, out := execVerb(t, "account", "--agent", "grok", "login", "Work"); code != 0 {
		t.Fatalf("login: %d %q", code, out)
	}
	if gotProvider != "grok" || gotHome == "" || gotHome != want.RuntimeHome("grok") {
		t.Fatalf("sign-in opened for provider %q home %q, want grok under %q", gotProvider, gotHome, want.RuntimeHome("grok"))
	}
}

func TestGrokAccountStatusSaysSignedInNotVerified(t *testing.T) {
	cmdGrokPrepR1New(t)
	home := filepath.Join(t.TempDir(), "grok-work")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GROK_HOME", home)
	status := func() map[string]any {
		code, out := execVerb(t, "account", "--agent", "grok", "status", "--json")
		if code != 0 {
			t.Fatalf("status: %d %q", code, out)
		}
		var report map[string]any
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatalf("status is not one JSON object: %v: %q", err, out)
		}
		return report
	}
	if got := status()["summary"]; got != "not signed in" {
		t.Fatalf("no credential file: summary = %v", got)
	}
	if err := os.WriteFile(filepath.Join(home, "auth.json"), []byte(`{"secret":"never-shown"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	report := status()
	if report["summary"] != "signed in (not verified)" {
		t.Fatalf("credential present: summary = %v", report["summary"])
	}
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), "never-shown") {
		t.Fatal("status leaked credential content")
	}
}
