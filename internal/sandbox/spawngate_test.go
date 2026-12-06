package sandbox

import "testing"

func TestApprovalGateLabelStatesTheRealGate(t *testing.T) {
	if got := ApprovalGateLabel("Commandem PreToolUse", true); got != "Commandem PreToolUse" {
		t.Fatalf("live gate disclosed as %q", got)
	}
	if got := ApprovalGateLabel("Commandem PreToolUse", false); got != NoSandbox {
		t.Fatalf("absent gate disclosed as %q, want %q", got, NoSandbox)
	}
	d := SpawnDisclosure{Mode: "default", Profile: "p", ApprovalGate: ApprovalGateLabel("hook", false)}
	if !contains(d.Notice(), `approval gate "NONE"`) {
		t.Fatalf("notice does not state the absent gate: %s", d.Notice())
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
