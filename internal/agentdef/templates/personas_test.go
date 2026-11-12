package templates

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// personaTemplateRoles is the closed role -> template table (Mission
// m-ad137ec2 task t-33230cfa). One PRIMARY template per role; owners-eye-doctor
// is a narrower gated sibling that also declares tester.
var personaTemplateRoles = map[agentdef.PersonaRole]string{
	agentdef.PersonaOrchestrator: "commander",
	agentdef.PersonaDeveloper:    "developer",
	agentdef.PersonaDebugger:     "debugger",
	agentdef.PersonaReviewer:     "fable",
	agentdef.PersonaPlanner:      "planner",
	agentdef.PersonaTester:       "tester",
	agentdef.PersonaResearcher:   "research-lead",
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
	doc, err := Store().LoadTemplate("owners-eye-doctor")
	if err != nil {
		t.Fatal(err)
	}
	if got := agentdef.PersonaRoleOf(doc.Definition); got != agentdef.PersonaTester {
		t.Errorf("owners-eye-doctor persona.role = %q, want tester", got)
	}
}

// TestPersonaReadOnlyPosture: reviewer and planner are read-only by default
// (plan mode, no edit/write capability), and so is the tester.
func TestPersonaReadOnlyPosture(t *testing.T) {
	for _, slug := range []string{"fable", "planner", "tester"} {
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
