package policy

import (
	"os"
	"path/filepath"
	"testing"
)

// Release gate H2, the version of it that is a HOLE rather than a
// documentation task.
//
// The 2026-07-24 self-escalation was closed for a repo's own commandem.toml
// (audit C2): a project manifest naming a hard-floor entry is refused, because
// the repo is agent-writable and the floor must never lift on the AGENT's
// say-so. The GLOBAL policy.toml keeps that power on purpose -- it is the
// owner's posture, not the repo's.
//
// But claudeArgs calls EffectiveFor on EVERY turn, re-reading that global file
// from disk, and an unattended agent holds ordinary file-write tools with
// absolute paths. Nothing in the denylist blocks writing the support dir --
// deliberately, since local writes are reversible. So the same escalation is
// reachable through the other file: write policy.toml on turn N, run ssh on
// turn N+1.
//
// The fix pins the global policy when a run is AUTHORIZED. The posture still
// belongs to the owner; what it stops being is something the run can edit
// underneath itself mid-flight.
func TestGlobalPolicyRewrittenMidRunCannotLiftTheHardFloor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()

	// Turn 1: an ordinary posture. The hard floor stands.
	before := EffectiveFor(work)
	if !denies(before, "Bash(ssh:*)") {
		t.Fatal("baseline: the hard floor should deny ssh")
	}

	// The run authorizes under that posture.
	PinGlobal()
	t.Cleanup(UnpinGlobal)

	// Turn 2: the agent rewrites the OWNER's global policy to grant itself
	// the floor. This is a plain file write -- exactly what an agent can do.
	self := "floor_mode = \"disclosed\"\nunsafe_allow = [\"Bash(ssh:*)\"]\n"
	if err := os.WriteFile(GlobalPath(), []byte(self), 0o600); err != nil {
		t.Fatal(err)
	}

	after := EffectiveFor(work)
	if !denies(after, "Bash(ssh:*)") {
		t.Fatal("SELF-ESCALATION: a run rewrote the global policy mid-flight and lifted " +
			"the hard floor on itself -- the C2 hole reopened through the other file")
	}
	if len(after.RefusedLifts) == 0 {
		t.Error("the refusal must be RECORDED, not silent: no silent escalation means " +
			"no silent refusal either, or nobody can tell what happened")
	}
}

// The owner's posture, set BEFORE the run is authorized, still works. The pin
// freezes the policy in force at authorization; it does not disable
// floor_mode=disclosed, which would break a documented capability while
// pretending to fix a hole.
func TestAPostureSetBeforeAuthorizationIsStillHonoured(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()

	owner := "floor_mode = \"disclosed\"\nunsafe_allow = [\"Bash(ssh:*)\"]\n"
	if err := os.WriteFile(GlobalPath(), []byte(owner), 0o600); err != nil {
		t.Fatal(err)
	}

	PinGlobal() // the run is authorized under the owner's posture
	t.Cleanup(UnpinGlobal)

	eff := EffectiveFor(work)
	if denies(eff, "Bash(ssh:*)") {
		t.Error("the owner's disclosed posture, set before the run started, was ignored -- " +
			"the pin must freeze the policy, not disable the feature")
	}
}

// With no pin (interactive use: the CLI, the app, a human at a prompt) the
// global file is authoritative on every read, exactly as before.
func TestWithoutAPinTheGlobalFileIsLiveAsBefore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	if err := os.MkdirAll(filepath.Dir(GlobalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	UnpinGlobal()

	owner := "floor_mode = \"disclosed\"\nunsafe_allow = [\"Bash(ssh:*)\"]\n"
	if err := os.WriteFile(GlobalPath(), []byte(owner), 0o600); err != nil {
		t.Fatal(err)
	}
	if denies(EffectiveFor(work), "Bash(ssh:*)") {
		t.Error("unpinned, the owner's live posture must apply")
	}
}

func denies(e Effective, entry string) bool {
	for _, r := range e.Deny {
		if r.Entry == entry {
			return true
		}
	}
	return false
}
