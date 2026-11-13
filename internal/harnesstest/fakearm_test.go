package harnesstest

import (
	"os"
	"sort"
	"strings"
	"testing"
)

// expectedOnMain is the verdict of every check that is NOT "pass" on the
// unmodified binary, with the reason. Everything absent must pass. A product
// fix flips its entry in the same commit as the fix (PREREGISTRATION 3).
var expectedOnMain = map[string]string{
	"L4-d":        "fail",
	"L4-e":        "fail",
	"L5-early":    "fail",
	"L6-stop":     "fail",
	"P4":          "fail",
	"P4:H-ALL-2":  "fail",
	"P5":          "fail",
	"P6":          "fail",
	"M4-edit":     "fail",
	"M6-told":     "fail",
	"M7":          "fail",
	"M7:H-ALL-2":  "fail",
	"B1-label":    "fail",
	"B2-oneline":  "fail",
	"B4-disclose": "fail",
	"B5-silent":   "fail",
	"B6":          "fail",
	"B6:H-ALL-1":  "fail",
	"B6:H-ALL-3":  "fail",
	"G5-notice":   "fail",
	"R3-leak":     "fail",
	"R4-b":        "fail",
	"T1":          "fail",
	"T1:H-ALL-3":  "fail",
	"T2":          "fail",
	"T3":          "fail",
	"I1-b":        "fail",
}

func runAllFake(t *testing.T) map[string]Result {
	t.Helper()
	got := map[string]Result{}
	for _, sc := range All() {
		tr := RunScenario(sc, Config{Bin: testBin, Seed: 20261113})
		for _, r := range Evaluate(tr) {
			got[r.ID] = r
		}
	}
	return got
}

// C3 determinism + C4 known-good + C6/C7: two full passes, identical verdicts;
// each verdict equals the recorded expectation for main.
func TestFakeArmDeterministicAndAsRecorded(t *testing.T) {
	if os.Getenv("COMMANDEM_HARNESS_FULL") != "1" {
		t.Skip("full fake arm: set COMMANDEM_HARNESS_FULL=1")
	}
	a, b := runAllFake(t), runAllFake(t)
	var ids []string
	for id := range a {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if a[id].Verdict != b[id].Verdict {
			t.Errorf("C3: %s differs between passes: %s vs %s", id, a[id].Verdict, b[id].Verdict)
		}
		want := "pass"
		if w, ok := expectedOnMain[id]; ok {
			want = w
		}
		if a[id].Verdict != want {
			t.Errorf("%s = %s (%s), recorded expectation %s", id, a[id].Verdict, a[id].Evidence, want)
		}
	}
	for _, k := range []string{"L1-a", "L3-c", "P1-a"} {
		if a[k].Verdict != Pass {
			t.Errorf("C4 known-good %s = %s", k, a[k].Verdict)
		}
	}
	_ = strings.TrimSpace
}

// Event sequences are byte-stable after normalisation (C3).
func TestNormalisedEventsStable(t *testing.T) {
	for _, id := range []string{"L1", "P1", "G3"} {
		x := Normalise(RunScenario(Find(id), Config{Bin: testBin, Seed: 20261113}))
		y := Normalise(RunScenario(Find(id), Config{Bin: testBin, Seed: 20261113}))
		if x != y {
			t.Errorf("%s: normalised events differ between runs:\n%s\n---\n%s", id, x, y)
		}
	}
}
