package main

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/support"
)

// The plugins -> MCP bridge (phase 294). MARKETPLACE plugins are exposed as
// MCP tools named plugin_<name> by default; an author opts OUT with
// `mcp_tool = false` in the manifest (a deliberately CLI-only plugin).
// HAND-DROPPED plugins are exposed ONLY when the owner names them in the
// `mcp_plugins` settings pref (default: none). Route-never-rebuild: a plugin
// that can talk to the fleet via COMMANDEM_BIN becomes agent-discoverable
// through the same MCP surface the observation tools use.
//
// Why hand-dropped is opt-in (MCP audit 2026-10-13): a hand-dropped plugin has
// no manifest, so it had no way to opt out, and every private script in the
// plugins dir became a tool any MCP client could run with caller-chosen args,
// full user env, and no sandbox. The owner's explicit list is the consent.
//
// SAFETY MODEL, stated because MCP handlers are called DIRECTLY by external
// clients (Claude Desktop, any MCP client) with NO commandem PreToolUse gate:
// execution routes through runPlugin, so a MARKETPLACE plugin keeps every
// install-time rail by construction -- sha re-verify against the lockfile,
// minimal-env allowlist, fail-closed deny-network sandbox, lost-lockfile
// refusal -- and its install-time capability grant IS the disclosure point
// (greppable via `plugins`/`mcp ls`, restated in the tool description). A
// call must name a plugin that is BOTH listed by listPlugins() and exposed,
// and captured stdout is size-capped and secret-redacted before it reaches
// the client's context.

const mcpPluginToolPrefix = "plugin_"

// mcpPluginOutputCap bounds the plugin stdout/stderr returned over MCP, so one
// chatty plugin can't flood the client's context window.
const mcpPluginOutputCap = 64 << 10

// mcpHandDroppedOptIn returns the hand-dropped plugin names the owner opted
// into the MCP bridge via the `mcp_plugins` pref (comma/space separated).
func mcpHandDroppedOptIn() map[string]bool {
	prefs, err := support.LoadPreferences()
	if err != nil {
		return nil
	}
	set := map[string]bool{}
	for _, f := range strings.FieldsFunc(prefs.MCPPlugins, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	}) {
		set[f] = true
	}
	return set
}

// mcpPluginExposed decides whether an installed plugin is an MCP tool, with a
// human-readable reason when it is not.
func mcpPluginExposed(name string, optIn map[string]bool) (bool, string) {
	if m := installedManifest(name); m != nil {
		if m.MCPTool != nil && !*m.MCPTool {
			return false, fmt.Sprintf("plugin %q is CLI-only (mcp_tool = false in its manifest)", name)
		}
		return true, ""
	}
	if optIn[name] {
		return true, ""
	}
	return false, fmt.Sprintf("plugin %q is a hand-dropped plugin not opted into MCP (add it to the mcp_plugins pref: commandem prefs mcp_plugins %s)", name, name)
}

// mcpPluginToolDefs enumerates installed plugins as MCP tool definitions,
// honoring the manifest opt-out and the hand-dropped opt-in. Called on every
// tools/list, so a newly installed plugin appears without a server restart.
func mcpPluginToolDefs() []mcpToolDef {
	var defs []mcpToolDef
	optIn := mcpHandDroppedOptIn()
	for _, name := range listPlugins() {
		if ok, _ := mcpPluginExposed(name, optIn); !ok {
			continue
		}
		m := installedManifest(name)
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
			desc = fmt.Sprintf("Hand-dropped commandem plugin %q (unmanaged: your own executable, runs with your full user privileges; exposed because it is listed in the mcp_plugins pref).", name)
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

// cappedBuffer keeps at most mcpPluginOutputCap+1 bytes (the +1 lets
// mcpPluginOutput detect truncation) and silently drops the rest, so the
// server's memory stays bounded however much a plugin writes.
type cappedBuffer struct{ buf bytes.Buffer }

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := mcpPluginOutputCap + 1 - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string { return c.buf.String() }

// mcpPluginOutput caps and redacts captured plugin output for MCP egress.
func mcpPluginOutput(s string) string {
	truncated := len(s) > mcpPluginOutputCap
	if truncated {
		s = secrets.ApplyTruncatedPrefix(s)
	} else {
		s = secrets.Apply(s)
	}
	if len(s) > mcpPluginOutputCap {
		s = strings.ToValidUTF8(s[:mcpPluginOutputCap], "")
		truncated = true
	}
	if truncated {
		s += fmt.Sprintf("\n[commandem: plugin output truncated at %d bytes]", mcpPluginOutputCap)
	}
	return s
}

// mcpDispatchPluginTool runs plugin_<name> through the SAME hardened
// runPlugin path the CLI uses, with captured streams. ok=false when the name
// is not a plugin tool (the caller falls through to the builtin dispatch).
func mcpDispatchPluginTool(name string, args []string) (mcpToolResult, bool) {
	if !strings.HasPrefix(name, mcpPluginToolPrefix) {
		return mcpToolResult{}, false
	}
	pname := strings.TrimPrefix(name, mcpPluginToolPrefix)
	// Only a name listPlugins() returns can be called: the client's tool name
	// is never trusted as a path (the audit's plugin_x/../../bin/sh traversal).
	listed := false
	for _, n := range listPlugins() {
		if n == pname {
			listed = true
			break
		}
	}
	if !listed || !validPluginName(pname) {
		return mcpErrorResult(fmt.Sprintf("plugin %q is not installed", pname)), true
	}
	path := findPlugin(pname)
	if path == "" {
		return mcpErrorResult(fmt.Sprintf("plugin %q is not installed", pname)), true
	}
	// Exposure binds the CALL too, not just the listing -- a client that
	// remembers an old tool name must not bypass an opt-out or a missing opt-in.
	if ok, why := mcpPluginExposed(pname, mcpHandDroppedOptIn()); !ok {
		return mcpErrorResult(why), true
	}
	var stdout, stderr cappedBuffer
	code := runPlugin(path, args, strings.NewReader(""), &stdout, &stderr)
	out := stdout.String()
	if code != 0 {
		msg := stderr.String()
		if strings.TrimSpace(msg) == "" {
			msg = out
		}
		return mcpErrorResult(fmt.Sprintf("plugin %q exited %d: %s", pname, code, strings.TrimSpace(mcpPluginOutput(msg)))), true
	}
	if strings.TrimSpace(out) == "" {
		out = "(plugin produced no output)"
	}
	return mcpTextResult(mcpPluginOutput(out)), true
}
