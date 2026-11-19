package compile

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// geminiFrontmatter is the YAML frontmatter gemini's subagent loader reads.
// Field set verified against geminicli.com/docs/core/subagents/ (fetched
// 2026-10-13): name, description, kind (local/remote, default local; no
// Definition field maps to it, so it is always omitted -- gemini's own
// "local" default applies), tools, mcpServers, model (defaults to the
// inherited model when absent), temperature and max_turns/timeout_mins
// (also no Definition field -- schema gaps, never emitted or warned about,
// same as claude's maxTurns).
type geminiFrontmatter struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Tools       []string `yaml:"tools,omitempty"`
	Model       string   `yaml:"model,omitempty"`
	MCPServers  []any    `yaml:"mcpServers,omitempty"`
}

// compileGemini renders .gemini/agents/<slug>.md.
func compileGemini(def agentdef.Definition, workingDir string) (Plan, error) {
	plan := Plan{Target: agentdef.CompileGemini}

	tools, toolWarnings := translateCapabilities(agentdef.CompileGemini, geminiCapability, nonBashCapabilities(def.Tools.Allow))
	plan.Warnings = append(plan.Warnings, toolWarnings...)
	plan.Warnings = append(plan.Warnings, bashPatternWarnings(agentdef.CompileGemini, def.Tools.Allow)...)

	if def.Model.Effort != "" {
		plan.Warnings = append(plan.Warnings, Warning{Target: agentdef.CompileGemini, Field: "model.effort", Message: "gemini has no per-agent reasoning-effort field"})
	}
	if def.Permissions.Mode != "" {
		plan.Warnings = append(plan.Warnings, Warning{Target: agentdef.CompileGemini, Field: "permissions.mode", Message: "gemini has no per-agent permission field; the session's approval policy applies"})
	}
	if def.Permissions.AllowWeb {
		plan.Warnings = append(plan.Warnings, Warning{Target: agentdef.CompileGemini, Field: "permissions.allow_web", Message: "gemini has no per-agent egress toggle; the session's policy applies"})
	}
	if len(def.Skills) > 0 {
		plan.Warnings = append(plan.Warnings, Warning{Target: agentdef.CompileGemini, Field: "skills", Message: "gemini subagent files have no skills field (skills live separately under .gemini/skills/); not applied to this target"})
	}
	if g := def.Multiagent; g != nil && g.Subagents != nil && g.Subagents.Enabled {
		plan.Warnings = append(plan.Warnings, Warning{Target: agentdef.CompileGemini, Field: "multiagent.subagents", Message: "gemini subagents cannot invoke their own subagents"})
	}

	fm := geminiFrontmatter{
		Name:        def.Slug,
		Description: def.Description,
		Tools:       tools,
		Model:       def.Model.ID,
		MCPServers:  translateMCPServers(def),
	}

	var yamlBuf bytes.Buffer
	enc := yaml.NewEncoder(&yamlBuf)
	enc.SetIndent(2)
	if err := enc.Encode(fm); err != nil {
		return Plan{}, fmt.Errorf("compile gemini: render frontmatter: %w", err)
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
		Path:       filepath.Join(".gemini", "agents", def.Slug+".md"),
		Data:       data,
		MarkerHash: hash,
	}}
	return plan, nil
}

// nonBashCapabilities and bashPatternWarnings: a "Bash(cmd:*)" pattern is
// claude's own extended vocabulary (agentdef.Validate's exception for
// policy.FriendlyName-matched entries); gemini and antigravity have no
// pattern syntax for their single shell capability, so such an entry is
// always a warning here rather than a silent pass-through or a guessed
// plain "bash".
func nonBashCapabilities(allow []string) []string {
	out := make([]string, 0, len(allow))
	for _, c := range allow {
		if !strings.HasPrefix(c, "Bash(") {
			out = append(out, c)
		}
	}
	return out
}

func bashPatternWarnings(target agentdef.CompileTarget, allow []string) []Warning {
	var warnings []Warning
	for _, c := range allow {
		if strings.HasPrefix(c, "Bash(") {
			warnings = append(warnings, Warning{
				Target:  target,
				Field:   "tools.allow",
				Message: fmt.Sprintf("%q is claude's scoped-bash pattern syntax; %s has only one flat shell capability, so this entry has no equivalent and is omitted", c, target),
			})
		}
	}
	return warnings
}
