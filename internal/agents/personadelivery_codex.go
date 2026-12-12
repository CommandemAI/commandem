package agents

// Codex persona delivery. Established by the live checks
// (the data persona live checks note (internal), C1-C6) on codex-cli 0.167:
//
//	app-server (watched)
//	  thread/start developerInstructions   delivered (new thread only)
//	  thread/resume developerInstructions  IGNORED (the thread keeps its own)
//	  thread/inject_items developer message  swaps the persona for the model; the
//	                                       old persona text stays in history
//	  config features.shell_tool / web_search  removes those tools (start AND resume)
//	  approvalPolicy on-request            lets an in-sandbox write run with NO
//	                                       approval request, so a persona turn
//	                                       uses "untrusted" instead
//	exec / exec resume (unwatched)
//	  -c developer_instructions            first turn only; ignored on resume
//	  -c features.shell_tool=false         honored on every resume (live, C6)
//
// Image viewing, sub-agents, apply_patch and other built-in tools could not be
// addressed by any key, so a Codex tool limit is PARTIAL, never "enforced".

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

const codexPartialTools = "Image viewing, sub-agents and other built-in tools are not limited."

func codexInstructions(p *ChatPersona) string {
	sys := strings.TrimSpace(p.System)
	if len(sys) > personaMaxSystemBytes {
		sys = sys[:personaMaxSystemBytes]
	}
	return sys
}

// codexLimitConfig is the `config` object (app-server) / -c key set (exec) that
// removes the tools a persona's capabilities do not name.
func codexLimitConfig(p *ChatPersona, mcpServers []string) map[string]any {
	if !p.limited() && !(p != nil && p.DeclaresMCP) {
		return nil
	}
	has := map[string]bool{}
	for _, c := range p.Capabilities {
		has[c] = true
	}
	cfg := map[string]any{}
	if p.limited() && !has["bash"] {
		cfg["features"] = map[string]any{"shell_tool": false}
	}
	if p.limited() && !has["web_search"] {
		cfg["web_search"] = "disabled"
	}
	if len(mcpServers) > 0 {
		allowed := map[string]bool{}
		if p.DeclaresMCP {
			for _, n := range p.MCPAllowed {
				allowed[n] = true
			}
		}
		servers := map[string]any{}
		for _, n := range mcpServers {
			if !allowed[n] {
				servers[n] = map[string]any{"enabled": false}
			}
		}
		if len(servers) > 0 {
			cfg["mcp_servers"] = servers
		}
	}
	return cfg
}

// codexExecLimitArgs renders the same limit as repeated `-c key=value` pairs.
func codexExecLimitArgs(p *ChatPersona, mcpServers []string) []string {
	cfg := codexLimitConfig(p, mcpServers)
	var args []string
	if f, ok := cfg["features"].(map[string]any); ok && f["shell_tool"] == false {
		args = append(args, "-c", "features.shell_tool=false")
	}
	if cfg["web_search"] == "disabled" {
		args = append(args, "-c", `web_search="disabled"`)
	}
	if servers, ok := cfg["mcp_servers"].(map[string]any); ok {
		names := make([]string, 0, len(servers))
		for n := range servers {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			args = append(args, "-c", "mcp_servers."+tomlKey(n)+".enabled=false")
		}
	}
	return args
}

func tomlKey(k string) string {
	for _, r := range k {
		if !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return tomlBasicString(k)
		}
	}
	return k
}

// tomlBasicString renders s as a TOML basic string for a `-c key=value`.
func tomlBasicString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// codexConfiguredMCPServers names the MCP servers in the Codex config home so a
// limited persona can switch them off by name. Project-scoped servers are not
// enumerated (the label says so). The file is read, never written or logged.
func codexConfiguredMCPServers(home string) []string {
	if home == "" {
		home = os.Getenv("CODEX_HOME")
	}
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".codex")
		}
	}
	var cfg struct {
		MCPServers map[string]any `toml:"mcp_servers"`
	}
	if _, err := toml.DecodeFile(filepath.Join(home, "config.toml"), &cfg); err != nil {
		return nil
	}
	names := make([]string, 0, len(cfg.MCPServers))
	for n := range cfg.MCPServers {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func codexPersonaUpdateItem(text string) map[string]any {
	return map[string]any{"type": "message", "role": "developer",
		"content": []any{map[string]any{"type": "input_text", "text": text}}}
}

func codexSwapText(p *ChatPersona) string {
	return "Persona update: from now on follow these instructions, which replace any earlier persona instructions in this conversation.\n\n" + codexInstructions(p)
}

const codexRetireText = "Persona update: the earlier persona is retired. Stop following its instructions and behave as the default assistant."

const (
	codexSwapNote   = " Persona changes are added to the conversation. The previous persona text stays in the history."
	codexExecFrozen = " Codex fixes a background session's persona when the session is created; it cannot be changed afterwards."
)

func codexPersonaDelivery(d PersonaDelivery, route PersonaRoute, p *ChatPersona) PersonaDelivery {
	changed := route.Resuming && personaHash(p) != route.PriorHash
	if p == nil {
		// Persona cleared on a thread that carries one: append a retire note on
		// the watched path; nothing is sent otherwise.
		if route.Watched && route.Resuming && route.PriorHash != "" {
			d.InjectItems = []map[string]any{codexPersonaUpdateItem(codexRetireText)}
			d.Enforcement = EnforcementInstructed
			d.Label = labelInstructedHead + " Codex was told the earlier persona is retired; its text stays in the history."
		}
		return d
	}
	var mcp []string
	if p.limited() || p.DeclaresMCP {
		mcp = route.MCPServers
	}
	limit := ""
	if p.limited() {
		limit = " Codex's shell and web-search tools the persona does not allow are removed"
		{
			if len(mcp) > 0 {
				limit += " and the MCP servers in your Codex config are turned off for this chat (project-level servers are not)"
			} else {
				limit += " (project-level MCP servers are not limited)"
			}
		}
		limit += ". " + codexPartialTools + droppedBashNote(p)
	}
	if route.Watched {
		d.ApprovalPolicy = "untrusted"
		d.ThreadConfig = codexLimitConfig(p, mcp)
		if !route.Resuming {
			d.DeveloperInstructions = codexInstructions(p)
		} else if changed {
			d.InjectItems = []map[string]any{codexPersonaUpdateItem(codexSwapText(p))}
		}
		if p.limited() {
			d.Enforcement = EnforcementPartial
			d.Label = "Persona: partly enforced." + limit + " Every command asks first (untrusted approvals); the model can still ignore the instructions."
		} else {
			d.Enforcement = EnforcementInstructed
			d.Label = labelInstructedHead + " Codex receives the instructions as developer instructions and can ignore them. Every command asks first (untrusted approvals)."
		}
		if changed {
			d.Label += codexSwapNote
		}
		return d
	}
	// exec / exec resume (unwatched).
	if route.Resuming && changed {
		d.Refusal = "Codex cannot change the persona of an existing background session. Start a new session (a new chat tab) to use this persona."
		d.Enforcement = EnforcementUnsupported
		d.Label = "Persona: not applied." + codexExecFrozen + " This persona was not sent."
		return d
	}
	if !route.Resuming {
		d.Args = append(d.Args, "-c", "developer_instructions="+tomlBasicString(codexInstructions(p)))
	}
	d.Args = append(d.Args, codexExecLimitArgs(p, mcp)...)
	if p.limited() {
		d.Enforcement = EnforcementPartial
		d.Label = "Persona: partly enforced." + limit + " The instructions are set at session creation." + " The model can still ignore them."
	} else {
		d.Enforcement = EnforcementInstructed
		d.Label = labelInstructedHead + " Codex receives the instructions once, when the session is created, and can ignore them."
	}
	return d
}
