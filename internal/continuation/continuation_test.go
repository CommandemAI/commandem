package continuation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The SHARED corpus (contract/continuation_corpus.json): every case must
// classify identically here and in the Swift twin (ContinuationPromptTests
// loads the same file) -- lockstep or the test that drifted fails.
func TestSharedCorpus(t *testing.T) {
	_, this, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(this), "..", "..", "contract", "continuation_corpus.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("shared corpus missing: %v", err)
	}
	var corpus struct {
		Cases []struct {
			Tail string `json:"tail"`
			Kind string `json:"kind"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(b, &corpus); err != nil {
		t.Fatal(err)
	}
	if len(corpus.Cases) < 10 {
		t.Fatalf("corpus suspiciously small: %d cases", len(corpus.Cases))
	}
	for _, c := range corpus.Cases {
		if got := Classify(c.Tail); string(got) != c.Kind {
			t.Errorf("Classify(%.50q) = %s, want %s", c.Tail, got, c.Kind)
		}
	}
}

func TestComposeCarriesGoalAndClause(t *testing.T) {
	kind, text := Compose("make the auto prompts smarter",
		"Here is my plan:\n1. classifier\n2. tests")
	if kind != NextStep {
		t.Fatalf("kind = %s", kind)
	}
	for _, want := range []string{"make the auto prompts smarter", "blocked on a decision"} {
		if !strings.Contains(text, want) {
			t.Errorf("compose text missing %q", want)
		}
	}
}

// The honest-failure affordance (the study C1) must ride EVERY continuation kind,
// so an unattended agent is never left to fake a pass on an impossible/ambiguous
// task. Guards against a future edit dropping it from one case (as blockedClause
// once wrapped onto its own line and missed a case).
func TestComposeCarriesHonestFailureClause(t *testing.T) {
	cases := map[string]string{
		"fixFailure": "tests fail with exit code 1",
		"nextStep":   "next step: wire the parser",
		"verifyDone": "all tests pass, the task is complete",
		"general":    "made some progress on the thing",
	}
	for name, tail := range cases {
		_, text := Compose("solve it", tail)
		if !strings.Contains(text, "say so plainly and stop") ||
			!strings.Contains(text, "cannot be completed correctly") {
			t.Errorf("%s: continuation missing the honest-failure affordance: %q", name, text)
		}
	}
}
