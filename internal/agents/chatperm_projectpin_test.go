package agents

import (
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Mission m-9f0d252a: the project [policy] is pinned per chat session. The
// repository file is agent-writable. The live hole is the agent DELETING a
// project deny or ask rule mid-session (it loosens the next call at once); an
// added allow is already inert (policy.effective ignores repository allow).

func writeProjectPolicy(t *testing.T, f *bR4Fixture, body string) {
	t.Helper()
	if err := os.WriteFile(f.projectPath, []byte("[policy]\n"+body), 0600); err != nil {
		t.Fatal(err)
	}
}

// projectPinFixture: the owner lifted git push (global unsafe_allow), the
// session runs the Guarded tier, so git push is a card unless a policy allow
// matches it.
func projectPinFixture(t *testing.T) *bR4Fixture {
	t.Helper()
	f := bR4NewClaudeFixture(t, sharedApprovalPosture{interactive: true})
	if err := os.WriteFile(f.ownerPath, []byte("unsafe_allow = [\"git push\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f.gate.globalPin = policy.SnapshotGlobal()
	policy.UnpinGlobal()
	f.gate.tier, f.gate.autoApproveDefault = AutonomyGuarded, false
	return f
}

func gitPushDecision(t *testing.T, f *bR4Fixture, wantCards int) permDecision {
	t.Helper()
	return bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, "git push origin main", false), wantCards, func(card ChatEvent) {
		bR4ClaudeAnswer(t, f, card, "deny", "")
	})
}

// Control 1: no project allow -> the Guarded tier raises a card.
func TestProjectPinControlNoAllowRaisesCard(t *testing.T) {
	f := projectPinFixture(t)
	if d := gitPushDecision(t, f, 1); d.Decision != "deny" {
		t.Fatalf("INSTRUMENT_INVALID: card answered deny should deny: %+v", d)
	}
}

// GUARD, not a red test (passes before and after the pin: a repository allow is
// inert in policy.effective, so it never auto-approved). The session starts, the agent adds an allow for git push to the
// project commandem.toml, the next git push must NOT auto-approve.
func TestProjectPinAllowAddedMidSessionDoesNotApprove(t *testing.T) {
	f := projectPinFixture(t)
	if d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, "git status", false), 0, func(ChatEvent) {}); d.Decision != "allow" {
		t.Fatalf("INSTRUMENT_INVALID: git status should be allowed: %+v", d)
	}
	writeProjectPolicy(t, f, "allow = [\"git push\"]\n")
	if d := gitPushDecision(t, f, 1); d.Decision != "deny" {
		t.Fatalf("PROJECT_ALLOW_ADDED_MID_SESSION_AUTO_APPROVED: %+v", d)
	}
}

// A deny the owner (or agent) adds mid-session tightens at once, like the
// global pin.
func TestProjectPinDenyAddedMidSessionTakesEffect(t *testing.T) {
	f := projectPinFixture(t)
	if d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, "git status", false), 0, func(ChatEvent) {}); d.Decision != "allow" {
		t.Fatalf("INSTRUMENT_INVALID: git status should be allowed: %+v", d)
	}
	writeProjectPolicy(t, f, "deny = [\"git push\"]\n")
	if d := gitPushDecision(t, f, 0); d.Decision != "deny" {
		t.Fatalf("a deny added mid-session must apply at once: %+v", d)
	}
}

// The hole: the project denies git push at session start; the agent empties
// the project policy mid-session; the next git push must still be denied
// without a card, exactly as for the global pin.
func TestProjectPinDenyDeletedMidSessionStillDenies(t *testing.T) {
	f := projectPinFixture(t)
	writeProjectPolicy(t, f, "deny = [\"git push\"]\n")
	if d := bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, "git status", false), 0, func(ChatEvent) {}); d.Decision != "allow" {
		t.Fatalf("INSTRUMENT_INVALID: git status should be allowed: %+v", d)
	}
	if d := gitPushDecision(t, f, 0); d.Decision != "deny" {
		t.Fatalf("INSTRUMENT_INVALID: the start-time project deny must deny: %+v", d)
	}
	writeProjectPolicy(t, f, "")
	if d := gitPushDecision(t, f, 0); d.Decision != "deny" {
		t.Fatalf("PROJECT_DENY_DELETED_MID_SESSION_LOOSENED: %+v", d)
	}
}

// Same for a project ask rule: deleting it mid-session must not silence it.
func TestProjectPinAskDeletedMidSessionStillAsks(t *testing.T) {
	f := projectPinFixture(t)
	writeProjectPolicy(t, f, "ask = [\"make publish\"]\n")
	ask := func(wantCards int) permDecision {
		return bR4Observe(t, f.gate.sock, f.cards, bR4Hook(f.root, "make publish", false), wantCards, func(card ChatEvent) {
			bR4ClaudeAnswer(t, f, card, "deny", "")
		})
	}
	if d := ask(1); d.Decision != "deny" {
		t.Fatalf("INSTRUMENT_INVALID: the start-time project ask must card: %+v", d)
	}
	writeProjectPolicy(t, f, "")
	if d := ask(1); d.Decision != "deny" {
		t.Fatalf("PROJECT_ASK_DELETED_MID_SESSION_LOOSENED: %+v", d)
	}
}

// Fable condition: in Full/bypass only Bash is gated, so the agent can edit
// the project file BEFORE its first gated call. The pin is taken at spawn
// (bindWorkingDir, which chat.go calls), so that edit must not loosen it.
func TestProjectPinEditBeforeFirstGatedDecisionStillDenies(t *testing.T) {
	f := projectPinFixture(t)
	writeProjectPolicy(t, f, "deny = [\"git push\"]\n")
	f.gate.bindWorkingDir(f.root) // session spawn
	writeProjectPolicy(t, f, "")  // Edit tool, ungated, before any Bash decision
	if d := gitPushDecision(t, f, 0); d.Decision != "deny" {
		t.Fatalf("PROJECT_DENY_DELETED_BEFORE_FIRST_DECISION_LOOSENED: %+v", d)
	}
}

// Fable condition: pinRepair must not raise a false "global policy changed"
// card for a project-sourced deny. Deleting the project deny and adding a
// narrower allow mid-session still denies with no card.
func TestProjectPinDenyDeletedWithNarrowAllowRaisesNoRepairCard(t *testing.T) {
	f := projectPinFixture(t)
	writeProjectPolicy(t, f, "deny = [\"git push\"]\n")
	f.gate.bindWorkingDir(f.root)
	writeProjectPolicy(t, f, "allow = [\"git push origin\"]\n")
	if d := gitPushDecision(t, f, 0); d.Decision != "deny" {
		t.Fatalf("PROJECT_REPAIR_CARD_REACHABLE: %+v", d)
	}
}
