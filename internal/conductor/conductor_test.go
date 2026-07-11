package conductor

import (
	"strings"
	"testing"
)

type fakeQ struct {
	resp       string
	err        error
	lastPrompt string
}

func (f *fakeQ) Query(prompt string, _ int) (string, error) {
	f.lastPrompt = prompt
	return f.resp, f.err
}

func TestDecomposeValidatesAndDedups(t *testing.T) {
	projects := []ProjectBrief{{Name: "polaris"}, {Name: "beacon"}}
	// A hallucinated project (ghost) and a case-variant dup (Commandem) must drop.
	q := &fakeQ{resp: `Sure, here:
	[{"project":"polaris","task":"add a flag"},
	 {"project":"ghost","task":"nope"},
	 {"project":"POLARIS","task":"dup"},
	 {"project":"beacon","task":"bump deps"}]`}
	plans, err := Decompose("do stuff", projects, q, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 {
		t.Fatalf("want 2 (hallucinated + dup dropped), got %d: %+v", len(plans), plans)
	}
	if plans[0].Project != "polaris" || plans[0].Task != "add a flag" {
		t.Errorf("plan 0 wrong: %+v", plans[0])
	}
	if plans[1].Project != "beacon" {
		t.Errorf("plan 1 wrong: %+v", plans[1])
	}
}

func TestDecomposeCapsAtMax(t *testing.T) {
	projects := []ProjectBrief{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	q := &fakeQ{resp: `[{"project":"a","task":"x"},{"project":"b","task":"y"},{"project":"c","task":"z"}]`}
	plans, _ := Decompose("g", projects, q, 2)
	if len(plans) != 2 {
		t.Errorf("cap not applied: got %d", len(plans))
	}
}

func TestDecomposeErrors(t *testing.T) {
	if _, err := Decompose("", []ProjectBrief{{Name: "a"}}, &fakeQ{}, 3); err == nil {
		t.Error("empty goal should error")
	}
	if _, err := Decompose("g", nil, &fakeQ{}, 3); err == nil {
		t.Error("no candidate projects should error")
	}
	if _, err := Decompose("g", []ProjectBrief{{Name: "a"}}, &fakeQ{resp: "no json here"}, 3); err == nil {
		t.Error("unparseable reply -> no assignable sub-tasks -> error")
	}
}

func TestIntegrate(t *testing.T) {
	q := &fakeQ{resp: "  Merged polaris; beacon incomplete.  "}
	out, err := Integrate("goal", []Outcome{
		{Project: "polaris", Reason: "done", Branch: "orch-x", DiffStat: "+3 -1"},
	}, q)
	if err != nil {
		t.Fatal(err)
	}
	if out != "Merged polaris; beacon incomplete." {
		t.Errorf("integrate output not trimmed: %q", out)
	}
	if !strings.Contains(q.lastPrompt, "orch-x") {
		t.Error("integrate prompt should include the worker's branch")
	}
	if _, err := Integrate("g", nil, q); err == nil {
		t.Error("no outcomes should error")
	}
}
