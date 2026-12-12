package compile

import "github.com/CommandemAI/commandem/internal/agentdef"

// blankFixture is the minimal valid definition: no tools beyond the core
// set, ask permissions, no multiagent/mcp/skills. Mirrors template 0
// (Blank) from the agent builder design note (internal) section 3.2.
func blankFixture() agentdef.Definition {
	def := agentdef.New("Blank")
	def.Description = "Core toolset under the fleet policy."
	def.System = "You are a general-purpose agent. Read, edit, and run commands as the task needs."
	def.Tools.Allow = []string{"read", "grep", "glob", "edit", "write", "bash"}
	def.Permissions.Mode = agentdef.PermissionAsk
	return def
}

// deepResearcherFixture is a RICH definition exercising every field this
// package translates: a Bash(...) pattern alongside plain capabilities,
// allow_web, advisor, subagents with named refs, an inline commandem MCP
// server, skills, and an explicit model/effort. Mirrors template 1 (Deep
// researcher) from the agent builder design note (internal) section 3.2, trimmed to
// what this unit needs (the full template body ships with T1, a separate
// unit).
func deepResearcherFixture() agentdef.Definition {
	def := agentdef.New("Deep researcher")
	def.Slug = "deep-researcher"
	def.Description = "Conducts multi-step research with source synthesis and citations."
	def.System = "You are a research agent.\n\n1. Decompose the question into sub-questions.\n2. Cite every claim.\n"
	def.Model = agentdef.Model{ID: "claude-opus-5-5", Effort: "low"}
	def.Tools.Allow = []string{"read", "grep", "glob", "web_fetch", "web_search", "write", "Bash(git log:*)"}
	def.Permissions = agentdef.Permissions{Mode: agentdef.PermissionEdit, Policy: "fleet", AllowWeb: true}
	def.Skills = []string{"causal-debugging"}
	def.MCPServers = []agentdef.MCPServer{{
		Name:      "commandem",
		Commandem: true,
		Tools:     []string{"status", "roadmap", "recall", "search", "context", "board"},
		Projects:  []string{"@self"},
	}}
	def.Multiagent = &agentdef.Multiagent{
		Subagents: &agentdef.AgentGroup{
			Enabled: true,
			Inline:  true,
			Agents:  []agentdef.AgentRef{{Slug: "sub-question-worker"}},
		},
		Advisor: &agentdef.Advisor{Enabled: true, Role: "super"},
	}
	return def
}
