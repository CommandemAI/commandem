package agents

import "strings"

// ChatPersona is an agent definition applied to ONE interactive chat tab
// (Mission m-c34c201d). It is delivered at process start through two existing
// claude flags, so no new transport exists:
//
//	--append-system-prompt <System>   the definition's instructions
//	--tools <Tools>                   the definition's built-in tool limit
//
// A persona change therefore takes effect on the NEXT turn: the desktop
// client restarts the claude process with `--resume <same session>` (history
// kept) and the new flags. Nothing runs, and nothing is spent, until the user
// sends that next turn. The fleet policy wall (--disallowedTools) is built
// independently and is never loosened by a persona.
//
// Other engines: personadelivery.go carries the per-engine delivery seam
// (Mission m-ff91ecf0 spike, then the live checks in
// the data persona live checks note (internal)). This file's claude flags are one
// adapter of it. The system prompt is appended to claude's own, never replaced.
type ChatPersona struct {
	Slug   string
	Name   string
	Role   string
	System string
	// Tools is the claude built-in set the definition maps to (claude names).
	Tools []string
	// Capabilities is the same limit in portable names (read, grep, edit, ...),
	// the input every other engine's delivery maps from.
	Capabilities []string
	// BashPatterns are Bash(cmd:*) grants. No engine can express a command
	// pattern as a tool set, so they are dropped (never widened to bare Bash)
	// and named in the label.
	BashPatterns []string
	// LimitDeclared is true when tools.allow names anything. A declared limit
	// with an empty translation means NO tools, never "no limit".
	LimitDeclared bool
	// DeclaresMCP marks a persona that names its own MCP servers; those are
	// not applied by the chat tab, so the MCP limit is then not claimed.
	DeclaresMCP bool
	// MCPAllowed names the servers the persona declares; with DeclaresMCP the
	// limit is "these and no others" (a declared set must never widen access
	// to every ambient server). MCPConfig is the Claude --mcp-config JSON
	// built from the declarations that carry a launch spec (url or the
	// Commandem server); a name with no spec is dropped, never guessed.
	MCPAllowed []string
	MCPConfig  string
}

// personaMaxSystemBytes bounds the appended prompt: it rides argv, and a
// runaway definition must fail loudly rather than blow ARG_MAX mid-spawn.
const personaMaxSystemBytes = 32 * 1024

// limited reports whether the persona restricts the tool set at all.
func (p *ChatPersona) limited() bool {
	return p != nil && (p.LimitDeclared || len(p.Tools) > 0)
}

// personaArgs renders the claude argv additions for a persona, nil when there
// is none (the exact prior argv). Pure, so the contract is unit-tested.
//
// A declared limit always emits --tools, including `--tools ""` (no built-in
// tools) when nothing translated: an empty allow-list is never "no limit".
// `--tools` selects only claude's BUILT-IN set and does not restrict MCP
// tools, so a limited persona that names no MCP servers of its own also gets
// `--strict-mcp-config` with an empty --mcp-config, which removes every MCP
// server for the session. The fleet policy wall is built independently.
func personaArgs(p *ChatPersona) []string {
	if p == nil {
		return nil
	}
	var a []string
	if sys := strings.TrimSpace(p.System); sys != "" {
		if len(sys) > personaMaxSystemBytes {
			sys = sys[:personaMaxSystemBytes]
		}
		a = append(a, "--append-system-prompt", sys)
	}
	if p.limited() {
		a = append(a, "--tools", strings.Join(p.Tools, ","))
	}
	// MCP narrowing applies whether or not the persona limits tools: a persona
	// that declares servers is held to them; a tool-limited one that declares
	// none gets none. Always strict, so the ambient set is never inherited.
	if p.limited() || p.DeclaresMCP {
		cfg := `{"mcpServers":{}}`
		if p.DeclaresMCP && strings.TrimSpace(p.MCPConfig) != "" {
			cfg = p.MCPConfig
		}
		a = append(a, "--strict-mcp-config", "--mcp-config", cfg)
	}
	return a
}
