package reseed

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// fixture transcript: two compact summaries (the LATEST must win), real turns
// after, plus noise lines. The summary-line shape matches the live wire (type
// "user" + isCompactSummary + string content).
const contFixture = `{"type":"user","uuid":"u1","timestamp":"2026-07-01T10:00:00Z","message":{"role":"user","content":"original ask"}}
{"type":"user","isCompactSummary":true,"uuid":"s1","timestamp":"2026-07-01T11:00:00Z","message":{"role":"user","content":"FIRST SUMMARY: early state"}}
{"type":"assistant","uuid":"a1","timestamp":"2026-07-01T11:01:00Z","message":{"role":"assistant","content":[{"type":"text","text":"did a thing"}]}}
{"type":"user","isCompactSummary":true,"uuid":"s2","timestamp":"2026-07-02T09:00:00Z","message":{"role":"user","content":"LATEST SUMMARY: the design phase is mid-flight; next step is the token layer"}}
{"type":"user","uuid":"u2","timestamp":"2026-07-02T09:05:00Z","message":{"role":"user","content":"keep going on the token layer"}}
{"type":"assistant","uuid":"a2","timestamp":"2026-07-02T09:06:00Z","message":{"role":"assistant","content":[{"type":"text","text":"token layer scaffolded; tests pending"}]}}
`

func writeContFixture(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "sess.jsonl")
	if err := os.WriteFile(p, []byte(contFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestContinuationSeedComposes(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // isolate the ledger store
	p := writeContFixture(t)

	seed := ContinuationSeed("abcdef1234567890", p)
	if seed == "" {
		t.Fatal("expected a seed from a transcript with summaries + turns")
	}
	if !strings.Contains(seed, "CONTINUING FROM PREVIOUS SESSION abcdef12") {
		t.Errorf("header missing/short-id wrong:\n%s", seed)
	}
	if !strings.Contains(seed, "LATEST SUMMARY") || strings.Contains(seed, "FIRST SUMMARY") {
		t.Errorf("must carry the NEWEST compact summary only:\n%s", seed)
	}
	if !strings.Contains(seed, "Final exchanges") || !strings.Contains(seed, "token layer scaffolded") {
		t.Errorf("final exchanges missing:\n%s", seed)
	}
	if !strings.Contains(seed, "END CARRIED CONTEXT") {
		t.Errorf("footer missing:\n%s", seed)
	}
	if len(seed) > contTotalCap+200 {
		t.Errorf("seed exceeds cap: %d chars", len(seed))
	}
}

func TestContinuationSeedLedger(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := writeContFixture(t)
	id := "cafe0000dead0000"

	// A VALID ledger is carried.
	ledgerPath := support.Path("reseed", id+".md")
	if err := os.MkdirAll(filepath.Dir(ledgerPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ledgerPath, []byte("- the API uses bearer tokens\n- tests live in /tests"), 0o644); err != nil {
		t.Fatal(err)
	}
	if seed := ContinuationSeed(id, p); !strings.Contains(seed, "bearer tokens") {
		t.Errorf("valid ledger not carried:\n%s", seed)
	}

	// A PROMPT-ECHO ledger (the failed-distillation bug observed live) is
	// rejected, never carried.
	echo := "- decisions made and constraints stated (by the user especially)\n- the active task and its acceptance criteria"
	if err := os.WriteFile(ledgerPath, []byte(echo), 0o644); err != nil {
		t.Fatal(err)
	}
	if seed := ContinuationSeed(id, p); strings.Contains(seed, "acceptance criteria") {
		t.Errorf("prompt-echo ledger must be rejected:\n%s", seed)
	}
}

func TestContinuationSeedEmptyTranscript(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "empty.jsonl")
	if err := os.WriteFile(p, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if seed := ContinuationSeed("id", p); seed != "" {
		t.Errorf("empty transcript should yield no seed, got:\n%s", seed)
	}
}

func TestCleanLedgerRejectsPromptEcho(t *testing.T) {
	echo := "- decisions made and constraints stated (by the user especially)\n- open TODOs and unresolved questions"
	if got := cleanLedger(echo); got != "" {
		t.Errorf("cleanLedger must reject a prompt echo, got %q", got)
	}
	if got := cleanLedger("- real fact one\n- real fact two"); got == "" {
		t.Error("cleanLedger must keep real facts")
	}
}

// The echo guard must not depend on the model's capitalization or markdown:
// the audit found five "**Decisions made and constraints stated**:" lines kept.
func TestCleanLedgerRejectsCapitalizedPromptEcho(t *testing.T) {
	echo := "- **Decisions made and constraints stated**: the user wants X"
	if got := cleanLedger(echo); got != "" {
		t.Errorf("cleanLedger must reject a capitalized prompt echo, got %q", got)
	}
}
