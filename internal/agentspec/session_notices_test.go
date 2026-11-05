package agentspec

import (
	"encoding/json"
	"strings"
	"testing"
)

// Independently frozen pre-refactor literals, not read from the declaration.
func expectedAntigravitySessionNotices() SessionNotices {
	return SessionNotices{
		NativePermissions: "Antigravity uses its native permissions with the terminal sandbox enabled. Headless tools needing approval are denied; choose Full access explicitly for coding turns that require them. Live approval cards and shared project grants are unavailable. Plan mode currently has no effect here (Commandem disables slash-command expansion, which Antigravity needs for Plan); the sandbox and headless auto-deny, not Plan, are what block writes.",
		HookDelegated:     "Antigravity approvals are live: Commandem installed a PreToolUse hook into .agents/hooks.json and runs this turn with native permissions fully delegated to Commandem (--dangerously-skip-permissions). Shell and file-writing tool calls, and any tool not known to be read-only, show an approval card here, with the same shared project grants other agents use. The hard guardrail floor is never lifted here (no override is wired for Antigravity). Plan mode stays a planning instruction, not a read-only boundary.",
		NativeFullAccess:  "Antigravity Full access is active: its native --dangerously-skip-permissions mode auto-approves every tool and disables the terminal sandbox. Live approval cards and shared project grants are unavailable.",
	}
}

// Independently frozen, like the Antigravity literal above. Mission
// m-0dbd288f (2026-10-29) made SessionNotices a two-consumer field: this
// test used to assert antigravity was the ONLY agent allowed one at all,
// which was correct under the single-consumer assumption at the time it was
// written but is not a design invariant -- the mechanism is a generic
// per-agent disclosure slot, and Grok Build's own EXPERIMENTAL-status
// notice is the second deliberate use of it, not an accidental leak.
func expectedGrokSessionNotices() SessionNotices {
	return SessionNotices{
		NativePermissions: "Grok Build is an EXPERIMENTAL Commandem binding. It only runs with a live human watching: every tool call Grok does not classify as read-only is gated by a real ACP session/request_permission round trip, with no bypass/plan mode, no model or effort override, and no resume -- an admission refusal, not a silent fallback. Filesystem access is additionally confined to this project, Grok's own state, and temp dirs via Grok's native --sandbox workspace profile. A live round trip against a real, signed-in Grok session has not yet been separately verified; treat behavior claims as unverified until that canary runs.",
	}
}

func TestAntigravitySessionNoticesAreExactAndPrivate(t *testing.T) {
	spec, ok := Lookup("antigravity")
	if !ok || spec.SessionNotices != expectedAntigravitySessionNotices() {
		t.Fatal("SESSION_NOTICE_DECLARATION_CHANGED")
	}
	grok, ok := Lookup("grok")
	if !ok || grok.SessionNotices != expectedGrokSessionNotices() {
		t.Fatal("GROK_SESSION_NOTICE_DECLARATION_CHANGED")
	}
	for _, other := range Registry() {
		if other.Name != "antigravity" && other.Name != "grok" && other.SessionNotices != (SessionNotices{}) {
			t.Fatalf("unrelated agent %s acquired session notice copy", other.Name)
		}
	}
	for _, spec := range []Spec{spec, grok} {
		raw, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "SessionNotices") {
			t.Fatalf("%s: SESSION_NOTICE_INTERNAL_COPY_EXPOSED_AS_JSON", spec.Name)
		}
		// Grok (unlike Antigravity) only populates NativePermissions, so
		// checking an EMPTY HookDelegated/NativeFullAccess field with
		// strings.Contains would be vacuously true for any JSON -- compare
		// only the fields this Spec actually set.
		for _, text := range []string{spec.SessionNotices.NativePermissions, spec.SessionNotices.HookDelegated, spec.SessionNotices.NativeFullAccess} {
			if text != "" && strings.Contains(string(raw), text) {
				t.Fatalf("%s: SESSION_NOTICE_INTERNAL_COPY_EXPOSED_AS_JSON", spec.Name)
			}
		}
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil || len(object) != 3 || object["Name"] == nil || object["Label"] == nil || object["Models"] == nil {
			t.Fatalf("%s: SESSION_NOTICE_INTERNAL_SPEC_JSON_SHAPE_CHANGED", spec.Name)
		}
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
