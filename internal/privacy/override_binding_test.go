package privacy

import (
	"path/filepath"
	"strings"
	"testing"
)

func overrideTestContext(t *testing.T) OverrideContext {
	t.Helper()
	return OverrideContext{ProjectName: "fixture", CanonicalRoot: t.TempDir(), Provider: "claude", ProfileHome: t.TempDir(), Mode: ModeStandard, PolicyRevision: "revision-1"}
}

func TestOverrideBindingProfileSwitchRequiresFreshAuthorization(t *testing.T) {
	context := overrideTestContext(t)
	selected := OverrideSelection{ClassifiedPosture: true}
	frozen, issue := FreezeOverrideSelection(context, selected)
	if issue != BindingMatched {
		t.Fatal(issue)
	}
	if got, issue := frozen.SelectionAt(context); issue != BindingMatched || got != selected {
		t.Fatalf("healthy binding: %+v %s", got, issue)
	}
	context.ProfileHome = filepath.Join(context.ProfileHome, "different-profile")
	got, issue := frozen.SelectionAt(context)
	if issue != BindingProfileChanged || got != (OverrideSelection{}) || !strings.Contains(issue.RefusalGuidance(), "authorize") {
		t.Fatalf("PROFILE_BINDING_EXPECTATION switched Profile retained selection: %+v %s", got, issue)
	}
}

func TestOverrideBindingEveryIdentityAndExecutionBoundary(t *testing.T) {
	context := overrideTestContext(t)
	frozen, issue := FreezeOverrideSelection(context, OverrideSelection{SensitiveReview: true, ClassifiedPosture: true})
	if issue != BindingMatched {
		t.Fatal(issue)
	}
	for _, tc := range []struct {
		name   string
		change func(*OverrideContext)
		want   OverrideBindingIssue
	}{
		{"rename", func(c *OverrideContext) { c.ProjectName += "-renamed" }, BindingProjectChanged},
		{"move", func(c *OverrideContext) { c.CanonicalRoot += "-moved" }, BindingRootChanged},
		{"provider", func(c *OverrideContext) { c.Provider = "codex" }, BindingProviderChanged},
		{"profile", func(c *OverrideContext) { c.ProfileHome += "-other" }, BindingProfileChanged},
		{"mode", func(c *OverrideContext) { c.Mode = ModeIncognito }, BindingModeChanged},
		{"policy", func(c *OverrideContext) { c.PolicyRevision = "revision-2" }, BindingPolicyChanged},
		{"unattended", func(c *OverrideContext) { c.Unattended = true }, BindingUnattended},
		{"agent", func(c *OverrideContext) { c.AgentInvoked = true }, BindingAgent},
		{"plugin", func(c *OverrideContext) { c.PluginInvoked = true }, BindingPlugin},
		{"no_project_fallback", func(c *OverrideContext) { c.ProjectName = "" }, BindingInvalid},
		{"blank_project", func(c *OverrideContext) { c.ProjectName = " \t" }, BindingInvalid},
		{"blank_provider", func(c *OverrideContext) { c.Provider = " " }, BindingInvalid},
		{"relative_root", func(c *OverrideContext) { c.CanonicalRoot = "relative" }, BindingInvalid},
		{"root_alias", func(c *OverrideContext) { c.CanonicalRoot += "/../alias" }, BindingInvalid},
		{"empty_profile", func(c *OverrideContext) { c.ProfileHome = "" }, BindingInvalid},
		{"unknown_mode", func(c *OverrideContext) { c.Mode = "bad" }, BindingInvalid},
		{"missing_revision", func(c *OverrideContext) { c.PolicyRevision = "" }, BindingInvalid},
		{"blank_revision", func(c *OverrideContext) { c.PolicyRevision = " " }, BindingInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := context
			tc.change(&now)
			got, issue := frozen.SelectionAt(now)
			if issue != tc.want || got != (OverrideSelection{}) {
				t.Fatalf("changed context retained selection: %+v %s want=%s", got, issue, tc.want)
			}
			if issue.RefusalGuidance() == "" {
				t.Fatal("no recovery guidance")
			}
			if (tc.want == BindingProjectChanged || tc.want == BindingRootChanged) && !strings.Contains(issue.RefusalGuidance(), "no longer binds") {
				t.Fatal("stale configured identity not disclosed")
			}
			// The same boundaries are refused when creating a snapshot too.
			if tc.want == BindingUnattended || tc.want == BindingAgent || tc.want == BindingPlugin || tc.want == BindingInvalid {
				if _, initial := FreezeOverrideSelection(now, OverrideSelection{ClassifiedPosture: true}); initial != tc.want {
					t.Fatalf("unsafe initial binding accepted: %s", initial)
				}
			}
		})
	}
	if got, issue := (FrozenOverrideSelection{}).SelectionAt(context); issue != BindingInvalid || got != (OverrideSelection{}) {
		t.Fatal("zero snapshot returned selection")
	}
}

func TestOverrideBindingMidRunInputMutationCannotWidenSnapshot(t *testing.T) {
	context := overrideTestContext(t)
	preference := OverrideSelection{}
	frozen, issue := FreezeOverrideSelection(context, preference)
	if issue != BindingMatched {
		t.Fatal(issue)
	}
	// Models a later preference write by any cooperating same-UID process.
	// No file loader or author authentication is implemented in this unit.
	preference.SensitiveReview, preference.ClassifiedPosture = true, true
	context.PolicyRevision = "agent-written-revision"
	if got, issue := frozen.SelectionAt(context); issue != BindingPolicyChanged || got != (OverrideSelection{}) {
		t.Fatal("changed policy widened frozen selection")
	}
	context.PolicyRevision = "revision-1"
	if got, issue := frozen.SelectionAt(context); issue != BindingMatched || got != (OverrideSelection{}) || got == preference {
		t.Fatalf("mutated input preference reached frozen copy: %+v %s", got, issue)
	}
}
