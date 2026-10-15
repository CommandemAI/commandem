package agentdef

// OriginateManaged tests (M3b, design-agent-builder.md section 5.2's
// "agents --deploy" roadmap follow-up, t-8198669e): ExportManaged's overlay
// contract only patches an IMPORTED Managed.Raw object (TestManagedUnsupported
// EditsRefused / TestAgentdefValidateExportConvert in test/e2e both pin that
// "lacks an explicit modeled configuration" refusal as the CORRECT behavior
// for --export without --deploy, and this file leaves it untouched). These
// tests cover the OTHER half: originating a FRESH Managed "create agent"
// request body directly from a locally authored definition that was never
// imported, the path `agents --deploy` needs.
//
// Seen RED: OriginateManaged did not exist before this unit; every case
// below failed to compile against internal/agentdef (undefined:
// OriginateManaged), then failed on the missing happy-path assertions once a
// stub was added. Each case's comment below records what specifically it
// pinned red.

import (
	"strings"
	"testing"
)

// originateBase returns a from-scratch definition with no imported
// Managed.Raw -- the shape `agents --create --template ...` (or a
// hand-authored .commandem/agents/<slug>.toml) produces, never
// `agents --import`.
func originateBase() Definition {
	def := New("Valid Bot")
	def.Model = Model{ID: "claude-opus-5-5", Effort: "low"}
	return def
}

// TestOriginateManagedRequiresNoImportedRaw pins that OriginateManaged is
// the from-scratch half: a definition carrying an imported Managed.Raw must
// go through ExportManaged's overlay machinery instead, never this path
// (the two must not silently produce different answers for the same
// def -- RED before this guard existed: nothing refused the call, so a
// definition imported-then-edited could originate a SECOND, divergent
// agent create request for what ExportManaged already treats as an edit).
func TestOriginateManagedRequiresNoImportedRaw(t *testing.T) {
	def := originateBase()
	def.Managed.Raw = `{"name":"Valid Bot","model":"claude-opus-5-5"}`
	if _, err := OriginateManaged(def); err == nil {
		t.Fatal("expected OriginateManaged to refuse a definition with an imported Managed.Raw")
	}
}

// TestOriginateManagedRequiresModel pins the honest refusal for a
// definition that resolves its engine/model through routing.role (e.g. the
// Blank template, which deliberately carries no model.id so the owner's
// `roles` bindings decide the engine) -- Managed Agents has no concept of a
// commandem role and REQUIRES a concrete model on create
// (managedagents.CreateAgent refuses the same way), so this must be a clear
// refusal, never a guessed model id or a request sent with no model at all.
func TestOriginateManagedRequiresModel(t *testing.T) {
	def := New("Role Routed")
	def.Routing.Role = "worker"
	// def.Model.ID intentionally left empty.
	if _, err := OriginateManaged(def); err == nil {
		t.Fatal("expected OriginateManaged to refuse a definition with no model.id")
	}
}

// TestOriginateManagedBasicShape pins the minimal valid create payload: name,
// model as an object (id + effort), and nothing else when the definition
// declares no tools/mcp/multiagent/metadata.
func TestOriginateManagedBasicShape(t *testing.T) {
	def := originateBase()
	def.Description = "A valid bot."
	def.System = "You are a valid bot."
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("OriginateManaged: %v", err)
	}
	if object["name"] != "Valid Bot" {
		t.Fatalf("name: got %v", object["name"])
	}
	if object["description"] != "A valid bot." {
		t.Fatalf("description: got %v", object["description"])
	}
	if object["system"] != "You are a valid bot." {
		t.Fatalf("system: got %v", object["system"])
	}
	model, ok := object["model"].(map[string]any)
	if !ok {
		t.Fatalf("model: expected an object, got %#v", object["model"])
	}
	if model["id"] != "claude-opus-5-5" || model["effort"] != "low" {
		t.Fatalf("model: got %#v", model)
	}
	if _, present := object["tools"]; present {
		t.Fatalf("tools must be absent when Tools.Allow is empty, got %#v", object["tools"])
	}
	if _, present := object["mcp_servers"]; present {
		t.Fatalf("mcp_servers must be absent when unset, got %#v", object["mcp_servers"])
	}
	if _, present := object["multiagent"]; present {
		t.Fatalf("multiagent must be absent when unset, got %#v", object["multiagent"])
	}
	if _, present := object["id"]; present {
		t.Fatalf("a create request must never carry a server-assigned id")
	}
}

// TestOriginateManagedPermissionPolicyD7 pins D7 (design-agent-builder.md
// section 9, the design's own RECOMMENDED option, taken per the working
// agreement since D7 itself is still an open owner decision): always_ask
// for permissions.mode ask/edit, always_allow only for a read-only
// capability set under mode plan, and always_ask again for a NON-read-only
// capability set even under plan (a write/edit/bash capability present
// means a human must be asked, regardless of mode) -- auto is NEVER emitted
// here, since D7 reserves it for an imported-and-untouched policy this
// from-scratch path by definition never has.
func TestOriginateManagedPermissionPolicyD7(t *testing.T) {
	cases := []struct {
		name   string
		mode   PermissionMode
		allow  []string
		policy string
	}{
		{"ask mode always asks", PermissionAsk, []string{"read"}, "always_ask"},
		{"edit mode always asks", PermissionEdit, []string{"read"}, "always_ask"},
		{"plan mode, read-only capabilities allows", PermissionPlan, []string{"read", "grep", "glob", "web_fetch", "web_search"}, "always_allow"},
		{"plan mode, write capability still asks", PermissionPlan, []string{"read", "write"}, "always_ask"},
		{"plan mode, bash capability still asks", PermissionPlan, []string{"bash"}, "always_ask"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			def := originateBase()
			def.Permissions = Permissions{Mode: c.mode, Policy: "fleet"}
			def.Tools.Allow = c.allow
			object, err := OriginateManaged(def)
			if err != nil {
				t.Fatalf("OriginateManaged: %v", err)
			}
			tools, ok := object["tools"].([]any)
			if !ok || len(tools) != 1 {
				t.Fatalf("expected exactly one tools entry, got %#v", object["tools"])
			}
			toolset := tools[0].(map[string]any)
			if toolset["type"] != managedToolsetType {
				t.Fatalf("toolset type: got %v", toolset["type"])
			}
			if got := policyType(t, toolset); got != c.policy {
				t.Fatalf("policy: got %q, want %q", got, c.policy)
			}
		})
	}
}

// TestOriginateManagedNoCapabilitiesOmitsToolset pins the least-surprise
// choice for a definition with NO declared capabilities at all: no toolset
// is attached, rather than the server's implicit full-toolset default
// (which the owner fixtures show a bare `{(owner request):
// "agent_toolset_20260401"}` with no configs grants). A locally declared
// empty Tools.Allow must never silently become every Managed tool.
func TestOriginateManagedNoCapabilitiesOmitsToolset(t *testing.T) {
	def := originateBase()
	def.Permissions = Permissions{Mode: PermissionPlan, Policy: "fleet"}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("OriginateManaged: %v", err)
	}
	if _, present := object["tools"]; present {
		t.Fatalf("expected no tools entry for a definition with no declared capabilities, got %#v", object["tools"])
	}
}

func policyType(t *testing.T, toolset map[string]any) string {
	t.Helper()
	defaultConfig, ok := toolset["default_config"].(map[string]any)
	if !ok {
		t.Fatalf("default_config missing: %#v", toolset)
	}
	policy, ok := defaultConfig["permission_policy"].(map[string]any)
	if !ok {
		t.Fatalf("permission_policy missing: %#v", defaultConfig)
	}
	s, _ := policy["type"].(string)
	return s
}

// TestOriginateManagedCapabilityConfigsRoundTrip pins that every declared
// Tools.Allow capability gets an EXPLICIT enabled=true config entry and
// every undeclared one of the 8 known capabilities gets an explicit
// enabled=false entry -- so the originated object round-trips through
// managedProjection (the same decoder ImportManaged uses) back to the exact
// same Tools.Allow set, proving the shape this unit emits is something the
// rest of agentdef (and, by the same decoder, the real API) can actually
// read back, not merely bytes that happen to marshal.
func TestOriginateManagedCapabilityConfigsRoundTrip(t *testing.T) {
	def := originateBase()
	def.Permissions = Permissions{Mode: PermissionAsk, Policy: "fleet"}
	def.Tools.Allow = []string{"read", "grep", "glob", "edit", "write", "bash"}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("OriginateManaged: %v", err)
	}
	projected, err := managedProjection(object)
	if err != nil {
		t.Fatalf("managedProjection(originated object): %v", err)
	}
	gotAllow := map[string]bool{}
	for _, c := range projected.Tools.Allow {
		gotAllow[c] = true
	}
	wantAllow := map[string]bool{"read": true, "grep": true, "glob": true, "edit": true, "write": true, "bash": true}
	for c := range wantAllow {
		if !gotAllow[c] {
			t.Errorf("expected capability %q to round-trip as allowed, did not", c)
		}
	}
	for _, c := range []string{"web_fetch", "web_search"} {
		if gotAllow[c] {
			t.Errorf("capability %q was not declared but round-tripped as allowed", c)
		}
	}
	if projected.Model.ID != def.Model.ID {
		t.Fatalf("model id: got %q, want %q", projected.Model.ID, def.Model.ID)
	}
}

// TestOriginateManagedCustomToolsRefused pins the same lossy-import boundary
// ExportManaged already enforces for a custom tool (no local executor or
// verified wire mapping exists): origination must refuse rather than send a
// custom-tool block the server would accept but commandem can never service.
func TestOriginateManagedCustomToolsRefused(t *testing.T) {
	def := originateBase()
	def.Tools.Custom = []map[string]any{{"type": "custom", "name": "lookup_order"}}
	if _, err := OriginateManaged(def); err == nil {
		t.Fatal("expected a custom tool to be refused")
	}
}

// TestOriginateManagedUnlinkedSkillRefused mirrors
// TestManagedUnsupportedEditsRefused's "unlinked skill" case for the
// origination path: a bare local skill name has no Managed skill_id to
// send, so it must refuse rather than guess or silently drop it.
func TestOriginateManagedUnlinkedSkillRefused(t *testing.T) {
	def := originateBase()
	def.Skills = []string{"causal-debugging"}
	if _, err := OriginateManaged(def); err == nil {
		t.Fatal("expected an unlinked skill to be refused")
	}
}

// TestOriginateManagedStdioMCPOmittedWithWarning follows D4's explicit
// owner contract: local commandem stdio cannot be reached by a hosted agent,
// so omit it with a warning while retaining the source definition. The former
// refusal assertion contradicted the documented interim behavior.
func TestOriginateManagedStdioMCPOmittedWithWarning(t *testing.T) {
	def := originateBase()
	def.MCPServers = []MCPServer{{Name: "commandem", Commandem: true, Tools: []string{"status"}}}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("D4 omission unexpectedly refused: %v", err)
	}
	if entries, _ := object["mcp_servers"].([]any); len(entries) != 0 {
		t.Fatalf("unhosted commandem stdio remains in Managed payload: %#v", entries)
	}
	warnings := ManagedExportWarnings(def)
	if len(warnings) != 1 || warnings[0].Field != "mcp_servers" || !strings.Contains(warnings[0].Message, "omitted") || !strings.Contains(warnings[0].Message, "stdio") {
		t.Fatalf("omission has no explicit warning: %#v", warnings)
	}
	if len(def.MCPServers) != 1 || !def.MCPServers[0].Commandem || def.MCPServers[0].Tools[0] != "status" {
		t.Fatal("omission edited the source definition")
	}
}

// TestOriginateManagedMultiagentShape pins that a declared Multiagent block
// originates in the exact wire shape managedProjection decodes (reusing
// managedPatchMultiagent against a fresh object), matching the owner's
// Blank fixture's advisor shape (Appendix A.1): {"type":"enabled",
// "model":"claude-haiku-5-5"}.
func TestOriginateManagedMultiagentShape(t *testing.T) {
	def := originateBase()
	def.Multiagent = &Multiagent{
		Workflows: &AgentGroup{Enabled: false},
		Subagents: &AgentGroup{Enabled: true, Inline: true},
		Advisor:   &Advisor{Enabled: true, Role: "super", Model: "claude-haiku-5-5"},
	}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("OriginateManaged: %v", err)
	}
	block, ok := object["multiagent"].(map[string]any)
	if !ok {
		t.Fatalf("multiagent missing: %#v", object)
	}
	if block["type"] != managedMultiagentType {
		t.Fatalf("multiagent.type: got %v", block["type"])
	}
	workflows, _ := block["workflows"].(map[string]any)
	if workflows["type"] != "disabled" {
		t.Fatalf("workflows.type: got %#v", workflows)
	}
	subagents, _ := block["subagents"].(map[string]any)
	if subagents["type"] != "enabled" {
		t.Fatalf("subagents.type: got %#v", subagents)
	}
	advisor, _ := block["advisor"].(map[string]any)
	if advisor["type"] != "enabled" || advisor["model"] != "claude-haiku-5-5" {
		t.Fatalf("advisor: got %#v", advisor)
	}
	// Round-trip through the same decoder ImportManaged uses.
	projected, err := managedProjection(object)
	if err != nil {
		t.Fatalf("managedProjection: %v", err)
	}
	if projected.Multiagent == nil || projected.Multiagent.Advisor == nil || projected.Multiagent.Advisor.Model != "claude-haiku-5-5" {
		t.Fatalf("round-tripped multiagent: %#v", projected.Multiagent)
	}
}

// TestOriginateManagedMetadataPreserved pins that declared metadata keys
// carry through (template provenance, e.g. metadata.template, per section
// 1.3's "exact" class), and that values are coerced to the string form the
// API accepts.
func TestOriginateManagedMetadataPreserved(t *testing.T) {
	def := originateBase()
	def.Metadata = map[string]any{"template": "deep-research"}
	object, err := OriginateManaged(def)
	if err != nil {
		t.Fatalf("OriginateManaged: %v", err)
	}
	md, ok := object["metadata"].(map[string]any)
	if !ok || md["template"] != "deep-research" {
		t.Fatalf("metadata: got %#v", object["metadata"])
	}
}

// TestOriginateManagedNewerSchemaRefused mirrors
// TestManagedFuturePortableSchemaIsReadOnly: a future-schema definition must
// never be converted into Managed wire data by EITHER export path.
func TestOriginateManagedNewerSchemaRefused(t *testing.T) {
	def := originateBase()
	def.Version = CurrentVersion + 1
	if _, err := OriginateManaged(def); err == nil || !strings.Contains(err.Error(), "newer schema") {
		t.Fatalf("expected a newer-schema refusal, got %v", err)
	}
}
