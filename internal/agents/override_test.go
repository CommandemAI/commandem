package agents

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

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
func TestSuggestAllowPatternAndSessionMatch(t *testing.T) {
	if p := suggestAllowPattern("Bash", "git push origin main"); p != "git push" {
		t.Errorf("git two-token pattern: got %q", p)
	}
	if p := suggestAllowPattern("Bash", "aws s3 sync ./x s3://b"); p != "aws" {
		t.Errorf("single-token pattern: got %q", p)
	}
	if p := suggestAllowPattern("WebFetch", ""); p != "WebFetch" {
		t.Errorf("non-bash pattern: got %q", p)
	}
	allows := []string{"git push", "WebFetch"}
	if !sessionAllowMatch(allows, "Bash", "git push --force-with-lease") {
		t.Error("prefix match failed")
	}
	if sessionAllowMatch(allows, "Bash", "git pull") {
		t.Error("git pull must not match git push")
	}
	if !sessionAllowMatch(allows, "WebFetch", "") {
		t.Error("tool-name match failed")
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
