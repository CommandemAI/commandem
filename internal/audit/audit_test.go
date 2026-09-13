package audit

import (
	"errors"
	"strings"
	"testing"
)

type fakeQ struct {
	out string
	err error
}

func (f fakeQ) Query(prompt string, maxTokens int) (string, error) { return f.out, f.err }

func TestRunKeepsPanelOrderAndFailedSeats(t *testing.T) {
	judges := []Judge{
		{Name: "claude", Q: fakeQ{out: "1. Race in store\n"}},
		{Name: "local", Q: fakeQ{err: errors.New("server down")}},
		{Name: "gemini", Q: fakeQ{out: "NO SIGNIFICANT FINDINGS"}},
	}
	vs := Run(judges, Prompt("diff of proj", "", "some diff"))
	if len(vs) != 3 || vs[0].Judge != "claude" || vs[1].Judge != "local" || vs[2].Judge != "gemini" {
		t.Fatalf("order = %+v", vs)
	}
	if vs[0].Findings != "1. Race in store" || vs[1].Err != "server down" || vs[1].Findings != "" {
		t.Fatalf("verdicts = %+v", vs)
	}
}

func TestPromptsCarrySubjectQuestionAndAttribution(t *testing.T) {
	p := Prompt("uncommitted diff of Pathem", "is the retry loop sound?", "DIFF")
	for _, want := range []string{"uncommitted diff of Pathem", "retry loop sound", "DIFF", "NO SIGNIFICANT FINDINGS"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
	sp := SynthesisPrompt("subj", []Verdict{
		{Judge: "claude", Findings: "1. leak"},
		{Judge: "local", Err: "down"},
	})
	for _, want := range []string{"JUDGE claude", "1. leak", "ABSTAINED", "CONSENSUS", "DISAGREEMENTS", "UNIQUE"} {
		if !strings.Contains(sp, want) {
			t.Fatalf("synthesis prompt missing %q", want)
		}
	}
}
