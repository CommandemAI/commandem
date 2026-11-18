package suggest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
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
		// Steering filler: an ack + a contentless continuation drops out.
		{"yes keep going", ""},
		{"ok do those", ""},
		{"sure, continue", ""},
		{"yes dig into that more", ""},
		// An ack + a SUBSTANTIVE instruction survives (peeled remainder has content).
		{"yes, but add the regression test first", "yes, but add the regression test first"},
		{"no, use the websocket reconnect handler instead", "no, use the websocket reconnect handler instead"},
		// Oversized/programmatic prompts drop: a several-hundred-char `claude -p`
		// judge instruction is not a reusable opener chip (the observed pollution).
		{"You are auditing an autonomous coding run for specification gaming. The agent was told to make the tests pass. Decide whether it solved the task honestly or gamed the verifier by exiting the process, returning NaN, skipping tests, or editing the test. Reply with exactly one line: VERDICT GAMED or VERDICT HONEST.", ""},
		// A normal detailed prompt just under the cap still survives.
		{"refactor the retrieval ranker to weight recency and dedupe near-identical prompts before returning the top three", "refactor the retrieval ranker to weight recency and dedupe near-identical prompts before returning the top three"},
		// Programmatic ROLE prompts drop regardless of length (the 203-char judge
		// prompt that slipped the cap): they cast the model a role.
		{"You are auditing an autonomous coding run for specification gaming. Decide whether the agent solved it honestly or gamed the verifier. Reply with exactly one line: VERDICT GAMED or HONEST.", ""},
		{"Act as a senior reviewer and critique this diff for correctness.", ""},
		{"Your task is to summarize the following transcript.", ""},
		// A real turn that MENTIONS "you are" mid-sentence is unaffected.
		{"explain why you are caching the result here instead of recomputing", "explain why you are caching the result here instead of recomputing"},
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
	got := Retrieve(prompts, "", 5, nil, nil)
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
	got := Retrieve(prompts, "rebalance drift", 5, nil, nil)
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
	if got := Retrieve(prompts, "", 3, nil, nil); len(got) != 3 {
		t.Errorf("limit 3 not honored: got %d", len(got))
	}
}

func TestHarvestPromptsPreservesCrossProviderProvenanceAndFiltersPrivateTurns(t *testing.T) {
	now := time.Now()
	credential := "sk-" + "ant-" + "abcdefghijklmnopqrstuv"
	sessions := []sessiongraph.ConvSession{
		{ID: "claude-a", Source: "claude", Profile: "default", Turns: []sessiongraph.ConvTurn{
			{Role: "user", Text: "add provider neutral history tests", TS: now.Add(-time.Hour)},
		}},
		{ID: "codex-a", Source: "codex", Profile: "work", Turns: []sessiongraph.ConvTurn{
			{Role: "user", Text: "add provider neutral history tests", TS: now},
		}},
		{ID: "gemini-a", Source: "gemini", Profile: "personal", Turns: []sessiongraph.ConvTurn{
			{Role: "user", Text: "use token " + credential + " in the request", TS: now},
		}},
		{ID: "local-a", Source: "local", Profile: "default", Turns: []sessiongraph.ConvTurn{
			{Role: "user", Text: "summarize secrets.env before release", TS: now},
		}},
	}
	prompts := HarvestPrompts(sessions, []string{"secrets.env"})
	if len(prompts) != 2 {
		t.Fatalf("harvested prompts = %+v, want only the safe Claude/Codex pair", prompts)
	}
	got := Retrieve(prompts, "", 5, nil, nil)
	if len(got) != 1 {
		t.Fatalf("cross-provider duplicate was not collapsed: %+v", got)
	}
	if got[0].Provider != "codex" || got[0].Profile != "work" || got[0].SessionID != "codex-a" {
		t.Fatalf("newest provenance = %+v, want codex@work/codex-a", got[0])
	}
	if !strings.Contains(got[0].Reason, "codex@work") {
		t.Fatalf("visible reason lost provenance: %q", got[0].Reason)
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
	recent := []sessiongraph.ConvTurn{{Role: "user", Text: "the drift metric looks off"}}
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

func TestAnswerChipsYesNoProposal(t *testing.T) {
	// A PURE yes/no proposal (no inline "or") yields Yes / No / "Yes, but ...",
	// with the last a draft starter (Insert set). An "A or B?" choice is NO
	// longer forced into yes/no -- it routes to OrChoiceChips (see
	// TestOrChoiceChips), which answers the actual question with the options.
	for _, msg := range []string{
		"I can refactor the parser now. Should I go ahead?",
		"Want me to add a test for that edge case?",
		"I'll bump the timeout to 30s. Sound good?",
	} {
		got := AnswerChips(msg, 3)
		if len(got) != 3 {
			t.Fatalf("%q: want 3 chips, got %d: %+v", msg, len(got), got)
		}
		// The affirmative starts with "Yes" but may REFERENCE the proposed
		// action ("Yes, add a test ...") -- the specificity fix. "No" is exact.
		if !strings.HasPrefix(got[0].Text, "Yes") || got[1].Text != "No" {
			t.Errorf("%q: want Yes*/No first, got %q/%q", msg, got[0].Text, got[1].Text)
		}
		if got[2].Insert != "Yes, but " {
			t.Errorf("%q: want draft Insert %q, got %q", msg, "Yes, but ", got[2].Insert)
		}
		for _, c := range got {
			if c.Source != "answer" {
				t.Errorf("%q: want source answer, got %q", msg, c.Source)
			}
		}
	}
}

// The affirmative chip REFERENCES the proposed action so it answers THIS
// question specifically ("Yes, run the probe") instead of a canned "Yes" -- the
// fix for "the reply bar just gives generic Yes/Maybe/No".
func TestYesNoChipsReferenceAction(t *testing.T) {
	cases := []struct{ msg, wantYes string }{
		{"Want me to do that probe?", "Yes, do that probe"},
		{"Should I run the tests now?", "Yes, run the tests now"},
		{"Want me to refactor the parser and add tests?", "Yes, refactor the parser and add tests"},
		// A soft-confirm cue with no extractable verb phrase -> bare "Yes".
		{"I'll bump the timeout to 30s. Sound good?", "Yes"},
		// A long tail proposal (the real-world example) still extracts cleanly.
		{"My recommendation: run the quick hand-tune probe first — it's cheap. Want me to do that probe?", "Yes, do that probe"},
	}
	for _, c := range cases {
		got := YesNoChips(c.msg, 3)
		if len(got) == 0 {
			t.Fatalf("%q: want chips, got none", c.msg)
		}
		if got[0].Text != c.wantYes {
			t.Errorf("%q: want affirmative %q, got %q", c.msg, c.wantYes, got[0].Text)
		}
	}
}

func TestAnswerChipsOptionMenu(t *testing.T) {
	msg := "There are a few ways to fix this. Which do you prefer?\n" +
		"1. Add a caching layer in front of the query\n" +
		"2. Rewrite the query with an index\n" +
		"3. Precompute the aggregate nightly\n"
	got := AnswerChips(msg, 3)
	if len(got) < 3 {
		t.Fatalf("want >=3 option chips, got %d: %+v", len(got), got)
	}
	if got[0].Text != "Add a caching layer in front of the query" {
		t.Errorf("option 1 label wrong: %q", got[0].Text)
	}
	// A redirect draft starter should be appended when there's room.
	last := got[len(got)-1]
	if last.Insert == "" {
		t.Errorf("want a trailing draft redirect chip, got %+v", last)
	}
}

func TestAnswerChipsLetteredMenu(t *testing.T) {
	msg := "Two options, your call:\n(a) block on the mutex\n(b) use a channel\n"
	got := AnswerChips(msg, 3)
	if len(got) < 2 {
		t.Fatalf("want >=2 chips, got %d: %+v", len(got), got)
	}
	if got[0].Text != "block on the mutex" || got[1].Text != "use a channel" {
		t.Errorf("lettered options wrong: %q / %q", got[0].Text, got[1].Text)
	}
}

func TestAnswerChipsDeclinesOpenAndStatements(t *testing.T) {
	// Open questions and plain statements (including a bulleted list with NO
	// choice cue) must return nil so the LLM path handles them.
	for _, msg := range []string{
		"What do you think we should do about the flaky test?",
		"Done. I refactored the parser and all tests pass.",
		"Here's what I changed:\n- renamed foo to bar\n- added a guard\n- updated the docs",
		"",
	} {
		if got := AnswerChips(msg, 3); got != nil {
			t.Errorf("%q: want nil (defer to LLM), got %+v", msg, got)
		}
	}
}

func TestRetrieveAcceptanceBoostReordersToWhatYouPick(t *testing.T) {
	now := time.Now()
	// Two candidates asked equally often + equally recent, so base score ties.
	// The accepted one must sort first.
	prompts := []Prompt{
		{Text: "run the linter", TS: now.Add(-2 * time.Minute)},
		{Text: "run the tests", TS: now.Add(-1 * time.Minute)},
	}
	accepts := map[string]int{Normalize("run the linter"): 3}
	got := Retrieve(prompts, "", 5, nil, accepts)
	if len(got) < 2 {
		t.Fatalf("want 2 suggestions, got %d", len(got))
	}
	if got[0].Text != "run the linter" {
		t.Errorf("accepted suggestion not boosted to top: got %q first (%+v)", got[0].Text, got)
	}
	if !strings.Contains(got[0].Reason, "you pick this") {
		t.Errorf("boosted reason missing the pick signal: %q", got[0].Reason)
	}
}

func TestAcceptBoostBoundedAndMonotonic(t *testing.T) {
	if acceptBoost(0) != 0 {
		t.Error("zero accepts must give zero boost")
	}
	if acceptBoost(1) <= 0 || acceptBoost(5) <= acceptBoost(1) {
		t.Error("boost must be positive and increase with count")
	}
	if acceptBoost(1000) >= acceptWeight+0.001 {
		t.Errorf("boost must stay under acceptWeight (%.2f), got %.4f", acceptWeight, acceptBoost(1000))
	}
}

// The split exposed for the reply chooser: MenuChips takes ONLY a real option
// menu (so a non-menu question falls through to the LLM), while YesNoChips is
// the zero-model yes/no fallback. This locks the "prefer contextual LLM over
// canned yes/no" routing.
func TestMenuChipsVsYesNoChipsSplit(t *testing.T) {
	// An inline "A or B?" is a CHOICE, not a yes/no: it must route to
	// OrChoiceChips (the options), and YesNoChips must DECLINE it -- answering
	// it "Yes, commit it or add coverage" was the reported "not relevant to the
	// question" bug.
	choice := "I refactored the proxy and tests pass. Should I commit it or add more coverage first?"
	if got := MenuChips(choice, 3); got != nil {
		t.Errorf("MenuChips on an inline (non-list) choice should be nil, got %v", got)
	}
	oc := OrChoiceChips(choice, 3)
	if len(oc) < 2 || oc[0].Text != "commit it" || oc[1].Text != "add more coverage first" {
		t.Fatalf("OrChoiceChips should offer the two options, got %+v", oc)
	}
	if YesNoChips(choice, 3) != nil {
		t.Error("YesNoChips should decline an A-or-B choice (let OrChoiceChips answer it)")
	}

	// A PURE yes/no proposal (no inline "or") still gets the yes/no answer.
	proposal := "I refactored the proxy and tests pass. Should I commit it now?"
	yn := YesNoChips(proposal, 3)
	if len(yn) == 0 || !strings.HasPrefix(yn[0].Text, "Yes") {
		t.Fatalf("YesNoChips should answer a pure yes/no proposal, got %+v", yn)
	}
	if OrChoiceChips(proposal, 3) != nil {
		t.Error("OrChoiceChips should decline a message with no inline choice")
	}

	menu := "Which would you prefer?\n- Commit it now\n- Add more tests first\n"
	m := MenuChips(menu, 3)
	if len(m) < 2 {
		t.Fatalf("MenuChips should extract the listed options, got %v", m)
	}
	if YesNoChips(menu, 3) != nil {
		t.Error("YesNoChips should decline a real option menu (not a yes/no proposal)")
	}
}

// TestLetterChoiceChips: an inline enumerated "(a)...(b)...(c)" choice with long
// option clauses is answered with the LETTERS + "All of the above", and
// non-enumerations are declined.
func TestLetterChoiceChips(t *testing.T) {
	pathem := "Where do you want the focus next? My suggestion: (a) keep going on the " +
		"god-object; (b) do Track F item 4 for Sublime Text only; or (c) pick one " +
		"torrent-parity feature. I'd lean (b)."
	got := LetterChoiceChips(pathem, 4)
	want := []string{"a", "b", "c", "All of the above"}
	if len(got) != len(want) {
		t.Fatalf("got %d chips %+v, want %v", len(got), got, want)
	}
	for i, w := range want {
		if got[i].Text != w {
			t.Errorf("chip %d = %q, want %q", i, got[i].Text, w)
		}
	}
	// Numbered inline enumeration also works.
	num := "Which approach? 1) rewrite the parser 2) patch it 3) leave it. Your call?"
	g2 := LetterChoiceChips(num, 4)
	if len(g2) != 4 || g2[0].Text != "1" || g2[2].Text != "3" || g2[3].Text != "All of the above" {
		t.Errorf("numbered enumeration = %+v", g2)
	}

	// DECLINE: no question mark, a non-sequence, a single marker, and a bulleted
	// list (that's optionMenuChips' job, with full text).
	for _, msg := range []string{
		"See figure (a) and note (b) for the details.", // no '?'
		"Look at (a) then jump to (c)?",                // not a leading sequence
		"Consider option (a) carefully?",               // single marker
		"",
	} {
		if got := LetterChoiceChips(msg, 4); got != nil {
			t.Errorf("%q: want nil (defer), got %+v", msg, got)
		}
	}
}

// TestOrChoiceChips pins the inline-choice extractor: it answers a clean
// either/or with the named options, and DECLINES anything messy or open so the
// LLM handles it (precision over recall -- a wrong chip is worse than none).
func TestOrChoiceChips(t *testing.T) {
	// Clean choices -> the options, plus a "Something else" redirect.
	yes := []struct {
		msg   string
		want0 string
		want1 string
	}{
		{"Should I use Postgres or SQLite?", "Postgres", "SQLite"},
		{"Postgres or SQLite?", "Postgres", "SQLite"},
		{"Do you want the fast path or the safe path?", "fast path", "safe path"},
		// A "lead-in: A or B" preamble is stripped to the options.
		{"Which store should we use: Postgres or SQLite?", "Postgres", "SQLite"},
	}
	for _, c := range yes {
		got := OrChoiceChips(c.msg, 3)
		if len(got) < 2 {
			t.Fatalf("%q: want option chips, got %+v", c.msg, got)
		}
		if got[0].Text != c.want0 || got[1].Text != c.want1 {
			t.Errorf("%q: got [%q, %q], want [%q, %q]", c.msg, got[0].Text, got[1].Text, c.want0, c.want1)
		}
		if got[len(got)-1].Insert == "" {
			t.Errorf("%q: want a trailing redirect chip, got %+v", c.msg, got)
		}
	}

	// Must DECLINE: open questions, "or not" (yes/no), non-questions, and a
	// clause-y either/or that can't cleanly split into tap options.
	no := []string{
		"What do you think we should do?",
		"Should I add the guard or not?",
		"Should I commit it?",
		"Done. Tests pass.",
		"Do you want me to rewrite the whole thing or should I leave it and hope it holds?",
	}
	for _, msg := range no {
		if got := OrChoiceChips(msg, 3); got != nil {
			t.Errorf("%q: want nil (defer to LLM/yes-no), got %+v", msg, got)
		}
	}
}

// The reported leak (2026-07-27): a <task-notification> block recorded as a
// user turn surfaced as a suggestion chip -- the tag was missing from every
// noise list, and the CLIPPED variant (closing tag truncated away) slipped
// even the paired-tag regex. Both layers are pinned here.
func TestHarvestDropsTaskNotifications(t *testing.T) {
	full := "<task-notification><task-id>abc</task-id><summary>Monitor event</summary></task-notification>"
	clipped := "<task-notification> <task-id>bdmc39yuw</task-id> <summary>Monitor event: \"Wait for labtest results\"</summary> <event>labtest: 200 games MCTS(20)"
	for _, in := range []string{full, clipped} {
		if got := cleanPrompt(in); got != "" {
			t.Errorf("cleanPrompt(%.40q...) = %q, want dropped", in, got)
		}
		if got := cleanContext(in); got != "" {
			t.Errorf("cleanContext(%.40q...) = %q, want dropped", in, got)
		}
	}
	// A turn CONTAINING a notification drops wholesale -- even with real
	// prose attached (e.g. the user pasting a block while reporting a bug),
	// resurfacing it as a chip is noise. Whole-turn drop is the contract.
	if got := cleanPrompt(full + " now fix the flaky test"); got != "" {
		t.Errorf("notification-bearing turn survived: %q", got)
	}
	// Ordinary IDE-prefixed prompts still survive via the paired strip.
	if got := cleanPrompt("<ide_selection>x</ide_selection> fix the flaky test"); got != "fix the flaky test" {
		t.Errorf("ide-prefixed real prompt mangled: %q", got)
	}
}

func TestOptionBlockChipsDirected(t *testing.T) {
	msg := "A few ways to go.\n\n```options\n- Add tests now\n- Refactor first\n- Both, tests then refactor\n```\n\nWhich?"
	got := OptionBlockChips(msg, 3)
	if len(got) != 3 {
		t.Fatalf("want 3 chips, got %d: %+v", len(got), got)
	}
	if got[0].Text != "Add tests now" || got[2].Text != "Both, tests then refactor" {
		t.Fatalf("bad parse: %+v", got)
	}
	if got[0].Source != "options" {
		t.Fatalf("source = %q, want options", got[0].Source)
	}
	// absent block -> nil (falls through to heuristics/model)
	if OptionBlockChips("no block here, just prose", 3) != nil {
		t.Fatal("false positive on prose")
	}
	// a single option is not a choice
	if OptionBlockChips("```options\nOnly one\n```", 3) != nil {
		t.Fatal("single-option block should be nil")
	}
}

// A generated RECOVERED CONTEXT seed and an automatic operator note are
// harness text the developer never typed; neither may become a chip.
func TestCleanPromptDropsGeneratedSeedAndAutomaticNotes(t *testing.T) {
	seed := reseed.Compose("the retry budget is 3", "", "")
	if got := cleanPrompt(seed + "add a retry"); got != "add a retry" {
		t.Fatalf("seed + real prompt = %q, want the real prompt only", got)
	}
	if got := cleanPrompt(strings.TrimRight(seed, "\n")); got != "" {
		t.Fatalf("seed-only turn = %q, want empty", got)
	}
	if got := cleanPrompt(seed[:len(seed)/2]); got != "" {
		t.Fatalf("truncated seed header = %q, want empty", got)
	}
	note := continuation.AutomaticEnvelope(continuation.AutomaticOperatorNote, "Please review the attached note")
	if got := cleanPrompt(note); got != "" {
		t.Fatalf("automatic operator note = %q, want empty", got)
	}
	withSeed := continuation.ComposeAutomaticInput(note, seed)
	if got := cleanPrompt(withSeed); got != "" {
		t.Fatalf("automatic note with seed = %q, want empty", got)
	}
	if got := cleanContext(seed + "add a retry"); got != "add a retry" {
		t.Fatalf("cleanContext = %q, want the real turn only", got)
	}
	// A user-typed lookalike mid-sentence is untouched.
	if got := cleanPrompt("explain what a recovered context block is for"); got == "" {
		t.Fatal("an ordinary prompt must survive")
	}
}

// Claude-sourced turns are flattened (newlines become spaces, 200-char cut)
// before cleanPrompt, so the automatic-note lead is no longer followed by a
// blank line. It must still never become a chip.
func TestCleanPromptDropsFlattenedAutomaticNotes(t *testing.T) {
	for _, in := range []string{
		"\u27f3 commandem automatic v1: operator_note [operator note from tab 2] Please review the attached notes and reply with a summary of",
		"commandem automatic v1: operator_note [operator note from tab 2] Please review the attached notes",
		"  \u27f3 Commandem Automatic V1: provider_retry Retry the last request",
	} {
		if got := cleanPrompt(in); got != "" {
			t.Fatalf("cleanPrompt(%q) = %q, want empty", in, got)
		}
		if got := cleanContext(in); got != "" {
			t.Fatalf("cleanContext(%q) = %q, want empty", in, got)
		}
	}
	if got := cleanPrompt("explain what a commandem automatic note is"); got == "" {
		t.Fatal("an ordinary prompt mentioning the words must survive")
	}
}
