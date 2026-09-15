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
