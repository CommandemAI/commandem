package compile

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// antigravityFrontmatter is the YAML frontmatter antigravity's (agy)
// Markdown custom-agent loader reads. Field set confirmed via the installed
// agy 1.3.4 binary's own CHANGELOG text (embedded in the binary, grepped
// 2026-10-13): "Markdown agents support `mainAgent`, `subagent`, `hidden`,
// `inheritMcp`, and `commandExecutionPolicy` frontmatter fields" (v1.1.6),
// cross-checked against antigravity.google/docs/subagents/ (fetched the
// same day), which lists the same fields plus `tools`, `model`,
// `mcpServers`, `skills`/`plugins`.
//
// commandExecutionPolicy's valid values are confirmed by the docs as
// off/auto/eager/sandbox (default sandbox); this compiler only ever emits
// "off" (permissions.mode=plan) or "sandbox" (ask/edit), matching the
// design doc's chosen mapping -- "auto"/"eager" have no Definition-level
// equivalent and are never emitted.
//
// CORRECTION against the design doc (recorded here and in
// the agent builder design note (internal) section 2.1): the target is a PER-AGENT
// DIRECTORY, not a flat file. The installed binary's own format string is
// "{workspace}/.agents/agents/{agent_name}/", and its error strings
// ("internal error: failed to write agent.md: %w", "...to format agent.md:
// %w") confirm the file inside that directory is always literally named
// agent.md -- so the real path is .agents/agents/<slug>/agent.md, not
// .agents/agents/<slug>.md.
type antigravityFrontmatter struct {
	Name                   string   `yaml:"name"`
	Description            string   `yaml:"description"`
	Tools                  []string `yaml:"tools,omitempty"`
	Subagent               *bool    `yaml:"subagent,omitempty"`
	Model                  string   `yaml:"model,omitempty"`
	CommandExecutionPolicy string   `yaml:"commandExecutionPolicy,omitempty"`
	MCPServers             []any    `yaml:"mcpServers,omitempty"`
	Skills                 []string `yaml:"skills,omitempty"`
}

func compileAntigravity(def agentdef.Definition, workingDir string) (Plan, error) {
	plan := Plan{Target: agentdef.CompileAntigravity}

	tools, toolWarnings := translateCapabilities(agentdef.CompileAntigravity, antigravityCapability, nonBashCapabilities(def.Tools.Allow))
	plan.Warnings = append(plan.Warnings, toolWarnings...)
	plan.Warnings = append(plan.Warnings, bashPatternWarnings(agentdef.CompileAntigravity, def.Tools.Allow)...)

	model, modelWarnings := antigravityModel(def.Model.ID)
	plan.Warnings = append(plan.Warnings, modelWarnings...)

	if def.Model.Effort != "" {
		plan.Warnings = append(plan.Warnings, Warning{Target: agentdef.CompileAntigravity, Field: "model.effort", Message: "antigravity has no per-agent reasoning-effort frontmatter field; use `--effort` at spawn"})
	}

	var subagent *bool
	if g := def.Multiagent; g != nil && g.Subagents != nil && g.Subagents.Enabled {
		enabled := true
		subagent = &enabled
		if len(g.Subagents.Agents) > 0 {
			plan.Warnings = append(plan.Warnings, Warning{
				Target:  agentdef.CompileAntigravity,
				Field:   "multiagent.subagents.agents",
				Message: "antigravity has no documented way to scope which named subagents this agent may invoke; it is only marked subagent: true (invokable by others), not restricted to specific targets",
			})
		}
	}

	if len(def.Skills) > 0 {
		plan.Warnings = append(plan.Warnings, Warning{
			Target:  agentdef.CompileAntigravity,
			Field:   "skills",
			Message: "antigravity's skills field is documented as file paths, not bare names; the exact path convention was not verified, so names are emitted as-is and may need adjustment",
		})
	}

	if def.Permissions.AllowWeb {
		plan.Warnings = append(plan.Warnings, Warning{Target: agentdef.CompileAntigravity, Field: "permissions.allow_web", Message: "antigravity has no per-agent egress toggle"})
	}

	fm := antigravityFrontmatter{
		Name:                   def.Slug,
		Description:            def.Description,
		Tools:                  tools,
		Subagent:               subagent,
		Model:                  model,
		CommandExecutionPolicy: antigravityCommandExecutionPolicy(def.Permissions.Mode),
		MCPServers:             translateMCPServers(def),
		Skills:                 append([]string(nil), def.Skills...),
	}

	var yamlBuf bytes.Buffer
	enc := yaml.NewEncoder(&yamlBuf)
	enc.SetIndent(2)
	if err := enc.Encode(fm); err != nil {
		return Plan{}, fmt.Errorf("compile antigravity: render frontmatter: %w", err)
	}
	_ = enc.Close()

	var body bytes.Buffer
	body.WriteString("---\n")
	for _, line := range runtimeDisclosures(def) {
		fmt.Fprintf(&body, "# %s\n", line)
	}
	body.Write(yamlBuf.Bytes())
	body.WriteString("---\n\n")
	body.WriteString(strings.TrimRight(def.System, "\n"))
	body.WriteString("\n")

	data, hash := renderWithMarker(def.Slug, sourcePath(def.Slug), 1, body.Bytes())
	plan.Files = []File{{
		Path:       filepath.Join(".agents", "agents", def.Slug, "agent.md"),
		Data:       data,
		MarkerHash: hash,
	}}
	return plan, nil
}

// antigravityModel confines model.id to the three documented values
// (inherit|flash|pro, antigravity.google/docs/subagents/, fetched
// 2026-10-13); anything else -- including a claude or gemini id -- falls
// back to "inherit" with a warning rather than being written verbatim
// (section 2.2's documented honesty: "other ids become inherit + warning",
// distinct from codex's hard refusal for the same situation).
func antigravityModel(id string) (string, []Warning) {
	switch id {
	case "", "inherit", "flash", "pro":
		return id, nil
	default:
		return "inherit", []Warning{{
			Target:  agentdef.CompileAntigravity,
			Field:   "model.id",
			Message: fmt.Sprintf("antigravity accepts only inherit|flash|pro in a subagent file; %q was not one of those, so model falls back to inherit", id),
		}}
	}
}

func antigravityCommandExecutionPolicy(mode agentdef.PermissionMode) string {
	switch mode {
	case agentdef.PermissionPlan:
		return "off"
	case agentdef.PermissionAsk, agentdef.PermissionEdit:
		return "sandbox"
	default:
		return ""
	}
}
