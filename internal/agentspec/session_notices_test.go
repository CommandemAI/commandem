package agentspec

import (
	"encoding/json"
	"strings"
	"testing"
)

// Independent literals updated for the reviewed per-mode disclosure change.
func expectedAntigravitySessionNotices() SessionNotices {
	return SessionNotices{
		NativePermissions: "Antigravity uses native permissions with the terminal sandbox enabled; Commandem approval cards are unavailable.",
		HookDelegated:     "Antigravity approvals are handled by Commandem via .agents/hooks.json (best effort by name, not an OS boundary).",
		PlanGated:         "Antigravity Plan is read-only via Commandem's PreToolUse gate with the terminal sandbox enabled.",
		NativeFullAccess:  "Antigravity native bypass mode auto-approves all tools and disables the terminal sandbox; approval cards are unavailable.",
		FullAutoPreview:   "Antigravity Custom auto (Preview): OS sandbox on, Commandem approval gate on, guardrail floor enforced.",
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
		NativePermissions: "Grok Build is an EXPERIMENTAL Commandem binding. It only runs with a live human watching: every tool call Grok does not classify as read-only is gated by a real ACP session/request_permission round trip, with no plan mode and no effort override (an admission refusal, not a silent fallback). The model is one Grok reports for your account. One Grok conversation carries across turns and resumes after a restart when Grok advertises session load. Commandem requests Grok's native workspace sandbox. The spawn notice names the requested profile and its additional scope. A live round trip against a real, signed-in Grok session has not yet been separately verified; treat behavior claims as unverified until that canary runs.",
	}
}

// Independently frozen like the literals above: Meta Muse is the third
// deliberate use of the per-agent disclosure slot (experimental status).
func expectedMuseSessionNotices() SessionNotices {
	return SessionNotices{
		NativePermissions: "Meta Muse is an EXPERIMENTAL Commandem binding (not yet verified against a signed-in model session). Default mode asks you before any command, file write or other tool call Muse does not already allow; Muse's own sandbox stays on. Plan mode is read-only, enforced by Commandem (every non-read request is denied) and by Muse's write and shell switches. Muse's own saved rules or LLM approval judge may settle a request before Commandem sees it; Commandem says so when it notices. No bypass, resume of foreign projects, named accounts, effort override or unattended use.",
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
	muse, ok := Lookup("muse")
	if !ok || muse.SessionNotices != expectedMuseSessionNotices() {
		t.Fatal("MUSE_SESSION_NOTICE_DECLARATION_CHANGED")
	}
	for _, other := range Registry() {
		if other.Name != "antigravity" && other.Name != "grok" && other.Name != "muse" && other.SessionNotices != (SessionNotices{}) {
			t.Fatalf("unrelated agent %s acquired session notice copy", other.Name)
		}
	}
	for _, spec := range []Spec{spec, grok, muse} {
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
