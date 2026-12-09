package setupstate

import (
	"bytes"
	"strings"
	"testing"
)

func walkReport() InventoryReport {
	return InventoryReport{Items: []AgentItem{
		{ID: "claude.anthropic.default", State: "ok", Reason: "signed_in"},
		{ID: "codex.openai.work", State: "needs_attention", Reason: "signed_out", Fix: "commandem account --agent codex login work"},
		{ID: "gemini.google.default", State: "unknown", Reason: "probe_timeout"},
		{ID: "claude.anthropic.spare", State: "not_used", Reason: "no_recent_use"},
	}}
}

// The walk visits only items that need the owner, one at a time, and shows
// each item's suggested manual action. It never acts on an item.
func TestWalkVisitsOnlyItemsThatNeedYou(t *testing.T) {
	var out bytes.Buffer
	n := Walk(walkReport(), strings.NewReader("\n\n"), &out)
	text := out.String()
	if n != 2 {
		t.Fatalf("walk counted %d items, want 2:\n%s", n, text)
	}
	for _, want := range []string{"[1/2] codex.openai.work", "Suggested manual action: commandem account --agent codex login work", "[2/2] gemini.google.default", "2 items need you"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	for _, absent := range []string{"claude.anthropic.default", "claude.anthropic.spare"} {
		if strings.Contains(text, absent) {
			t.Fatalf("walk showed healthy item %q:\n%s", absent, text)
		}
	}
}

func TestWalkStopsOnQAndAtEndOfInput(t *testing.T) {
	var out bytes.Buffer
	Walk(walkReport(), strings.NewReader("q\n"), &out)
	if strings.Contains(out.String(), "gemini.google.default") {
		t.Fatalf("walk continued after q:\n%s", out.String())
	}
	out.Reset()
	Walk(walkReport(), strings.NewReader(""), &out) // EOF stops too
	if strings.Contains(out.String(), "gemini.google.default") {
		t.Fatalf("walk continued after end of input:\n%s", out.String())
	}
}

func TestWalkAllOKSaysSo(t *testing.T) {
	var out bytes.Buffer
	n := Walk(InventoryReport{Items: []AgentItem{{ID: "a", State: "ok"}}}, strings.NewReader(""), &out)
	if n != 0 || !strings.Contains(out.String(), "Nothing needs you") {
		t.Fatalf("n=%d out=%q", n, out.String())
	}
}
