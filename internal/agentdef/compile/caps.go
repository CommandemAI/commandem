// Package compile renders a portable commandem.agent Definition
// (internal/agentdef) into each engine's native agent-file bytes: claude's
// .claude/agents/<slug>.md subagent, codex's .codex/agents/<slug>.toml,
// gemini's .gemini/agents/<slug>.md, antigravity's
// .agents/agents/<slug>/agent.md, and a file-less "local" target compiled
// at dispatch time (internal/agentdef design, section 2).
//
// Compilation is a PURE function: Compile/CompileMany take a Definition (and
// a working directory, needed only to resolve the project's effective fleet
// policy for claude's disallowedTools) and return the file(s) that WOULD be
// written, plus a Warning for every field the target engine cannot express.
// Nothing here touches disk. Writing -- including the "refuse to clobber a
// hand-authored file" / drift-reporting decision ClassifyExisting exposes --
// is the CLI verb's job (`agents --compile --apply`).
//
// # Verification (2026-10-13)
//
// Every capability/field mapping below was checked against the INSTALLED
// CLI, not only its docs, per the design doc's instruction that an
// unverified mapping must be a warning, never a guessed name. Versions
// checked: claude 2.1.281, codex-cli 0.160.0 (native codex-darwin-arm64
// binary 0.160.0), gemini-cli 0.59.0, agy 1.3.4 (the design doc's Appendix B
// cites agy 1.2.3; this install had since auto-updated -- recorded as a
// correction, not silently overwritten). Methods used, per the "run
// --help/docs locally, read-only" instruction:
//   - official docs, fetched the same day (code.claude.com, geminicli.com,
//     antigravity.google, and codex's docs -- which 308-redirect from
//     developers.openai.com to learn.chatgpt.com as of this date);
//   - the installed gemini-cli's own bundled JS source
//     (/opt/homebrew/lib/node_modules/@google/gemini-cli/bundle/*.js),
//     which exports its builtin tool names as named constants
//     (e.g. `GREP_TOOL_NAME = "grep_search"`) -- the strongest possible
//     evidence, since it is the exact code that runs;
//   - `strings` over the installed agy and codex native binaries, for the
//     same reason, where no public bundle exists to read directly.
//
// Three corrections this produced against the original design doc (detailed
// on the fields below, and mirrored into the agent builder design note (internal)):
//  1. Codex subagent TOML files CANNOT set sandbox_mode, approval_policy,
//     model_provider or mcp_servers -- they inherit the parent session's and
//     "can't override" them (learn.chatgpt.com/docs/agent-configuration/
//     subagents, fetched 2026-10-13, quoted verbatim in codex.go). The only
//     real capability lever is `features.shell_tool`.
//  2. Antigravity's target path is a PER-AGENT DIRECTORY,
//     .agents/agents/<slug>/agent.md, not a flat <slug>.md file (confirmed
//     via the installed agy binary's own format string
//     "{workspace}/.agents/agents/{agent_name}/" plus "failed to write
//     agent.md"/"failed to format agent.md" error strings).
//  3. Gemini's full capability vocabulary (glob/edit/write/bash/web_fetch/
//     web_search) is now fully verified via the CLI's own TOOL_NAME
//     constants, not merely the four the design doc had already marked
//     verified from docs.
package compile

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// Capability vocabulary: translates a portable commandem.agent capability
// (as accepted by agentdef.Validate: read, grep, glob, edit, write, bash,
// web_fetch, web_search) to the literal tool-name string each engine's
// agent-file `tools:` list expects. A capability with no entry in an
// engine's map is NOT guessed -- the compiler emits a Warning instead (see
// translateCapabilities).

// claudeCapability: code.claude.com/docs/en/sub-agents (fetched 2026-10-13),
// cross-checked against this repo's own .claude/agents/commander.md, which
// already uses this exact vocabulary (Read, Grep, Glob, Edit, Write, Bash).
var claudeCapability = map[string]string{
	"read":       "Read",
	"grep":       "Grep",
	"glob":       "Glob",
	"edit":       "Edit",
	"write":      "Write",
	"bash":       "Bash",
	"web_fetch":  "WebFetch",
	"web_search": "WebSearch",
}

// geminiCapability: the INSTALLED gemini-cli 0.59.0 bundle's own exported
// constants (chunk-S4PJ76PA.js and siblings), grepped 2026-10-13:
//
//	READ_FILE_TOOL_NAME = "read_file"     GREP_TOOL_NAME = "grep_search"
//	GLOB_TOOL_NAME      = "glob"          EDIT_TOOL_NAME = "replace"
//	WRITE_FILE_TOOL_NAME = "write_file"   SHELL_TOOL_NAME = "run_shell_command"
//	WEB_FETCH_TOOL_NAME = "web_fetch"     WEB_SEARCH_TOOL_NAME = "google_web_search"
//
// This CORRECTS the design doc, which had marked glob/edit/write/bash/
// web_fetch/web_search "to verify": all eight are now verified against the
// CLI's own source. Notably `edit` is the tool literally named "replace",
// and `bash` is "run_shell_command" (not "run_command" -- that is
// antigravity's name). geminicli.com/docs/core/subagents/ (fetched the same
// day) independently confirms read_file/write_file/grep_search/
// run_shell_command as the `tools:` frontmatter vocabulary (the same
// strings), so the file-format namespace and the internal tool-name
// namespace are the same for gemini.
var geminiCapability = map[string]string{
	"read":       "read_file",
	"grep":       "grep_search",
	"glob":       "glob",
	"edit":       "replace",
	"write":      "write_file",
	"bash":       "run_shell_command",
	"web_fetch":  "web_fetch",
	"web_search": "google_web_search",
}

// antigravityCapability: official docs (antigravity.google/docs/subagents/,
// fetched 2026-10-13) confirm exactly four examples for the `tools:` field:
// view_file, replace_file_content, grep_search, run_command. `write` is
// confirmed instead against the INSTALLED agy 1.3.4 binary's own embedded
// system-prompt text ("always use specialized tools such as grep_search,
// find_by_name, view_file, write_to_file, edit_file,
// multi_replace_file_content, and list_dir") plus a literal `write_to_file`
// few-shot tool-call example embedded in the same binary -- the docs do not
// name it.
//
// glob, web_fetch and web_search are DELIBERATELY ABSENT. Neither the
// official docs nor the installed binary's own canonical tool enumeration
// above names them (the closest candidates seen -- `find_by_name` and
// `search_web` -- appear only once each, outside that canonical list, which
// is not enough to call verified). Antigravity's own docs warn that
// "specifying an unmapped or misspelled tool name... may cause the subagent
// process to hang," so an absent entry here means the compiler WARNS
// instead of guessing (TestUnverifiedCapabilityIsWarningNotName).
var antigravityCapability = map[string]string{
	"read":  "view_file",
	"grep":  "grep_search",
	"edit":  "replace_file_content",
	"bash":  "run_command",
	"write": "write_to_file",
}

// translateCapabilities maps each of def.Tools.Allow through vocab,
// collecting a Warning (never a guessed name) for anything vocab does not
// cover. A "Bash(cmd:*)" pattern (claude's own extended vocabulary, see
// agentdef.Validate) has no equivalent in any non-claude engine and is
// always warned here; claude.go passes those through itself instead of
// calling this helper for them.
func translateCapabilities(target agentdef.CompileTarget, vocab map[string]string, allow []string) (tools []string, warnings []Warning) {
	for _, capName := range allow {
		name, ok := vocab[capName]
		if !ok {
			warnings = append(warnings, newCapabilityWarning(target, capName))
			continue
		}
		tools = append(tools, name)
	}
	return tools, warnings
}

func newCapabilityWarning(target agentdef.CompileTarget, capName string) Warning {
	return Warning{
		Target:  target,
		Field:   "tools.allow",
		Message: fmt.Sprintf("capability %q has no verified %s tool name; omitted rather than guessed", capName, target),
	}
}

// runtimeDisclosures renders the advisor/workflows/allow_web notes that are
// true of every engine alike: none of the three is expressible as a file
// field (advisor is super-on-ESCALATE at runtime, workflows is a swarm
// template link, allow_web changes only claude's disallowedTools), so they
// surface as comment lines in the generated file instead of being silently
// lost. Shared across claude/gemini/antigravity, which all render YAML
// frontmatter with "#" comments; codex (TOML, also "#" comments) uses it
// too.
func runtimeDisclosures(def agentdef.Definition) []string {
	var lines []string
	if def.Permissions.AllowWeb {
		lines = append(lines, "allow_web: true -- WebFetch (and the curl/wget shell clients, where this engine has one) is permitted; see permissions.allow_web")
	}
	if g := def.Multiagent; g != nil {
		if a := g.Advisor; a != nil && a.Enabled {
			role := a.Role
			if role == "" {
				role = "super"
			}
			lines = append(lines, fmt.Sprintf("advisor: roles.%s, consulted on ESCALATE at runtime (not expressible in this file)", role))
		}
		if w := g.Workflows; w != nil && w.Enabled {
			tmpl := w.SwarmTemplate
			if tmpl == "" {
				tmpl = "(none set)"
			}
			lines = append(lines, fmt.Sprintf("workflows: swarm template %s, run via `commandem swarm run` (not expressible in this file)", tmpl))
		}
	}
	return lines
}

// translateMCPServers renders the definition's MCP servers into the
// claude-documented inline shape -- a list whose entries are either a bare
// string (reference an already-configured server by name) or a single-key
// map {name: {type, ...}} (an inline definition) -- confirmed verbatim in
// code.claude.com/docs/en/sub-agents's `mcpServers:` example. gemini and
// antigravity are documented to carry the same `mcpServers:` field (their
// own docs describe it but do not show the inline multi-key form), so this
// is the best-effort consistent rendering across the three, not
// independently verified for those two -- recorded here rather than
// silently assumed.
func translateMCPServers(def agentdef.Definition) []any {
	var out []any
	for _, s := range def.MCPServers {
		switch {
		case s.Commandem:
			out = append(out, map[string]any{s.Name: map[string]any{
				"type":    "stdio",
				"command": "commandem",
				"args":    commandemMCPArgs(s),
			}})
		case s.URL != "":
			out = append(out, map[string]any{s.Name: map[string]any{
				"type": "url",
				"url":  s.URL,
			}})
		default:
			out = append(out, s.Name)
		}
	}
	return out
}

// commandemMCPArgs renders the `commandem mcp` launch args for the built-in
// fleet server (design doc section 4.2). It passes the definition's own
// tools/projects values through VERBATIM, including a literal "@self"
// default -- resolving "@self" to a concrete registered project name is the
// MCP allowlist verb's job (T4, cmd/commandem/mcp_allowlist.go), not
// compile's: compile only knows a filesystem workingDir, not the commandem
// registry, and resolving it here would be a second, divergent resolver.
func commandemMCPArgs(s agentdef.MCPServer) []string {
	args := []string{"mcp"}
	if len(s.Tools) > 0 {
		args = append(args, "--tools", strings.Join(s.Tools, ","))
	}
	projects := s.Projects
	if len(projects) == 0 {
		projects = []string{"@self"}
	}
	args = append(args, "--projects", strings.Join(projects, ","))
	return args
}

// sourcePath is the project-relative path of the definition's own source
// file, as internal/agentdef's ProjectStore lays it out
// (.commandem/agents/<slug>.toml) -- embedded in every generated file's
// marker comment so a reader lands on the thing to actually edit.
func sourcePath(slug string) string {
	return filepath.Join(".commandem", "agents", slug+".toml")
}

// File is one planned write: Path is relative to the PROJECT ROOT (the repo
// commandem.toml lives in), never absolute -- the CLI verb (A4) joins it
// against the resolved project's working_dir before touching disk.
type File struct {
	Path string
	Data []byte
	// MarkerHash is the 12-hex-char body hash embedded in Data's marker
	// comment, duplicated here so a caller (or a test) can assert drift
	// without re-parsing the rendered format.
	MarkerHash string
}

// Warning names one definition field the target engine cannot express.
// Target/Field let a caller group or filter; Message is the human line the
// `--compile` preview and the app's warning rows render.
type Warning struct {
	Target  agentdef.CompileTarget
	Field   string
	Message string
}

// Plan is the result of compiling one definition for one engine target: the
// file(s) that WOULD be written, plus every warning collected along the
// way. Never touches disk.
type Plan struct {
	Target   agentdef.CompileTarget
	Files    []File
	Warnings []Warning
}

// EngineTargets is the five LOCAL compile targets this package renders.
// agentdef.CompileTargets() also lists "managed-agents", which is the
// Managed Agents API export (phase 4, internal/agentdef/managed.go) -- a
// JSON POST body, not a file this package writes, so Compile refuses it.
func EngineTargets() []agentdef.CompileTarget {
	return []agentdef.CompileTarget{
		agentdef.CompileClaude,
		agentdef.CompileCodex,
		agentdef.CompileGemini,
		agentdef.CompileAntigravity,
		agentdef.CompileLocal,
	}
}

// Compile renders def for one engine target. workingDir resolves the
// project's effective fleet policy for claude's disallowedTools (floor +
// project policy, section 2.2's "fleet floor" row); the other four targets
// ignore it, but every compiler takes it for a uniform signature.
func Compile(def agentdef.Definition, target agentdef.CompileTarget, workingDir string) (Plan, error) {
	if err := agentdef.Validate(def); err != nil {
		return Plan{}, fmt.Errorf("compile %s: invalid definition: %w", target, err)
	}
	switch target {
	case agentdef.CompileClaude:
		return compileClaude(def, workingDir)
	case agentdef.CompileCodex:
		return compileCodex(def, workingDir)
	case agentdef.CompileGemini:
		return compileGemini(def, workingDir)
	case agentdef.CompileAntigravity:
		return compileAntigravity(def, workingDir)
	case agentdef.CompileLocal:
		return compileLocal(def, workingDir)
	default:
		return Plan{}, fmt.Errorf("compile: target %q is not a file this package writes (managed-agents is the API export, internal/agentdef/managed.go)", target)
	}
}

// CompileMany compiles def for each of targets (default: every EngineTargets()
// entry) and returns one Plan per target in the same order. A failure on any
// target (e.g. TestCodexRefusesClaudeModel) aborts the whole call: a partial
// compile across engines is not a useful result to hand to a `--compile
// --engine all` preview.
func CompileMany(def agentdef.Definition, targets []agentdef.CompileTarget, workingDir string) ([]Plan, error) {
	if len(targets) == 0 {
		targets = EngineTargets()
	}
	plans := make([]Plan, 0, len(targets))
	for _, t := range targets {
		p, err := Compile(def, t, workingDir)
		if err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, nil
}

// IncompatibleError reports that a definition cannot be compiled for one
// engine because of a property of the definition itself (today: a Claude
// model id on Codex), as opposed to a malformed definition or a render
// failure. Reason is a plain sentence safe to show an owner and carries no
// model id; Error() keeps the original technical text.
type IncompatibleError struct {
	Target agentdef.CompileTarget
	Reason string
	cause  error
}

func (e *IncompatibleError) Error() string { return e.cause.Error() }
func (e *IncompatibleError) Unwrap() error { return e.cause }

// PlainReason is the owner-facing sentence for a refused target.
func (e *IncompatibleError) PlainReason() string {
	return e.Reason + "."
}

// TargetLabel is the owner-facing engine name (owner request).
func TargetLabel(t agentdef.CompileTarget) string {
	switch t {
	case agentdef.CompileClaude:
		return "Claude"
	case agentdef.CompileCodex:
		return "Codex"
	case agentdef.CompileGemini:
		return "Gemini"
	case agentdef.CompileAntigravity:
		return "Antigravity"
	case agentdef.CompileLocal:
		return "Local"
	}
	return string(t)
}

// Skip is one target CompileTolerant left out because the definition is
// incompatible with that engine.
type Skip struct {
	Target agentdef.CompileTarget
	Reason string
}

// CompileTolerant is CompileMany for the "every engine" case: a target the
// definition is incompatible with is reported as a Skip instead of aborting
// the whole compile. Any other failure (an invalid definition, a render
// error) is still a hard error. Plans keep EngineTargets order.
func CompileTolerant(def agentdef.Definition, targets []agentdef.CompileTarget, workingDir string) ([]Plan, []Skip, error) {
	if len(targets) == 0 {
		targets = EngineTargets()
	}
	plans := make([]Plan, 0, len(targets))
	var skips []Skip
	for _, t := range targets {
		p, err := Compile(def, t, workingDir)
		if err != nil {
			var inc *IncompatibleError
			if errors.As(err, &inc) {
				skips = append(skips, Skip{Target: t, Reason: inc.PlainReason()})
				continue
			}
			return nil, nil, err
		}
		plans = append(plans, p)
	}
	return plans, skips, nil
}

// --- Marker + drift -----------------------------------------------------
//
// Every generated file carries a one-line marker comment
// ("# commandem:agent <slug> rev <hash> (generated; edit <path>)") naming
// the slug, a 12-hex-char sha256 of the file's own body (everything BUT
// that line), and the source .toml to actually edit. Two things read it:
//   - ClassifyExisting (compile's own refuse-to-clobber decision, called by
//     the --apply writer, A4, before every write);
//   - `agents --check` (A4), the drift/marker audit health-check hook,
//     which re-hashes an on-disk file's body and compares it to its own
//     marker to catch a hand edit made AFTER generation.
//
// The marker line is always the FIRST line of a TOML file (codex) or the
// line immediately after the opening "---" of a YAML-frontmatter file
// (claude/gemini/antigravity) -- ParseMarker checks exactly those two
// positions, nothing deeper, so a marker is never mistaken for an unrelated
// comment later in the file (e.g. a system-prompt line that happens to start
// with "# commandem:agent").

var markerPattern = regexp.MustCompile(`^#\s*commandem:agent\s+(\S+)\s+rev\s+([0-9a-f]{12})\s+\(generated; edit (.+)\)$`)

// ComputeHash is the 12-hex-char sha256 prefix recorded in a marker. Not a
// security digest -- a short collision-resistant-enough fingerprint so a
// hand edit after generation is visible, matching the doctrine of every
// other short-hash marker in this codebase (e.g. AGENT_TOOL rev tags).
func ComputeHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])[:12]
}

func markerCommentLine(slug, hash, sourceRelPath string) string {
	return fmt.Sprintf("# commandem:agent %s rev %s (generated; edit %s)", slug, hash, sourceRelPath)
}

// renderWithMarker computes hash = ComputeHash(body), then splices the
// marker comment in as the line at index insertAtLine (0 for a TOML file's
// very first line; 1 for a YAML-frontmatter file, right after the opening
// "---"). body must NOT already contain a marker line -- the hash is over
// body exactly as given, and StripMarkerLine's job on read-back is to
// reproduce that same body by removing the one line this function adds.
func renderWithMarker(slug, sourceRelPath string, insertAtLine int, body []byte) (data []byte, hash string) {
	hash = ComputeHash(body)
	marker := markerCommentLine(slug, hash, sourceRelPath)
	lines := strings.Split(string(body), "\n")
	if insertAtLine > len(lines) {
		insertAtLine = len(lines)
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:insertAtLine]...)
	out = append(out, marker)
	out = append(out, lines[insertAtLine:]...)
	return []byte(strings.Join(out, "\n")), hash
}

// markerLineIndex finds the marker among a file's first two lines (line 0:
// TOML; line 1: YAML frontmatter, after "---"). -1 when absent.
func markerLineIndex(data []byte) int {
	lines := strings.SplitN(string(data), "\n", 3)
	for i := 0; i < len(lines) && i < 2; i++ {
		if markerPattern.MatchString(strings.TrimRight(lines[i], "\r")) {
			return i
		}
	}
	return -1
}

// ParseMarker extracts (slug, hash, ok) from a file's marker line. ok=false
// when no line in the first two matches -- an UNMARKED, i.e. hand-authored,
// file (ClassifyExisting's StatusUnmarked).
func ParseMarker(data []byte) (slug, hash string, ok bool) {
	idx := markerLineIndex(data)
	if idx < 0 {
		return "", "", false
	}
	lines := strings.SplitN(string(data), "\n", 3)
	m := markerPattern.FindStringSubmatch(strings.TrimRight(lines[idx], "\r"))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// StripMarkerLine returns data with its marker line removed (a no-op when
// there is none), reproducing exactly the `body` renderWithMarker hashed --
// so ClassifyExisting's ComputeHash(StripMarkerLine(existing)) reconstructs
// the same hash a fresh compile would have embedded, for an unmodified file.
func StripMarkerLine(data []byte) []byte {
	idx := markerLineIndex(data)
	if idx < 0 {
		return data
	}
	lines := strings.Split(string(data), "\n")
	if idx >= len(lines) {
		return data
	}
	lines = append(lines[:idx], lines[idx+1:]...)
	return []byte(strings.Join(lines, "\n"))
}

// FileStatus classifies an existing on-disk file against its marker, for
// the --apply refuse-to-clobber decision.
type FileStatus string

const (
	// StatusNew: nothing exists yet at this path. Always safe to write.
	StatusNew FileStatus = "new"
	// StatusCurrent: a commandem marker is present and its hash matches the
	// file's own body -- untouched since the last compile. Safe to write
	// (a routine re-compile).
	StatusCurrent FileStatus = "current"
	// StatusDrifted: a commandem marker is present but its hash no longer
	// matches the file's body -- hand-edited (by a human or another tool)
	// since it was generated. Still commandem-OWNED (the marker is ours),
	// so --apply may still overwrite it; the caller reports the drift
	// rather than silently discarding the edit unremarked.
	StatusDrifted FileStatus = "drifted"
	// StatusUnmarked: no commandem marker at all -- a hand-authored file
	// that happens to share this path. REFUSED without --force
	// (TestCompileRefusesUnmarkedTarget).
	StatusUnmarked FileStatus = "unmarked"
)

// ClassifyExisting inspects the bytes already on disk at one planned file's
// path (found=false / existing=nil when there is nothing there yet) and
// reports which of the four states above applies. Pure: it takes bytes, not
// a path, so a caller -- compile's own tests, or `agents --check`'s drift
// audit (A4) -- can exercise it without touching a filesystem, and so the
// two share exactly one decision instead of two that could drift apart.
func ClassifyExisting(existing []byte, found bool) FileStatus {
	if !found {
		return StatusNew
	}
	_, hash, ok := ParseMarker(existing)
	if !ok {
		return StatusUnmarked
	}
	if ComputeHash(StripMarkerLine(existing)) == hash {
		return StatusCurrent
	}
	return StatusDrifted
}

// Writable reports whether --apply may proceed for a file at this status.
// Only StatusUnmarked is refused, and only without force=true: a marked
// file is commandem-owned even when drifted, so overwriting it is safe by
// construction (the drift itself is reported elsewhere, via ClassifyExisting
// -- Writable only answers the refuse/proceed question).
func (s FileStatus) Writable(force bool) bool {
	return force || s != StatusUnmarked
}
