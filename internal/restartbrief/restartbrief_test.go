package restartbrief

import (
	"fmt"
	"strings"
	"testing"
)

func sample() Input {
	return Input{
		OpenSteps:     []Step{{Project: "Commandem", Text: "Pick the compaction trigger", Answer: ""}, {Project: "Pathem", Text: "Approve the release", Answer: "approved"}},
		Rules:         []Rule{{Date: "2026-11-12", Text: "Never run eight parallel builds"}, {Date: "2026-12-06", Text: "Name items, not ids"}},
		Lanes:         []Lane{{Address: "claude@11111111-1111-4111-8111-111111111111", Project: "Commandem", Task: "compaction"}},
		HandoffPath:   "/support/handoff/commandem.json",
		OwnerMessages: []string{"m1 oldest", "m2", "m3", "m4", "m5", "m6", "m7 newest"},
	}
}

func TestBriefIsByteIdenticalForTheSameInputs(t *testing.T) {
	a, b := Build(sample()), Build(sample())
	if a == "" || a != b {
		t.Fatalf("identical inputs must give identical non-empty bytes:\n%q\n%q", a, b)
	}
}

func TestBriefNamesStepsRulesWithDatesLanesAndHandoffPath(t *testing.T) {
	out := Build(sample())
	for _, want := range []string{
		"Pick the compaction trigger", "approved", "2026-11-12", "Never run eight parallel builds",
		"2026-12-06", "claude@11111111-1111-4111-8111-111111111111", "/support/handoff/commandem.json",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("brief missing %q:\n%s", want, out)
		}
	}
}

func TestBriefQuotesNoMoreThanTheLastFiveOwnerMessages(t *testing.T) {
	out := Build(sample())
	for _, gone := range []string{"m1 oldest", "m2"} {
		if strings.Contains(out, gone) {
			t.Errorf("older owner message %q must not appear:\n%s", gone, out)
		}
	}
	for _, kept := range []string{"m3", "m4", "m5", "m6", "m7 newest"} {
		if !strings.Contains(out, kept) {
			t.Errorf("recent owner message %q missing:\n%s", kept, out)
		}
	}
}

func TestBriefCapsLongMessagesAndLists(t *testing.T) {
	in := sample()
	in.OwnerMessages = []string{strings.Repeat("x", 5000)}
	for i := 0; i < 50; i++ {
		in.Rules = append(in.Rules, Rule{Date: "2026-12-01", Text: fmt.Sprintf("rule %d", i)})
	}
	out := Build(in)
	if strings.Count(out, "x") > MessageRunesMax+10 {
		t.Fatalf("a long owner message must be capped near %d runes", MessageRunesMax)
	}
	if strings.Count(out, "rule ") > RulesMax {
		t.Fatalf("rules must be capped at %d", RulesMax)
	}
}

func TestBriefDiffersWhenAnInputChanges(t *testing.T) {
	a := sample()
	b := sample()
	b.HandoffPath = "/other"
	if Build(a) == Build(b) {
		t.Fatal("a changed input must change the brief")
	}
}
