package policy

import (
	"os"
	"path/filepath"
	"testing"
)

// Mission m-9f0d252a, task t-ed6f8fde: an authorized run (PinGlobal) also
// pins each project's [policy] on first read, so a run that rewrites its own
// commandem.toml cannot delete a deny or ask rule and loosen its next call.
func hasRule(rules []Rule, entry string) bool {
	for _, r := range rules {
		if NormalizeEntry(r.Entry) == NormalizeEntry(entry) {
			return true
		}
	}
	return false
}

func TestRunPinKeepsProjectDenyAfterMidRunEdit(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\nask = ['make']\n")
	PinGlobal()
	t.Cleanup(UnpinGlobal)
	if !hasRule(EffectiveFor(d).Deny, "rm") {
		t.Fatal("precondition: project deny must apply")
	}
	writeProject(t, d, "deny = ['terraform']\n")
	eff := EffectiveFor(d)
	if !hasRule(eff.Deny, "rm") || !hasRule(eff.Ask, "make") {
		t.Fatalf("a mid-run edit must not delete pinned rules: deny %v ask %v", eff.Deny, eff.Ask)
	}
	if !hasRule(eff.Deny, "terraform") {
		t.Fatalf("a mid-run edit may still tighten: deny %v", eff.Deny)
	}
}

func TestUnpinnedProjectFollowsTheFile(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	UnpinGlobal()
	_ = EffectiveFor(d)
	writeProject(t, d, "deny = []\n")
	if hasRule(EffectiveFor(d).Deny, "rm") {
		t.Fatal("without a run pin the project file is read live")
	}
}

func TestUnpinReleasesProjectPins(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	PinGlobal()
	_ = EffectiveFor(d)
	UnpinGlobal()
	writeProject(t, d, "deny = []\n")
	if hasRule(EffectiveFor(d).Deny, "rm") {
		t.Fatal("a finished run must not leave its project pin behind")
	}
}

func TestRunPinCoversDirectoryAliases(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	PinGlobal()
	t.Cleanup(UnpinGlobal)
	_ = EffectiveFor(d)
	writeProject(t, d, "deny = []\n")
	if !hasRule(EffectiveFor(d+"/").Deny, "rm") || !hasRule(EffectiveFor(d+"/.").Deny, "rm") {
		t.Fatal("an alias of the pinned directory must read through the pin")
	}
}

func TestRePinKeepsProjectSnapshots(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	PinGlobal()
	t.Cleanup(UnpinGlobal)
	_ = EffectiveFor(d)
	writeProject(t, d, "deny = []\n")
	PinGlobal()
	if !hasRule(EffectiveFor(d).Deny, "rm") {
		t.Fatal("a second PinGlobal in a live run must not drop the project pin")
	}
}

func TestAgentRunChildFailsClosedOnChangedProjectPolicy(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	PinGlobal()
	PinProject(d)
	kv := PinnedProjectEnvironment()
	UnpinGlobal()
	// Now act as the provider child: no in-process pin, inherited env.
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	t.Setenv(projectPinEnv, kv[len(projectPinEnv)+1:])
	if err := EffectiveFor(d).ApprovalSourceError(); err != nil {
		t.Fatalf("an unchanged project policy must verify in the child: %v", err)
	}
	writeProject(t, d, "deny = []\n")
	if EffectiveFor(d).ApprovalSourceError() == nil {
		t.Fatal("a child must refuse a project policy changed after the run started")
	}
}

func TestAgentRunChildIgnoresUnrelatedManifestEdits(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	PinGlobal()
	PinProject(d)
	kv := PinnedProjectEnvironment()
	UnpinGlobal()
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	t.Setenv(projectPinEnv, kv[len(projectPinEnv)+1:])
	if err := os.WriteFile(filepath.Join(d, "commandem.toml"), []byte("name = 'x'\n[policy]\ndeny = ['rm']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EffectiveFor(d).ApprovalSourceError(); err != nil {
		t.Fatalf("a roadmap or name edit must not fail the child: %v", err)
	}
}

// Fable pass on 5e22f8c57: a child with no project pin variable, or an
// emptied one, must fail closed like the global pin, not read the file live.
func TestAgentRunChildFailsClosedWithoutProjectPins(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	UnpinGlobal()
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	os.Unsetenv(projectPinEnv)
	if EffectiveFor(d).ApprovalSourceError() == nil {
		t.Fatal("a stripped project pin variable must fail closed")
	}
	t.Setenv(projectPinEnv, "")
	if EffectiveFor(d).ApprovalSourceError() == nil {
		t.Fatal("an emptied project pin variable must fail closed")
	}
}

// A child that authorizes its own run (PinGlobal) must still check the
// digest its parent passed, as the global pin inherits the parent's sum.
func TestAgentRunChildRePinChecksInheritedDigest(t *testing.T) {
	d := projectDir(t, "deny = ['rm']\n")
	PinGlobal()
	PinProject(d)
	kv := PinnedProjectEnvironment()
	UnpinGlobal()
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	t.Setenv(projectPinEnv, kv[len(projectPinEnv)+1:])
	writeProject(t, d, "deny = []\n")
	PinGlobal()
	t.Cleanup(UnpinGlobal)
	if EffectiveFor(d).ApprovalSourceError() == nil {
		t.Fatal("a child re-pin must not snapshot a policy changed after the parent started")
	}
}

// A fan-out worker runs in a fresh worktree; it must inherit the rules the
// run pinned for the primary checkout, not start a new pin from its copy.
func TestPinProjectFromCarriesPrimaryRules(t *testing.T) {
	primary := projectDir(t, "deny = ['rm']\nallow = ['go']\n")
	wt := projectDir(t, "allow = ['go', 'curl']\n")
	PinGlobal()
	t.Cleanup(UnpinGlobal)
	PinProject(primary)
	PinProjectFrom(wt, primary)
	eff := EffectiveFor(wt)
	if !hasRule(eff.Deny, "rm") {
		t.Fatalf("the worktree must keep the primary's pinned deny: %v", eff.Deny)
	}
	if hasRule(eff.Allow, "curl") {
		t.Fatalf("the worktree must not add allows the primary lacked: %v", eff.Allow)
	}
}
