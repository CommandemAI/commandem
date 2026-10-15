package agentdef

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	// ErrManagedUnsupportedEdit prevents an unmodeled edit from silently changing
	// hosted semantics. The imported original remains available in Managed.Raw.
	ErrManagedUnsupportedEdit = errors.New("Managed export cannot represent this edit without an explicit mapping")
	// ErrManagedPermissionPolicy records the unresolved design decision instead
	// of reusing imported auto or inventing an always_allow permission policy.
	ErrManagedPermissionPolicy = errors.New("Managed permission-policy edit refused: owner decision D7 is unresolved")
)

const managedMultiagentType = "multiagent_20261001"
const managedToolsetType = "agent_toolset_20260401"

// ImportManaged reads a Console YAML or API JSON agent. The full wire object is
// retained as JSON, including absence, null, unknown fields and imported value
// forms. Local defaults compose with the fleet policy; imported server-side
// auto and the Console's model/advisor pairing are never treated as local
// execution authority or corrected by this translation layer.
func ImportManaged(data []byte, format Format) (Definition, error) {
	if format != FormatJSON && format != FormatYAML {
		return Definition{}, fmt.Errorf("Managed import requires json or yaml, got %q", format)
	}
	object, err := DecodeObject(data, format)
	if err != nil {
		return Definition{}, fmt.Errorf("decode Managed agent: %w", err)
	}
	if format == FormatYAML {
		if err := managedYAMLStrings(data); err != nil {
			return Definition{}, err
		}
	}
	def, err := managedProjection(object)
	if err != nil {
		return Definition{}, err
	}
	raw, err := EncodeObject(object, FormatJSON)
	if err != nil {
		return Definition{}, fmt.Errorf("retain Managed wire object: %w", err)
	}
	def.Managed.Raw = string(raw)
	def.Provenance.ImportedFrom = "managed-agents"
	def.Provenance.SourceSHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	if err := Validate(def); err != nil {
		return Definition{}, fmt.Errorf("validate imported agent definition: %w", err)
	}
	return def, nil
}

// ExportManaged overlays changed modeled fields onto the imported wire object.
// It does not serialize the whole Definition: that would invent defaults and
// expose routing, project scopes, local policy or other Commandem-only fields.
// Unmodeled edits and unresolved permission translations return an error.
// Server response fields are retained in provenance/raw but omitted on create.
// Callers presenting a successful payload must also show ManagedExportWarnings.
func ExportManaged(def Definition, format Format) ([]byte, error) {
	if format != FormatJSON && format != FormatYAML {
		return nil, fmt.Errorf("Managed export requires json or yaml, got %q", format)
	}
	if err := writableVersion(def); err != nil {
		return nil, err
	}
	if err := Validate(def); err != nil {
		return nil, fmt.Errorf("validate exported agent definition: %w", err)
	}
	object := map[string]any{}
	original := New("")
	if def.Managed.Raw != "" {
		var err error
		object, err = DecodeObject([]byte(def.Managed.Raw), FormatJSON)
		if err != nil {
			return nil, fmt.Errorf("decode retained Managed wire object: %w", err)
		}
		original, err = managedProjection(object)
		if err != nil {
			return nil, fmt.Errorf("project retained Managed wire object: %w", err)
		}
	}
	if def.Permissions != original.Permissions {
		return nil, ErrManagedPermissionPolicy
	}
	if !reflect.DeepEqual(def.Skills, original.Skills) {
		return nil, fmt.Errorf("skills require an explicit local-name to Managed-skill link: %w", ErrManagedUnsupportedEdit)
	}
	if !reflect.DeepEqual(def.Tools.Custom, original.Tools.Custom) {
		return nil, fmt.Errorf("hosted custom-tool edits have no local executor or verified wire mapping: %w", ErrManagedUnsupportedEdit)
	}
	for _, field := range []struct{ key, current, previous string }{
		{"name", def.Name, original.Name}, {"description", def.Description, original.Description}, {"system", def.System, original.System},
	} {
		if field.current != field.previous {
			object[field.key] = field.current
		}
	}
	if def.Model != original.Model {
		if err := managedPatchModel(object, def.Model, original.Model); err != nil {
			return nil, err
		}
	}
	if !reflect.DeepEqual(def.Metadata, original.Metadata) {
		if def.Metadata == nil {
			delete(object, "metadata")
		} else {
			object["metadata"] = def.Metadata
		}
	}
	if !reflect.DeepEqual(def.Tools.Allow, original.Tools.Allow) {
		if err := managedPatchCapabilities(object, def.Tools.Allow); err != nil {
			return nil, err
		}
	}
	if !reflect.DeepEqual(def.MCPServers, original.MCPServers) {
		if err := managedPatchMCPServers(object, def.MCPServers, original.MCPServers); err != nil {
			return nil, err
		}
	}
	if !reflect.DeepEqual(def.Multiagent, original.Multiagent) {
		if err := managedPatchMultiagent(object, def.Multiagent, original.Multiagent); err != nil {
			return nil, err
		}
	}
	for _, key := range []string{"id", "version", "created_at", "updated_at"} {
		delete(object, key)
	}
	result, err := EncodeObject(object, format)
	if err != nil {
		return nil, fmt.Errorf("encode Managed agent: %w", err)
	}
	return result, nil
}

// managedKnownCapabilities is managedCapability's vocabulary in a stable,
// deterministic order, so an originated toolset's configs[] array (and
// therefore its JSON bytes) don't vary run to run the way ranging a map
// would.
var managedKnownCapabilities = []string{"bash", "read", "write", "edit", "glob", "grep", "web_fetch", "web_search"}

// OriginateManaged builds a FRESH Managed Agents "create agent" request body
// (POST /v1/agents, agent-setup.md "Create an agent") directly from a
// LOCALLY AUTHORED definition that carries no imported Managed.Raw -- the
// create-from-local path `agents --deploy` needs (M3b, design-agent-
// builder.md section 5.2's roadmap follow-up, t-8198669e).
//
// ExportManaged's overlay contract is deliberately narrower (its own doc
// comment: "does not serialize the whole Definition... would invent
// defaults"): it PATCHES an object the agent was imported from, and
// correctly refuses a definition with no such object ("lacks an explicit
// modeled configuration" -- an honest round-trip-safety boundary, pinned by
// test/e2e's TestAgentdefValidateExportConvert, not a bug to route around).
// This function is the other half, for the definition ExportManaged was
// never meant to serve: one authored from a template or by hand, with
// nothing to overlay onto. It reuses the SAME proven wire-shape helpers
// ExportManaged's edit path uses (managedPatchModel/MCPServers/Multiagent)
// against a fresh empty object and a zero-value "previous", which those
// helpers already handle correctly when previous is nil/zero (see each
// one's own doc comment) -- so no new wire-shape logic is invented here,
// only a fresh starting object and the D7 permission mapping ExportManaged
// structurally cannot make (it only ever carries an imported, already-
// resolved policy forward, or refuses the edit via ErrManagedPermissionPolicy).
// Callers presenting a successful payload must also show ManagedExportWarnings.
func OriginateManaged(def Definition) (map[string]any, error) {
	if err := writableVersion(def); err != nil {
		return nil, err
	}
	if def.Managed.Raw != "" {
		return nil, fmt.Errorf("agentdef: OriginateManaged is for a definition with no imported Managed object; ExportManaged edits an imported one")
	}
	if err := Validate(def); err != nil {
		return nil, fmt.Errorf("validate agent definition: %w", err)
	}
	// Managed Agents has no concept of commandem's routing.role -- it is a
	// Commandem-only field (section 1.3's mapping table: "none |
	// routing.* | cmd-only"). A definition that resolves its model through
	// a role (e.g. the Blank template, on purpose: "resolves through the
	// `worker` role so the owner's roles bindings decide the engine") has
	// no model id Managed can read. Refusing with a clear reason here
	// mirrors the project's standing doctrine of never guessing a wire
	// value (2.3's "An unverified cell is emitted as a warning, never as a
	// guessed name") -- resolving a role to a concrete model id at deploy
	// time is a real feature, deliberately left for a future unit.
	if strings.TrimSpace(def.Model.ID) == "" {
		return nil, fmt.Errorf("agent %q has no model.id (it resolves via routing.role=%q, a commandem-only routing concept Managed Agents cannot read); set [model] id explicitly before --deploy", def.Slug, def.Routing.Role)
	}
	if err := managedRequireOriginatedAdvisorModel(def); err != nil {
		return nil, err
	}
	if len(def.Tools.Custom) > 0 {
		return nil, fmt.Errorf("hosted custom-tool edits have no local executor or verified wire mapping: %w", ErrManagedUnsupportedEdit)
	}
	if len(def.Skills) > 0 {
		return nil, fmt.Errorf("skills require an explicit local-name to Managed-skill link: %w", ErrManagedUnsupportedEdit)
	}

	object := map[string]any{"name": def.Name}
	if def.Description != "" {
		object["description"] = def.Description
	}
	if def.System != "" {
		object["system"] = def.System
	}
	if err := managedPatchModel(object, def.Model, Model{}); err != nil {
		return nil, err
	}
	if len(def.Metadata) > 0 {
		object["metadata"] = def.Metadata
	}
	// Attaching the agent_toolset_20260401 tool with NO configs[] grants
	// the server's FULL default toolset (every capability), gated only by
	// default_config.permission_policy -- the owner fixtures show this is
	// what the Console itself emits (Appendix A.1/A.2, neither carries
	// configs). Commandem's translation is deliberately more conservative:
	// a definition that declared NO capabilities at all gets no toolset
	// (least-surprise -- a locally-declared empty Tools.Allow must never
	// silently become every Managed tool); one with a declared set gets
	// exactly that set as explicit true/false configs (mapped, 1.3).
	if len(def.Tools.Allow) > 0 {
		toolset, err := managedOriginateToolset(def)
		if err != nil {
			return nil, err
		}
		object["tools"] = []any{toolset}
	}
	if err := managedPatchMCPServers(object, def.MCPServers, nil); err != nil {
		return nil, err
	}
	if err := managedPatchMultiagent(object, def.Multiagent, nil); err != nil {
		return nil, err
	}
	return object, nil
}

// managedRequireOriginatedAdvisorModel applies only to fresh create requests.
// A local role is not a Managed model id; do not emit an enabled advisor whose
// required wire model would be absent or guessed. Imported objects retain their
// original value forms through ExportManaged's separate overlay path.
func managedRequireOriginatedAdvisorModel(def Definition) error {
	if def.Multiagent == nil || def.Multiagent.Advisor == nil || !def.Multiagent.Advisor.Enabled {
		return nil
	}
	advisor := def.Multiagent.Advisor
	if strings.TrimSpace(advisor.Model) == "" {
		return fmt.Errorf("agent %q has no multiagent.advisor.model (advisor role=%q is a commandem-only routing concept Managed Agents cannot read); set [multiagent.advisor] model explicitly before --deploy", def.Slug, advisor.Role)
	}
	return nil
}

// managedOriginateToolset builds the single agent_toolset_20260401 tool
// entry for a freshly originated agent: default_config.permission_policy
// per D7 (section 9 -- the design's own recommended option, taken per the
// unit's working agreement since D7 itself is still an open owner
// decision), plus one explicit configs[] entry per KNOWN capability
// (managedKnownCapabilities) when any are declared, so Tools.Allow
// round-trips through managedProjection exactly the way an imported
// agent's configs do (TestOriginateManagedCapabilityConfigsRoundTrip).
func managedOriginateToolset(def Definition) (map[string]any, error) {
	toolset := map[string]any{
		"type":           managedToolsetType,
		"default_config": map[string]any{"permission_policy": map[string]any{"type": managedOriginatePolicy(def)}},
	}
	if len(def.Tools.Allow) == 0 {
		return toolset, nil
	}
	allowed := map[string]bool{}
	for _, name := range def.Tools.Allow {
		if !managedCapability(name) {
			return nil, fmt.Errorf("capability %q has no verified Managed mapping: %w", name, ErrManagedUnsupportedEdit)
		}
		allowed[name] = true
	}
	configs := make([]any, 0, len(managedKnownCapabilities))
	for _, name := range managedKnownCapabilities {
		configs = append(configs, map[string]any{"type": name, "name": name, "enabled": allowed[name]})
	}
	toolset["configs"] = configs
	return toolset, nil
}

// managedOriginatePolicy is D7 (section 9): "always_ask for ask/edit modes
// and always_allow only for read-only capability sets; never emit auto
// unless it was imported and left untouched." auto never applies here by
// construction -- this path has nothing imported to leave untouched.
func managedOriginatePolicy(def Definition) string {
	if def.Permissions.Mode == PermissionAsk || def.Permissions.Mode == PermissionEdit {
		return "always_ask"
	}
	for _, name := range def.Tools.Allow {
		switch name {
		case "read", "grep", "glob", "web_fetch", "web_search":
			continue
		default:
			return "always_ask"
		}
	}
	return "always_allow"
}

func managedProjection(object map[string]any) (Definition, error) {
	name, err := managedString(object, "name", true, "name")
	if err != nil {
		return Definition{}, err
	}
	def := New(name)
	// Names accepted by Managed need not produce an ASCII filesystem identifier.
	// Keep the exact name and use a full content hash only for an invalid slug.
	if !IsSlug(def.Slug) {
		def.Slug = fmt.Sprintf("agent-%x", sha256.Sum256([]byte(name)))
	}
	if def.Description, err = managedString(object, "description", false, "description"); err != nil {
		return Definition{}, err
	}
	if def.System, err = managedString(object, "system", false, "system"); err != nil {
		return Definition{}, err
	}
	if value, present := object["model"]; present {
		if def.Model, err = managedModel(value, "model"); err != nil {
			return Definition{}, err
		}
	}
	if value, present := object["metadata"]; present && value != nil {
		if def.Metadata, err = managedMap(value, "metadata"); err != nil {
			return Definition{}, err
		}
	}
	if value, present := object["tools"]; present && value != nil {
		entries, err := managedList(value, "tools")
		if err != nil {
			return Definition{}, err
		}
		seen := map[string]bool{}
		for index, value := range entries {
			path := fmt.Sprintf("tools[%d]", index)
			tool, err := managedMap(value, path)
			if err != nil {
				return Definition{}, err
			}
			kind, err := managedString(tool, "type", true, path+".type")
			if err != nil {
				return Definition{}, err
			}
			switch kind {
			case managedToolsetType:
				// Configurations whose enabled boolean is explicit can be mapped without
				// guessing the server's omitted defaults or unknown configuration shapes.
				if value, present := tool["configs"]; present {
					configs, err := managedList(value, path+".configs")
					if err != nil {
						return Definition{}, err
					}
					for configIndex, value := range configs {
						configPath := fmt.Sprintf("%s.configs[%d]", path, configIndex)
						config, err := managedMap(value, configPath)
						if err != nil {
							return Definition{}, err
						}
						capability, err := managedString(config, "type", true, configPath+".type")
						if err != nil {
							return Definition{}, err
						}
						enabled, explicit := config["enabled"].(bool)
						if explicit && enabled && managedCapability(capability) && !seen[capability] {
							def.Tools.Allow = append(def.Tools.Allow, capability)
							seen[capability] = true
						}
					}
				}
			case "custom":
				def.Tools.Custom = append(def.Tools.Custom, tool)
			}
		}
	}
	if value, present := object["mcp_servers"]; present && value != nil {
		entries, err := managedList(value, "mcp_servers")
		if err != nil {
			return Definition{}, err
		}
		for index, value := range entries {
			path := fmt.Sprintf("mcp_servers[%d]", index)
			server, err := managedMap(value, path)
			if err != nil {
				return Definition{}, err
			}
			kind, err := managedString(server, "type", true, path+".type")
			if err != nil {
				return Definition{}, err
			}
			if kind != "url" {
				continue
			}
			name, err := managedString(server, "name", true, path+".name")
			if err != nil {
				return Definition{}, err
			}
			url, err := managedString(server, "url", true, path+".url")
			if err != nil {
				return Definition{}, err
			}
			def.MCPServers = append(def.MCPServers, MCPServer{Name: name, Type: kind, URL: url})
		}
	}
	if value, present := object["multiagent"]; present && value != nil {
		block, err := managedMap(value, "multiagent")
		if err != nil {
			return Definition{}, err
		}
		kind, err := managedString(block, "type", true, "multiagent.type")
		if err != nil {
			return Definition{}, err
		}
		if kind == managedMultiagentType {
			def.Multiagent = &Multiagent{}
			if value, present := block["workflows"]; present {
				def.Multiagent.Workflows, err = managedGroup(value, "multiagent.workflows")
				if err != nil {
					return Definition{}, err
				}
			}
			if value, present := block["subagents"]; present {
				def.Multiagent.Subagents, err = managedGroup(value, "multiagent.subagents")
				if err != nil {
					return Definition{}, err
				}
			}
			if value, present := block["advisor"]; present {
				def.Multiagent.Advisor, err = managedAdvisor(value)
				if err != nil {
					return Definition{}, err
				}
			}
		}
	}
	if _, hasID := object["id"]; hasID {
		id, err := managedString(object, "id", true, "id")
		if err != nil {
			return Definition{}, err
		}
		ref := &ManagedRef{AgentID: id}
		if value, present := object["version"]; present {
			ref.Version, err = managedInteger(value, "version")
			if err != nil {
				return Definition{}, err
			}
		}
		def.Provenance.Managed = ref
	} else if value, present := object["version"]; present {
		version, err := managedInteger(value, "version")
		if err != nil {
			return Definition{}, err
		}
		def.Provenance.Managed = &ManagedRef{Version: version}
	}
	return def, nil
}

func managedModel(value any, path string) (Model, error) {
	if id, ok := value.(string); ok {
		return Model{ID: id}, nil
	}
	object, err := managedMap(value, path)
	if err != nil {
		return Model{}, err
	}
	result := Model{}
	if result.ID, err = managedString(object, "id", false, path+".id"); err != nil {
		return Model{}, err
	}
	if value, present := object["effort"]; present {
		if result.Effort, err = managedStringOrType(value, path+".effort"); err != nil {
			return Model{}, err
		}
	}
	// These fields have no local meaning. Project only their known string form;
	// future forms remain opaque in raw rather than being coerced or rejected.
	result.Speed, _ = object["speed"].(string)
	result.InferenceGeo, _ = object["inference_geo"].(string)
	return result, nil
}

func managedGroup(value any, path string) (*AgentGroup, error) {
	object, err := managedMap(value, path)
	if err != nil {
		return nil, err
	}
	kind, err := managedString(object, "type", false, path+".type")
	if err != nil {
		return nil, err
	}
	if kind != "" && kind != "enabled" && kind != "disabled" {
		return nil, nil
	}
	result := &AgentGroup{Enabled: kind != "disabled"}
	if value, present := object["inline_agents"]; present {
		inline, err := managedMap(value, path+".inline_agents")
		if err != nil {
			return nil, err
		}
		kind, err := managedString(inline, "type", true, path+".inline_agents.type")
		if err != nil {
			return nil, err
		}
		if kind != "enabled" && kind != "disabled" {
			return nil, nil
		}
		result.Inline = kind == "enabled"
	}
	if value, present := object["predefined_agents"]; present {
		entries, err := managedList(value, path+".predefined_agents")
		if err != nil {
			return nil, err
		}
		for index, value := range entries {
			refPath := fmt.Sprintf("%s.predefined_agents[%d]", path, index)
			entry, err := managedMap(value, refPath)
			if err != nil {
				return nil, err
			}
			kind, err := managedString(entry, "type", true, refPath+".type")
			if err != nil {
				return nil, err
			}
			if kind != "agent" {
				continue
			}
			id, err := managedString(entry, "id", true, refPath+".id")
			if err != nil {
				return nil, err
			}
			ref := AgentRef{ID: id}
			if value, present := entry["version"]; present {
				ref.Version, err = managedInteger(value, refPath+".version")
				if err != nil {
					return nil, err
				}
			}
			result.Agents = append(result.Agents, ref)
		}
	}
	return result, nil
}

func managedAdvisor(value any) (*Advisor, error) {
	object, err := managedMap(value, "multiagent.advisor")
	if err != nil {
		return nil, err
	}
	kind, err := managedString(object, "type", false, "multiagent.advisor.type")
	if err != nil {
		return nil, err
	}
	if kind != "" && kind != "enabled" && kind != "disabled" {
		return nil, nil
	}
	result := &Advisor{Enabled: kind != "disabled", Role: "super"}
	if value, present := object["model"]; present {
		model, err := managedModel(value, "multiagent.advisor.model")
		if err != nil {
			return nil, err
		}
		result.Model = model.ID
	}
	return result, nil
}

func managedPatchModel(object map[string]any, current, previous Model) error {
	if old, ok := object["model"].(string); ok && current.Effort == "" && current.Speed == "" && current.InferenceGeo == "" {
		if current.ID != previous.ID {
			object["model"] = current.ID
		} else {
			object["model"] = old
		}
		return nil
	}
	block, ok := object["model"].(map[string]any)
	if !ok {
		block = map[string]any{}
		if previous.ID != "" {
			block["id"] = previous.ID
		}
		object["model"] = block
	}
	for _, field := range []struct{ key, current, previous string }{
		{"id", current.ID, previous.ID}, {"speed", current.Speed, previous.Speed}, {"inference_geo", current.InferenceGeo, previous.InferenceGeo},
	} {
		if field.current != field.previous {
			if value, present := block[field.key]; present && field.key != "id" {
				if _, modeled := value.(string); !modeled {
					return fmt.Errorf("model.%s has an unmodeled imported form: %w", field.key, ErrManagedUnsupportedEdit)
				}
			}
			managedSetOrDelete(block, field.key, field.current)
		}
	}
	if current.Effort != previous.Effort {
		if current.Effort == "" {
			delete(block, "effort")
		} else if effort, ok := block["effort"].(map[string]any); ok {
			effort["type"] = current.Effort
		} else {
			block["effort"] = current.Effort
		}
	}
	return nil
}

func managedPatchCapabilities(object map[string]any, current []string) error {
	desired := map[string]bool{}
	for _, name := range current {
		if !managedCapability(name) {
			return fmt.Errorf("capability %q has no verified Managed mapping: %w", name, ErrManagedUnsupportedEdit)
		}
		desired[name] = true
	}
	mapped := map[string]bool{}
	if entries, ok := object["tools"].([]any); ok {
		for _, value := range entries {
			tool, ok := value.(map[string]any)
			if !ok || tool["type"] != managedToolsetType {
				continue
			}
			configs, _ := tool["configs"].([]any)
			for _, value := range configs {
				config, ok := value.(map[string]any)
				if !ok {
					continue
				}
				capability, _ := config["type"].(string)
				_, explicit := config["enabled"].(bool)
				if !explicit || !managedCapability(capability) {
					continue
				}
				if mapped[capability] {
					return fmt.Errorf("capability %q has ambiguous repeated configurations: %w", capability, ErrManagedUnsupportedEdit)
				}
				config["enabled"] = desired[capability]
				mapped[capability] = true
			}
		}
	}
	for name := range desired {
		if !mapped[name] {
			return fmt.Errorf("capability %q lacks an explicit modeled configuration: %w", name, ErrManagedUnsupportedEdit)
		}
	}
	return nil
}

func managedPatchMCPServers(object map[string]any, current, previous []MCPServer) error {
	current = managedMCPExportSelection(current)
	if reflect.DeepEqual(current, previous) {
		return nil
	}
	originals := map[string]MCPServer{}
	for _, server := range previous {
		originals[server.Name] = server
	}
	desired := map[string]MCPServer{}
	for _, server := range current {
		if (server.Type != "" && server.Type != "url") || server.URL == "" {
			return fmt.Errorf("MCP server %q requires a supported hosted endpoint: %w", server.Name, ErrManagedUnsupportedEdit)
		}
		if _, duplicate := desired[server.Name]; duplicate {
			return fmt.Errorf("duplicate MCP server name %q: %w", server.Name, ErrManagedUnsupportedEdit)
		}
		if original, ok := originals[server.Name]; ok {
			if !reflect.DeepEqual(server.Tools, original.Tools) {
				return fmt.Errorf("MCP tool selections require a verified mcp_toolset mapping: %w", ErrManagedUnsupportedEdit)
			}
		} else if len(server.Tools) != 0 {
			return fmt.Errorf("MCP tool selections require a verified mcp_toolset mapping: %w", ErrManagedUnsupportedEdit)
		}
		desired[server.Name] = server
	}
	entries, _ := object["mcp_servers"].([]any)
	result := make([]any, 0, len(entries)+len(current))
	written := map[string]bool{}
	for _, value := range entries {
		server, ok := value.(map[string]any)
		if !ok || server["type"] != "url" {
			result = append(result, value)
			continue
		}
		name, _ := server["name"].(string)
		if written[name] {
			return fmt.Errorf("MCP server %q has ambiguous wire entries: %w", name, ErrManagedUnsupportedEdit)
		}
		if edited, ok := desired[name]; ok {
			server["url"] = edited.URL
			result = append(result, server)
			written[name] = true
		}
	}
	for _, server := range current {
		if !written[server.Name] {
			result = append(result, map[string]any{"type": "url", "name": server.Name, "url": server.URL})
			written[server.Name] = true
		}
	}
	if current == nil && len(result) == 0 {
		delete(object, "mcp_servers")
	} else {
		object["mcp_servers"] = result
	}
	return nil
}

func managedPatchMultiagent(object map[string]any, current, previous *Multiagent) error {
	if current == nil {
		delete(object, "multiagent")
		return nil
	}
	block, ok := object["multiagent"].(map[string]any)
	if ok && block["type"] != managedMultiagentType {
		return fmt.Errorf("unmodeled multiagent type cannot be replaced implicitly: %w", ErrManagedUnsupportedEdit)
	}
	if !ok {
		block = map[string]any{"type": managedMultiagentType}
		object["multiagent"] = block
	}
	old := &Multiagent{}
	if previous != nil {
		old = previous
	}
	for _, group := range []struct {
		key               string
		current, previous *AgentGroup
	}{
		{"workflows", current.Workflows, old.Workflows}, {"subagents", current.Subagents, old.Subagents},
	} {
		if reflect.DeepEqual(group.current, group.previous) {
			continue
		}
		if err := managedPatchGroup(block, group.key, group.current, group.previous); err != nil {
			return err
		}
	}
	if !reflect.DeepEqual(current.Advisor, old.Advisor) {
		if current.Advisor == nil {
			delete(block, "advisor")
		} else {
			advisor, ok := block["advisor"].(map[string]any)
			if ok && old.Advisor == nil {
				return fmt.Errorf("unmodeled advisor cannot be replaced implicitly: %w", ErrManagedUnsupportedEdit)
			}
			if !ok {
				advisor = map[string]any{}
				block["advisor"] = advisor
			}
			previous := &Advisor{}
			if old.Advisor != nil {
				previous = old.Advisor
			}
			if current.Advisor.Role != previous.Role && current.Advisor.Role != "super" {
				return fmt.Errorf("advisor role needs an explicit bound-model resolution: %w", ErrManagedUnsupportedEdit)
			}
			if current.Advisor.Enabled != previous.Enabled || old.Advisor == nil {
				advisor["type"] = managedEnabled(current.Advisor.Enabled)
			}
			if current.Advisor.Model != previous.Model {
				if model, ok := advisor["model"].(map[string]any); ok {
					managedSetOrDelete(model, "id", current.Advisor.Model)
				} else {
					managedSetOrDelete(advisor, "model", current.Advisor.Model)
				}
			}
		}
	}
	return nil
}

func managedPatchGroup(block map[string]any, key string, current, previous *AgentGroup) error {
	if current == nil {
		delete(block, key)
		return nil
	}
	object, ok := block[key].(map[string]any)
	if ok && previous == nil {
		return fmt.Errorf("unmodeled %s cannot be replaced implicitly: %w", key, ErrManagedUnsupportedEdit)
	}
	if !ok {
		object = map[string]any{}
		block[key] = object
	}
	old := &AgentGroup{}
	if previous != nil {
		old = previous
	}
	if current.Enabled != old.Enabled || previous == nil {
		object["type"] = managedEnabled(current.Enabled)
	}
	if current.Inline != old.Inline || previous == nil {
		inline, ok := object["inline_agents"].(map[string]any)
		if !ok {
			inline = map[string]any{}
			object["inline_agents"] = inline
		}
		inline["type"] = managedEnabled(current.Inline)
	}
	if !reflect.DeepEqual(current.Agents, old.Agents) {
		entries, _ := object["predefined_agents"].([]any)
		result := make([]any, 0, len(entries)+len(current.Agents))
		desired := map[string]AgentRef{}
		for _, agent := range current.Agents {
			if agent.ID == "" || agent.Slug != "" {
				return fmt.Errorf("%s local agents require deployed Managed identities: %w", key, ErrManagedUnsupportedEdit)
			}
			if _, duplicate := desired[agent.ID]; duplicate {
				return fmt.Errorf("duplicate %s Managed id: %w", key, ErrManagedUnsupportedEdit)
			}
			desired[agent.ID] = agent
		}
		previousRefs := map[string]AgentRef{}
		for _, agent := range old.Agents {
			previousRefs[agent.ID] = agent
		}
		seen := map[string]bool{}
		for _, value := range entries {
			entry, ok := value.(map[string]any)
			if !ok || entry["type"] != "agent" {
				result = append(result, value)
				continue
			}
			id, _ := entry["id"].(string)
			if seen[id] {
				return fmt.Errorf("ambiguous %s Managed id: %w", key, ErrManagedUnsupportedEdit)
			}
			if agent, ok := desired[id]; ok {
				if original, found := previousRefs[id]; !found || agent.Version != original.Version {
					entry["version"] = agent.Version
				}
				result = append(result, entry)
				seen[id] = true
			}
		}
		for _, agent := range current.Agents {
			if !seen[agent.ID] {
				result = append(result, map[string]any{"type": "agent", "id": agent.ID, "version": agent.Version})
				seen[agent.ID] = true
			}
		}
		object["predefined_agents"] = result
	}
	return nil
}

func managedCapability(name string) bool {
	switch name {
	case "bash", "read", "write", "edit", "glob", "grep", "web_fetch", "web_search":
		return true
	}
	return false
}

func managedEnabled(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}
func managedSetOrDelete(object map[string]any, key, value string) {
	if value == "" {
		delete(object, key)
	} else {
		object[key] = value
	}
}
func managedMap(value any, path string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok || object == nil {
		return nil, fmt.Errorf("Managed %s must be an object", path)
	}
	return object, nil
}
func managedList(value any, path string) ([]any, error) {
	result, ok := value.([]any)
	if !ok || result == nil {
		return nil, fmt.Errorf("Managed %s must be an array", path)
	}
	return result, nil
}
func managedString(object map[string]any, key string, required bool, path string) (string, error) {
	value, present := object[key]
	if !present && !required {
		return "", nil
	}
	result, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("Managed %s must be a string", path)
	}
	return result, nil
}
func managedStringOrType(value any, path string) (string, error) {
	if result, ok := value.(string); ok {
		return result, nil
	}
	object, err := managedMap(value, path)
	if err != nil {
		return "", err
	}
	return managedString(object, "type", true, path+".type")
}
func managedInteger(value any, path string) (int, error) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, fmt.Errorf("Managed %s must be an integer", path)
	}
	result, err := strconv.Atoi(string(number))
	if err != nil || result < 0 {
		return 0, fmt.Errorf("Managed %s must be a nonnegative representable integer", path)
	}
	return result, nil
}

// YAML 1.2 leaves no/yes/on as strings, but they remain a known source of
// cross-parser scalar guessing. Refuse those plain spellings in modeled string
// fields with the explicit quoted fix. Unknown passthrough scalars remain data.
func managedYAMLStrings(data []byte) error {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("decode Managed YAML node: %w", err)
	}
	var visit func(*yaml.Node, []string, int) error
	visit = func(node *yaml.Node, path []string, depth int) error {
		if node == nil || depth > codecMaxDepth {
			return fmt.Errorf("Managed YAML nesting exceeds %d", codecMaxDepth)
		}
		if node.Kind == yaml.DocumentNode {
			for _, child := range node.Content {
				if err := visit(child, path, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		if node.Kind == yaml.AliasNode {
			return visit(node.Alias, path, depth+1)
		}
		if managedStringPath(path, node) {
			if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" || ambiguousYAMLString(node) {
				return fmt.Errorf("Managed %s must be a YAML string; quote the value as %s", strings.Join(path, "."), strconv.Quote(node.Value))
			}
		}
		switch node.Kind {
		case yaml.MappingNode:
			fields, err := yamlFieldNodes(node, map[*yaml.Node]bool{}, depth+1)
			if err != nil {
				return err
			}
			for key, child := range fields {
				next := append(append([]string(nil), path...), key)
				if err := visit(child, next, depth+1); err != nil {
					return err
				}
			}
		case yaml.SequenceNode:
			for _, child := range node.Content {
				next := append(append([]string(nil), path...), "[]")
				if err := visit(child, next, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return visit(&document, nil, 0)
}

func managedStringPath(path []string, node *yaml.Node) bool {
	value := strings.Join(path, ".")
	switch value {
	case "name", "description", "system", "id":
		return true
	case "model", "multiagent.advisor.model":
		return node.Kind != yaml.MappingNode
	case "model.id", "multiagent.advisor.model.id":
		return true
	case "model.speed", "model.inference_geo", "multiagent.advisor.model.speed", "multiagent.advisor.model.inference_geo":
		return node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str"
	case "model.effort", "multiagent.advisor.model.effort":
		return node.Kind != yaml.MappingNode
	case "model.effort.type", "multiagent.advisor.model.effort.type", "multiagent.type", "multiagent.workflows.type", "multiagent.subagents.type", "multiagent.advisor.type", "multiagent.workflows.inline_agents.type", "multiagent.subagents.inline_agents.type":
		return true
	case "tools.[].type", "tools.[].configs.[].type", "mcp_servers.[].type", "mcp_servers.[].name", "mcp_servers.[].url", "skills.[].type", "skills.[].skill_id":
		return true
	case "multiagent.workflows.predefined_agents.[].type", "multiagent.workflows.predefined_agents.[].id", "multiagent.subagents.predefined_agents.[].type", "multiagent.subagents.predefined_agents.[].id":
		return true
	}
	return false
}
