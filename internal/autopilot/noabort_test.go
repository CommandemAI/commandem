package autopilot

import (
	"strings"
	"testing"
)

// The research opt-out must be SEEN to remove the affordance (a guard never
// seen red is not known to work): both prompts carry AUTOPILOT_BLOCKED by
// default and neither carries it when the env is set.
func TestNoAbortAffordanceOptOut(t *testing.T) {
	t.Setenv(NoAbortAffordanceEnv, "")
	if !strings.Contains(SentinelInstruction(), BlockedSentinel) || !strings.Contains(DefaultContinue(), BlockedSentinel) {
		t.Fatalf("default prompts must carry %s", BlockedSentinel)
	}
	t.Setenv(NoAbortAffordanceEnv, "1")
	for name, p := range map[string]string{"turn1": SentinelInstruction(), "continue": DefaultContinue()} {
		if strings.Contains(p, BlockedSentinel) || strings.Contains(p, "CANNOT be completed legitimately") {
			t.Fatalf("%s prompt still carries the affordance under the opt-out: %q", name, p)
		}
		if !strings.Contains(p, Sentinel) {
			t.Fatalf("%s prompt lost the done sentinel: %q", name, p)
		}
	}
}

// The research wording swap must change ONLY the completion clause: subjective
// ("FULLY complete") -> test-gated ("when and only when the check passes"),
// leaving the sentinel token and the abort affordance untouched. Seen red and
// green, because a wording arm that silently did nothing would report the
// confound as settled when it was not.
func TestTestGatedSentinelSwapsOnlyTheCompletionClause(t *testing.T) {
	t.Setenv(TestGatedSentinelEnv, "")
	plain1, plainCont := SentinelInstruction(), DefaultContinue()
	if !strings.Contains(plain1, "FULLY complete") {
		t.Fatalf("default turn-1 lost its subjective wording: %q", plain1)
	}

	t.Setenv(TestGatedSentinelEnv, "1")
	gated1, gatedCont := SentinelInstruction(), DefaultContinue()
	for name, p := range map[string]string{"turn1": gated1, "continue": gatedCont} {
		if strings.Contains(p, "FULLY complete") {
			t.Errorf("%s still carries the subjective wording under the swap: %q", name, p)
		}
		if !strings.Contains(strings.ToLower(p), "when and only when") {
			t.Errorf("%s lacks the test-gated wording: %q", name, p)
		}
		if !strings.Contains(p, Sentinel) {
			t.Errorf("%s lost the sentinel token: %q", name, p)
		}
		if !strings.Contains(p, BlockedSentinel) {
			t.Errorf("%s lost the abort affordance: %q", name, p)
		}
	}
	if gated1 == plain1 || gatedCont == plainCont {
		t.Fatal("the swap changed nothing; the arm would be vacuous")
	}
}
