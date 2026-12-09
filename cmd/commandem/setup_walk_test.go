package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Roadmap 778 G3: bare `commandem setup` in a terminal runs the read-only
// walk; without a terminal it still refuses with exit 2 (design 4.1).
func TestSetupBareRunsWalkOnlyInATerminal(t *testing.T) {
	old := setupInteractive
	t.Cleanup(func() { setupInteractive = old })

	setupInteractive = func() bool { return false }
	code, out, stderr := setupFixtureCall(t)
	if code != 2 || out != "" || !strings.Contains(stderr, "run it in a terminal for the walk") {
		t.Fatalf("non-terminal: code=%d out=%q stderr=%q", code, out, stderr)
	}

	setupInteractive = func() bool { return true }
	input := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(input, []byte("q\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	oldIn := os.Stdin
	os.Stdin = in
	t.Cleanup(func() { os.Stdin = oldIn })
	code, out, stderr = setupFixtureCall(t)
	if code != 0 || stderr != "" {
		t.Fatalf("terminal walk: code=%d stderr=%q out=%q", code, stderr, out)
	}
	if !strings.Contains(out, "need") && !strings.Contains(out, "Nothing needs you") {
		t.Fatalf("terminal walk printed no walk header: %q", out)
	}

	// --only without --json/--check is not a walk: it keeps refusing.
	code, _, _ = setupFixtureCall(t, "--only", "gh")
	if code != 2 {
		t.Fatalf("--only without --json/--check: code=%d, want 2", code)
	}
}
