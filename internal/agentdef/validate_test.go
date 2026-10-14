package agentdef

import (
	"strings"
	"testing"
)

func TestValidateRejectsHardFloorLift(t *testing.T) {
	def := New("Reviewer")
	def.Tools.Allow = []string{"read", "grep", "ssh"}
	if err := Validate(def); err == nil || !strings.Contains(err.Error(), "hard floor") {
		t.Fatalf("ssh tools.allow must fail with its hard-floor cause, got %v", err)
	}
	def.Tools.Allow = []string{"read", "grep", "Bash(ssh:*)"}
	if err := Validate(def); err == nil {
		t.Fatal("canonical ssh floor lift accepted")
	}
	def.Tools.Allow = []string{"read", "grep", "Bash(git show:*)", "bash"}
	if err := Validate(def); err != nil {
		t.Fatalf("ordinary capabilities failed: %v", err)
	}
}

func TestValidatePortableBoundsAndStageOnly(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Definition)
	}{
		{"name", func(d *Definition) { d.Name = strings.Repeat("x", MaxNameChars+1) }},
		{"description", func(d *Definition) { d.Description = strings.Repeat("x", MaxDescriptionChars+1) }},
		{"system", func(d *Definition) { d.System = strings.Repeat("x", MaxSystemChars+1) }},
		{"slug", func(d *Definition) { d.Slug = "../reviewer" }},
		{"policy", func(d *Definition) { d.Permissions.Policy = "none" }},
		{"mode", func(d *Definition) { d.Permissions.Mode = "bypassPermissions" }},
		{"schedule", func(d *Definition) { d.Properties.Schedule = &Schedule{Cron: "@weekly", Mode: "execute"} }},
		{"artifact", func(d *Definition) { d.Properties.Artifact = &Artifact{Kind: ArtifactMarkdown, Path: "../outside.md"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := New("Reviewer")
			tt.change(&d)
			if err := Validate(d); err == nil {
				t.Fatal("invalid definition accepted")
			}
		})
	}
}

func TestNormalizeSlugMatchesExistingAgentConvention(t *testing.T) {
	for input, want := range map[string]string{"Commander": "commander", "My Helper!": "my-helper", "__A  B__": "a-b", "Éclair": "clair"} {
		if got := NormalizeSlug(input); got != want {
			t.Fatalf("NormalizeSlug(%q)=%q want%q", input, got, want)
		}
	}
}
