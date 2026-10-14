package main

// Per-agent MCP config writers (Mission 834 follow-up): `mcp add` used to
// write only Claude Code's .mcp.json, so a server wired in commandem was
// invisible to codex/gemini sessions on the same project. `mcp add <project>
// <name> ... --agent claude|codex|gemini|all` (default claude, back-compat)
// writes the SAME resolved server spec into the config file EACH agent CLI
// actually reads, verified against the installed CLIs (codex-cli 0.160.0,
// gemini-cli 0.59.0), not assumed from docs alone:
//
//   - claude: unchanged, .mcp.json (ensureMCPServer, mcpattach.go).
//   - gemini: .gemini/settings.json's top-level "mcpServers" map, PROJECT
//     scoped by default (`gemini mcp add` defaults to `--scope project`).
//     The entry shape is byte-identical to what mcpSpecFor already builds
//     for Claude (a remote entry is {"url","type","headers"}, a stdio entry
//     is {"command","args","env"}), so the exact same additive-merge writer
//     (ensureMCPServerAt) covers it -- only the path differs.
//   - codex: ~/.codex/config.toml (or $CODEX_HOME/config.toml). GLOBAL, not
//     per-project -- confirmed empirically (`codex mcp add` prints "Added
//     global MCP server", and `codex mcp add --help` has no project/scope
//     flag at all), so there is no project-scoped equivalent to target. A
//     `[mcp_servers.<name>]` TOML table, written additively the same way
//     .mcp.json is: every other key/table in the file survives untouched,
//     and a file that fails to parse as TOML is refused, never clobbered.
//
// Scope deliberately narrower than the whole `mcp` surface: --agent applies
// to `mcp add` only (preset form and manual form). `mcp ls`/`mcp rm` stay
// Claude's .mcp.json only for now -- listing/removing a codex/gemini entry
// needs its own per-agent read path, which is future work, not silently
// implied by this one.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/tomledit"
)

// mcpAlreadyWiredReason is the shared, matchable "no-op, not an error"
// reason string: the server already exists and --force was not passed.
const mcpAlreadyWiredReason = "already wired (use --force to replace)"

const (
	mcpAgentClaude = "claude"
	mcpAgentCodex  = "codex"
	mcpAgentGemini = "gemini"
	mcpAgentAll    = "all"
)

// mcpAllAgents is the expansion order for --agent all: claude first (the
// default, unchanged path) then the two additions, alphabetical among those.
var mcpAllAgents = []string{mcpAgentClaude, mcpAgentCodex, mcpAgentGemini}

// mcpResolveAgents turns the --agent flag value into the ordered list of
// agents to write. Empty defaults to claude-only (back-compat: every caller
// that never passed --agent keeps writing only .mcp.json).
func mcpResolveAgents(flag string) ([]string, error) {
	a := strings.ToLower(strings.TrimSpace(flag))
	switch a {
	case "":
		return []string{mcpAgentClaude}, nil
	case mcpAgentClaude, mcpAgentCodex, mcpAgentGemini:
		return []string{a}, nil
	case mcpAgentAll:
		return append([]string(nil), mcpAllAgents...), nil
	default:
		return nil, fmt.Errorf("--agent %q not recognized (want claude, codex, gemini, or all)", flag)
	}
}

// geminiSettingsPath is Gemini CLI's project-scoped MCP config file.
func geminiSettingsPath(workDir string) string {
	return filepath.Join(workDir, ".gemini", "settings.json")
}

// codexConfigPath is Codex CLI's single, GLOBAL config file. $CODEX_HOME
// overrides the default ~/.codex the same way the real `codex` binary
// resolves it (and the way commandem's own `account --agent codex add`
// isolation already relies on).
func codexConfigPath() (string, error) {
	if home := strings.TrimSpace(os.Getenv("CODEX_HOME")); home != "" {
		return filepath.Join(home, "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex", "config.toml"), nil
}

// mcpAgentWriteResult is one agent's outcome for a single `mcp add` call --
// the per-agent reporting shape both the --agent all text summary and
// --json use.
type mcpAgentWriteResult struct {
	Agent   string `json:"agent"`
	Path    string `json:"path,omitempty"`
	Wrote   bool   `json:"wrote"`
	Skipped string `json:"skipped,omitempty"` // non-empty = not an error, just not attempted/applicable
}

// mcpSpecNeedsLiteralStdioEnv reports whether spec carries a non-empty
// stdio "env" map -- the case codex's config.toml cannot represent through
// commandem's NAME-only --env mechanism (see mcpWriteForAgent).
func mcpSpecNeedsLiteralStdioEnv(spec map[string]any) bool {
	e, ok := spec["env"].(map[string]any)
	return ok && len(e) > 0
}

// mcpWriteForAgent writes spec into the ONE config file `agent` reads, using
// the same ensureMCPServer* discipline every writer already shares: additive
// merge, refuse (never overwrite) existing content that fails to parse, and
// a no-op (not an error) when the server already exists and force is off.
func mcpWriteForAgent(agent, workDir, name string, spec map[string]any, force bool) mcpAgentWriteResult {
	switch agent {
	case mcpAgentClaude:
		path := mcpPath(workDir)
		wrote, err := ensureMCPServer(workDir, name, spec, force)
		if err != nil {
			return mcpAgentWriteResult{Agent: agent, Path: path, Skipped: err.Error()}
		}
		if !wrote {
			return mcpAgentWriteResult{Agent: agent, Path: path, Skipped: mcpAlreadyWiredReason}
		}
		return mcpAgentWriteResult{Agent: agent, Path: path, Wrote: true}

	case mcpAgentGemini:
		path := geminiSettingsPath(workDir)
		wrote, err := ensureMCPServerAt(path, ".gemini/settings.json", name, spec, force)
		if err != nil {
			return mcpAgentWriteResult{Agent: agent, Path: path, Skipped: err.Error()}
		}
		if !wrote {
			return mcpAgentWriteResult{Agent: agent, Path: path, Skipped: mcpAlreadyWiredReason}
		}
		return mcpAgentWriteResult{Agent: agent, Path: path, Wrote: true}

	case mcpAgentCodex:
		path, perr := codexConfigPath()
		if perr != nil {
			return mcpAgentWriteResult{Agent: agent, Skipped: perr.Error()}
		}
		if mcpSpecNeedsLiteralStdioEnv(spec) {
			return mcpAgentWriteResult{Agent: agent, Path: path, Skipped: "codex's config.toml stores literal env values and commandem only ever " +
				"collects variable NAMES, never secret values (--env declares a NAME, see `mcp add -h`); " +
				"add it directly with codex's own CLI instead: codex mcp add " + name + " --env KEY=VALUE -- <command> <args>"}
		}
		wrote, err := ensureCodexMCPServer(path, name, spec, force)
		if err != nil {
			return mcpAgentWriteResult{Agent: agent, Path: path, Skipped: err.Error()}
		}
		if !wrote {
			return mcpAgentWriteResult{Agent: agent, Path: path, Skipped: mcpAlreadyWiredReason}
		}
		return mcpAgentWriteResult{Agent: agent, Path: path, Wrote: true}

	default:
		return mcpAgentWriteResult{Agent: agent, Skipped: fmt.Sprintf("unrecognized agent %q", agent)}
	}
}

// mcpApplyAgents runs mcpWriteForAgent for every resolved agent and reports
// the outcome (text or --json), returning the process exit code. extra is an
// optional detail line printed only on a single-agent (the common, --agent
// omitted) success -- e.g. a preset's Title, or the remote-OAuth hint --
// kept so that familiar message is unchanged when --agent is not passed.
func mcpApplyAgents(agents []string, wd, projectName, name string, spec map[string]any, force, jsonOut bool, extra string) int {
	results := make([]mcpAgentWriteResult, 0, len(agents))
	for _, a := range agents {
		results = append(results, mcpWriteForAgent(a, wd, name, spec, force))
	}

	wroteAny, alreadyWiredAny := false, false
	for _, r := range results {
		if r.Wrote {
			wroteAny = true
		} else if r.Skipped == mcpAlreadyWiredReason {
			alreadyWiredAny = true
		}
	}

	switch {
	case jsonOut:
		out, _ := json.MarshalIndent(map[string]any{
			"project": projectName, "server": name, "results": results,
		}, "", "  ")
		fmt.Println(string(out))

	case len(agents) == 1:
		r := results[0]
		switch {
		case r.Wrote:
			fmt.Printf("commandem: wired MCP server %q into %s (%s).\n", name, projectName, r.Path)
			fmt.Printf("  %s\n", mcpSummary(spec))
			if extra != "" {
				fmt.Println("  " + extra)
			}
			if r.Agent == mcpAgentCodex {
				fmt.Println("  note: codex's MCP config is GLOBAL (not per-project) -- this is now" +
					" available to every codex session on this machine, not just this project.")
			}
		case r.Skipped == mcpAlreadyWiredReason:
			fmt.Printf("commandem: %s already has an MCP server named %q (use --force to replace).\n", projectName, name)
		default:
			fmt.Fprintf(os.Stderr, "commandem: %s\n", r.Skipped)
		}

	default: // --agent all (or a future multi-value form)
		fmt.Printf("commandem: %q for %s:\n", name, projectName)
		mcpPrintAgentResults(name, results)
	}

	if len(agents) == 1 && !jsonOut {
		if results[0].Wrote || results[0].Skipped == mcpAlreadyWiredReason {
			return 0
		}
		return 1
	}
	if wroteAny || alreadyWiredAny {
		return 0
	}
	return 1
}

// mcpPrintAgentResults renders the per-agent outcome lines for a multi-agent
// (or single-agent) `mcp add`. For a single explicitly-named agent, a
// non-write outcome that is a real error (not a benign "already wired")
// should already have short-circuited the caller before this is reached;
// this function just reports what happened.
func mcpPrintAgentResults(name string, results []mcpAgentWriteResult) {
	for _, r := range results {
		switch {
		case r.Wrote:
			fmt.Printf("  [%s] wired %q into %s\n", r.Agent, name, r.Path)
			if r.Agent == mcpAgentCodex {
				fmt.Println("    note: codex's MCP config is GLOBAL (not per-project) -- this is now" +
					" available to every codex session on this machine, not just this project.")
			}
		case r.Skipped != "":
			fmt.Printf("  [%s] skipped: %s\n", r.Agent, r.Skipped)
		default:
			fmt.Printf("  [%s] no change\n", r.Agent)
		}
	}
}

// ----- Codex's TOML writer -------------------------------------------------

// codexMCPServerBlockBounds returns the [start,end) line range covering the
// named server's `[mcp_servers.<name>]` table AND any of its sub-tables
// (`.env`, `.http_headers`, ...), so a replace (force) removes the whole
// thing in one piece rather than leaving an orphaned sub-table behind.
// found=false when no such header exists.
func codexMCPServerBlockBounds(lines []string, name string) (start, end int, found bool) {
	header := "[mcp_servers." + name + "]"
	subPrefix := "[mcp_servers." + name + "."
	for i, l := range lines {
		if strings.TrimSpace(l) == header {
			start = i
			end = len(lines)
			for j := i + 1; j < len(lines); j++ {
				t := strings.TrimSpace(lines[j])
				if strings.HasPrefix(t, "[") && !strings.HasPrefix(t, subPrefix) {
					end = j
					break
				}
			}
			return start, end, true
		}
	}
	return 0, 0, false
}

// codexTOMLKey renders k as a TOML key: bare if it's a safe identifier
// (letters/digits/underscore/hyphen, matching real header/env-var names),
// else a quoted string key (also valid TOML) so an unusual header name can
// never produce broken syntax.
func codexTOMLKey(k string) string {
	for _, r := range k {
		if !(r == '_' || r == '-' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return tomledit.EncString(k)
		}
	}
	if k == "" {
		return tomledit.EncString(k)
	}
	return k
}

// codexMCPBlockLines renders spec (the SAME mcpSpecFor shape every other
// agent writer consumes) as the TOML lines for one `[mcp_servers.<name>]`
// table. Shape confirmed empirically against the real `codex` binary (see
// mcpagents_test.go / the commit body): a remote server is `url` (+ an
// optional literal `http_headers` sub-table, confirmed to round-trip through
// `codex mcp list --json`); a stdio server is `command` (+ optional `args`
// array, + an optional literal `env` sub-table -- never emitted here, see
// mcpSpecNeedsLiteralStdioEnv).
func codexMCPBlockLines(name string, spec map[string]any) []string {
	header := "[mcp_servers." + name + "]"
	if url, ok := spec["url"].(string); ok {
		lines := []string{header, "url = " + tomledit.EncString(url)}
		if h, ok := spec["headers"].(map[string]any); ok && len(h) > 0 {
			lines = append(lines, "", "[mcp_servers."+name+".http_headers]")
			for _, k := range sortedAnyKeys(h) {
				v, _ := h[k].(string)
				lines = append(lines, codexTOMLKey(k)+" = "+tomledit.EncString(v))
			}
		}
		return lines
	}
	cmd, _ := spec["command"].(string)
	lines := []string{header, "command = " + tomledit.EncString(cmd)}
	if argsRaw, ok := spec["args"].([]any); ok && len(argsRaw) > 0 {
		parts := make([]string, 0, len(argsRaw))
		for _, a := range argsRaw {
			parts = append(parts, tomledit.EncString(fmt.Sprint(a)))
		}
		lines = append(lines, "args = ["+strings.Join(parts, ", ")+"]")
	}
	if e, ok := spec["env"].(map[string]any); ok && len(e) > 0 {
		lines = append(lines, "", "[mcp_servers."+name+".env]")
		for _, k := range sortedAnyKeys(e) {
			v, _ := e[k].(string)
			lines = append(lines, codexTOMLKey(k)+" = "+tomledit.EncString(v))
		}
	}
	return lines
}

func sortedAnyKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// tomlValid reports whether raw parses as well-formed TOML (an empty
// document is valid). Used both to REFUSE an unparseable existing file (the
// same discipline readMCP applies to corrupt JSON) and, defensively, to
// verify our own surgical edit didn't produce broken output before it is
// ever written to disk.
func tomlValid(raw []byte) bool {
	var v map[string]any
	return toml.Unmarshal(raw, &v) == nil
}

// ensureCodexMCPServer additively merges one server's TOML table into
// codex's config.toml at path. Mirrors ensureMCPServer's contract exactly:
// a missing file is an empty config; a file that fails to parse as TOML is
// refused untouched; an existing same-named server is a no-op unless force;
// everything else in the file (comments aside -- TOML comments are not
// preserved by this surgical appender today) survives byte-for-byte.
func ensureCodexMCPServer(path, name string, spec map[string]any, force bool) (bool, error) {
	raw, rerr := os.ReadFile(path)
	var lines []string
	switch {
	case rerr == nil:
		if !tomlValid(raw) {
			return false, fmt.Errorf("%s exists but is not valid TOML; refusing to modify it (fix or remove it first)", path)
		}
		lines = strings.Split(string(raw), "\n")
	case os.IsNotExist(rerr):
		lines = nil
	default:
		return false, rerr
	}

	_, _, exists := codexMCPServerBlockBounds(lines, name)
	if exists && !force {
		return false, nil
	}
	if exists {
		start, end, _ := codexMCPServerBlockBounds(lines, name)
		lines = append(lines[:start:start], lines[end:]...)
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}

	block := codexMCPBlockLines(name, spec)
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, block...)

	out := strings.Join(lines, "\n") + "\n"
	if !tomlValid([]byte(out)) {
		return false, fmt.Errorf("internal error building a codex MCP entry for %q; refusing to write a broken config.toml", name)
	}

	perm := os.FileMode(0o600)
	if fi, ferr := os.Stat(path); ferr == nil {
		perm = fi.Mode().Perm()
	}
	if err := store.WriteAtomic(path, []byte(out), perm); err != nil {
		return false, err
	}
	return true, nil
}
