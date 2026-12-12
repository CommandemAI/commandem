package compile

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// codexFile is the TOML table codex's custom-agent loader reads. Field set
// and required-ness verified TWICE against learn.chatgpt.com/docs/
// agent-configuration/subagents (fetched 2026-10-13; developers.openai.com
// 308-redirects there as of this date) and independently confirmed against
// the installed codex-darwin-arm64 0.160.0 native binary's own validation
// error strings ("agent role file at <path> must contain a TOML table",
// "must define a non-empty `name`", "% must define `developer_instructions`",
// "developer_instructions cannot be blank", "must define a description").
//
// CORRECTION against the design doc (recorded here and in
// the agent builder design note (internal) section 2.1/2.2/4.1): the design doc listed
// `sandbox_mode` and `mcp_servers` as optional fields of this file, and had
// permissions.mode map to sandbox_mode = "read-only"/"workspace-write".
// Neither is real. The docs state VERBATIM: "Other session settings,
// including `sandbox_mode`, `approval_policy`, `model_provider`, and
// `mcp_servers`, don't override the parent configuration when placed in a
// custom agent file... A custom agent file can't replace those settings,"
// and again: "Custom agents inherit the parent's permissions, provider, and
// MCP servers but cannot override those settings." So this struct has no
// SandboxMode or MCPServers field at all -- codexPermissionWarnings and
// codexMCPWarnings below explain the gap instead of emitting dead config.
// The one REAL capability lever the docs document is `features.shell_tool`
// (a boolean under `[features]`), which this compiler uses for
// permissions.mode=plan instead.
type codexFile struct {
	Name                  string         `toml:"name"`
	Description           string         `toml:"description"`
	DeveloperInstructions string         `toml:"developer_instructions"`
	Model                 string         `toml:"model,omitempty"`
	ModelReasoningEffort  string         `toml:"model_reasoning_effort,omitempty"`
	Features              *codexFeatures `toml:"features,omitempty"`
}

type codexFeatures struct {
	ShellTool *bool `toml:"shell_tool,omitempty"`
}

// compileCodex renders .codex/agents/<slug>.toml. Encoded with
// github.com/BurntSushi/toml's own Encoder (already a direct dependency)
// rather than hand-building TOML strings, so multi-line system prompts and
// any quote/backslash content in name/description are escaped correctly by
// a real TOML writer instead of a bespoke one.
func compileCodex(def agentdef.Definition, workingDir string) (Plan, error) {
	if looksLikeClaudeModel(def.Model.ID) {
		// TestCodexRefusesClaudeModel. The docs' examples use only OpenAI
		// identifiers (gpt-6-luna, gpt-6.1-sol) and say nothing about
		// cross-vendor ids; "Custom agents inherit the parent's... provider"
		// means a claude id under codex's own provider is not just
		// untested, it is a guaranteed engine mismatch at spawn time. This
		// is the one target that REFUSES rather than warns-and-drops
		// (section 2.2's "a claude id is refused: engine mismatch"),
		// because there is no sane file to emit, not because the field is
		// merely unsupported.
		return Plan{}, &IncompatibleError{
			Target: agentdef.CompileCodex,
			Reason: "this agent is pinned to a Claude model, which Codex cannot run",
			cause:  fmt.Errorf("compile codex: model %q looks like a claude model id; codex is an OpenAI-provider engine and cannot use it (engine mismatch)", def.Model.ID),
		}
	}

	plan := Plan{Target: agentdef.CompileCodex}
	plan.Warnings = append(plan.Warnings, codexShellOnlyWarning(def)...)

	file := codexFile{
		Name:                  def.Slug,
		Description:           def.Description,
		DeveloperInstructions: def.System,
		Model:                 def.Model.ID,
		ModelReasoningEffort:  def.Model.Effort,
	}
	if shellTool, explicit := codexShellTool(def); explicit {
		file.Features = &codexFeatures{ShellTool: &shellTool}
	}

	plan.Warnings = append(plan.Warnings, codexPermissionWarnings(def)...)
	plan.Warnings = append(plan.Warnings, codexMCPWarnings(def)...)
	plan.Warnings = append(plan.Warnings, codexSkillsWarnings(def)...)

	bodyBytes, err := toml.Marshal(file)
	if err != nil {
		return Plan{}, fmt.Errorf("compile codex: render TOML: %w", err)
	}

	var body []byte
	for _, line := range runtimeDisclosures(def) {
		body = append(body, []byte("# "+line+"\n")...)
	}
	body = append(body, bodyBytes...)

	data, hash := renderWithMarker(def.Slug, sourcePath(def.Slug), 0, body)
	plan.Files = []File{{
		Path:       filepath.Join(".codex", "agents", def.Slug+".toml"),
		Data:       data,
		MarkerHash: hash,
	}}
	return plan, nil
}

// looksLikeClaudeModel matches commandem's own claude model-id convention
// throughout this codebase (claude-opus-5-5, claude-sonnet-5, claude-haiku-
// 5-5, ...): anything starting with "claude".
func looksLikeClaudeModel(id string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(id)), "claude")
}

// codexShellOnlyWarning explains, once, that codex has no per-tool
// capability list at all (section 2.2's "n/a: no tool list; expressed only
// via sandbox_mode (lossy)" row -- corrected here to features.shell_tool,
// see the codexFile doc comment) -- every capability beyond bash/no-bash is
// silently inexpressible, which is worth one combined warning rather than
// one per capability.
func codexShellOnlyWarning(def agentdef.Definition) []Warning {
	if len(def.Tools.Allow) == 0 {
		return nil
	}
	return []Warning{{
		Target:  agentdef.CompileCodex,
		Field:   "tools.allow",
		Message: "codex subagent files have no per-tool capability list; the only expressible lever is features.shell_tool (on/off), derived from permissions.mode and whether \"bash\" is allowed",
	}}
}

// codexShellTool derives features.shell_tool: off for an explicit read-only
// (plan) definition, or when tools.allow is explicitly scoped and excludes
// bash. Otherwise the field is omitted (codex's own default, true, applies
// -- consistent with "n/a" meaning nothing is lost when nothing was asked
// for).
func codexShellTool(def agentdef.Definition) (value bool, explicit bool) {
	if def.Permissions.Mode == agentdef.PermissionPlan {
		return false, true
	}
	if len(def.Tools.Allow) > 0 && !containsCapability(def.Tools.Allow, "bash") {
		return false, true
	}
	return true, false
}

func containsCapability(allow []string, want string) bool {
	for _, c := range allow {
		if c == want {
			return true
		}
	}
	return false
}

// codexPermissionWarnings discloses the collapse the corrected mapping
// creates: `ask` and `edit` both inherit the parent session's
// approval_policy verbatim (there is no file-level distinction between
// them), and allow_web has nothing to lift here (codex's web access is
// controlled by the inherited sandbox, not a WebFetch-shaped tool).
func codexPermissionWarnings(def agentdef.Definition) []Warning {
	var warnings []Warning
	if def.Permissions.Mode == agentdef.PermissionAsk || def.Permissions.Mode == agentdef.PermissionEdit {
		warnings = append(warnings, Warning{
			Target:  agentdef.CompileCodex,
			Field:   "permissions.mode",
			Message: "codex subagent files cannot set approval_policy; ask and edit both inherit the parent session's approval policy unchanged",
		})
	}
	if def.Permissions.AllowWeb {
		warnings = append(warnings, Warning{
			Target:  agentdef.CompileCodex,
			Field:   "permissions.allow_web",
			Message: "codex subagent files cannot set sandbox_mode; network access is controlled by the inherited parent-session sandbox, not a per-agent toggle",
		})
	}
	return warnings
}

// codexMCPWarnings: see the codexFile doc comment -- mcp_servers "can't
// override" the parent session's, so a server named in the definition is
// never applied to this target.
func codexMCPWarnings(def agentdef.Definition) []Warning {
	if len(def.MCPServers) == 0 {
		return nil
	}
	names := make([]string, 0, len(def.MCPServers))
	for _, s := range def.MCPServers {
		names = append(names, s.Name)
	}
	return []Warning{{
		Target:  agentdef.CompileCodex,
		Field:   "mcp_servers",
		Message: fmt.Sprintf("codex subagent files cannot scope MCP servers per agent (they inherit the parent session's and \"can't override\" them); %s not applied to this target -- configure them in ~/.codex/config.toml or the project's .codex/config.toml instead", strings.Join(names, ", ")),
	}}
}

// codexSkillsWarnings: codex's documented skills.config mechanism DISABLES
// specific bundled skills (default on); it has no documented way to PRELOAD
// an additional named skill the way claude/antigravity's `skills:` field
// does, so commandem's skills list (which names skills to enable) has no
// faithful translation here.
func codexSkillsWarnings(def agentdef.Definition) []Warning {
	if len(def.Skills) == 0 {
		return nil
	}
	return []Warning{{
		Target:  agentdef.CompileCodex,
		Field:   "skills",
		Message: "codex's skills.config disables specific bundled skills; it has no mechanism to preload additional named ones, so skills are not applied to this target",
	}}
}
