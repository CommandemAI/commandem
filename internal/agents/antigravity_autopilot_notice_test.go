package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Live test 2026-11-05, finding 3: an unattended agy turn whose only tool call
// was auto-denied ended SUCCESS and the run log said nothing about the denial.
// A fake agy reproduces that shape: a SUCCESS result plus the vendor's stderr
// denial diagnostic.
func TestUnattendedAntigravityDeniedToolIsSurfaced(t *testing.T) {
	// The real unattended router requires seatbelt even for a fake provider.
	if !sandbox.Available() {
		t.Skip("requires macOS seatbelt to reach the unattended diagnostic")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "agy")
	script := "#!/bin/sh\nprintf '%s\\n' '{\"event\":\"init\",\"conversation_id\":\"c1\"}' '{\"event\":\"result\",\"result\":{\"conversation_id\":\"c1\",\"status\":\"SUCCESS\",\"response\":\"could not run it\"}}'\nprintf '%s\\n' 'jetski: a tool required the \"run_command\" permission that headless mode cannot prompt for, so it was auto-denied.' >&2\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var surfaced []string
	old := unattendedNoticeSink
	unattendedNoticeSink = func(s string) { surfaced = append(surfaced, s) }
	t.Cleanup(func() { unattendedNoticeSink = old })

	_, _, _, err := UnattendedTurn(context.Background(), &antigravityAgent{}, "test", dir, "", "", "do it", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(surfaced) != 1 || !strings.Contains(surfaced[0], "auto-denied") {
		t.Fatalf("denied tool not surfaced to the run log: %q", surfaced)
	}
}

func TestUnattendedPostureNoticesAreNotSurfaced(t *testing.T) {
	var surfaced []string
	old := unattendedNoticeSink
	unattendedNoticeSink = func(s string) { surfaced = append(surfaced, s) }
	t.Cleanup(func() { unattendedNoticeSink = old })
	surfaceUnattendedNotice("antigravity", "Antigravity uses its native permissions with the terminal sandbox enabled.")
	surfaceUnattendedNotice("codex", "Antigravity diagnostic (x)")
	if len(surfaced) != 0 {
		t.Fatalf("unexpected: %q", surfaced)
	}
}
