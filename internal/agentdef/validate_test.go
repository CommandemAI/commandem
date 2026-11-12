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

func TestValidatePersonaRole(t *testing.T) {
	base := New("Persona probe")
	if err := Validate(base); err != nil {
		t.Fatalf("absent persona must validate: %v", err)
	}
	for _, role := range PersonaRoles() {
		def := base
		def.Persona = &Persona{Role: role}
		if err := Validate(def); err != nil {
			t.Errorf("role %q rejected: %v", role, err)
		}
	}
	empty := base
	empty.Persona = &Persona{}
	if err := Validate(empty); err != nil {
		t.Errorf("empty persona table must validate: %v", err)
	}
	bad := base
	bad.Persona = &Persona{Role: "Developer"} // ids are exact lowercase
	err := Validate(bad)
	if err == nil || !strings.Contains(err.Error(), `unknown persona role "Developer"`) || !strings.Contains(err.Error(), "orchestrator") {
		t.Fatalf("unknown role error = %v, want a clear message naming the valid ids", err)
	}
}

func TestPersonaRoleRoundTripsAllEncodings(t *testing.T) {
	def := New("Persona rt")
	def.Persona = &Persona{Role: PersonaDebugger}
	for _, f := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		data, err := Encode(def, f)
		if err != nil {
			t.Fatalf("%s encode: %v", f, err)
		}
		back, err := Decode(data, f)
		if err != nil {
			t.Fatalf("%s decode: %v", f, err)
		}
		if PersonaRoleOf(back) != PersonaDebugger {
			t.Errorf("%s round trip role = %q", f, PersonaRoleOf(back))
		}
	}
	plain := New("Plain probe")
	for _, f := range []Format{FormatTOML, FormatYAML, FormatJSON} {
		data, _ := Encode(plain, f)
		if strings.Contains(string(data), "persona") {
			t.Errorf("%s encoding of a persona-less definition mentions persona:\n%s", f, data)
		}
	}
}
