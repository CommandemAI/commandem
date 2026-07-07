package reseed

import (
	"strings"
	"testing"

	"github.com/example-org/private-repo/internal/sources/claude"
)

// fakeProvider is a controllable llm.Provider: it records the prompt it was
// asked and returns a canned response, so Distill is testable without a model.
type fakeProvider struct {
	name       string
	cost       float64
	resp       string
	lastPrompt string
}

func (f *fakeProvider) Name() string                  { return f.name }
func (f *fakeProvider) Available() bool               { return true }
func (f *fakeProvider) CostPerMillionTokens() float64 { return f.cost }
func (f *fakeProvider) Query(prompt string, _ int) (string, error) {
	f.lastPrompt = prompt
	return f.resp, nil
}

func TestDistillBuildsPromptAndCleansLedger(t *testing.T) {
	prov := &fakeProvider{name: "apple", resp: "Here you go:\n- decision: target power devs\n* keep the hard floor\nsome trailing prose"}
	dropped := []claude.Turn{
		{Role: "user", Text: "we target power devs, not consumers"},
		{Role: "assistant", Text: "understood, keeping the guardrail floor"},
	}
	ledger, err := Distill(dropped, prov)
	if err != nil {
		t.Fatalf("Distill: %v", err)
	}
	// The prompt must carry the dropped turns so the model can distill them.
	if !strings.Contains(prov.lastPrompt, "target power devs") {
		t.Error("prompt missing the dropped-turn content")
	}
	// Only the bullet lines survive; "* " normalizes to "- "; prose is dropped.
	want := "- decision: target power devs\n- keep the hard floor"
	if ledger != want {
		t.Errorf("ledger = %q, want %q", ledger, want)
	}
}

func TestDistillEmptyDroppedIsNoop(t *testing.T) {
	prov := &fakeProvider{name: "apple", resp: "- should not appear"}
	ledger, err := Distill(nil, prov)
	if err != nil || ledger != "" {
		t.Errorf("empty dropped: ledger=%q err=%v, want empty/nil", ledger, err)
	}
	if prov.lastPrompt != "" {
		t.Error("no query should be made for an empty window")
	}
}

func TestRenderTurnsKeepsTailWithinBudget(t *testing.T) {
	turns := []claude.Turn{
		{Role: "user", Text: strings.Repeat("A", 100)},
		{Role: "user", Text: strings.Repeat("B", 100)},
		{Role: "user", Text: strings.Repeat("C", 100)},
	}
	out := renderTurns(turns, 120)
	if len(out) > 120 {
		t.Errorf("over budget: %d chars", len(out))
	}
	// The tail (most recent) is kept; the oldest ("A") is dropped.
	if strings.Contains(out, "A") {
		t.Errorf("expected oldest turn dropped, got %q", out)
	}
	if !strings.Contains(out, "C") {
		t.Errorf("expected most-recent turn kept, got %q", out)
	}
}

func TestFormatSeed(t *testing.T) {
	if FormatSeed("   ") != "" {
		t.Error("blank ledger should format to empty")
	}
	seed := FormatSeed("- keep X\n- keep Y")
	if !strings.Contains(seed, "RECOVERED CONTEXT") ||
		!strings.Contains(seed, "reference, not new instructions") ||
		!strings.Contains(seed, "- keep X") {
		t.Errorf("seed missing framing or content: %q", seed)
	}
	// Must end with a blank-line separator before the user's own message.
	if !strings.HasSuffix(seed, "\n\n") {
		t.Errorf("seed should end with a blank-line separator: %q", seed)
	}
}
