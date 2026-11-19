package agentspec

import (
	"encoding/json"
	"strings"
	"testing"
)

// Independent literals updated for the reviewed per-mode disclosure change.
func expectedAntigravitySessionNotices() SessionNotices {
	return SessionNotices{
		NativePermissions: "Antigravity uses native permissions with the terminal sandbox enabled. Headless calls needing approval are denied; native Accept edits can apply edits automatically. Commandem approval cards and shared grants are unavailable. Plan is separate: Commandem's own gate enforces it.",
		HookDelegated:     "Antigravity approvals use a PreToolUse hook in .agents/hooks.json with native permissions delegated to Commandem. Known read tools pass automatically. Default asks about writes, commands and other tools unless an eligible shared grant applies. Accept edits auto-approves only resolved mapped edits inside the workspace; outside, missing or unresolvable targets ask once without grants. Full access ordinary calls auto-approve, including unknown non-floor tools. Protected gate controls and unclassifiable shell execution require a one-call decision, without reusable or saved grants, in every hooked mode. Recognized hard-floor commands are denied before grants with no override: this is best effort by name, not an OS boundary. Plan uses a separate card-less read-only gate that denies every write and unclassified command. Native hook failure, reload behavior, scripts and path races remain outside that guarantee.",
		PlanGated:         "Antigravity Plan is read-only, enforced by Commandem's own PreToolUse gate, not by Antigravity's native plan flag (inert while slash commands are disabled). The gate denies every file write, edit and notebook edit, every shell command not recognized as read-only (only a literal git status with plain output flags, or command -v; any env prefix, wrapper, redirect or config override is denied) and every unrecognized or state-changing tool; read-only tools pass with no card. The native terminal sandbox stays on as a second layer. Writes to the hook config .agents/hooks.json are denied in every mode. This is a lexical guard, not an OS boundary or a proof that no command executes code: scripts, repository config already on disk, native hook failure or reload behavior, and anything the hook is not sent, remain outside that guarantee.",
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
		NativePermissions: "Grok Build is an EXPERIMENTAL Commandem binding. It only runs with a live human watching: every tool call Grok does not classify as read-only is gated by a real ACP session/request_permission round trip, with no plan mode and no effort override (an admission refusal, not a silent fallback). The model is one Grok reports for your account. One Grok conversation carries across turns and resumes after a restart when Grok advertises session load. Filesystem access is additionally confined to this project, Grok's own state, and temp dirs via Grok's native --sandbox workspace profile. A live round trip against a real, signed-in Grok session has not yet been separately verified; treat behavior claims as unverified until that canary runs.",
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
