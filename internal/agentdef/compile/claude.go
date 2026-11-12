package compile

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
)

// claudeFrontmatter is the YAML frontmatter claude's subagent loader reads.
// Field set and valid values verified against code.claude.com/docs/en/
// sub-agents (fetched 2026-10-13): name, description, tools,
// disallowedTools, model, effort (low/medium/high/xhigh/max),
// permissionMode (default/plan/... -- compile only ever emits default or
// plan, section 2.2), skills, mcpServers. maxTurns is a real documented
// field too, but internal/agentdef's v1 Definition has no corresponding
// value to read (A1 shipped the schema without one) -- a schema gap, not a
// translation loss, so it is never emitted and never warned about.
type claudeFrontmatter struct {
	Name            string   `yaml:"name"`
	Description     string   `yaml:"description"`
	Tools           []string `yaml:"tools,omitempty"`
	DisallowedTools []string `yaml:"disallowedTools,omitempty"`
	Model           string   `yaml:"model,omitempty"`
	Effort          string   `yaml:"effort,omitempty"`
	PermissionMode  string   `yaml:"permissionMode,omitempty"`
	Skills          []string `yaml:"skills,omitempty"`
	MCPServers      []any    `yaml:"mcpServers,omitempty"`
}

// compileClaude renders .claude/agents/<slug>.md: YAML frontmatter + a
// markdown body (the system prompt), the same shape
// cmd/commandem/agents.go's buildAgentMarkdown already writes by hand for
// name/description/tools/model -- this compiler is a richer, separate
// writer (disallowedTools/effort/permissionMode/skills/mcpServers have no
// equivalent in the hand-rolled one), kept in its own package per the unit
// split, not a refactor of the existing verb.
func compileClaude(def agentdef.Definition, workingDir string) (Plan, error) {
	plan := Plan{Target: agentdef.CompileClaude}

	tools, toolWarnings := claudeTools(def)
	plan.Warnings = append(plan.Warnings, toolWarnings...)

	fm := claudeFrontmatter{
		Name:            def.Slug,
		Description:     def.Description,
		Tools:           tools,
		DisallowedTools: claudeDisallowedTools(def, workingDir),
		Model:           def.Model.ID,
		Effort:          def.Model.Effort,
		PermissionMode:  claudePermissionMode(def.Permissions.Mode),
		Skills:          append([]string(nil), def.Skills...),
		MCPServers:      translateMCPServers(def),
	}

	var yamlBuf bytes.Buffer
	enc := yaml.NewEncoder(&yamlBuf)
	enc.SetIndent(2)
	if err := enc.Encode(fm); err != nil {
		return Plan{}, fmt.Errorf("compile claude: render frontmatter: %w", err)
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
		Path:       filepath.Join(".claude", "agents", def.Slug+".md"),
		Data:       data,
		MarkerHash: hash,
	}}
	return plan, nil
}

// claudeTools translates def.Tools.Allow into claude's `tools:` vocabulary,
// passing a "Bash(cmd:*)" pattern through verbatim (claude's own extended
// syntax, accepted by agentdef.Validate and used by e.g. the Bug hunter
// auditor template's `Bash(git show:*)`) rather than routing it through the
// capability map, and appends an `Agent(<slugs>)` entry when
// multiagent.subagents is enabled.
func claudeTools(def agentdef.Definition) ([]string, []Warning) {
	var tools []string
	var warnings []Warning
	for _, capName := range def.Tools.Allow {
		if strings.HasPrefix(capName, "Bash(") {
			tools = append(tools, capName)
			continue
		}
		name, ok := claudeCapability[capName]
		if !ok {
			warnings = append(warnings, newCapabilityWarning(agentdef.CompileClaude, capName))
			continue
		}
		tools = append(tools, name)
	}
	if g := def.Multiagent; g != nil && g.Subagents != nil && g.Subagents.Enabled {
		var names []string
		for _, a := range g.Subagents.Agents {
			if a.Slug != "" {
				names = append(names, a.Slug)
			}
		}
		if len(names) > 0 {
			tools = append(tools, fmt.Sprintf("Agent(%s)", strings.Join(names, ", ")))
		} else {
			tools = append(tools, "Agent")
		}
		// code.claude.com/docs/en/sub-agents, "Restrict which subagents can
		// be spawned" (fetched 2026-10-13, quoted): "The Agent(agent_type)
		// allowlist syntax applies only to an agent running as the main
		// thread with `claude --agent`... In a subagent definition, listing
		// Agent in tools lets that subagent spawn subagents of its own...
		// but any type list inside the parentheses is ignored." This file is
		// a Task-dispatched SUBAGENT (section 2.1's target), so the name
		// list is written for when the SAME file is later run via
		// `claude --agent`, but has no effect in ordinary subagent use --
		// disclosed rather than silently claimed as an enforced allowlist.
		warnings = append(warnings, Warning{
			Target:  agentdef.CompileClaude,
			Field:   "multiagent.subagents",
			Message: "the Agent(...) name list only restricts spawning when this file runs as the main thread via `claude --agent`; as an ordinary Task-dispatched subagent the list is ignored (bare Agent spawning still applies within the depth limit)",
		})
	}
	return tools, warnings
}

// claudeDisallowedTools is the effective deny set -- the project's fleet
// policy (floor + any project-level deny/ask, folded in as unattended since
// a compiled subagent file has no live human to ask) with permissions.
// allow_web's WebFetch/curl/wget lift applied, exactly as
// agents.claudeArgs builds --disallowedTools for a spawned run today. This
// is what makes "the floor travels with the file" (section 2.2) true: a
// raw `claude --agent` invocation of this file outside commandem still
// carries the deny list.
func claudeDisallowedTools(def agentdef.Definition, workingDir string) []string {
	base := policy.EffectiveFor(workingDir).UnattendedDenyEntries()
	deny, _, _, _ := agentpolicy.EffectiveDenylistOver(base, def.Permissions.AllowWeb, nil)
	sort.Strings(deny)
	return deny
}

func claudePermissionMode(mode agentdef.PermissionMode) string {
	switch mode {
	case agentdef.PermissionPlan:
		return "plan"
	case agentdef.PermissionAsk, agentdef.PermissionEdit:
		return "default"
	default:
		return ""
	}
}

// PersonaToolSet is a definition's tool limit in portable terms, for the chat
// tab Persona on every engine. Declared is true whenever tools.allow names
// anything at all, even if nothing in it translates: an allow-list whose
// entries are all unknown is an EMPTY set (no tools), never "no limit".
type PersonaToolSet struct {
	Declared     bool
	Capabilities []string // portable names (read, grep, glob, edit, write, bash, web_fetch, web_search), deduped, in order
	BashPatterns []string // Bash(cmd:*) entries: not expressible as a tool set on any persona engine
	Unknown      []string // entries that map to nothing
}

// PersonaTools splits def.Tools.Allow for per-engine persona delivery.
func PersonaTools(def agentdef.Definition) PersonaToolSet {
	set := PersonaToolSet{Declared: len(def.Tools.Allow) > 0}
	seen := map[string]bool{}
	for _, c := range def.Tools.Allow {
		switch {
		case strings.HasPrefix(c, "Bash("):
			set.BashPatterns = append(set.BashPatterns, c)
		case claudeCapability[c] != "":
			if !seen[c] {
				seen[c] = true
				set.Capabilities = append(set.Capabilities, c)
			}
		default:
			set.Unknown = append(set.Unknown, c)
		}
	}
	return set
}

// GeminiToolNames maps portable capabilities to Gemini CLI built-in tool names.
func GeminiToolNames(caps []string) []string { return mapCaps(geminiCapability, caps) }

// GeminiAllToolNames is every Gemini built-in tool a persona limit can name.
func GeminiAllToolNames() []string {
	var out []string
	for _, c := range []string{"read", "grep", "glob", "edit", "write", "bash", "web_fetch", "web_search"} {
		out = append(out, geminiCapability[c])
	}
	return out
}

func mapCaps(m map[string]string, caps []string) []string {
	var out []string
	for _, c := range caps {
		if n, ok := m[c]; ok {
			out = append(out, n)
		}
	}
	return out
}

// ClaudeBuiltinTools returns the claude built-in tool names a definition's
// tools.allow maps to, for `claude --tools` (the chat tab Persona). A
// "Bash(cmd:*)" pattern is NOT widened to bare "Bash": `--tools` selects the
// built-in SET and has no pattern syntax, so a pattern-only Bash grant yields
// no Bash at all (narrower than declared, never wider; PersonaTools reports
// the dropped pattern so the label can say so). Agent entries and unknown
// capabilities are dropped. The result is empty both for "no limit declared"
// and for "declared but nothing translates": callers must consult
// PersonaTools(def).Declared to tell them apart, and an empty declared set
// means NO tools, not unlimited.
func ClaudeBuiltinTools(def agentdef.Definition) []string {
	return mapCaps(claudeCapability, PersonaTools(def).Capabilities)
}
