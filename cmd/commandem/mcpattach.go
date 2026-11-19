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
	"regexp"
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
	return readMCPAt(mcpPath(workDir), ".mcp.json")
}

func writeMCP(workDir string, root, servers map[string]any) error {
	return writeMCPAt(mcpPath(workDir), root, servers)
}

// readMCPAt / writeMCPAt generalize readMCP/writeMCP to an ARBITRARY path, so
// the same additive-merge-never-clobber discipline backs every agent's MCP
// config file, not just Claude's project-local .mcp.json. label names the
// file in an error message (e.g. ".mcp.json", ".gemini/settings.json").
//
// This is also the per-agent writer for Gemini CLI: Gemini's own
// `gemini mcp add --scope project` writes `.gemini/settings.json`'s
// top-level "mcpServers" map with an entry shape BYTE-IDENTICAL to what
// mcpSpecFor already builds for Claude (verified against the installed
// gemini CLI 0.59.0: a remote entry is {"url","type","headers"}, a stdio
// entry is {"command","args","env"}) -- so the exact same spec + this exact
// same additive-merge writer covers both agents, only the path differs.
func readMCPAt(path, label string) (root map[string]any, servers map[string]any, err error) {
	root = map[string]any{}
	b, rerr := os.ReadFile(path)
	if rerr == nil {
		if jerr := json.Unmarshal(b, &root); jerr != nil {
			return nil, nil, fmt.Errorf("%s exists but is not valid JSON; refusing to modify it "+
				"(fix or remove it first): %v", label, jerr)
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

func writeMCPAt(path string, root, servers map[string]any) error {
	root["mcpServers"] = servers
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, append(out, '\n'), 0o644)
}

// mcpSpecFor builds the server entry. A target starting with http(s):// is a
// REMOTE server; anything else is a stdio server (a command plus its args).
// env is written only on a stdio spec -- see mcpEnvRefsFromFlags, whose
// values are ALWAYS "${NAME}" references, never a real secret.
func mcpSpecFor(target []string, headers map[string]string, env map[string]string) map[string]any {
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
	if len(env) > 0 {
		e := make(map[string]any, len(env))
		for k, v := range env {
			e[k] = v
		}
		spec["env"] = e
	}
	return spec
}

// mcpEnvNameRe matches a POSIX-shell-valid environment variable name.
var mcpEnvNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// mcpEnvRefsFromFlags builds the env-var REFERENCE map for a stdio MCP server
// from repeatable --env <NAME> flags. Each flag names a variable; commandem
// writes only a "${NAME}" reference the agent CLI resolves from its OWN
// process environment at run time -- it never reads or stores the actual
// secret. A NAME=VALUE form is refused outright: accepting a literal value
// here would mean a secret lands in the project's checked-in .mcp.json,
// exactly what this mechanism exists to avoid.
//
// Per-agent honesty: this reference form is resolved by Claude Code's own
// .mcp.json loader (confirmed: ${VAR} / ${VAR:-default} expansion in
// command/args/env/url/headers). Codex CLI does not read .mcp.json at all --
// its MCP servers live in ~/.codex/config.toml / <project>/.codex/config.toml,
// which has its own env_vars pass-through mechanism. Gemini CLI also does not
// read .mcp.json (a 2026 feature request for it was closed as not-planned) --
// its servers live in .gemini/settings.json. So a preset wired this way is a
// Claude-Code-specific convenience today; a codex/gemini user needs the
// equivalent wired in their own agent's native config.
func mcpEnvRefsFromFlags(cmd *cobra.Command) (map[string]string, error) {
	raw, _ := cmd.Flags().GetStringArray("env")
	if len(raw) == 0 {
		return nil, nil
	}
	env := make(map[string]string, len(raw))
	for _, e := range raw {
		name := strings.TrimSpace(e)
		if name == "" {
			return nil, fmt.Errorf("bad --env %q (want a bare variable NAME, e.g. --env SLACK_BOT_TOKEN)", e)
		}
		if strings.Contains(name, "=") {
			bare := strings.SplitN(name, "=", 2)[0]
			// Echo only the NAME, never the VALUE: formatting the raw flag
			// text here (which is exactly what this refusal exists to catch)
			// would leak the very secret it protects into stderr, logs, and
			// chat transcripts (security audit, 2026-10-14).
			return nil, fmt.Errorf("--env %q looks like a NAME=VALUE pair -- commandem never writes a secret VALUE into .mcp.json. "+
				"Pass just the variable NAME (--env %s); the agent resolves ${%s} from your own shell/launch environment at run time", bare+"=...", bare, bare)
		}
		if !mcpEnvNameRe.MatchString(name) {
			return nil, fmt.Errorf("bad --env %q: a variable name may only contain letters, digits, and underscores, and must not start with a digit", e)
		}
		env[name] = "${" + name + "}"
	}
	return env, nil
}

// missingEnvVars returns the entries of declared that are not keys of got, in
// declared order. A nil/empty declared list (a preset with no EnvVars
// requirement) always returns nil -- nothing is required.
func missingEnvVars(declared []string, got map[string]string) []string {
	if len(declared) == 0 {
		return nil
	}
	var missing []string
	for _, name := range declared {
		if _, ok := got[name]; !ok {
			missing = append(missing, name)
		}
	}
	return missing
}

// mcpHostRe matches a bare hostname (optionally with a :port): letters,
// digits, hyphens, and dots, no scheme, no path, no userinfo. Deliberately
// strict -- a --host value is spliced directly into a hardcoded "https://"
// URL template (mcpHostPlaceholder), so anything resembling a scheme, path,
// query string, or "@" could redirect the request or inject a path/query the
// template never intended.
var mcpHostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$`)

// validMCPHost refuses anything that isn't a bare hostname (+ optional
// port): no "://" scheme, no "/" path, no "?"/"#" query/fragment, no "@"
// userinfo, no whitespace or control characters.
func validMCPHost(host string) error {
	h := strings.TrimSpace(host)
	if h == "" {
		return fmt.Errorf("--host must not be empty")
	}
	if strings.Contains(h, "://") {
		return fmt.Errorf("--host %q must be a bare hostname, not a URL -- no scheme (the preset already supplies https://)", host)
	}
	if !mcpHostRe.MatchString(h) {
		return fmt.Errorf("--host %q is not a valid hostname (letters, digits, hyphens, dots, and an optional :port only -- no path, query, or \"@\")", host)
	}
	return nil
}

// ensureMCPServer additively merges one server into the project's .mcp.json.
// Returns false (no error) when it already exists and force is off -- we never
// stomp a user's existing config silently.
func ensureMCPServer(workDir, name string, spec map[string]any, force bool) (bool, error) {
	return ensureMCPServerAt(mcpPath(workDir), ".mcp.json", name, spec, force)
}

// ensureMCPServerAt is the path-generalized form behind ensureMCPServer (and
// Gemini's settings.json writer, see readMCPAt).
func ensureMCPServerAt(path, label, name string, spec map[string]any, force bool) (bool, error) {
	root, servers, err := readMCPAt(path, label)
	if err != nil {
		return false, err
	}
	if _, exists := servers[name]; exists && !force {
		return false, nil
	}
	servers[name] = spec
	return true, writeMCPAt(path, root, servers)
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
	// `mcp search <query>` is also project-less -- it queries the external
	// registry, not any one project's .mcp.json.
	if action == "search" {
		jsonOut, _ := cmd.Flags().GetBool("json")
		limit, _ := cmd.Flags().GetInt("limit")
		query := strings.Join(args[1:], " ")
		return true, cmdMCPSearch(query, limit, jsonOut)
	}
	if action == "link" {
		return true, cmdInstallLink(cmd, "mcp", args[1:])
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
		agentFlag, _ := cmd.Flags().GetString("agent")
		agents, aerr := mcpResolveAgents(agentFlag)
		if aerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", aerr)
			return true, 2
		}

		// Resolve the same target selection before either bundle or individual
		// dispatch. A bundle must never silently fall back to Claude's config.
		if bundle, _ := cmd.Flags().GetString("bundle"); strings.TrimSpace(bundle) != "" {
			return true, cmdMCPBundle(cmd, p, bundle, agents, jsonOut, force)
		}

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
				env, eerr := mcpEnvRefsFromFlags(cmd)
				if eerr != nil {
					fmt.Fprintf(os.Stderr, "commandem: %v\n", eerr)
					return true, 2
				}
				if missing := missingEnvVars(e.EnvVars, env); len(missing) > 0 {
					fmt.Fprintf(os.Stderr, "commandem: %q needs env vars -- add --env %s.\n"+
						"  commandem never writes their value; the agent resolves ${VAR} from your own shell/launch environment at run time.\n",
						e.Name, strings.Join(missing, " --env "))
					return true, 2
				}
				host, _ := cmd.Flags().GetString("host")
				target := e.target()
				if e.requiresHost() {
					if strings.TrimSpace(host) == "" {
						fmt.Fprintf(os.Stderr, "commandem: %q needs a --host (e.g. --host gitlab.example.com); it has no fixed vendor URL.\n", e.Name)
						return true, 2
					}
					if herr := validMCPHost(host); herr != nil {
						fmt.Fprintf(os.Stderr, "commandem: %v\n", herr)
						return true, 2
					}
					target = []string{strings.ReplaceAll(e.URL, mcpHostPlaceholder, host)}
				} else if strings.TrimSpace(host) != "" {
					fmt.Fprintf(os.Stderr, "commandem: %q has no configurable host; --host does not apply here.\n", e.Name)
					return true, 2
				}
				spec := mcpSpecFor(target, headers, env)
				return true, mcpApplyAgents(agents, wd, p.Name, e.Name, spec, force, jsonOut, e.Title)
			}
		}
		if len(rest) < 3 {
			fmt.Fprintln(os.Stderr, "commandem: `mcp add` needs <project> <name> <https://... | command args...>, or <project> <preset> (see `mcp catalog`), or <project> --bundle <name> (see `mcp catalog` for bundles).")
			mcpUsage()
			return true, 2
		}
		if host, _ := cmd.Flags().GetString("host"); strings.TrimSpace(host) != "" {
			fmt.Fprintln(os.Stderr, "commandem: --host only applies when adding a catalog preset that needs one (see `mcp catalog`); ignoring here.")
		}
		name, target := rest[1], rest[2:]
		headers, herr := mcpHeadersFromFlags(cmd)
		if herr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", herr)
			return true, 2
		}
		env, eerr := mcpEnvRefsFromFlags(cmd)
		if eerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", eerr)
			return true, 2
		}
		spec := mcpSpecFor(target, headers, env)
		if len(headers) > 0 {
			if _, isHTTP := spec["url"]; !isHTTP {
				fmt.Fprintln(os.Stderr, "commandem: --header/--bearer apply only to a remote (https://) MCP server; ignoring for a stdio command.")
			}
		}
		if len(env) > 0 {
			if _, isHTTP := spec["url"]; isHTTP {
				fmt.Fprintln(os.Stderr, "commandem: --env applies only to a stdio MCP server; ignoring for a remote (https://) one.")
			}
		}
		extra := ""
		if t, _ := spec["type"].(string); t == "http" {
			extra = "Remote server: run `/mcp` inside claude once to authenticate (one-time OAuth)."
		}
		return true, mcpApplyAgents(agents, wd, p.Name, name, spec, force, jsonOut, extra)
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
			// Never echo the raw flag text (h): a malformed --header commonly
			// carries the intended secret value past a missing/misplaced colon,
			// so formatting h into the error would leak it the same way the
			// --env NAME=VALUE case does (security audit, 2026-10-14).
			if !ok {
				return nil, fmt.Errorf("bad --header value (want 'Key: Value', colon-separated; got no colon)")
			}
			return nil, fmt.Errorf("bad --header value (want 'Key: Value'; the key before the colon was empty)")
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
	s := "stdio " + strings.Join(parts, " ")
	if e, ok := m["env"].(map[string]any); ok && len(e) > 0 {
		keys := make([]string, 0, len(e))
		for k := range e {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		s += "  [env: " + strings.Join(keys, ", ") + "]"
	}
	return s
}

func mcpUsage() {
	fmt.Fprint(os.Stderr, `
usage: commandem mcp add|ls|rm <project> ...

  commandem mcp add <project> <name> https://host/mcp        remote (HTTP) server
  commandem mcp add <project> <name> -- npx -y @scope/pkg    stdio server (command + args)
  commandem mcp ls  <project> [--json]                       list wired servers
  commandem mcp rm  <project> <name>                         unwire one
  commandem mcp add <project> <preset> --env NAME            declare an env var a stdio preset needs
  commandem mcp add <project> <preset> --host <hostname>     fill in a per-instance preset's host (e.g. gitlab)

NOTE: put "--" before a stdio command that has its own flags, so they are passed
through to the server instead of being parsed by commandem (e.g. npx's -y).

--env takes a bare variable NAME, never a value: commandem writes only a
"${NAME}" reference, resolved from your own shell/launch environment at run
time. That reference form is expanded by Claude Code's own .mcp.json loader;
Codex CLI and Gemini CLI do not read .mcp.json at all (their MCP config lives
in ~/.codex/config.toml and .gemini/settings.json respectively), so a preset
needing --env is, today, a Claude-Code-specific convenience.

Writes the project's .mcp.json additively (your other servers are preserved; a
corrupt file is refused, never clobbered). Every agent commandem dispatches
(claude/codex/gemini) loads these natively -- so the whole MCP ecosystem is
available without commandem reimplementing a single integration.

A bare "commandem mcp" (no sub-action) runs commandem's OWN MCP server over stdio.
`)
}
