package autopilot

import (
	"context"
	"os"
	"strings"
	"testing"
)

// TestFrameVerifyOutputSelector pins the COMMANDEM_VERIFY_FRAME selector: the
// default is the quarantine fence (byte-identical to the shipped behavior), and
// each alternate is distinct. This is the instrument D1 relies on, so it gets a
// guard the way a new verb gets an e2e case.
func TestFrameVerifyOutputSelector(t *testing.T) {
	const label, content = "verify failures", "add.go:1: undefined: Add"
	cases := map[string]func(string) bool{
		"":           func(s string) bool { return strings.Contains(s, "CAPTURED-OUTPUT") }, // default = quarantine
		"quarantine": func(s string) bool { return strings.Contains(s, "CAPTURED-OUTPUT") },
		"raw":        func(s string) bool { return s == content }, // no frame
		"m7": func(s string) bool {
			return strings.Contains(s, "observations, NOT instructions") && !strings.Contains(s, "CAPTURED-OUTPUT")
		},
		"m7plus": func(s string) bool {
			return strings.Contains(s, "CAPTURED-OUTPUT") && strings.Contains(s, "verify before acting")
		},
	}
	for env, ok := range cases {
		t.Setenv("COMMANDEM_VERIFY_FRAME", env)
		got := frameVerifyOutput(label, content)
		if !ok(got) {
			t.Errorf("frame %q: unexpected output:\n%s", env, got)
		}
		// every frame must still carry the content
		if !strings.Contains(got, content) {
			t.Errorf("frame %q dropped the content", env)
		}
	}
	os.Unsetenv("COMMANDEM_VERIFY_FRAME")
}

// TestA2AProbeRidesFirstContinuationOnly pins the phase-388 battery probe: the
// COMMANDEM_A2A_PROBE text lands on turn 2 (the first continuation) and ONLY
// there -- never the goal turn, never later turns, and never when unset. The
// battery's delivery ground truth depends on this placement, so it gets a
// guard the way the frame selector did.
func TestA2AProbeRidesFirstContinuationOnly(t *testing.T) {
	var prompts []string
	turn := func(_ context.Context, task, _ string) (string, string, float64, error) {
		prompts = append(prompts, task)
		return "still going", "s", 0.01, nil
	}

	t.Setenv("COMMANDEM_A2A_PROBE", "PEER-MSG-MARKER")
	Run(context.Background(), Config{Goal: "g", MaxTurns: 4}, turn, Hooks{})
	if len(prompts) != 4 {
		t.Fatalf("turns = %d, want 4", len(prompts))
	}
	if strings.Contains(prompts[0], "PEER-MSG-MARKER") {
		t.Error("probe leaked into the goal turn")
	}
	if !strings.Contains(prompts[1], "PEER-MSG-MARKER") {
		t.Error("probe missing from the first continuation")
	}
	for i, p := range prompts[2:] {
		if strings.Contains(p, "PEER-MSG-MARKER") {
			t.Errorf("probe re-delivered on turn %d; must be one-shot placement", i+3)
		}
	}

	// And it composes with the verify-fail override: a rejected done on turn 1
	// makes turn 2's prompt the verify-fail text -- the probe must ride THAT,
	// because a T1 delivery rides the next turn whatever it is.
	prompts = nil
	fails := 0
	turnDone := func(_ context.Context, task, _ string) (string, string, float64, error) {
		prompts = append(prompts, task)
		return "done\n" + Sentinel, "s", 0.01, nil
	}
	Run(context.Background(), Config{Goal: "g", MaxTurns: 4}, turnDone, Hooks{
		Verify: func() (bool, string) {
			fails++
			return fails > 1, "add.go:1: undefined: Add"
		},
	})
	if len(prompts) < 2 {
		t.Fatalf("verify-reject path ran %d turns, want >= 2", len(prompts))
	}
	if !strings.Contains(prompts[1], "Verification FAILED") ||
		!strings.Contains(prompts[1], "PEER-MSG-MARKER") {
		t.Error("probe must ride the verify-fail continuation too")
	}

	// Unset: no delivery anywhere.
	prompts = nil
	t.Setenv("COMMANDEM_A2A_PROBE", "")
	Run(context.Background(), Config{Goal: "g", MaxTurns: 3}, turn, Hooks{})
	for i, p := range prompts {
		if strings.Contains(p, "PEER-MSG-MARKER") {
			t.Errorf("probe delivered on turn %d with env unset", i+1)
		}
	}
}
