package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/restartbrief"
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
		in.OwnerMessages = nil
		return restartbrief.Build(in)
	}
	if plantedDecisionSurvives(dropper) {
		t.Fatal("control: a brief that drops owner messages must lose the planted decision")
	}
}

func TestRestartBriefHasNoOwnerTextBeyondTheLastFive(t *testing.T) {
	var tail []tailMsg
	for _, s := range []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"} {
		tail = append(tail, tailMsg{role: "user", text: s})
	}
	out := restartBriefBuilder(gatherRestartInput(ChatOpts{Project: "p"}, tail, restartSources{}))
	if strings.Contains(out, `"u1"`) || strings.Contains(out, `"u2"`) || !strings.Contains(out, `"u7"`) || !strings.Contains(out, `"u3"`) {
		t.Fatalf("only the last five owner messages:\n%s", out)
	}
}

func TestRestartInputForAPrivateLaneCarriesNoOwnerTextOrPath(t *testing.T) {
	in := gatherRestartInput(ChatOpts{Project: "p", Incognito: true}, []tailMsg{{role: "user", text: "secret"}}, restartSources{})
	if len(in.OwnerMessages) != 0 || in.HandoffPath != "" {
		t.Fatalf("a private lane restarts empty: %+v", in)
	}
}
