package agentspec

import (
	"strings"
	"testing"
)

func TestAntigravityNoticeNamesModePostures(t *testing.T) {
	spec, _ := Lookup("antigravity")
	for _, want := range []string{"Default asks", "inside the workspace", "Full access ordinary calls auto-approve", "one-call", "best effort by name", "not an OS", "separate card-less read-only gate"} {
		if !strings.Contains(spec.SessionNotices.HookDelegated, want) {
			t.Errorf("hook disclosure missing %q", want)
		}
	}
	if !strings.Contains(spec.SessionNotices.NativePermissions, "Accept edits") {
		t.Error("native posture does not distinguish automatic edits")
	}
	if !strings.Contains(spec.SessionNotices.NativePermissions, "Commandem's own gate enforces it") {
		t.Error("native posture does not point Plan at the gate")
	}
}
