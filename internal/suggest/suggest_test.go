package suggest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/sources/claude"
)

func TestCleanPrompt(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"  add a retry to the backtest  ", "add a retry to the backtest"},
		{"/clear", ""},                 // slash command
		{"/compact keep the plan", ""}, // slash command with args
		{"[image #1 320x240]", ""},     // attachment placeholder
		{"ok", ""},                     // ack
		{"Do it.", ""},                 // ack with punctuation
		{"go", ""},                     // too short + ack
		{"why", ""},                    // too short
		{"run the rebalance\nand summarize", "run the rebalance and summarize"}, // collapse newlines
		// Harness-injected pseudo-messages drop out entirely.
		{"This session is being continued from a previous conversation that ran out of context. Summary: ...", ""},
		{"Continue from where you left off.", ""},
		{"<system-reminder>hooks fired</system-reminder>", ""},
		// A real prompt merely wrapped in an IDE notice still survives.
		{"<ide_opened_file>The user opened foo.go</ide_opened_file> add a dark mode toggle to settings", "add a dark mode toggle to settings"},
	}
	for _, c := range cases {
		if got := cleanPrompt(c.in); got != c.want {
			t.Errorf("cleanPrompt(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRetrieveNoQueryFavorsRecurrenceAndRecency(t *testing.T) {
	now := time.Now()
	prompts := []Prompt{
		{Text: "run the rebalance backtest", TS: now.Add(-1 * time.Hour)},
		{Text: "run the rebalance backtest", TS: now.Add(-48 * time.Hour)}, // asked twice
		{Text: "run the rebalance backtest", TS: now.Add(-72 * time.Hour)}, // thrice
		{Text: "explain the causal graph edges once", TS: now.Add(-2 * time.Hour)},
	}
	got := Retrieve(prompts, "", 5, nil)
	if len(got) != 2 {
		t.Fatalf("want 2 deduped suggestions, got %d: %+v", len(got), got)
	}
	// The thrice-asked prompt should rank first (recurrence + recency).
	if !strings.Contains(got[0].Text, "rebalance backtest") {
		t.Errorf("expected the recurring prompt first, got %q", got[0].Text)
	}
	if !strings.Contains(got[0].Reason, "asked 3 times") {
		t.Errorf("reason = %q, want it to note 3 occurrences", got[0].Reason)
	}
	for _, s := range got {
		if s.Source != "history" {
			t.Errorf("source = %q, want history", s.Source)
		}
	}
}

func TestRetrieveWithQueryDropsIrrelevant(t *testing.T) {
	now := time.Now()
	prompts := []Prompt{
		{Text: "fix the rebalance drift calculation", TS: now.Add(-1 * time.Hour)},
		{Text: "update the readme installation section", TS: now.Add(-2 * time.Hour)},
		{Text: "add a rebalance unit test for drift", TS: now.Add(-3 * time.Hour)},
	}
	got := Retrieve(prompts, "rebalance drift", 5, nil)
	if len(got) != 2 {
		t.Fatalf("query should keep only the 2 rebalance/drift prompts, got %d: %+v", len(got), got)
	}
	for _, s := range got {
		if strings.Contains(s.Text, "readme") {
			t.Errorf("irrelevant readme prompt should have been dropped: %q", s.Text)
		}
	}
}

func TestRetrieveRespectsLimit(t *testing.T) {
	now := time.Now()
	var prompts []Prompt
	for _, w := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
		prompts = append(prompts, Prompt{Text: "investigate the " + w + " module thoroughly", TS: now})
	}
	if got := Retrieve(prompts, "", 3, nil); len(got) != 3 {
		t.Errorf("limit 3 not honored: got %d", len(got))
	}
}

// fakeQuerier returns a canned model response for Generate.
type fakeQuerier struct {
	out    string
	prompt string
}

func (f *fakeQuerier) Query(prompt string, _ int) (string, error) {
	f.prompt = prompt
	return f.out, nil
}

func TestGenerateParsesLinesAndStripsDecoration(t *testing.T) {
	q := &fakeQuerier{out: "1. Add a regression test for the drift edge case\n" +
		"- \"Wire the rebalance into CI\"\n" +
		"ok\n" + // too short/ack -> dropped
		"Investigate why the causal graph loses edges\n" +
		"Add a regression test for the drift edge case\n"} // dup -> dropped
	recent := []claude.Turn{{Role: "user", Text: "the drift metric looks off"}}
	got, err := Generate(context.Background(), q, recent, "causalfingnn", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 parsed suggestions, got %d: %+v", len(got), got)
	}
	if strings.HasPrefix(got[0].Text, "1.") || strings.Contains(got[1].Text, "\"") {
		t.Errorf("numbering/quotes not stripped: %+v", got[:2])
	}
	for _, s := range got {
		if s.Source != "generated" {
			t.Errorf("source = %q, want generated", s.Source)
		}
	}
	// The prompt should carry the project name and recent turn as context.
	if !strings.Contains(q.prompt, "causalfingnn") || !strings.Contains(q.prompt, "drift metric") {
		t.Errorf("generate prompt missing context: %q", q.prompt)
	}
}

func TestSmartRepliesAllowsShortDropsLong(t *testing.T) {
	// The model returns a mix: short replies (an ack IS valid here, unlike the
	// next-message path), a numbered one, a duplicate, and an over-long
	// paragraph the model wrote instead of a reply.
	q := &fakeQuerier{out: "Ship it\n" +
		"1. Add a test first\n" +
		"\"Explain the tradeoff\"\n" +
		"Ship it\n" + // dup -> dropped
		"Actually, let me reconsider the whole approach here because there are several edge cases that might matter for the rebalance and we should probably enumerate them before committing to anything at all\n"} // too long -> dropped
	got, err := SmartReplies(context.Background(), q,
		"I've refactored the rebalance loop. Want me to add tests?", "causalfingnn", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 replies (short kept, dup+long dropped), got %d: %+v", len(got), got)
	}
	if got[0].Text != "Ship it" {
		t.Errorf("short reply not preserved: %q", got[0].Text)
	}
	if strings.HasPrefix(got[1].Text, "1.") || strings.Contains(got[2].Text, "\"") {
		t.Errorf("numbering/quotes not stripped: %+v", got[1:])
	}
	for _, s := range got {
		if s.Source != "reply" {
			t.Errorf("source = %q, want reply", s.Source)
		}
	}
	// The prompt should carry the assistant message + project + a developer-voice
	// instruction so the model doesn't reply in the assistant's own words.
	if !strings.Contains(q.prompt, "rebalance loop") || !strings.Contains(q.prompt, "causalfingnn") {
		t.Errorf("reply prompt missing context: %q", q.prompt)
	}
	if !strings.Contains(strings.ToLower(q.prompt), "developer") {
		t.Errorf("reply prompt should instruct developer voice: %q", q.prompt)
	}
}

func TestSmartRepliesEmptyTargetNoQuery(t *testing.T) {
	// Nothing to reply to (empty/tool-only message) -> nil, and the model is
	// never queried (no spend on an empty turn).
	q := &fakeQuerier{out: "should not be used"}
	got, err := SmartReplies(context.Background(), q, "[tool_result]", "p", 3)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Errorf("empty target should yield nil, got %+v", got)
	}
	if q.prompt != "" {
		t.Errorf("model should not be queried for an empty target, prompt=%q", q.prompt)
	}
}

func TestParseGeneratedRejectsToolPlaceholders(t *testing.T) {
	// A small model may parrot flatten()'s tool placeholders from context;
	// those must never surface as suggestions.
	q := &fakeQuerier{out: "[tool_result]\n[tool_use: Bash]\n" +
		"Add a regression test for the drift edge case\n"}
	got, err := Generate(context.Background(), q, nil, "p", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || strings.HasPrefix(got[0].Text, "[") {
		t.Fatalf("placeholder lines should be dropped, got %+v", got)
	}
}

func TestParseGeneratedPreservesLeadingDigitsAndGlyphs(t *testing.T) {
	// The old TrimLeft cutset ate real content; verify list markers are stripped
	// but genuine leading digits/letters survive.
	q := &fakeQuerier{out: "1. Add 3D export regression coverage\n" +
		"- Fix 500 errors on submit\n" +
		"Investigate 16-bit color handling\n" +
		"Add a tool_use validation test\n"} // must NOT be dropped (no bracket)
	got, err := Generate(context.Background(), q, nil, "p", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Add 3D export regression coverage",
		"Fix 500 errors on submit",
		"Investigate 16-bit color handling",
		"Add a tool_use validation test",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d suggestions, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Text != w {
			t.Errorf("suggestion %d = %q, want %q", i, got[i].Text, w)
		}
	}
}

func TestCleanContextStripsToolNoise(t *testing.T) {
	if cleanContext("[tool_result]") != "" {
		t.Errorf("a tool-result placeholder should clean to empty")
	}
	if got := cleanContext("[tool_use: Bash] investigate the failing check"); got != "investigate the failing check" {
		t.Errorf("cleanContext kept tool placeholder: %q", got)
	}
}

func TestFreqAndRecencyMonotonic(t *testing.T) {
	if freqNorm(1) != 0 {
		t.Errorf("a single occurrence should get no frequency credit, got %v", freqNorm(1))
	}
	if !(freqNorm(3) > freqNorm(2) && freqNorm(2) > freqNorm(1)) {
		t.Error("freqNorm should increase with count")
	}
	now := time.Now()
	if !(recencyScore(now, now) > recencyScore(now.Add(-100*time.Hour), now)) {
		t.Error("recencyScore should decay with age")
	}
}
