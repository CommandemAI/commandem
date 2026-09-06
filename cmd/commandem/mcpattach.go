package main

// `commandem mcp add|ls|rm` -- attach ANY MCP server to a project.
//
// This is ROUTE-NEVER-REBUILD executed (see CLAUDE.md "Positioning"). Rival
// agents advertise "70+ extensions" as a moat; those extensions ARE MCP servers,
// and every agent we dispatch (claude/codex/gemini) speaks MCP natively. So we
// do not rebuild 70 integrations -- we hand the agent the same commons in one
// verb. The ecosystem is not their moat; it's a shared well we drink from by
// being the layer above.
//
//	commandem mcp add <project> <name> <https://...>        # remote/HTTP server
//	commandem mcp add <project> <name> -- npx -y @scope/pkg # stdio server ('--' passes its flags through)
//	commandem mcp ls  <project>                             # what's wired (--json)
//	commandem mcp rm  <project> <name>
//
// Writes the project's `.mcp.json` (claude's project-scoped MCP config) additively:
// your other servers and keys are preserved, and a corrupt file is REFUSED, never
// clobbered (the same discipline as the brief managed block).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/store"
)

func mcpPath(workDir string) string { return filepath.Join(workDir, ".mcp.json") }

// readMCP loads a project's .mcp.json. A missing file is an empty config; a
// CORRUPT file is an error -- we refuse to touch JSON we can't parse rather than
// silently overwrite a user's servers.
func readMCP(workDir string) (root map[string]any, servers map[string]any, err error) {
	root = map[string]any{}
	b, rerr := os.ReadFile(mcpPath(workDir))
	if rerr == nil {
		if jerr := json.Unmarshal(b, &root); jerr != nil {
			return nil, nil, fmt.Errorf(".mcp.json exists but is not valid JSON; refusing to modify it "+
				"(fix or remove it first): %v", jerr)
		}
	} else if !os.IsNotExist(rerr) {
		return nil, nil, rerr
	}
	servers, _ = root["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	return root, servers, nil
}

func writeMCP(workDir string, root, servers map[string]any) error {
	root["mcpServers"] = servers
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(mcpPath(workDir), append(out, '\n'), 0o644)
}

// mcpSpecFor builds the server entry. A target starting with http(s):// is a
// REMOTE server; anything else is a stdio server (a command plus its args).
func mcpSpecFor(target []string, headers map[string]string) map[string]any {
	if len(target) == 1 && (strings.HasPrefix(target[0], "https://") || strings.HasPrefix(target[0], "http://")) {
		spec := map[string]any{"type": "http", "url": target[0]}
		// Auth/other headers for an AUTHENTICATED remote MCP server (e.g. the
		// Gemini Enterprise Agent Platform remote MCP: Streamable-HTTP + bearer).
		// This is what lets commandem WIRE any frontier provider's MCP endpoint
		// without reimplementing it (route, never rebuild).
		if len(headers) > 0 {
			h := make(map[string]any, len(headers))
			for k, v := range headers {
				h[k] = v
			}
			spec["headers"] = h
		}
		return spec
	}
	spec := map[string]any{"command": target[0]}
	if len(target) > 1 {
		args := make([]any, 0, len(target)-1)
		for _, a := range target[1:] {
			args = append(args, a)
		}
		spec["args"] = args
	}
	return spec
}

// ensureMCPServer additively merges one server into the project's .mcp.json.
// Returns false (no error) when it already exists and force is off -- we never
// stomp a user's existing config silently.
func ensureMCPServer(workDir, name string, spec map[string]any, force bool) (bool, error) {
	root, servers, err := readMCP(workDir)
	if err != nil {
		return false, err
	}
	if _, exists := servers[name]; exists && !force {
		return false, nil
	}
	servers[name] = spec
	return true, writeMCP(workDir, root, servers)
}

// cmdMCPAttach handles the add|ls|rm sub-actions. Returns (handled, exitcode) so
// a bare `commandem mcp` still runs the stdio server (back-compat).
func cmdMCPAttach(cmd *cobra.Command, args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	action := args[0]
	// `mcp catalog [--json]` is project-less -- the marketplace's data source.
	if action == "catalog" {
		jsonOut, _ := cmd.Flags().GetBool("json")
		return true, cmdMCPCatalog(jsonOut)
	}
	switch action {
	case "add", "ls", "list", "rm", "remove":
	default:
		return false, 0 // not a sub-action -- let the server path handle it
	}
	rest := args[1:]
	if len(rest) == 0 {
		fmt.Fprintf(os.Stderr, "commandem: `mcp %s` needs a <project>.\n", action)
		mcpUsage()
		return true, 2
	}
	p, code := resolveProject(rest[0])
	if p == nil {
		return true, code
	}
	wd := p.WorkingDir
	jsonOut, _ := cmd.Flags().GetBool("json")
	force, _ := cmd.Flags().GetBool("force")

	switch action {
	case "ls", "list":
		_, servers, err := readMCP(wd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return true, 1
		}
		if jsonOut {
			out, _ := json.MarshalIndent(map[string]any{
				"project": p.Name, "path": mcpPath(wd), "servers": servers,
			}, "", "  ")
			fmt.Println(string(out))
			return true, 0
		}
		if len(servers) == 0 {
			fmt.Printf("commandem: %s has no MCP servers wired (%s).\n", p.Name, mcpPath(wd))
			fmt.Println("  Attach one:  commandem mcp add " + p.Name + " <name> <https://... | command args...>")
			return true, 0
		}
		names := make([]string, 0, len(servers))
		for n := range servers {
			names = append(names, n)
		}
		sort.Strings(names)
		fmt.Printf("MCP servers for %s (%s):\n\n", p.Name, mcpPath(wd))
		for _, n := range names {
			fmt.Printf("  %-18s %s\n", n, mcpSummary(servers[n]))
		}
		fmt.Println("\nThe agent you dispatch (claude/codex/gemini) loads these natively.")
		return true, 0

	case "rm", "remove":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: `mcp rm` needs <project> <name>.")
			return true, 2
		}
		name := rest[1]
		root, servers, err := readMCP(wd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return true, 1
		}
		if _, ok := servers[name]; !ok {
			fmt.Fprintf(os.Stderr, "commandem: %s has no MCP server named %q.\n", p.Name, name)
			return true, 1
		}
		delete(servers, name)
		if err := writeMCP(wd, root, servers); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return true, 1
		}
		fmt.Printf("commandem: removed MCP server %q from %s.\n", name, p.Name)
		return true, 0

	default: // add
		// PRESET form: `mcp add <project> <preset>` -- a curated catalog server
		// (the preset name is both the server name and the source). Append
		// --bearer for the ones that need auth.
		if len(rest) == 2 {
			if e := mcpCatalogLookup(rest[1]); e != nil {
				headers, herr := mcpHeadersFromFlags(cmd)
				if herr != nil {
					fmt.Fprintf(os.Stderr, "commandem: %v\n", herr)
					return true, 2
				}
				if e.NeedsToken && len(headers) == 0 {
					fmt.Fprintf(os.Stderr, "commandem: %q needs a token -- add --bearer <token>.\n  %s\n", e.Name, e.TokenHint)
					return true, 2
				}
				spec := mcpSpecFor(e.target(), headers)
				wrote, err := ensureMCPServer(wd, e.Name, spec, force)
				if err != nil {
					fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
					return true, 1
				}
				if !wrote {
					fmt.Printf("commandem: %s already has an MCP server named %q (use --force).\n", p.Name, e.Name)
					return true, 0
				}
				fmt.Printf("commandem: wired %q (%s) into %s.\n  %s\n", e.Name, e.Title, p.Name, mcpSummary(spec))
				return true, 0
			}
		}
		if len(rest) < 3 {
			fmt.Fprintln(os.Stderr, "commandem: `mcp add` needs <project> <name> <https://... | command args...>, or <project> <preset> (see `mcp catalog`).")
			mcpUsage()
			return true, 2
		}
		name, target := rest[1], rest[2:]
		headers, herr := mcpHeadersFromFlags(cmd)
		if herr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", herr)
			return true, 2
		}
		spec := mcpSpecFor(target, headers)
		if len(headers) > 0 {
			if _, isHTTP := spec["url"]; !isHTTP {
				fmt.Fprintln(os.Stderr, "commandem: --header/--bearer apply only to a remote (https://) MCP server; ignoring for a stdio command.")
			}
		}
		wrote, err := ensureMCPServer(wd, name, spec, force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return true, 1
		}
		if !wrote {
			fmt.Printf("commandem: %s already has an MCP server named %q (use --force to replace).\n", p.Name, name)
			return true, 0
		}
		fmt.Printf("commandem: wired MCP server %q into %s (%s).\n", name, p.Name, mcpPath(wd))
		fmt.Printf("  %s\n", mcpSummary(spec))
		if t, _ := spec["type"].(string); t == "http" {
			fmt.Println("  Remote server: run `/mcp` inside claude once to authenticate (one-time OAuth).")
		}
		return true, 0
	}
}

// mcpHeadersFromFlags builds the header map for a remote MCP server from
// --header "K: V" (repeatable) and the --bearer <token> shorthand.
func mcpHeadersFromFlags(cmd *cobra.Command) (map[string]string, error) {
	headers := map[string]string{}
	raw, _ := cmd.Flags().GetStringArray("header")
	for _, h := range raw {
		k, v, ok := strings.Cut(h, ":")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("bad --header %q (want 'Key: Value')", h)
		}
		headers[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if b, _ := cmd.Flags().GetString("bearer"); strings.TrimSpace(b) != "" {
		headers["Authorization"] = "Bearer " + strings.TrimSpace(b)
	}
	if len(headers) == 0 {
		return nil, nil
	}
	return headers, nil
}

// mcpSummary renders a server entry for humans (header VALUES redacted -- they
// carry tokens).
func mcpSummary(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return "(unrecognized entry)"
	}
	if u, ok := m["url"].(string); ok {
		s := "http  " + u
		if h, ok := m["headers"].(map[string]any); ok && len(h) > 0 {
			keys := make([]string, 0, len(h))
			for k := range h {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			s += "  [headers: " + strings.Join(keys, ", ") + "]"
		}
		return s
	}
	c, _ := m["command"].(string)
	parts := []string{c}
	if raw, ok := m["args"].([]any); ok {
		for _, a := range raw {
			parts = append(parts, fmt.Sprint(a))
		}
	}
	return "stdio " + strings.Join(parts, " ")
}

func mcpUsage() {
	fmt.Fprint(os.Stderr, `
usage: commandem mcp add|ls|rm <project> ...

  commandem mcp add <project> <name> https://host/mcp        remote (HTTP) server
  commandem mcp add <project> <name> -- npx -y @scope/pkg    stdio server (command + args)
  commandem mcp ls  <project> [--json]                       list wired servers
  commandem mcp rm  <project> <name>                         unwire one

NOTE: put "--" before a stdio command that has its own flags, so they are passed
through to the server instead of being parsed by commandem (e.g. npx's -y).

Writes the project's .mcp.json additively (your other servers are preserved; a
corrupt file is refused, never clobbered). Every agent commandem dispatches
(claude/codex/gemini) loads these natively -- so the whole MCP ecosystem is
available without commandem reimplementing a single integration.

A bare "commandem mcp" (no sub-action) runs commandem's OWN MCP server over stdio.
`)
}
