package harnesstest

import (
	"os"
	"strings"
	"testing"
)

func runID(t *testing.T, id string) (*Trace, []Result) {
	t.Helper()
	sc := Find(id)
	if sc == nil {
		t.Fatalf("no scenario %s", id)
	}
	tr := RunScenario(sc, Config{Bin: testBin, Seed: 20261113})
	return tr, Evaluate(tr)
}

func TestL1Fake(t *testing.T) {
	tr, res := runID(t, "L1")
	for _, r := range res {
		t.Logf("%s %s %s", r.ID, r.Verdict, r.Evidence)
	}
	if tr.Infra != "" {
		t.Fatal(tr.Infra)
	}
	t.Logf("stderr: %s\nsupport: %v", tr.Stderr, tr.SupportFiles)
	for _, e := range tr.Events {
		t.Log(e.Raw)
	}
}

func logRun(t *testing.T, id string) []Result {
	t.Helper()
	tr, res := runID(t, id)
	for _, r := range res {
		t.Logf("%s %s [pred %s] %s", r.ID, r.Verdict, r.Pred, r.Evidence)
	}
	if tr.Infra != "" {
		t.Fatalf("%s infra: %s", id, tr.Infra)
	}
	if os.Getenv("STRESS_EVENTS") == "1" {
		for _, e := range tr.Events {
			t.Log("  EV", e.Raw)
		}
		t.Log("  STDERR", tr.Stderr)
	}
	return res
}

func TestTry(t *testing.T) {
	ids := os.Getenv("STRESS_IDS")
	if ids == "" {
		t.Skip()
	}
	var list []string
	if ids == "all" {
		for _, sc := range All() {
			list = append(list, sc.ID)
		}
	} else {
		list = strings.Split(ids, ",")
	}
	for _, id := range list {
		logRun(t, id)
	}
}
