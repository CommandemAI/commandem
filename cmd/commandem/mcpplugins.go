package main

import (
	"bytes"
	"fmt"
	"strings"
)

// The plugins -> MCP bridge (phase 294, DEFAULT-ON by owner decision
// 2026-08-27): every installed plugin is auto-exposed as an MCP tool named
// plugin_<name>; an author opts OUT with `mcp_tool = false` in the manifest
// (a deliberately CLI-only plugin). Route-never-rebuild: a plugin that can
// talk to the fleet via COMMANDEM_BIN becomes agent-discoverable through the
// same MCP surface the observation tools use, instead of each domain tool
// growing its own server.
//
// SAFETY MODEL, stated because MCP handlers are called DIRECTLY by external
// clients (Claude Desktop, any MCP client) with NO commandem PreToolUse gate:
// execution routes through runPlugin, so a MARKETPLACE plugin keeps every
// install-time rail by construction -- sha re-verify against the lockfile,
// minimal-env allowlist, fail-closed deny-network sandbox, lost-lockfile
// refusal -- and its install-time capability grant IS the disclosure point
// (greppable via `plugins`/`mcp ls`, restated in the tool description). A
// HAND-DROPPED plugin is the user's own executable running as the user for
// the user's own MCP client -- trust-the-user, labeled unmanaged in the
// description so a client (and its human) sees the provenance.

const mcpPluginToolPrefix = "plugin_"

// mcpPluginToolDefs enumerates installed plugins as MCP tool definitions,
// honoring the manifest opt-out. Called on every tools/list, so a newly
// installed plugin appears without a server restart.
func mcpPluginToolDefs() []mcpToolDef {
	var defs []mcpToolDef
	for _, name := range listPlugins() {
		m := installedManifest(name)
		if m != nil && m.MCPTool != nil && !*m.MCPTool {
			continue // deliberately CLI-only
		}
		desc := ""
		if m != nil {
			caps := []string{}
			if m.Caps.Network {
				caps = append(caps, "network")
			} else {
				caps = append(caps, "no-network (sandbox-enforced)")
			}
			if len(m.Caps.Env) > 0 {
				caps = append(caps, "env: "+strings.Join(m.Caps.Env, ","))
			}
			desc = fmt.Sprintf("%s [marketplace plugin v%s; capabilities: %s]",
				m.Description, m.Version, strings.Join(caps, "; "))
		} else {
			desc = fmt.Sprintf("Hand-dropped commandem plugin %q (unmanaged: your own executable, runs with your full user privileges).", name)
		}
		defs = append(defs, mcpToolDef{
			Name:        mcpPluginToolPrefix + name,
			Description: desc,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"args": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Command-line arguments passed to the plugin.",
					},
				},
			},
		})
	}
	return defs
}

// mcpDispatchPluginTool runs plugin_<name> through the SAME hardened
// runPlugin path the CLI uses, with captured streams. ok=false when the name
// is not a plugin tool (the caller falls through to the builtin dispatch).
func mcpDispatchPluginTool(name string, args []string) (mcpToolResult, bool) {
	if !strings.HasPrefix(name, mcpPluginToolPrefix) {
		return mcpToolResult{}, false
	}
	pname := strings.TrimPrefix(name, mcpPluginToolPrefix)
	path := findPlugin(pname)
	if path == "" {
		return mcpErrorResult(fmt.Sprintf("plugin %q is not installed", pname)), true
	}
	// The manifest opt-out binds the CALL too, not just the listing -- a
	// client that remembers an old tool name must not bypass a later opt-out.
	if m := installedManifest(pname); m != nil && m.MCPTool != nil && !*m.MCPTool {
		return mcpErrorResult(fmt.Sprintf("plugin %q is CLI-only (mcp_tool = false in its manifest)", pname)), true
	}
	var stdout, stderr bytes.Buffer
	code := runPlugin(path, args, strings.NewReader(""), &stdout, &stderr)
	out := stdout.String()
	if code != 0 {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(out)
		}
		return mcpErrorResult(fmt.Sprintf("plugin %q exited %d: %s", pname, code, msg)), true
	}
	if strings.TrimSpace(out) == "" {
		out = "(plugin produced no output)"
	}
	return mcpTextResult(out), true
}
