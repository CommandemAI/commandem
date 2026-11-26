package templates

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// TestPersonaTemplatesAreSelfConsistent: each of the seven primary persona
// templates declares no outcome gate (so `agents --validate` has no dangling
// gate file) and pins no model id (so it compiles for every engine).
func TestPersonaTemplatesAreSelfConsistent(t *testing.T) {
	for role, slug := range personaTemplateRoles {
		doc, err := Store().LoadTemplate(slug)
		if err != nil {
			t.Fatal(err)
		}
		d := doc.Definition
		if d.Properties.Outcome != nil {
			t.Errorf("%s (%s) declares an outcome gate nothing creates", slug, role)
		}
		if d.Model.ID != "" || d.Routing.Engine != "" {
			t.Errorf("%s (%s) pins model %q / engine %q; it must route via routing.role", slug, role, d.Model.ID, d.Routing.Engine)
		}
	}
}

// personaTemplateRoles is the closed role -> template table (Mission
// m-ad137ec2 task t-33230cfa). One PRIMARY template per role; owners-eye-doctor
// is a narrower gated sibling that also declares tester.
var personaTemplateRoles = map[agentdef.PersonaRole]string{
	agentdef.PersonaOrchestrator: "orchestrator",
	agentdef.PersonaDeveloper:    "developer",
	agentdef.PersonaDebugger:     "debugger",
	agentdef.PersonaReviewer:     "reviewer",
	agentdef.PersonaPlanner:      "planner",
	agentdef.PersonaTester:       "tester",
	agentdef.PersonaResearcher:   "researcher",
}

// TestPersonaTemplatesDeclareRole: every one of the seven role ids has a
// built-in template that declares it, and the declared role matches the table.
func TestPersonaTemplatesDeclareRole(t *testing.T) {
	if len(personaTemplateRoles) != len(agentdef.PersonaRoles()) {
		t.Fatalf("table covers %d roles, vocabulary has %d", len(personaTemplateRoles), len(agentdef.PersonaRoles()))
	}
	for role, slug := range personaTemplateRoles {
		doc, err := Store().LoadTemplate(slug)
		if err != nil {
			t.Fatalf("load %s: %v", slug, err)
		}
		if got := agentdef.PersonaRoleOf(doc.Definition); got != role {
			t.Errorf("template %q persona.role = %q, want %q", slug, got, role)
		}
	}
	// Older templates mapped to a role as a secondary tag.
	for slug, want := range map[string]agentdef.PersonaRole{
		"commander": agentdef.PersonaOrchestrator, "fable": agentdef.PersonaReviewer,
		"research-lead": agentdef.PersonaResearcher, "owners-eye-doctor": agentdef.PersonaTester,
	} {
		doc, err := Store().LoadTemplate(slug)
		if err != nil {
			t.Fatal(err)
		}
		if got := agentdef.PersonaRoleOf(doc.Definition); got != want {
			t.Errorf("%s persona.role = %q, want %q", slug, got, want)
		}
	}
}

// TestPersonaReadOnlyPosture: reviewer and planner are read-only by default
// (plan mode, no edit/write capability), and so is the tester.
func TestPersonaReadOnlyPosture(t *testing.T) {
	for _, slug := range []string{"reviewer", "planner", "researcher", "tester"} {
		doc, err := Store().LoadTemplate(slug)
		if err != nil {
			t.Fatal(err)
		}
		def := doc.Definition
		if def.Permissions.Mode != agentdef.PermissionPlan {
			t.Errorf("%s permissions.mode = %q, want plan", slug, def.Permissions.Mode)
		}
		for _, tool := range def.Tools.Allow {
			if tool == "edit" || tool == "write" {
				t.Errorf("%s grants %q; a read-only persona must not", slug, tool)
			}
		}
	}
}

// TestBuiltInPersonasCarryValidAskNotes: the persona templates ship a
// "how to ask this agent" note that validates and renders to one line.
func TestBuiltInPersonasCarryValidAskNotes(t *testing.T) {
	slugs := []string{"fable", "commander"}
	for _, slug := range personaTemplateRoles {
		slugs = append(slugs, slug)
	}
	for _, slug := range slugs {
		doc, err := Store().LoadTemplate(slug)
		if err != nil {
			t.Fatal(err)
		}
		n := doc.Definition.Delegation
		if n == nil {
			t.Errorf("%s has no delegation note", slug)
			continue
		}
		if err := agentdef.Validate(doc.Definition); err != nil {
			t.Errorf("%s: %v", slug, err)
		}
		if n.OneLine() == "" {
			t.Errorf("%s: empty one-line note", slug)
		}
	}
}
