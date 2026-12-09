package agents

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Attribution: each account's usage is read with that account's own HOME, so a
// report is filed under the account whose sign-in produced it. A fake agy
// answers from the HOME it is launched with (as the real agy does: its token
// comes from the keychain under $HOME).
func TestReadAntigravityUsageUsesEachAccountsOwnHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	bin := filepath.Join(root, "agy")
	script := "#!/bin/sh\ncat \"$HOME/usage.json\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)

	mk := func(name, claudeRemaining string) string {
		home := filepath.Join(root, name)
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		doc := `{"command":{"data":{"groups":[{"name":"Claude and GPT models","buckets":[{"window":"weekly","remaining_fraction":` +
			claudeRemaining + `,"reset_time":"2026-12-13T12:39:25Z"}]}]}}}`
		if err := os.WriteFile(filepath.Join(home, "usage.json"), []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		return home
	}
	a, b := mk("acct-a", "0.2"), mk("acct-b", "0.9")
	now := time.Now()
	ra, err := ReadAntigravityUsage(context.Background(), a, now)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := ReadAntigravityUsage(context.Background(), b, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := *ra.ClaudeGPT.Weekly.RemainingPct; got < 19.9 || got > 20.1 {
		t.Fatalf("acct-a remaining = %v, want 20 (its own HOME)", got)
	}
	if got := *rb.ClaudeGPT.Weekly.RemainingPct; got < 89.9 || got > 90.1 {
		t.Fatalf("acct-b remaining = %v, want 90 (its own HOME)", got)
	}
	if ra.Fingerprint() == rb.Fingerprint() {
		t.Fatal("different usage must not fingerprint alike")
	}
}
