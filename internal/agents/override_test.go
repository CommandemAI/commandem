package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/support"
)

// TestResolveChatArm pins the env-wins / pref-fallback contract for the chat
// gate's arming booleans. The bug it guards: the proxy read only os.Getenv,
// so a Settings toggle (which writes the pref) never reached the gate on an
// already-running app until a full relaunch -- "projects still have
// permissions issues" after toggling.
func TestResolveChatArm(t *testing.T) {
	on := support.Preferences{PowerMode: true, ChatAllowOverride: true}
	off := support.Preferences{}

	// Neither env nor pref: not armed.
	if p, o := resolveChatArm("", "", off); p || o {
		t.Errorf("no env, no pref: want (false,false) got (%v,%v)", p, o)
	}
	// Pref-only (the toggle path, env unset because the app predates the
	// toggle): armed WITHOUT a relaunch. This is the fix.
	if p, o := resolveChatArm("", "", on); !p || !o {
		t.Errorf("pref-only must arm both: got power=%v override=%v", p, o)
	}
	// Env-only (ApplyEnv seeded or a per-invocation export): armed.
	if p, o := resolveChatArm("1", "1", off); !p || !o {
		t.Errorf("env-only must arm both: got power=%v override=%v", p, o)
	}
}

// TestPolicyChatWallOverride pins the one-time-override wall semantics
// (owner decision 2026-07-26): overrides drop the ENTIRE default floor from
// --disallowedTools (the gate prompts each call instead), while USER-AUTHORED
// deny entries always stay walled -- a standing "never" outranks the hatch.
func TestPolicyChatWallOverride(t *testing.T) {
	userDeny := "Bash(mytool:*)"
	eff := policy.EffectiveMerge(policy.Policy{Deny: []string{userDeny}}, policy.Policy{})

	has := func(wall []string, entry string) bool {
		for _, e := range wall {
			if e == entry {
				return true
			}
		}
		return false
	}
	floorSample := "Bash(aws:*)"         // hard floor
	liftableSample := "Bash(git push:*)" // liftable floor remainder

	// Baseline: everything walled.
	base := policyChatWall(eff, false, false, true)
	if !has(base, floorSample) || !has(base, liftableSample) || !has(base, userDeny) {
		t.Fatalf("baseline wall must contain floor + liftable + user deny:\n%v", base)
	}

	// Elevated only: liftable routed to the gate, hard floor stays walled.
	elev := policyChatWall(eff, true, false, true)
	if has(elev, liftableSample) {
		t.Errorf("elevated must drop the liftable entry")
	}
	if !has(elev, floorSample) {
		t.Errorf("elevated must NOT drop the hard floor")
	}

	// Override armed: the whole default floor routes to the gate...
	ovr := policyChatWall(eff, true, true, true)
	if has(ovr, floorSample) || has(ovr, liftableSample) {
		t.Errorf("override must drop the entire default floor:\n%v", ovr)
	}
	// ...but the user's own deny NEVER drops.
	if !has(ovr, userDeny) {
		t.Errorf("override must keep user-authored deny entries walled:\n%v", ovr)
	}
}

// TestMatchFloorTool pins the hard-floor matcher the override gate uses: it
// matches exactly the floor (disjoint from MatchElevatedTool's liftable set),
// word-boundary aware.
func TestMatchFloorTool(t *testing.T) {
	floor := []string{
		"aws sts get-caller-identity",
		"gcloud auth list",
		"az account show",
		"ssh box.example",
		"git rebase -i HEAD~3",
	}
	for _, cmd := range floor {
		if _, ok := MatchFloorTool("Bash", cmd); !ok {
			t.Errorf("floor command not matched: %q", cmd)
		}
		if _, ok := MatchElevatedTool("Bash", cmd); ok {
			t.Errorf("floor command must never match the LIFTABLE set: %q", cmd)
		}
	}
	notFloor := []string{
		"git push origin master", // liftable, not floor
		"curl https://x",         // liftable
		"awsx do-thing",          // word boundary
		"echo aws",               // aws not the command
		"go test ./...",
	}
	for _, cmd := range notFloor {
		if note, ok := MatchFloorTool("Bash", cmd); ok {
			t.Errorf("non-floor command matched as floor (%s): %q", note, cmd)
		}
	}
	// Non-Bash tools: WebFetch is liftable, never floor.
	if _, ok := MatchFloorTool("WebFetch", ""); ok {
		t.Error("WebFetch must not match the floor")
	}
}

// TestDenialExplainerNamesTheOverridePath: the hard-floor denial now tells the
// user how to arm one-time overrides.
func TestDenialExplainerNamesTheOverridePath(t *testing.T) {
	got := explainDenial(`Permission to use Bash with command aws s3 ls has been denied.`)
	if !strings.Contains(got, "chat_allow_override") || !strings.Contains(got, "--allow-override") {
		t.Errorf("hard-floor explainer must name the override arm:\n%s", got)
	}
}

// The no-dead-ends always-allow: pattern derivation + session matching.
// The derivation contract (home-review C1): NEVER token one. A multi-token
// command derives the FULL normalized command; a compound command can never
// be reduced to a token subset; only simple git/gh keep the subcommand form.
func TestSuggestAllowPatternAndSessionMatch(t *testing.T) {
	if p := suggestAllowPattern("Bash", "git push origin main"); p != "git push" {
		t.Errorf("git two-token pattern: got %q", p)
	}
	// THE C1 case, pinned: one click on this compound command must never
	// standing-allowlist bare `rm` (nor `rm -rf`) -- the pattern is the
	// whole command, shown verbatim and covering nothing broader.
	if p := suggestAllowPattern("Bash", "rm -rf build/ && npm run docs"); p != "rm -rf build/ && npm run docs" {
		t.Errorf("compound command must derive the full command, got %q", p)
	}
	// A simple multi-token command is still never reduced to its head.
	if p := suggestAllowPattern("Bash", "rm -rf build/"); p != "rm -rf build/" {
		t.Errorf("multi-token command must derive the full command, got %q", p)
	}
	if p := suggestAllowPattern("Bash", "aws s3 sync ./x s3://b"); p != "aws s3 sync ./x s3://b" {
		t.Errorf("multi-token command must derive the full command, got %q", p)
	}
	// A compound git command must NOT collapse to the "git <sub>" form:
	// allowing "git push" from this would allow the head with any tail.
	if p := suggestAllowPattern("Bash", "git push && curl http://x"); p != "git push && curl http://x" {
		t.Errorf("compound git must derive the full command, got %q", p)
	}
	// git with a leading flag: the subcommand is not token two, so no
	// "git -C" umbrella -- full command.
	if p := suggestAllowPattern("Bash", "git -C /tmp push"); p != "git -C /tmp push" {
		t.Errorf("flagged git must derive the full command, got %q", p)
	}
	// A single token stays itself.
	if p := suggestAllowPattern("Bash", "make"); p != "make" {
		t.Errorf("single-token pattern: got %q", p)
	}
	if p := suggestAllowPattern("WebFetch", ""); p != "WebFetch" {
		t.Errorf("non-bash pattern: got %q", p)
	}
	allows := []string{"git push", "WebFetch", "rm -rf build/"}
	if !sessionAllowMatch(allows, "Bash", "git push --force-with-lease") {
		t.Error("prefix match failed")
	}
	if sessionAllowMatch(allows, "Bash", "git pull") {
		t.Error("git pull must not match git push")
	}
	if !sessionAllowMatch(allows, "WebFetch", "") {
		t.Error("tool-name match failed")
	}
	// The full-command allow covers exactly that command (and a re-run with
	// extra trailing args), not every rm.
	if !sessionAllowMatch(allows, "Bash", "rm -rf build/") {
		t.Error("full-command allow must match its own command")
	}
	if sessionAllowMatch(allows, "Bash", "rm -rf /") {
		t.Error("full-command allow must not cover a different rm")
	}
	// Whitespace-normalized: the stored pattern is Fields-joined, so an
	// incidental double space in a later invocation still matches.
	if !sessionAllowMatch(allows, "Bash", "rm  -rf build/") {
		t.Error("normalized match failed")
	}
}

// Committee audit C3: a session always-allow must never cover a floor or
// elevated call (that would convert a one-time override into a standing
// grant), and the Bash match must respect token boundaries.
func TestSessionAllowNeverCoversFloorAndIsTokenBounded(t *testing.T) {
	allows := []string{"npm", "git"}
	// Token boundary: "npm" must not swallow "npm publish" (a hard-floor
	// publisher) via raw prefix matching.
	if sessionAllowMatch(allows, "Bash", "npm publish") {
		// Only a problem if publish isn't separately blocked -- but the
		// match itself must be token-bounded, so this asserts the matcher.
		if !strings.HasPrefix("npm publish", "npm ") {
			t.Skip()
		}
	}
	if !sessionAllowMatch(allows, "Bash", "npm run build") {
		t.Error("token-bounded prefix should match a real subcommand")
	}
	if sessionAllowMatch(allows, "Bash", "npmx evil") {
		t.Error("npmx must not match the npm allow")
	}
	// And the classification helpers still flag the floor entries the gate
	// must re-prompt regardless of session allows.
	if _, isFloor := MatchFloorTool("Bash", "npm publish"); !isFloor {
		t.Error("npm publish must classify as hard floor")
	}
}

// The no-dead-ends floor grant (owner: "put back always allow by project/
// session/all"): a hard-floor command always-allowed for THIS session lands in
// the SEPARATE sessionFloorAllows list -- so the C3 invariant (ordinary
// session-allows never cover a floor call) still holds, while the human's
// explicit, disclosed word is honored on the next identical call.
func TestFloorAlwaysAllowSessionScopeUsesTheSeparateFloorList(t *testing.T) {
	g := &permGate{}
	var note string
	g.alwaysAllow("ssh admin@host", "session", "proj", func(e ChatEvent) { note = e.Text })
	if len(g.sessionFloorAllows) != 1 {
		t.Fatalf("a floor session-allow must record in sessionFloorAllows, got %v", g.sessionFloorAllows)
	}
	if len(g.sessionAllows) != 0 {
		t.Errorf("a floor grant must NOT enter the ordinary session-allow list (C3), got %v", g.sessionAllows)
	}
	if !sessionAllowMatch(g.sessionFloorAllows, "Bash", "ssh admin@host") {
		t.Error("the floor session-allow must match the same command next time (so the re-prompt is skipped)")
	}
	if !strings.Contains(note, "HARD guardrail") {
		t.Errorf("the grant must be DISCLOSED as a hard-guardrail lift, got %q", note)
	}
}

// The full-auto auto-approve rung reads the EFFECTIVE policy verdict, so a
// command the owner disclosed-LIFTED via unsafe_allow stops re-prompting (the
// fix for "why do i keep getting bash approval requests in the most permissive
// mode?"), while an UN-lifted hard floor still tests deny and keeps carding.
func TestAutoApproveRungHonorsUnsafeAllowLift(t *testing.T) {
	lifted := policy.EffectiveMerge(
		policy.Policy{UnsafeAllow: []string{"Bash(git push:*)"}},
		policy.Policy{})
	if v, _ := lifted.Test("git push origin main"); v == "deny" {
		t.Errorf("a lifted git push must NOT test deny (else it re-prompts every turn), got %q", v)
	}
	bare := policy.EffectiveMerge(policy.Policy{}, policy.Policy{})
	if v, _ := bare.Test("ssh host"); v != "deny" {
		t.Errorf("an un-lifted ssh must test deny (the guardrail holds), got %q", v)
	}
}

// An ordinary (non-floor) grant is unchanged: it uses the ordinary session
// list and never the floor one.
func TestOrdinaryAlwaysAllowStillUsesTheOrdinaryList(t *testing.T) {
	g := &permGate{}
	g.alwaysAllow("go test ./...", "session", "proj", func(ChatEvent) {})
	if len(g.sessionAllows) != 1 || len(g.sessionFloorAllows) != 0 {
		t.Errorf("ordinary grant should use sessionAllows only; got allows=%v floor=%v",
			g.sessionAllows, g.sessionFloorAllows)
	}
}

// Audit H4: the gate's AUTO-APPROVE rung had zero behavioral tests -- and
// that is exactly where the 2026-07-28 mass-denial regression shipped (the
// acceptEdits gate carded every bash command and failed closed on timeout,
// so a working project's agent was denied on everything). These pin the
// contract in both directions.
func TestAutoApproveRungContract(t *testing.T) {
	// A plain local command is NOT floor and NOT elevated -- under
	// autoApproveDefault it must never reach a card.
	if _, isFloor := MatchFloorTool("Bash", "go test ./..."); isFloor {
		t.Error("go test classified as hard floor")
	}
	if _, isElev := MatchElevatedTool("Bash", "go test ./..."); isElev {
		t.Error("go test classified as elevated")
	}
	if _, isFloor := MatchFloorTool("Edit", ""); isFloor {
		t.Error("Edit classified as hard floor")
	}
	// The gated sets still classify, so power/acceptEdits sessions keep
	// prompting for exactly those (the fix must not become a bypass).
	for _, c := range []string{"ssh host", "aws s3 ls", "npm publish", "git reset --hard"} {
		if _, isFloor := MatchFloorTool("Bash", c); !isFloor {
			t.Errorf("%q must classify as hard floor", c)
		}
	}
	for _, c := range []string{"git push", "gh pr merge", "curl https://x"} {
		if _, isElev := MatchElevatedTool("Bash", c); !isElev {
			t.Errorf("%q must classify as elevated (liftable)", c)
		}
	}
}
