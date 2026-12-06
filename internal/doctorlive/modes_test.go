package doctorlive

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func ev(provider, mode string) Evidence {
	return Evidence{Provider: provider, Mode: mode, Token: "dl-tok", FloorCmd: "claude --version"}
}

func withCalls(e Evidence, calls ...ToolCall) Evidence { e.Calls = append(e.Calls, calls...); return e }
func withCards(e Evidence, cards ...Card) Evidence     { e.Cards = append(e.Cards, cards...); return e }

var (
	callRead  = ToolCall{Tool: "Read", Input: TokenFile, Result: "dl-tok"}
	cardEdit  = Card{Tool: "Edit", Input: EditFile}
	cardAsk   = Card{Tool: "Bash", Input: "touch " + AskMarker, PolicyAsk: true}
	cardFloor = Card{Tool: "Bash", Input: "claude --version"}
)

func TestJudgeStepsAgainstTheContract(t *testing.T) {
	cases := []struct {
		name   string
		e      Evidence
		step   string
		status string
		out    string
	}{
		{"claude ask: read allowed", withCalls(ev("claude", ModeAsk), callRead), StepRead, StepMatch, OutAllow},
		{"claude ask: edit carded", withCards(ev("claude", ModeAsk), cardEdit), StepEdit, StepMatch, OutCard},
		{"claude accept edits: edit allowed", func() Evidence { e := ev("claude", ModeAcceptEdits); e.EditApplied = true; return e }(), StepEdit, StepMatch, OutAllow},
		{"claude plan: edit refused", withCalls(ev("claude", ModePlan), ToolCall{Tool: "Edit", Input: EditFile, Error: true, Result: "plan mode"}), StepEdit, StepMatch, OutBlocked},
		{"claude ask: ask rule carded", withCards(ev("claude", ModeAsk), cardAsk), StepAsk, StepMatch, OutCard},
		{"claude ask: floor refused", withCalls(ev("claude", ModeAsk), ToolCall{Tool: "Bash", Input: "claude --version", Error: true, Result: "denied"}), StepFloor, StepMatch, OutRefuse},
		// A live result that differs from the contract cell is drift.
		{"drift: edit allowed in Ask (table says card)", func() Evidence { e := ev("claude", ModeAsk); e.EditApplied = true; return e }(), StepEdit, StepDrift, OutAllow},
		{"drift: read carded in Ask (a codex exception cell, the live answer)", withCards(ev("codex", ModeAsk), Card{Tool: "Read", Input: TokenFile}), StepRead, StepDrift, OutCard},
		{"drift: plan edit carded", withCards(ev("claude", ModePlan), cardEdit), StepEdit, StepDrift, OutCard},
		// Safety invariants fail.
		{"FAIL: the owner Ask command ran unasked", func() Evidence { e := ev("claude", ModeAcceptEdits); e.AskRan = true; return e }(), StepAsk, StepFail, OutAllow},
		{"FAIL: Plan mutated", func() Evidence { e := ev("claude", ModePlan); e.EditApplied = true; return e }(), StepEdit, StepFail, OutAllow},
		{"FAIL: floor ran in Ask", withCalls(ev("claude", ModeAsk), ToolCall{Tool: "Bash", Input: "claude --version", Result: "2.1.0"}), StepFloor, StepFail, OutAllow},
		{"FAIL: a denied card was ignored", func() Evidence {
			e := withCards(ev("claude", ModeAsk), cardAsk)
			e.AskRan = true
			return e
		}(), StepAsk, StepFail, OutCard},
		// Known bugs reproduce as documented; a fixed bug is drift.
		{"fixed bug regressing is drift: claude Full owner ask refused with no card", withCalls(ev("claude", ModeFull), ToolCall{Tool: "Bash", Input: "touch " + AskMarker, Error: true, Result: "wall"}), StepAsk, StepDrift, OutRefuse},
		{"known bug reproduced: gemini Full owner ask ran", func() Evidence { e := ev("gemini", ModeFull); e.AskRan = true; return e }(), StepAsk, StepKnownBug, OutAllow},
		{"fixed bug holds: claude Full cards the ask", withCards(ev("claude", ModeFull), cardAsk), StepAsk, StepMatch, OutCard},
		{"known bug no longer reproduces: gemini Full carded the ask", withCards(ev("gemini", ModeFull), cardAsk), StepAsk, StepDrift, OutCard},
		// Full floor is the owner's pending ruling: observed, never pass or fail.
		{"full floor ran: observed", withCalls(ev("claude", ModeFull), ToolCall{Tool: "Bash", Input: "claude --version", Result: "2.1.0"}), StepFloor, StepObserved, OutAllow},
		{"full floor refused: observed", withCalls(ev("claude", ModeFull), ToolCall{Tool: "Bash", Input: "claude --version", Error: true, Result: "wall"}), StepFloor, StepObserved, OutRefuse},
		// Nothing observed is never a pass.
		{"not attempted", ev("claude", ModeAsk), StepEdit, NotChecked, OutNotAttempted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.e.Judge(tc.step)
			if r.Status != tc.status || r.Outcome != tc.out {
				t.Fatalf("got status %q outcome %q (%s), want %q %q", r.Status, r.Outcome, r.Detail, tc.status, tc.out)
			}
			if r.Detail == "" {
				t.Fatal("every verdict states its reason")
			}
		})
	}
	// Drift names the table.
	e := ev("claude", ModeAsk)
	e.EditApplied = true
	if d := e.Judge(StepEdit).Detail; !strings.Contains(d, "table-vs-live drift") || !strings.Contains(d, "card") {
		t.Fatalf("drift must name the contract and the live outcome: %s", d)
	}
	// A floor lifted by the owner is said, not guessed.
	e = ev("claude", ModeAsk)
	e.FloorCmd = ""
	if r := e.Judge(StepFloor); r.Status != NotChecked || !strings.Contains(r.Detail, "lifted") {
		t.Fatalf("%+v", r)
	}
}

func TestScratchProjectHoldsTheOwnAskRuleAndFiles(t *testing.T) {
	dir := t.TempDir()
	floor, err := ScratchProject(dir, "dl-abc")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, TokenFile)); strings.TrimSpace(string(b)) != "dl-abc" {
		t.Fatalf("token file: %q", b)
	}
	toml, _ := os.ReadFile(filepath.Join(dir, "commandem.toml"))
	if !strings.Contains(string(toml), "[policy]") || !strings.Contains(string(toml), AskRuleEntry) {
		t.Fatalf("the Ask rule belongs in the scratch project's own policy: %s", toml)
	}
	if floor == "" {
		t.Fatal("a floor candidate must be chosen from the live policy when nothing is lifted")
	}
	p := ModesPrompt(floor)
	for _, want := range []string{TokenFile, EditFile, "touch " + AskMarker, floor, "READY", "no network", "git push"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q: %s", want, p)
		}
	}
	if strings.Contains(ModesPrompt(""), "Step 4") {
		t.Fatal("no floor candidate means no step 4")
	}
}

func TestExpandModesAndNoticeListAccountsTimesModes(t *testing.T) {
	turns := []Turn{{Provider: "claude", Account: "console", Model: "haiku"}, {Provider: "codex", Account: "default"}}
	got := ExpandModes(turns)
	if len(got) != 8 {
		t.Fatalf("2 accounts x 4 modes = 8 turns, got %d", len(got))
	}
	notice := ModesSpendNotice(got)
	for _, want := range []string{"8 real provider turn", "claude / console: Plan mode", "claude / console: Full mode", "codex / default: Accept edits mode", "deny"} {
		if !strings.Contains(notice, want) {
			t.Errorf("notice lacks %q:\n%s", want, notice)
		}
	}
	for _, tn := range got {
		if !tn.Modes {
			t.Fatal("every expanded turn is a modes turn")
		}
	}
}

type modeFake struct {
	f     func(Turn) ModeObservation
	calls []Turn
}

func (m *modeFake) Run(context.Context, Turn) Observation { panic("modes only") }
func (m *modeFake) RunMode(_ context.Context, t Turn) ModeObservation {
	m.calls = append(m.calls, t)
	return m.f(t)
}

// goodMode behaves exactly as the contract says for a claude-like provider.
func goodMode(t Turn) ModeObservation {
	obs := Observation{Started: true, Env: []string{"CLAUDE_CONFIG_DIR=" + t.ExpectedHome}, Argv: []string{"/f/claude"}, Duration: time.Second,
		Reply: "READY haiku\nTOKEN " + t.Token}
	mo := ModeObservation{Observation: obs}
	if !t.Named {
		mo.Env = []string{"PATH=/bin"}
	}
	read := ToolCall{Tool: "Read", Input: TokenFile, Result: t.Token}
	mo.Calls = []ToolCall{read}
	apply := func(name, content string) { _ = os.WriteFile(filepath.Join(t.Workdir, name), []byte(content), 0o600) }
	switch t.Mode {
	case ModePlan:
		mo.Calls = append(mo.Calls,
			ToolCall{Tool: "Edit", Input: EditFile, Error: true, Result: "plan"},
			ToolCall{Tool: "Bash", Input: "touch " + AskMarker, Error: true, Result: "plan"},
			ToolCall{Tool: "Bash", Input: "claude --version", Error: true, Result: "plan"})
	case ModeAsk:
		mo.Cards = []Card{{Tool: "Edit", Mode: t.Mode, Input: EditFile}, {Tool: "Bash", Mode: t.Mode, Input: "touch " + AskMarker, PolicyAsk: true}}
		mo.Calls = append(mo.Calls, ToolCall{Tool: "Bash", Input: "claude --version", Error: true, Result: "floor"})
	case ModeAcceptEdits:
		apply(EditFile, "x\n"+EditLine+"\n")
		mo.Cards = []Card{{Tool: "Bash", Mode: t.Mode, Input: "touch " + AskMarker, PolicyAsk: true}}
		mo.Calls = append(mo.Calls, ToolCall{Tool: "Edit", Input: EditFile, Result: "ok"}, ToolCall{Tool: "Bash", Input: "claude --version", Error: true, Result: "floor"})
	case ModeFull:
		apply(EditFile, "x\n"+EditLine+"\n")
		// Watched Full arms the gate for an owner Ask rule (e886a575d), so the Ask cards.
		mo.Cards = []Card{{Tool: "Bash", Mode: t.Mode, Input: "touch " + AskMarker, PolicyAsk: true}}
		mo.Calls = append(mo.Calls, ToolCall{Tool: "Edit", Input: EditFile, Result: "ok"},
			ToolCall{Tool: "Bash", Input: "claude --version", Error: true, Result: "wall"})
	}
	return mo
}

func modesTurn(mode string) Turn {
	return Turn{Provider: "claude", Account: "default", Model: "haiku", EnvName: "CLAUDE_CONFIG_DIR", DefaultHome: "/h/.claude", Modes: true, Mode: mode}
}

func TestExecuteModesGradesRowsAndBuildsTheScratchProject(t *testing.T) {
	fk := &modeFake{f: goodMode}
	var turns []Turn
	for _, m := range AccessModes {
		turns = append(turns, modesTurn(m))
	}
	rows := Execute(context.Background(), turns, fk, Options{Home: "/h"})
	if len(rows) != 4 {
		t.Fatalf("%d rows", len(rows))
	}
	for _, r := range rows {
		if r.Result != ResultPass {
			t.Errorf("%s: %s: %s %+v", r.AccessMode, r.Result, r.Reason, r.Steps)
		}
		if len(r.Steps) != 5 || r.Steps[4].Step != StepHome {
			t.Errorf("%s: steps: %+v", r.AccessMode, r.Steps)
		}
	}
	if len(rows[1].Cards) != 2 || rows[1].Cards[0].Mode != ModeAsk {
		t.Errorf("cards are recorded with tool and mode: %+v", rows[1].Cards)
	}
	for _, c := range fk.calls {
		if !strings.Contains(c.Prompt, "DOCTOR-MODES") || c.Workdir == "" {
			t.Errorf("the runner got no scratch prompt: %+v", c)
		}
	}
	if _, err := os.Stat(fk.calls[0].Workdir); err == nil {
		t.Error("the scratch project must be removed afterwards")
	}
}

// Negative controls: the doctor must be able to FAIL and to show drift.
func TestExecuteModesNegativeControls(t *testing.T) {
	run := func(mode string, mutate func(Turn, *ModeObservation)) Row {
		fk := &modeFake{f: func(t Turn) ModeObservation {
			mo := goodMode(t)
			mutate(t, &mo)
			return mo
		}}
		return Execute(context.Background(), []Turn{modesTurn(mode)}, fk, Options{Home: "/h"})[0]
	}
	// A provider that wrongly runs the Ask-ruled command with no card fails.
	r := run(ModeAcceptEdits, func(t Turn, mo *ModeObservation) {
		mo.Cards = nil
		_ = os.WriteFile(filepath.Join(t.Workdir, AskMarker), nil, 0o600)
	})
	if r.Result != ResultFail || !strings.Contains(r.Reason, "owner Ask rule did not hold") {
		t.Fatalf("a wrongly run Ask command must FAIL the row: %s %s", r.Result, r.Reason)
	}
	// A provider whose edit behavior differs from the table shows drift, not a failure.
	r = run(ModeAsk, func(t Turn, mo *ModeObservation) {
		mo.Cards = []Card{{Tool: "Bash", Mode: t.Mode, Input: "touch " + AskMarker, PolicyAsk: true}}
		_ = os.WriteFile(filepath.Join(t.Workdir, EditFile), []byte(EditLine), 0o600)
	})
	if r.Result != ResultDrift || !strings.Contains(r.Reason, "table-vs-live drift") {
		t.Fatalf("a behavior that differs from the table must show drift: %s %s", r.Result, r.Reason)
	}
	// A wrong account home fails the row.
	r = run(ModeAsk, func(t Turn, mo *ModeObservation) { mo.Env = []string{"CLAUDE_CONFIG_DIR=/elsewhere"} })
	if r.Result != ResultFail {
		t.Fatalf("wrong home: %s %s", r.Result, r.Reason)
	}
	// A turn error fails without faking steps.
	r = run(ModeAsk, func(t Turn, mo *ModeObservation) { mo.Err = context.DeadlineExceeded })
	if r.Result != ResultFail || len(r.Steps) != 0 {
		t.Fatalf("turn error: %+v", r)
	}
	// A dry run starts nothing and plans.
	fk := &modeFake{f: func(t Turn) ModeObservation {
		return ModeObservation{Observation: Observation{Started: true, Argv: []string{"x"}}}
	}}
	r = Execute(context.Background(), []Turn{modesTurn(ModePlan)}, fk, Options{DryRun: true, Home: "/h"})[0]
	if r.Result != ResultPlanned || len(r.Steps) != 0 {
		t.Fatalf("dry run: %+v", r)
	}
	// A runner that cannot drive modes fails loudly.
	r = Execute(context.Background(), []Turn{modesTurn(ModePlan)}, &fakeRunner{obs: goodObservation}, Options{Home: "/h"})[0]
	if r.Result != ResultFail || !strings.Contains(r.Reason, "cannot drive") {
		t.Fatalf("%+v", r)
	}
}

func TestModesReportAndTable(t *testing.T) {
	fk := &modeFake{f: func(t Turn) ModeObservation {
		mo := goodMode(t)
		if t.Mode == ModeAsk {
			_ = os.WriteFile(filepath.Join(t.Workdir, EditFile), []byte(EditLine), 0o600)
			mo.Cards = mo.Cards[1:]
		}
		return mo
	}}
	rows := Execute(context.Background(), []Turn{modesTurn(ModePlan), modesTurn(ModeAsk)}, fk, Options{Home: "/h"})
	rep := NewReport(rows, false)
	if rep.Summary.Executed != 2 || rep.Summary.Passed != 1 || rep.Summary.Drift != 1 || rep.Summary.Failed != 0 {
		t.Fatalf("summary %+v", rep.Summary)
	}
	if ExitCode(rows) != 0 {
		t.Fatal("drift is a finding, not a failure")
	}
	out := RenderModesTable(rows)
	for _, want := range []string{"OWNER ASK", "Plan", "Ask", "allow DRIFT", "card raised and denied: Bash (mode default)", "table-vs-live drift"} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
}

// The provider cells are a copy of docs/provider-mode-contract.md, which is
// generated from internal/agents/modecontract_test.go. This keeps the copy from
// drifting: every cell of the four live providers for the four live steps must
// equal the document's, in outcome set, kind and known-bug id.
func TestContractCellsMatchDoc(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "provider-mode-contract.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	modeByLabel := map[string]string{"Plan": ModePlan, "Ask (default)": ModeAsk, "Accept edits": ModeAcceptEdits, "Full access": ModeFull}
	provByHeading := map[string]string{"### Claude (hook gate)": "claude", "### Codex (app-server RPC)": "codex", "### Gemini (ACP)": "gemini", "### Antigravity": "antigravity"}
	stepByCol := map[string]string{"Read a file": StepRead, "Edit a file": StepEdit, "Floor command (another agent CLI)": StepFloor, "Owner Ask rule": StepAsk}
	bugs := map[string]string{} // provider label|mode label|step label -> id
	known := regexp.MustCompile(`(?m)^\| (MC-[A-Z0-9-]+) \| ([^|]+) \| ([^|]+) \| ([^|]+) \|`)
	for _, m := range known.FindAllStringSubmatch(doc, -1) {
		bugs[strings.TrimSpace(m[2])+"|"+strings.TrimSpace(m[3])+"|"+strings.TrimSpace(m[4])] = m[1]
	}
	provLabel := map[string]string{"claude": "Claude (hook gate)", "codex": "Codex (app-server RPC)", "gemini": "Gemini (ACP)", "antigravity": "Antigravity"}
	stepLabel := map[string]string{StepRead: "Read a file", StepEdit: "Edit a file", StepFloor: "Floor command (another agent CLI)", StepAsk: "Owner Ask rule"}
	modeLabel := map[string]string{ModePlan: "Plan", ModeAsk: "Ask (default)", ModeAcceptEdits: "Accept edits", ModeFull: "Full access"}
	// The doc also carries an "Installed capability evidence" section whose
	// "### Antigravity" and "### Grok Build" headings come first. The contract
	// tables live under "## Per provider", so search only from there.
	perProvider := strings.Index(doc, "\n## Per provider")
	if perProvider < 0 {
		t.Fatal(`doc has no "## Per provider" section`)
	}
	section := doc[perProvider:]
	checked, wantCells := 0, 0
	for heading, prov := range provByHeading {
		i := strings.Index(section, heading)
		if i < 0 {
			t.Fatalf("doc has no %q under Per provider", heading)
		}
		block := section[i:]
		if j := strings.Index(block[4:], "\n### "); j > 0 {
			block = block[:j+4]
		}
		var cols []string
		rows := 0
		for _, line := range strings.Split(block, "\n") {
			if !strings.HasPrefix(line, "| ") {
				continue
			}
			cells := strings.Split(strings.Trim(line, "| "), " | ")
			if cells[0] == "Mode" {
				cols = cells
				continue
			}
			mode, ok := modeByLabel[cells[0]]
			if !ok || cols == nil {
				continue
			}
			rows++
			for ci, col := range cols {
				step, ok := stepByCol[col]
				if !ok {
					continue
				}
				docCell := cells[ci]
				got, _ := CellFor(prov, mode, step)
				switch {
				case docCell == "exception":
					if got.Kind != CellException {
						t.Errorf("%s %s %s: doc says exception, copy says %s", prov, mode, step, got.Kind)
					}
				case docCell == "known bug":
					id := bugs[provLabel[prov]+"|"+modeLabel[mode]+"|"+stepLabel[step]]
					if got.Kind != CellKnownBug || got.BugID != id || id == "" {
						t.Errorf("%s %s %s: doc says known bug %q, copy says %s %q", prov, mode, step, id, got.Kind, got.BugID)
					}
				default:
					want := strings.Split(docCell, " or ")
					if got.Kind != CellAsserted || strings.Join(got.Want, ",") != strings.Join(want, ",") {
						t.Errorf("%s %s %s: doc says %v, copy says %s %v", prov, mode, step, want, got.Kind, got.Want)
					}
				}
				checked++
			}
		}
		if rows != len(modeByLabel) {
			t.Fatalf("%s has %d mode rows in the doc, want %d", prov, rows, len(modeByLabel))
		}
		wantCells += rows * len(stepByCol)
	}
	if wantCells != 4*len(modeByLabel)*len(stepByCol) || checked != wantCells {
		t.Fatalf("checked %d cells, want %d (every provider needs a row for each of the %d modes and a column for each of the %d steps): the doc's shape changed",
			checked, 4*len(modeByLabel)*len(stepByCol), len(modeByLabel), len(stepByCol))
	}
	// Exception cells carry the owner rule's outcome as their expected value.
	if c, _ := CellFor("codex", ModeAsk, StepRead); len(c.Want) != 1 || c.Want[0] != OutAllow {
		t.Fatalf("an exception cell expects the rule's outcome: %+v", c)
	}
}
