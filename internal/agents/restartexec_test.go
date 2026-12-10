package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/handoffnote"
	"github.com/CommandemAI/commandem/internal/restartbrief"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestRestartActionFirstCompactionStillCompacts(t *testing.T) {
	kind, ev := restartAction(compactDecision{Send: true, Action: compactActionCompact, Reason: "boundary", Tokens: 300000}, 0, "s1", func() string { return "BRIEF" })
	if kind != "compact" || ev.Event != "" {
		t.Fatalf("first compaction must send /compact, not restart: %q %+v", kind, ev)
	}
}

func TestRestartActionEmitsTheRequestWithBriefAndSession(t *testing.T) {
	d := compactDecision{Send: true, Action: compactActionRestart, Reason: "boundary", Tokens: 312000}
	kind, ev := restartAction(d, 0, "old-session", func() string { return "BRIEF" })
	if kind != "restart" || ev.Event != "restart_requested" || ev.Text != "BRIEF" || ev.Session != "old-session" || ev.PromptTokens != 312000 {
		t.Fatalf("restart request: %q %+v", kind, ev)
	}
	if !strings.Contains(ev.Message, "second compaction") {
		t.Fatalf("reason text: %q", ev.Message)
	}
	for reason, want := range map[string]string{"idle": "cache TTL", "handoff": "handoff"} {
		d.Reason = reason
		if _, e := restartAction(d, 0, "s", func() string { return "B" }); !strings.Contains(e.Message, want) {
			t.Fatalf("%s reason text: %q", reason, e.Message)
		}
	}
}

func TestRestartActionNeverWithAQueuedTurnOrWithoutADecision(t *testing.T) {
	d := compactDecision{Send: true, Action: compactActionRestart, Reason: "ceiling", Tokens: 450000}
	for _, queued := range []int32{1, 2} {
		if kind, ev := restartAction(d, queued, "s", func() string { return "B" }); kind != "none" || ev.Event != "" {
			t.Fatalf("pending=%d means not between turns: %q %+v", queued, kind, ev)
		}
	}
	if kind, _ := restartAction(compactDecision{}, 0, "s", func() string { return "B" }); kind != "none" {
		t.Fatalf("no decision, no action: %q", kind)
	}
}

func TestParseStandingRulesQuoteHeadingsWithDatesFromClaudeMd(t *testing.T) {
	md := "intro\n\n### Standing directives\n\n## Use American spelling\n\nWhy: spelling crept in.\n\n## Workbench pool\n\nWhy: owner 2026-11-12 said so (2026-12-06 too).\n"
	rules := ParseStandingRules(md)
	if len(rules) != 2 || rules[0].Text != "Use American spelling" || rules[0].Date != "undated" ||
		rules[1].Text != "Workbench pool" || rules[1].Date != "2026-11-12" {
		t.Fatalf("rules: %+v", rules)
	}
	if got := ParseStandingRules("## no standing block here"); len(got) != 0 {
		t.Fatalf("without the standing block there are no rules: %+v", got)
	}
}

// The audit control: an owner decision made in the session must reach the
// brief. plantedDecisionSurvives is run against the real builder and against a
// builder that drops it; the second must be reported as losing the decision.
const plantedDecision = "DECISION: ship option B on Friday"

func plantedDecisionSurvives(build func(restartbrief.Input) string) bool {
	tail := []tailMsg{{role: "user", text: "old thing one"}, {role: "assistant", text: "ok"}, {role: "user", text: plantedDecision}}
	in := gatherRestartInput(ChatOpts{Project: "p"}, tail, restartSources{})
	return strings.Contains(build(in), plantedDecision)
}

func TestPlantedOwnerDecisionAppearsInTheRestartBrief(t *testing.T) {
	if !plantedDecisionSurvives(restartBriefBuilder) {
		t.Fatal("the planted owner decision must appear in the restart brief")
	}
	dropper := func(in restartbrief.Input) string {
		in.Turns = nil
		return restartbrief.Build(in)
	}
	if plantedDecisionSurvives(dropper) {
		t.Fatal("control: a brief that drops owner messages must lose the planted decision")
	}
}

func TestRestartBriefHasNoOwnerTextBeyondTheLastThree(t *testing.T) {
	var tail []tailMsg
	for _, s := range []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"} {
		tail = append(tail, tailMsg{role: "user", text: s})
	}
	out := restartBriefBuilder(gatherRestartInput(ChatOpts{Project: "p"}, tail, restartSources{}))
	if strings.Contains(out, "\nu4\n") || strings.Contains(out, "\nu1\n") || !strings.Contains(out, "\nu7\n") || !strings.Contains(out, "\nu5\n") {
		t.Fatalf("only the last three owner turns:\n%s", out)
	}
}

func TestRestartInputCarriesAssistantTurnsAndTheProject(t *testing.T) {
	tail := []tailMsg{{role: "user", text: "ask"}, {role: "assistant", text: "reply"}, {role: "system", text: "noise"}}
	in := gatherRestartInput(ChatOpts{Project: "Commandem"}, tail, restartSources{})
	if in.Project != "Commandem" || len(in.Turns) != 2 || in.Turns[1].Role != "assistant" {
		t.Fatalf("turns and project: %+v", in)
	}
}

func TestRestartInputUsesTheInFlightSquadronAndLandingSources(t *testing.T) {
	src := restartSources{
		InFlight: func() []restartbrief.Flight {
			return []restartbrief.Flight{{Kind: "background task", Label: "SOAK RUN"}}
		},
		Squadron: func() []restartbrief.Member {
			return []restartbrief.Member{{Name: "Brief Builder", Task: "SQUAD TASK"}}
		},
		Landings: func() []string { return []string{"abc1234 fix: LANDED"} },
	}
	out := restartBriefBuilder(gatherRestartInput(ChatOpts{Project: "p"}, nil, src))
	for _, want := range []string{"SOAK RUN", "SQUAD TASK", "abc1234 fix: LANDED"} {
		if !strings.Contains(out, want) {
			t.Errorf("brief missing %q:\n%s", want, out)
		}
	}
}

func TestParseInFlightKeepsOnlyBackgroundWorkWithoutACompletionNotice(t *testing.T) {
	jsonl := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_A","name":"Bash","input":{"command":"make build","description":"build app","run_in_background":true}}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_B","name":"Bash","input":{"command":"make soak-vm","description":"soak","run_in_background":true}}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_C","name":"Bash","input":{"command":"ls"}}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_D","name":"Agent","input":{"prompt":"audit the lanes","description":"lane audit","run_in_background":true}}]}}
{"type":"user","message":{"content":"<task-notification>\n<task-id>x</task-id>\n<tool-use-id>toolu_A</tool-use-id>\n<status>completed</status>\n</task-notification>"}}
not json at all run_in_background
`
	got := ParseInFlight([]byte(jsonl))
	if len(got) != 2 || got[0].Label != "soak" || got[1].Kind != "background agent" || got[1].Label != "lane audit" {
		t.Fatalf("in flight: %+v", got)
	}
}

func TestTranscriptPathEncodesTheWorkingDirAndRefusesTraversal(t *testing.T) {
	if got := transcriptPath("/h/.claude", "/Users/a/Code/X", "s1"); got != "/h/.claude/projects/-Users-a-Code-X/s1.jsonl" {
		t.Fatalf("path: %q", got)
	}
	if transcriptPath("/h", "/w", "../x") != "" || transcriptPath("/h", "/w", "") != "" {
		t.Fatal("a bad session id yields no path")
	}
}

func TestOpenSquadronMembersListsLiveMembersOfThisProjectOnly(t *testing.T) {
	now := time.Now()
	open := squadron.New("job", "P", now)
	open.Members = []squadron.Member{{ID: "a", Role: "Brief Builder", Agent: "claude", Task: "dedupe", Status: squadron.StatusRunning}, {ID: "b", Status: squadron.StatusDone}}
	closed := squadron.New("old", "P", now)
	closed.ClosedAt = &now
	closed.Members = []squadron.Member{{ID: "c", Status: squadron.StatusRunning}}
	other := squadron.New("x", "Q", now)
	other.Members = []squadron.Member{{ID: "d", Status: squadron.StatusRunning}}
	got := openSquadronMembers([]*squadron.Squadron{open, closed, other}, "P")
	if len(got) != 1 || got[0].Name != "Brief Builder (claude)" || got[0].Task != "dedupe" {
		t.Fatalf("members: %+v", got)
	}
}

func TestRecentLandingsKeepsTheFirstNNonEmptyLines(t *testing.T) {
	got := recentLandings("a1 one\n\nb2 two\nc3 three\n", 2)
	if len(got) != 2 || got[0] != "a1 one" || got[1] != "b2 two" {
		t.Fatalf("landings: %v", got)
	}
}

func TestRestartInputForAPrivateLaneCarriesNoTurnTextOrPath(t *testing.T) {
	in := gatherRestartInput(ChatOpts{Project: "p", Incognito: true}, []tailMsg{{role: "user", text: "secret"}, {role: "assistant", text: "secret"}}, restartSources{})
	if len(in.Turns) != 0 || in.HandoffPath != "" {
		t.Fatalf("a private lane restarts empty: %+v", in)
	}
}

func TestRestartBriefCarriesOnlyTheMatchingSavedHandoff(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	note := handoffnote.Note{
		Schema: handoffnote.Schema, Project: "Fixture",
		InFlight: []string{"BUILD STILL RUNNING"},
		Threads:  []string{"REVIEW STILL OPEN"}, Plan: "CHECK RECEIPT NEXT",
		Sources: []handoffnote.Source{{Session: "session-a"}, {Session: "session-b"}},
	}
	path := handoffnote.Path(note.Project)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(note)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	build := func(opts ChatOpts, session string) string {
		in := gatherRestartInput(opts, []tailMsg{{role: "user", text: "PRIOR CONVERSATION"}}, defaultRestartSourcesFor(opts, session))
		return restartbrief.Build(in)
	}
	current := ChatOpts{Project: "Fixture"}
	out := build(current, "session-a")
	for _, marker := range []string{"BUILD STILL RUNNING", "REVIEW STILL OPEN", "CHECK RECEIPT NEXT"} {
		if i := strings.Index(out, marker); i < 0 || i > strings.Index(out, "PRIOR CONVERSATION") {
			t.Fatalf("missing saved handoff context before conversation (%s):\n%s", marker, out)
		}
	}
	for _, out := range []string{
		build(current, "session-b"),
		build(ChatOpts{Project: "fixture"}, "session-a"),
		build(ChatOpts{Project: "Fixture", PrivacyMode: PrivacyStrict}, "session-a"),
		build(ChatOpts{Project: "Fixture", Incognito: true}, "session-a"),
	} {
		if strings.Contains(out, "CHECK RECEIPT NEXT") {
			t.Fatalf("unrelated restart inherited the saved plan:\n%s", out)
		}
	}
}
