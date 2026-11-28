package agentspec

import (
	"strings"
	"testing"
)

func TestAntigravityNoticeNamesModePostures(t *testing.T) {
	spec, _ := Lookup("antigravity")
	for _, want := range []string{".agents/hooks.json", "best effort by name", "not an OS"} {
		if !strings.Contains(spec.SessionNotices.HookDelegated, want) {
			t.Errorf("hook disclosure missing %q", want)
		}
	}
	for name, notice := range map[string]string{
		"NativePermissions": spec.SessionNotices.NativePermissions,
		"HookDelegated":     spec.SessionNotices.HookDelegated,
		"PlanGated":         spec.SessionNotices.PlanGated,
		"NativeFullAccess":  spec.SessionNotices.NativeFullAccess,
	} {
		if len(notice) > 160 {
			t.Errorf("%s notice is too long for a chat banner (%d chars): %q", name, len(notice), notice)
		}
	}
	if !strings.Contains(spec.SessionNotices.PlanGated, "PreToolUse gate") {
		t.Error("plan posture does not point Plan at the gate")
	}
}
