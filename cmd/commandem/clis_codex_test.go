package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// TestClisCodexHonorsCodexHome is unit Q4's acceptance test
// (the accounts wizard design note (internal)): `clis`'s codex canary used to check a
// single hardcoded $HOME/.codex/auth.json for existence, which could never
// tell an ambient CODEX_HOME override or a Commandem-managed `account
// --agent codex` profile apart from the plain default -- it silently
// ignored both. The fix runs `codex login status` (via
// internal/codexbin.CommandAt) against EVERY registered profile's own
// resolved home. This proves both halves: the ambient CODEX_HOME reaches
// the default profile's probe, and a named profile is probed on its OWN
// isolated home, never the ambient one.
func TestClisCodexHonorsCodexHome(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	homesFile := filepath.Join(t.TempDir(), "homes-seen")
	bin := filepath.Join(t.TempDir(), "codex")
	// Records every CODEX_HOME it was invoked with, then reports logged in
	// -- exact per-profile delivery is under test, not order or a login verdict.
	script := `#!/bin/sh
printf '%s\n' "$CODEX_HOME" >> "` + homesFile + `"
echo "Logged in using ChatGPT"
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)

	ambientHome := t.TempDir()
	t.Setenv("CODEX_HOME", ambientHome)

	if _, err := agentaccount.Add("codex", "work"); err != nil {
		t.Fatal(err)
	}
	profile, err := agentaccount.Resolve("codex", "work")
	if err != nil {
		t.Fatal(err)
	}

	if got := cliCanary("codex"); got != "" {
		t.Fatalf("canary = %q, want empty (every profile reports logged in)", got)
	}

	seen, err := os.ReadFile(homesFile)
	if err != nil {
		t.Fatal(err)
	}
	homes := strings.Split(strings.TrimSuffix(string(seen), "\n"), "\n")
	if len(homes) != 2 {
		t.Fatalf("homes probed = %v, want exactly 2 (default + work)", homes)
	}
	// The shared inventory has two bounded workers. Completion order is not a
	// routing contract; each exact whole-line home must be delivered once.
	counts := make(map[string]int)
	for _, home := range homes {
		counts[home]++
	}
	if counts[filepath.Clean(ambientHome)] != 1 || counts[profile.Home] != 1 {
		t.Fatalf("homes probed = %v, want each exact ambient and managed home once", homes)
	}
}

// TestClisCodexReportsPerProfileNotLoggedIn proves the OTHER half: when a
// named profile is logged out while the default is fine, the note names
// that profile specifically (never a blanket "not logged in" that hides
// which identity needs attention).
func TestClisCodexReportsPerProfileNotLoggedIn(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())

	goodHome := t.TempDir()
	bin := filepath.Join(t.TempDir(), "codex")
	script := `#!/bin/sh
if [ "$CODEX_HOME" = "` + goodHome + `" ]; then
  echo "Logged in using ChatGPT"
  exit 0
fi
echo "Not logged in"
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	t.Setenv("CODEX_HOME", goodHome) // default profile: logged in

	if _, err := agentaccount.Add("codex", "stale"); err != nil {
		t.Fatal(err)
	}

	got := cliCanary("codex")
	if !strings.Contains(got, "stale") {
		t.Fatalf("canary = %q, want it to name the logged-out profile %q", got, "stale")
	}
	if strings.Contains(got, "default") {
		t.Fatalf("canary = %q, should not blame the default profile (it IS logged in)", got)
	}
}
