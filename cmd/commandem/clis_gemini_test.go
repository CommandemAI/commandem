package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// TestClisGeminiSurfacesLastRealUseAuthFailure is G5's gemini acceptance
// test (Mission 777, t-62a89c22; the reconciliation finding "clis not
// routed through setupstate"). Codex's clis note already reuses setupstate's
// shared, read-only inventory (codexAuthNote -> collectSetupAgentInventory);
// gemini's canary did not, so a gemini account whose last REAL run failed on
// authentication (per receipts.jsonl) was already folded into attention by
// `setup --json --only agents` and by doctor's aggregate "agent-accounts"
// row, while `commandem clis` stayed silent about the exact same account --
// the three surfaces disagreeing on the same evidence.
//
// This test fails before the fix (cliCanary("gemini") returns "" because a
// configured API key reports healthy and the receipt is never consulted) and
// passes after (geminiAuthNote routes the gemini branch through the same
// collector codex uses, surfacing the same-profile failure).
func TestClisGeminiSurfacesLastRealUseAuthFailure(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// A real API key is set, so the pre-fix "no API key in env" branch would
	// stay silent too -- isolating the gap to the missing receipt evidence,
	// not the already-covered no-key case.
	t.Setenv("GEMINI_API_KEY", "fixture-key-not-sent-anywhere")

	receipt := `{"agent":"gemini","account":"default","account_source":"flag","reason":"invalid api key synthetic-private-detail","finished_at":"` +
		time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `"}` + "\n"
	if err := os.WriteFile(support.Path("receipts.jsonl"), []byte(receipt), 0o600); err != nil {
		t.Fatal(err)
	}

	got := cliCanary("gemini")
	if !strings.Contains(got, "default") || !strings.Contains(got, "last real use failed authentication") {
		t.Fatalf("canary = %q, want it to name the gemini account whose last real run failed auth", got)
	}
	if strings.Contains(got, "synthetic-private-detail") {
		t.Fatalf("canary = %q, leaked raw receipt detail", got)
	}
}

// TestClisGeminiHealthyStaysSilent locks in that the new check is additive:
// a clean receipt history (or none at all) must not introduce a note where
// the existing ineligible/quota/API-key checks already agreed gemini is fine.
func TestClisGeminiHealthyStaysSilent(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("GEMINI_API_KEY", "fixture-key-not-sent-anywhere")

	if got := cliCanary("gemini"); got != "" {
		t.Fatalf("canary = %q, want empty with no receipt history", got)
	}

	receipt := `{"agent":"gemini","account":"default","account_source":"flag","reason":"done","finished_at":"` +
		time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `"}` + "\n"
	if err := os.WriteFile(support.Path("receipts.jsonl"), []byte(receipt), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := cliCanary("gemini"); got != "" {
		t.Fatalf("canary = %q, want empty with a successful last run", got)
	}
}
