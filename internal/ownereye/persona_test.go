package ownereye

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// personaPath is the DRAFT Owner's Eye commandem.agent persona (Mission
// 801). It deliberately lives under docs/, not internal/agentdef/templates
// -- see docs/owners-eye.md's "Owner's Eye persona (draft)" section for why
// (that directory's embedded template count is pinned by a separate,
// coordinator-scoped slice's test).
const personaPath = "../../docs/owners-eye-persona.toml"

// TestPersonaValidatesThroughAgentdef proves the draft persona is a real,
// valid commandem.agent definition: agentdef.Decode parses it AND runs the
// shared validator (Decode calls Validate internally) before returning. A
// malformed or policy-violating draft fails this test, not silently.
//
// Red-before (done by hand, not left in the test): dropping the required
// `schema = "commandem.agent"` line from a scratch copy of the file made
// Decode return an error ("agent schema must be..."); restoring it passed
// again -- the same discrimination proof the templates package's own gate
// tests use.
func TestPersonaValidatesThroughAgentdef(t *testing.T) {
	data, err := os.ReadFile(personaPath)
	if err != nil {
		t.Fatalf("read %s: %v", personaPath, err)
	}
	def, err := agentdef.Decode(data, agentdef.FormatTOML)
	if err != nil {
		t.Fatalf("persona failed to decode/validate: %v", err)
	}
	if def.Slug != "owners-eye-auditor" {
		t.Fatalf("persona slug = %q, want owners-eye-auditor", def.Slug)
	}
	if def.Permissions.Policy != "fleet" {
		t.Fatalf("persona permissions.policy = %q, want fleet (a definition cannot remove the policy floor)", def.Permissions.Policy)
	}
	// Read-only by design: the auditor observes and files findings, it
	// never fixes anything itself -- plan mode, no edit/write tool.
	if def.Permissions.Mode != agentdef.PermissionPlan {
		t.Fatalf("persona permissions.mode = %q, want plan (the auditor must stay read-only)", def.Permissions.Mode)
	}
	for _, tool := range def.Tools.Allow {
		if tool == "edit" || tool == "write" || tool == "bash" {
			t.Fatalf("persona tools.allow contains unscoped %q; the auditor must stay confined to read + its two named commands", tool)
		}
	}
	if def.Properties.Outcome == nil || strings.TrimSpace(def.Properties.Outcome.Goal) == "" {
		t.Fatal("persona declares no outcome.goal")
	}
}

// TestPersonaDecodeFailsOnMissingSchema is the RED half shown as a real
// test (not just the doc-comment's by-hand note): the exact same content
// with the schema line stripped must fail Decode, proving this test would
// have caught a broken draft rather than passing vacuously.
func TestPersonaDecodeFailsOnMissingSchema(t *testing.T) {
	data, err := os.ReadFile(personaPath)
	if err != nil {
		t.Fatalf("read %s: %v", personaPath, err)
	}
	broken := strings.Replace(string(data), `schema  = "commandem.agent"`, "", 1)
	if broken == string(data) {
		t.Fatal("test fixture did not actually strip the schema line -- update the literal to match the file")
	}
	if _, err := agentdef.Decode([]byte(broken), agentdef.FormatTOML); err == nil {
		t.Fatal("decoding the persona with no schema field should fail, got nil error")
	}
}
