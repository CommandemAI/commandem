package continuation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type corpusCase struct {
	Tail  string `json:"tail"`
	Kind  string `json:"kind"`
	State string `json:"state"`
}

func loadCorpus(t *testing.T) []corpusCase {
	t.Helper()
	_, this, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(this), "..", "..", "contract", "continuation_corpus.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("shared corpus missing: %v", err)
	}
	var corpus struct {
		Cases []corpusCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &corpus); err != nil {
		t.Fatal(err)
	}
	return corpus.Cases
}

// stateForHalt is the corpus contract: the halt reason a tail produces maps
// onto exactly one hand-labelled state. Keeping the mapping HERE (not in the
// classifier) keeps HaltReason's vocabulary free to gain a reason without
// forcing a new state label.
func stateForHalt(reason string) string {
	switch reason {
	case HaltOptions, HaltAwaitingDecision:
		return "waiting_on_user"
	case HaltDonePhrase:
		return "done"
	default:
		return "idle_after_reply"
	}
}

// TestHaltReasonCorpus is the slice-4 eval gate: the shared corpus must be big
// enough to be evidence (>= 50 hand-labelled tails), every case must carry BOTH
// labels, and HaltReason must agree with the hand-labelled state on every one.
// A classifier edit that "fixes" one tail by breaking another fails here rather
// than silently changing when auto-continue stops.
func TestHaltReasonCorpus(t *testing.T) {
	cases := loadCorpus(t)
	if len(cases) < 50 {
		t.Fatalf("corpus has %d cases, want >= 50 (the slice-4 eval floor)", len(cases))
	}
	validKind := map[string]bool{"fix_failure": true, "next_step": true, "verify_done": true, "general": true}
	validState := map[string]bool{"idle_after_reply": true, "waiting_on_user": true, "done": true}
	seenState := map[string]int{}
	for i, c := range cases {
		if !validKind[c.Kind] {
			t.Errorf("case %d (%.40q): kind %q is not one of the four", i, c.Tail, c.Kind)
		}
		if !validState[c.State] {
			t.Errorf("case %d (%.40q): state %q is not one of the three", i, c.Tail, c.State)
			continue
		}
		seenState[c.State]++
		if got := stateForHalt(HaltReason(c.Tail)); got != c.State {
			t.Errorf("case %d: HaltReason(%.60q) -> %s, want state %s", i, c.Tail, got, c.State)
		}
	}
	// A corpus that is all one state proves nothing about the classifier.
	for _, s := range []string{"idle_after_reply", "waiting_on_user", "done"} {
		if seenState[s] < 4 {
			t.Errorf("corpus has only %d %s cases; want >= 4 so each arm is exercised", seenState[s], s)
		}
	}
}

// TestHaltReasonShapes pins the individual reasons (the corpus asserts the
// STATE mapping, which collapses options and awaiting_decision together).
func TestHaltReasonShapes(t *testing.T) {
	cases := []struct{ tail, want string }{
		{"Pick one:\n```options\na\nb\n```", HaltOptions},
		{"There is nothing left to do here.", HaltDonePhrase},
		{"Should I use the cache or the file?", HaltAwaitingDecision},
		{"Let me know which profile to use.", HaltAwaitingDecision},
		{"Refactored the helper and re-ran the suite.", ""},
		{"", ""},
		{"   \n\n  ", ""},
		// A mid-tail rhetorical question is NOT a hand-back: only the parting
		// line counts, or ordinary narration would halt the loop.
		{"Why was it slow? The layout pass dominates. I cut the fan-out.", ""},
		// Trailing formatting must not hide the question.
		{"Which one?\n```\n", HaltAwaitingDecision},
	}
	for _, c := range cases {
		if got := HaltReason(c.tail); got != c.want {
			t.Errorf("HaltReason(%.50q) = %q, want %q", c.tail, got, c.want)
		}
	}
}
