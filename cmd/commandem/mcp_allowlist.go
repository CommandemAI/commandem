package main

// mcp_allowlist.go implements T4 (Agent Builder design doc, section 4.2): a
// per-project, read-only allowlist for `commandem mcp`'s stdio server,
// enforced SERVER-SIDE. A client-side tool list is advisory -- the client
// decides what it calls, not the server -- so the boundary lives here:
// tools/list returns only the allowed names, tools/call refuses anything
// else with a JSON-RPC -32601 (internal/mcp's AllowTool gate, previous
// commit), and every tool, resource, and prompt argument that names or
// searches a project is clamped to --projects: refused, never silently
// widened.
//
// Two independent flags arm it:
//
//	commandem mcp --tools status,roadmap,board,recall,search,context \
//	              --projects <project-name>
//
// Either flag alone is enough to activate its own dimension; the other stays
// open. With NEITHER flag -- every existing Claude Desktop config, every
// `mcp add` wiring, every invocation before this unit landed -- the module-
// level activeMCPAllowlist stays nil and every helper below is a no-op
// passthrough, so an unflagged server's behavior is unchanged.
//
// A design correction, recorded per the unit's working agreement: section
// 4.2's prose names "search" and "repos" among the tools "that take a
// project" and are "clamped to --projects". In the real tool schemas
// (mcpBuiltinToolDefinitions, this package) neither commandem_search nor
// commandem_repos has a "project" input field -- both already iterate every
// registered project with no per-call scope. Reality wins per the unit's
// instructions: both are clamped by restricting the PROJECT SET they iterate
// (mcpAllowlistConfigs), not by refusing a "project" argument that doesn't
// exist. Conversely, commandem_tokens/stalled/skills DO carry an optional
// "project" field despite not being named in that sentence; this
// implementation clamps every tool whose schema or body resolves a project,
// not only the ones the prose happened to list, since this is explicitly
// security work and an incomplete enumeration would be a real gap.
// commandem_status has no project field either (it is the fleet-wide
// dashboard by design) and is not marked "(clamped)" in the section 4.2
// table the way commandem_projects is -- but leaving it unclamped would make
// the allowlist pointless (an agent confined to one project could still read
// every other project's git/check/PR state through commandem_status), so it
// is clamped here too, adversarially, beyond the letter of the table.

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// mcpAllowAllProjects is the literal --projects token that arms fleet-wide
// scope (design doc D10's agent-definition `projects = ["*"]`, generalized
// here from recall to every project-clamped tool/resource/prompt).
const mcpAllowAllProjects = "*"

// mcpHardExcludedTools can never be admitted to an active allowlist, no
// matter what --tools names -- section 4.2's "Excluded from every agent
// allowlist" row. commandem_open dispatches a coding agent; commandem_
// board_post writes into another project's inbox; commandem_monitor makes
// outbound HTTP and writes monitor.json; commandem_approvals is sensitive
// even with its socket/nonce fields already stripped (MCP audit H1).
// Plugin tools (plugin_<name>, phase 294) are matched by PREFIX instead of
// listed here, since the installed set is per-machine and open-ended.
var mcpHardExcludedTools = map[string]bool{
	"commandem_open":       true,
	"commandem_board_post": true,
	"commandem_monitor":    true,
	"commandem_approvals":  true,
}

// mcpToolHardExcluded reports whether name can never be allowlisted: either
// an exact hard-excluded tool name, or any plugin tool by prefix.
func mcpToolHardExcluded(name string) bool {
	if mcpHardExcludedTools[name] {
		return true
	}
	return strings.HasPrefix(name, mcpPluginToolPrefix)
}

// mcpProjectClampAwareTools are the tools whose implementation has been
// verified to filter its own output/arguments to the allowlist's permitted
// project set -- see each tool's own doc comment in mcp.go for HOW
// (mcpAllowlistConfigs / mcpAllowlistResolveProject / mcpClampRollupRows /
// mcpClampSnapshotProjects / mcpClampByProjectField / mcpClampRecallResults).
//
// Under a REAL (non-fleet-wide) --projects scope, mcpToolAllowed admits ONLY
// a tool in this set -- fail CLOSED for anything else, even when --tools
// names it. This is the backstop a coordinator review asked for (2026-10-13)
// against a future tool shipping without its own project clamp: silence is
// refusal here, never an open door. TestMCPEveryToolCategorized gates that
// every registered builtin tool is in this set or in
// mcpProjectUnclampedTools (never neither -- a new, uncategorized tool fails
// that test rather than silently bypassing the clamp).
var mcpProjectClampAwareTools = map[string]bool{
	"commandem_status":   true,
	"commandem_projects": true,
	"commandem_search":   true,
	"commandem_health":   true,
	"commandem_activity": true,
	"commandem_roadmap":  true,
	"commandem_repos":    true,
	"commandem_context":  true,
	"commandem_tokens":   true,
	"commandem_stalled":  true,
	"commandem_skills":   true,
	"commandem_board":    true,
	"commandem_recall":   true,
	"commandem_queue":    true,
	"commandem_inbox":    true,
	// Smart terminals: both resolve the project through
	// mcpAllowlistResolveProject, so a project outside --projects never matches.
	"commandem_terminal_list": true,
	"commandem_terminal_read": true,
}

// mcpProjectUnclampedTools are tools DELIBERATELY left fleet-wide even under
// a --projects scope: each is a verdict/summary/cross-project view that
// doesn't cleanly decompose per project (a swarm roster, a measurement
// battery result, a quota-sized proposal). They are refused by
// mcpToolAllowed whenever --projects names a real, non-fleet-wide scope --
// NOT because they're dangerous (they stay in section 4.2's "Default
// read-only set"), but because fail-closed is the only honest answer for a
// tool nobody has taught to filter by project. Listed explicitly (rather
// than left as "not in the clamp-aware set") so TestMCPEveryToolCategorized
// can tell "deliberately unclamped" from "forgotten".
var mcpProjectUnclampedTools = map[string]bool{
	"commandem_saturate": true,
	"commandem_measure":  true,
	"commandem_swarms":   true,
}

// mcpAllowlist is the active server policy for one `commandem mcp` process,
// built once from --tools/--projects by mcpAllowlistFromFlags.
type mcpAllowlist struct {
	tools       map[string]bool // exact "commandem_xxx" (or "plugin_xxx") names from --tools
	allTools    bool            // --tools empty: no tool-name restriction (the hard floor still applies)
	projects    map[string]bool // lowercased registered project names from --projects
	allProjects bool            // --projects empty, or contains "*": no project restriction
	// remote marks a policy built for a remote-endpoint token. It is stricter
	// than stdio in three ways: untagged lessons and fleet-wide ("all") board
	// posts are excluded, status is served from the cached snapshot only, and
	// recall never embeds the query.
	remote bool
}

// activeMCPAllowlist is the policy for the current `commandem mcp` process.
// cmdMCP sets it once, before serving, from the --tools/--projects flags;
// every mcpTool*/mcpResource*/mcpDispatchPrompt function reads it. It is
// package-level because the mcp.Handlers closures wired into mcp.Serve take
// no extra context parameter, and because exactly one MCP server instance
// runs per `commandem mcp` process (tests that need a different policy set
// this directly and restore it with t.Cleanup -- see mcp_allowlist_test.go).
var activeMCPAllowlist *mcpAllowlist

// mcpAllowlistFromFlags builds the active policy from the raw --tools /
// --projects flag strings. Both empty returns nil (unrestricted, today's
// only shape); either one alone arms its own dimension while the other
// stays open. A --tools entry is normalized to the full "commandem_xxx" (or
// "plugin_xxx") form so both `--tools status` (the design doc's short-name
// example) and `--tools commandem_status` work. A --projects entry of "*"
// arms fleet-wide project scope, the same token D10 uses for recall.
func mcpAllowlistFromFlags(toolsFlag, projectsFlag string) *mcpAllowlist {
	toolsFlag = strings.TrimSpace(toolsFlag)
	projectsFlag = strings.TrimSpace(projectsFlag)
	if toolsFlag == "" && projectsFlag == "" {
		return nil
	}
	al := &mcpAllowlist{tools: map[string]bool{}, projects: map[string]bool{}}
	if toolsFlag == "" {
		al.allTools = true
	} else {
		for _, t := range strings.Split(toolsFlag, ",") {
			t = strings.ToLower(strings.TrimSpace(t))
			if t == "" {
				continue
			}
			if !strings.HasPrefix(t, "commandem_") && !strings.HasPrefix(t, mcpPluginToolPrefix) {
				t = "commandem_" + t
			}
			al.tools[t] = true
		}
	}
	if projectsFlag == "" {
		al.allProjects = true
	} else {
		for _, p := range strings.Split(projectsFlag, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if p == mcpAllowAllProjects {
				al.allProjects = true
				continue
			}
			al.projects[strings.ToLower(p)] = true
		}
	}
	return al
}

// mcpToolAllowed is the single source of truth BOTH tools/list filtering and
// the tools/call AllowTool gate read, so the two can never drift: a tool
// listed is a tool callable, and vice versa. nil (no allowlist) allows
// everything, unchanged from before T4. An active allowlist always refuses
// the hard floor first, even when a name is explicitly present in --tools
// (TestMCPAllowlistNeverAdmitsExcluded).
//
// A REAL (non-fleet-wide) --projects scope adds a second, independent gate
// AFTER the --tools check: only a tool in mcpProjectClampAwareTools is
// admitted. This is fail-CLOSED on purpose (coordinator review, 2026-10-13):
// --tools naming a tool says "this agent may call it", not "this tool knows
// how to respect --projects" -- those are different claims, and conflating
// them would let any future tool shipped without its own clamp quietly leak
// cross-project data the moment an operator typed its name into --tools.
func mcpToolAllowed(al *mcpAllowlist, name string) bool {
	if al == nil {
		return true
	}
	if mcpToolHardExcluded(name) {
		return false
	}
	if !al.allTools && !al.tools[name] {
		return false
	}
	if !al.allProjects && !mcpProjectClampAwareTools[name] {
		return false
	}
	return true
}

// mcpFilterToolDefs drops every tool mcpToolAllowed refuses.
func mcpFilterToolDefs(al *mcpAllowlist, defs []mcpToolDef) []mcpToolDef {
	if al == nil {
		return defs
	}
	out := make([]mcpToolDef, 0, len(defs))
	for _, d := range defs {
		if mcpToolAllowed(al, d.Name) {
			out = append(out, d)
		}
	}
	return out
}

// mcpProjectAllowed reports whether name is in the allowlist's permitted
// project set (case-insensitive). nil or fleet-wide allows everything.
func mcpProjectAllowed(al *mcpAllowlist, name string) bool {
	if al == nil || al.allProjects {
		return true
	}
	return al.projects[strings.ToLower(name)]
}

// mcpProjectOrUntaggedAllowed is mcpProjectAllowed plus D10's untagged-lesson
// carve-out: an empty project name (memory.Entry.Project == "") is always
// allowed, because an untagged lesson was never scoped to any one repo.
func mcpProjectOrUntaggedAllowed(al *mcpAllowlist, name string) bool {
	if name == "" {
		// A remote token is scoped to named projects only: an untagged lesson
		// belongs to no project it was granted.
		return al == nil || !al.remote
	}
	return mcpProjectAllowed(al, name)
}

// mcpAllowlistConfigs loads the registry and, when an allowlist is active
// and not fleet-wide, filters it down to only the allowed projects BEFORE
// any caller resolves a pattern against it.
//
// This is the load-bearing primitive for the whole clamp. A tool that
// resolves "which project did you mean" via the shared prefix/substring
// matcher (internal/checks.MatchConfig -> internal/match.Match) can only
// ever see the allowed names when it is handed THIS list, so a pattern
// structurally cannot resolve to an excluded project -- there is no
// "resolve against the full registry, then check membership" step for a
// substring match to slip through on a name like "Foobar" when only "Foo"
// is allowed. A project-scoped tool called with NO project argument also
// gets this filtered set, so it silently covers only the allowed projects
// rather than the whole registry (section 4.2's "projects (clamped)"
// default-set entry, generalized to every project-scoped tool).
func mcpAllowlistConfigs(al *mcpAllowlist) ([]registry.ProjectConfig, error) {
	configs, err := registry.Load()
	if err != nil {
		return nil, err
	}
	if al == nil || al.allProjects {
		return configs, nil
	}
	out := make([]registry.ProjectConfig, 0, len(configs))
	for _, c := range configs {
		if al.projects[strings.ToLower(c.Name)] {
			out = append(out, c)
		}
	}
	return out, nil
}

// mcpAllowlistResolveProject resolves pattern against ONLY the allowlist's
// permitted projects, mirroring resolveConfig's contract
// (cmd/commandem/verbs.go) but MCP-scoped: it must never fall back to the
// shared, registry-wide resolveConfig, which would reintroduce the
// substring-escape mcpAllowlistConfigs exists to close.
func mcpAllowlistResolveProject(al *mcpAllowlist, pattern string) (*registry.ProjectConfig, error) {
	configs, err := mcpAllowlistConfigs(al)
	if err != nil {
		return nil, err
	}
	return checks.MatchConfig(pattern, configs)
}

// mcpClampRollupRows filters roadmap rollup rows to the allowlist's
// permitted projects. roadmap.Rollup() always computes over the whole
// registry; it takes no project-list parameter to narrow at the source, so
// the clamp applies to its output instead.
func mcpClampRollupRows(al *mcpAllowlist, rows []roadmap.RollupRow) []roadmap.RollupRow {
	if al == nil || al.allProjects {
		return rows
	}
	out := make([]roadmap.RollupRow, 0, len(rows))
	for _, r := range rows {
		if al.projects[strings.ToLower(r.Project)] {
			out = append(out, r)
		}
	}
	return out
}

// mcpClampSnapshotProjects filters a status snapshot's project list, and the
// gitData/ghData maps keyed by working dir, to the allowlist's permitted
// projects. commandem_status / commandem://status are the one fleet-wide
// view with no "project" argument of their own to clamp against -- without
// this, an allowlisted agent could read every OTHER project's git/check/PR
// state through status even though every other tool is scoped, so the clamp
// applies to the merged snapshot directly.
func mcpClampSnapshotProjects(al *mcpAllowlist, projects []project.Project, gitData map[string]project.GitStatus, ghData map[string]project.GHStatus) ([]project.Project, map[string]project.GitStatus, map[string]project.GHStatus) {
	if al == nil || al.allProjects {
		return projects, gitData, ghData
	}
	keptDirs := map[string]bool{}
	filtered := make([]project.Project, 0, len(projects))
	for _, p := range projects {
		if al.projects[strings.ToLower(p.Name)] {
			filtered = append(filtered, p)
			keptDirs[p.WorkingDir] = true
		}
	}
	fg := map[string]project.GitStatus{}
	for k, v := range gitData {
		if keptDirs[k] {
			fg[k] = v
		}
	}
	fgh := map[string]project.GHStatus{}
	for k, v := range ghData {
		if keptDirs[k] {
			fgh[k] = v
		}
	}
	return filtered, fg, fgh
}

// mcpClampByProjectField filters any slice carrying a per-item project name
// (queue runs, stalled sessions) down to the allowlist's permitted set.
// Generic over the element type so both call sites share one loop.
func mcpClampByProjectField[T any](al *mcpAllowlist, items []T, projectOf func(T) string) []T {
	if al == nil || al.allProjects {
		return items
	}
	out := make([]T, 0, len(items))
	for _, it := range items {
		if al.projects[strings.ToLower(projectOf(it))] {
			out = append(out, it)
		}
	}
	return out
}

// mcpClampRecallResults applies D10: recall defaults to the allowlist's own
// project(s) plus untagged lessons, fleet-wide only when the allowlist
// itself is fleet-wide ("*" or no --projects given at all).
//
// This clamp is ALSO the enforcement point for the [memory] share=false
// per-project opt-out (registry.MemorySharedOrDefault; the 2026-10-15 D10
// generalization of recall scope into a preference) on the MCP surface --
// deliberately, there is no SEPARATE share-based filter here. A project not
// named in al.projects is already dropped by the loop below regardless of
// its share setting, so share=false adds nothing on a RESTRICTED allowlist
// (anything outside the allowed set is already gone); and with al nil or
// fleet-wide there is no "self" project to exclude OTHERS relative to -- an
// unrestricted MCP session reads as the direct owner, the same "no caller
// identity -> no exclusion" rule cmd/commandem's excludeUnshared applies to
// an unscoped `commandem recall`. (A standalone mcpExcludeUnsharedRecall was
// written and then DELETED here after `go test` with it stubbed out proved
// it never changed a single assertion -- every reachable branch was already
// subsumed by this clamp. Recorded so a future reader doesn't reintroduce
// the same dead code: the CLI's excludeUnshared is the real enforcement
// point precisely because the CLI has no pre-existing project-set clamp to
// lean on; MCP already does.)
func mcpClampRecallResults(al *mcpAllowlist, results []memory.Scored) []memory.Scored {
	if al == nil || al.allProjects {
		return results
	}
	out := make([]memory.Scored, 0, len(results))
	for _, r := range results {
		if mcpProjectOrUntaggedAllowed(al, r.Entry.Project) {
			out = append(out, r)
		}
	}
	return out
}

// mcpClampMemoryEntries is mcpClampRecallResults' sibling for the
// commandem://memory resource, which reads memory.Entry directly rather
// than memory.Scored. Without this, an allowlisted agent could bypass
// recall's D10 clamp entirely by reading the memory resource instead -- the
// same lessons, unscoped.
func mcpClampMemoryEntries(al *mcpAllowlist, entries []memory.Entry) []memory.Entry {
	if al == nil || al.allProjects {
		return entries
	}
	out := make([]memory.Entry, 0, len(entries))
	for _, e := range entries {
		if mcpProjectOrUntaggedAllowed(al, e.Project) {
			out = append(out, e)
		}
	}
	return out
}

// mcpResourceAllowed gates resources/list + resources/read. Only the
// per-project roadmap resource (commandem://roadmap/<p>) names a single
// project in its URI; every other resource either is fleet-wide-by-design
// (recipes, skills) or clamps its own payload when read (projects, memory,
// status), matching the tool-level precedent. An excluded roadmap/<p> is
// reported identically to an unknown URI (mcpReadResource's existing
// "unknown resource" branch) rather than a distinguishable "forbidden", so
// the allowlist never hands an agent an oracle for which other projects
// commandem tracks.
func mcpResourceAllowed(al *mcpAllowlist, uri string) bool {
	if al == nil {
		return true
	}
	if strings.HasPrefix(uri, mcpURIRoadmapPre) {
		proj := strings.TrimPrefix(uri, mcpURIRoadmapPre)
		return mcpProjectAllowed(al, proj)
	}
	return true
}

// mcpFilterResourceDefs drops every resource mcpResourceAllowed refuses.
func mcpFilterResourceDefs(al *mcpAllowlist, defs []mcpResourceDef) []mcpResourceDef {
	if al == nil {
		return defs
	}
	out := make([]mcpResourceDef, 0, len(defs))
	for _, d := range defs {
		if mcpResourceAllowed(al, d.URI) {
			out = append(out, d)
		}
	}
	return out
}

// mcpPromptProjectAllowed clamps a `project` argument passed to prompts/get
// (resolveForPrompt). Section 4.2: "Prompts and resources are filtered the
// same way." A prompt never hard-errors (resolveForPrompt's existing
// contract: an unknown project renders with the literal name and no cwd), so
// an out-of-allowlist project is treated identically to an unregistered one
// -- the caller gets no cwd/git context, never a distinguishable refusal.
func mcpPromptProjectAllowed(al *mcpAllowlist, name string) bool {
	return mcpProjectAllowed(al, name)
}
