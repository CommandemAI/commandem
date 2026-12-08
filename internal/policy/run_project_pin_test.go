package policy

import "testing"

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
