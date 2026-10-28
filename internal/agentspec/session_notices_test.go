package agentspec

import (
	"encoding/json"
	"strings"
	"testing"
)

// Independently frozen pre-refactor literals, not read from the declaration.
func expectedAntigravitySessionNotices() SessionNotices {
	return SessionNotices{
		NativePermissions: "Antigravity uses its native permissions with the terminal sandbox enabled. Headless tools needing approval are denied; choose Full access explicitly for coding turns that require them. Live approval cards and shared project grants are unavailable. Plan mode is an instruction, not a read-only boundary.",
		HookDelegated:     "Antigravity approvals are live: Commandem installed a PreToolUse hook into .agents/hooks.json and runs this turn with native permissions fully delegated to Commandem (--dangerously-skip-permissions). Shell and file-writing tool calls show an approval card here, with the same shared project grants other agents use. The hard guardrail floor is never lifted here (no override is wired for Antigravity). Plan mode stays a planning instruction, not a read-only boundary.",
		NativeFullAccess:  "Antigravity Full access is active: its native --dangerously-skip-permissions mode auto-approves every tool and disables the terminal sandbox. Live approval cards and shared project grants are unavailable.",
	}
}

func TestAntigravitySessionNoticesAreExactAndPrivate(t *testing.T) {
	spec, ok := Lookup("antigravity")
	if !ok || spec.SessionNotices != expectedAntigravitySessionNotices() {
		t.Fatal("SESSION_NOTICE_DECLARATION_CHANGED")
	}
	for _, other := range Registry() {
		if other.Name != "antigravity" && other.SessionNotices != (SessionNotices{}) {
			t.Fatalf("unrelated agent %s acquired session notice copy", other.Name)
		}
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "SessionNotices") || strings.Contains(string(raw), spec.SessionNotices.NativePermissions) || strings.Contains(string(raw), spec.SessionNotices.HookDelegated) || strings.Contains(string(raw), spec.SessionNotices.NativeFullAccess) {
		t.Fatal("SESSION_NOTICE_INTERNAL_COPY_EXPOSED_AS_JSON")
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || len(object) != 3 || object["Name"] == nil || object["Label"] == nil || object["Models"] == nil {
		t.Fatal("SESSION_NOTICE_INTERNAL_SPEC_JSON_SHAPE_CHANGED")
	}
}

func TestSessionNoticeValuesAreIndependentCopies(t *testing.T) {
	want, ok := Lookup("antigravity")
	if !ok {
		t.Fatal("Antigravity declaration missing")
	}
	changed := want
	changed.SessionNotices = SessionNotices{NativePermissions: "changed-native", HookDelegated: "changed-hook", NativeFullAccess: "changed-full"}
	registry := Registry()
	found := false
	for i := range registry {
		if registry[i].Name == "antigravity" {
			registry[i].SessionNotices = changed.SessionNotices
			found = true
		}
	}
	if !found {
		t.Fatal("Antigravity registry entry missing")
	}
	again, ok := Lookup("antigravity")
	if !ok || again.SessionNotices != want.SessionNotices {
		t.Fatal("caller changed shared notice copy")
	}
	for _, spec := range Registry() {
		if spec.Name == "antigravity" && spec.SessionNotices != want.SessionNotices {
			t.Fatal("registry caller changed shared notice copy")
		}
	}
}
