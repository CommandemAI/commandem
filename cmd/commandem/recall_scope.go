package main

// Recall-scope resolution (D10, 2026-10-15 owner decision): cross-project
// memory recall (`commandem recall`, buildMemorySeed/`autopilot --seed`, and
// the MCP `commandem_recall` tool) is FLEET-WIDE BY DEFAULT, but that is now
// a PREFERENCE with a documented, self-describing precedence chain instead
// of a hardcoded behavior:
//
//  1. An explicit PER-CALL override (`recall --scope`) always wins.
//  2. An agent definition's own declared project scope (the
//     `commandem mcp --projects` allowlist a compiled
//     `[[mcp_servers]].projects` entry arms -- see mcp_allowlist.go's
//     existing D10 clamp, which this generalizes) governs the MCP recall
//     tool specifically; that surface resolves its own scope in mcp.go
//     rather than through resolveRecallScope, since it is keyed on a
//     PROJECT SET, not a single caller project.
//  3. Otherwise, the `recall_scope` global settings.toml preference applies
//     (support.Preferences.RecallScope, default "fleet").
//
// Orthogonal to scope: a project's OWN [memory] share=false opt-out
// (excludedSharingProjects / registry.MemorySharedOrDefault) hides it from
// OTHER projects' recall regardless of which scope they used, but never from
// itself.
//
// Every recall result states which scope applied and WHY
// (recallScopeResolution.Reason) -- the CLAUDE.md "self-describing output"
// rule, applied here because a silently-narrowed or silently-widened recall
// is exactly the kind of surprise that rule exists to prevent.
//
// THEATER SCOPE (theater synergy #4, 2026-10-29,
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 4):
// `--scope theater` and the `recall_scope` preference now also accept a bare
// "theater" (derive the allowed-project set from the CALLER's own theater
// membership, registry.TheaterOfProject -- unioned when the caller belongs
// to more than one) or an explicit "theater:<name>" (one named theater,
// independent of the caller's own membership). Both resolve through
// memory.ScopeTheater + an allowed-project set this file computes from
// internal/registry (internal/memory has no registry access, by design --
// see memory.SearchScopedInSet's doc comment) and hands to
// memory.SearchScopedInSet alongside the usual [memory] share exclusions,
// which apply unchanged/orthogonally regardless of scope. A caller with no
// determinable project, or whose own project belongs to no theater, or an
// explicitly named theater the registry does not recognize at ALL,
// degrades to fleet -- disclosed, per the same doctrine as the existing
// project/project+general degrade. An explicit `--scope theater:<name>`
// naming an unknown theater is instead a loud error (the typo-should-be-
// loud rule): the user just typed a specific name, unlike the implicit
// derive-from-caller-project case, which has no name to get wrong.

import (
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// recallScopeResolution is one recall invocation's self-describing scope
// decision.
type recallScopeResolution struct {
	Scope    memory.Scope `json:"scope"`
	Project  string       `json:"project,omitempty"`  // the caller project scoped against, if any
	Theaters []string     `json:"theaters,omitempty"` // which theater(s) a ScopeTheater resolution actually matched (disclosure)
	Reason   string       `json:"reason"`

	// allowedProjects is ScopeTheater's resolved project allowlist
	// (lowercased names), the set memory.SearchScopedInSet needs but
	// cannot compute itself. Internal plumbing between resolveRecallScope
	// and its callers in this package -- not serialized; Theaters above is
	// the user-facing disclosure of the same resolution.
	allowedProjects map[string]bool
}

// recallScopeStderrLine renders res as the one human-readable line printed
// after a non-JSON `commandem recall` ("commandem: recall scope: <this>").
// The JSON path (emitJSON's "scope" key) marshals res directly and is
// UNTOUCHED by this function -- its reason/theaters/scope fields and their
// values stay byte-for-byte frozen; this only changes what gets PRINTED.
//
// Found 2026-10-29 (pre-demo audit): a theater resolution's Reason is
// already a parenthesized clause appended onto a parenthesized-looking
// prefix (resolveTheaterScope builds `"--scope=theater:X (theater \"X\", N
// project(s))"`), and the plain `"%s (%s)"` wrapper below then nests a
// THIRD layer of parens around the whole thing + repeats "theater" a
// second time: `recall scope: theater (--scope=theater:web-presence
// (theater "web-presence", 6 project(s)))`. Every OTHER scope's Reason is
// a flat sentence (e.g. "recall_scope preference unset; built-in default
// is fleet"), so only ScopeTheater needs its own, flatter rendering here;
// every other scope keeps the exact prior format unchanged.
func recallScopeStderrLine(res recallScopeResolution) string {
	if res.Scope != memory.ScopeTheater || len(res.Theaters) == 0 {
		return fmt.Sprintf("%s (%s)", res.Scope, res.Reason)
	}
	quoted := make([]string, len(res.Theaters))
	for i, t := range res.Theaters {
		quoted[i] = fmt.Sprintf("%q", t)
	}
	label := "theater"
	if len(quoted) > 1 {
		label = "theaters"
	}
	count := len(res.allowedProjects)
	plural := "s"
	if count == 1 {
		plural = ""
	}
	detail := fmt.Sprintf("%d project%s", count, plural)
	if source := recallScopeSourcePhrase(res.Reason); source != "" {
		detail += "; " + source
	}
	return fmt.Sprintf("%s %s (%s)", label, strings.Join(quoted, ", "), detail)
}

// recallScopeSourcePhrase names WHAT decided the scope (the --scope flag vs
// the recall_scope preference), read off Reason's own stable, already-
// tested prefix convention (resolveRecallScope always starts an explicit
// resolution's Reason with "--scope=" and a preference-driven one with
// "recall_scope preference"). An unrecognized prefix (a future scope-
// resolution path this hasn't been taught about yet) omits the clause
// rather than guessing.
func recallScopeSourcePhrase(reason string) string {
	switch {
	case strings.HasPrefix(reason, "--scope="):
		return "set by --scope"
	case strings.Contains(reason, "recall_scope preference"):
		return "set by the recall_scope preference"
	default:
		return ""
	}
}

// resolveRecallScope implements precedence layers 1 and 3 above (layer 2,
// the MCP agent-definition clamp, lives in mcp.go/mcp_allowlist.go and is
// not routed through this function). explicit is the `--scope` flag value
// ("" = not given); callerProject is the caller's own project, usually
// resolved from cwd via projectForCwdName (empty when none could be
// determined). prefs is injected so the non-theater scopes stay a pure,
// unit-testable resolution rather than reaching for disk itself -- the
// ScopeTheater branch is the one exception: it reads the registry (via
// resolveTheaterScope) to turn a bare "theater" or a named "theater:<name>"
// into a concrete project allowlist, the same registry-reaching role
// excludedSharingProjects already plays for the share opt-out, and for the
// same reason: the caller-project -> theater-membership lookup genuinely
// needs real registry data, no amount of parameter injection avoids that.
//
// An explicit scope that fails to parse is a real error (a typo in a value
// the user just typed should be loud, not silently reinterpreted); an
// invalid PREFERENCE value (e.g. a hand-edited settings.toml) instead
// degrades to fleet with a visible reason, since recall must never hard-fail
// over a stale config value nobody is actively looking at. Either way, a
// project/project+general/theater scope with no determinable caller project
// degrades to fleet rather than silently returning nothing -- never a
// silent narrow, always a disclosed fallback. An explicit `--scope
// theater:<name>` naming a theater unknown to the registry is the one
// exception that still errors loudly (see the file-level doc comment).
func resolveRecallScope(explicit, callerProject string, prefs support.Preferences) (recallScopeResolution, error) {
	if strings.TrimSpace(explicit) != "" {
		scope, theaterName, err := memory.ParseScopeValue(explicit)
		if err != nil {
			return recallScopeResolution{}, err
		}
		res := recallScopeResolution{Scope: scope, Project: callerProject, Reason: fmt.Sprintf("--scope=%s", explicit)}
		if scope == memory.ScopeTheater {
			return resolveTheaterScope(res, theaterName, true)
		}
		return degradeScopeWithoutCaller(res), nil
	}

	raw := strings.TrimSpace(prefs.RecallScope)
	if raw == "" {
		res := recallScopeResolution{Scope: memory.ScopeFleet, Project: callerProject,
			Reason: "recall_scope preference unset; built-in default is fleet"}
		return degradeScopeWithoutCaller(res), nil
	}
	scope, theaterName, err := memory.ParseScopeValue(raw)
	if err != nil {
		return recallScopeResolution{Scope: memory.ScopeFleet, Project: callerProject,
			Reason: fmt.Sprintf("recall_scope preference %q is invalid; fell back to fleet", raw)}, nil
	}
	res := recallScopeResolution{Scope: scope, Project: callerProject, Reason: fmt.Sprintf("recall_scope preference = %s", raw)}
	if scope == memory.ScopeTheater {
		// A preference value must never hard-fail recall (same doctrine as
		// the invalid-value branch above): loud=false means an unknown named
		// theater degrades to fleet (disclosed by resolveTheaterScope
		// itself) instead of the error the explicit-flag path gives, and
		// this branch never returns a non-nil error.
		out, _ := resolveTheaterScope(res, theaterName, false)
		if out.Scope == memory.ScopeFleet {
			// resolveTheaterScope's own degrade messages are scope-generic
			// (they don't know whether they were reached via --scope or the
			// preference); name the preference here, matching every other
			// preference-degrade reason's "recall_scope preference %q ..."
			// phrasing (see the invalid-value branch above).
			out.Reason = fmt.Sprintf("recall_scope preference %q: %s", raw, out.Reason)
		}
		return out, nil
	}
	return degradeScopeWithoutCaller(res), nil
}

// degradeScopeWithoutCaller falls a project/project+general/theater scope
// back to fleet when no caller project is known, disclosing why. It never
// runs for ScopeTheater (resolveTheaterScope handles that scope's own
// degrade, including the "caller project known but in no theater" case
// this function structurally cannot express), but is defensive about it
// regardless in case a future caller reaches it directly.
func degradeScopeWithoutCaller(res recallScopeResolution) recallScopeResolution {
	if res.Scope != memory.ScopeFleet && strings.TrimSpace(res.Project) == "" {
		res.Reason = fmt.Sprintf("%s scope requested but no project could be determined from the current directory; fell back to fleet", res.Scope)
		res.Scope = memory.ScopeFleet
	}
	return res
}

// resolveTheaterScope turns a ScopeTheater request (res.Scope is already
// ScopeTheater) into a concrete allowed-project set, or degrades to fleet
// disclosing why. explicitTheater is the name given after "theater:" ("" for
// a bare "theater", which derives the set from the caller's OWN theater
// membership instead). loud controls whether an unknown EXPLICIT theater
// name is a hard error (true, for the --scope flag -- a typo in a value the
// user just typed should be loud) or a disclosed degrade (false, for the
// recall_scope preference -- a stale config value must never hard-fail
// recall; its caller turns the returned error into its own degrade message).
func resolveTheaterScope(res recallScopeResolution, explicitTheater string, loud bool) (recallScopeResolution, error) {
	if explicitTheater != "" {
		known, err := registry.KnownTheaters()
		if err != nil {
			return degradeTheater(res, fmt.Sprintf("theater %q could not be resolved (%v); fell back to fleet", explicitTheater, err)), nil
		}
		if !containsFold(known, explicitTheater) {
			if loud {
				if len(known) == 0 {
					return recallScopeResolution{}, fmt.Errorf("commandem: unknown theater %q (no project's commandem.toml declares a `theater = \"...\"` on any [[campaign]] yet)", explicitTheater)
				}
				return recallScopeResolution{}, fmt.Errorf("commandem: unknown theater %q (known theaters: %s)", explicitTheater, strings.Join(known, ", "))
			}
			return degradeTheater(res, fmt.Sprintf("theater %q is not known; fell back to fleet", explicitTheater)), nil
		}
		projects, err := registry.ProjectsInTheater(explicitTheater)
		if err != nil {
			return degradeTheater(res, fmt.Sprintf("theater %q could not be resolved (%v); fell back to fleet", explicitTheater, err)), nil
		}
		res.Theaters = []string{explicitTheater}
		res.allowedProjects = lowerSet(projects)
		res.Reason = fmt.Sprintf("%s (theater %q, %d project(s))", res.Reason, explicitTheater, len(projects))
		return res, nil
	}

	if strings.TrimSpace(res.Project) == "" {
		return degradeTheater(res, "theater scope requested but no project could be determined from the current directory; fell back to fleet"), nil
	}
	// KNOWN COST, not fixed here: `commandem recall --scope theater` (bare,
	// no explicit name) now pays a SECOND registry.Load() on top of
	// resolveRecallCallerContext's own -- the exact double-parse class
	// recallCallerContext's doc comment says was measured and fixed for the
	// caller-project + share-exclusion join. Threading the already-loaded
	// configs through resolveRecallScope's signature would fix it but
	// touches every call site (including buildMemorySeedTrace and the
	// tests above), so it is deferred rather than done under this unit's
	// time budget; theater scope is not yet the common case fleet/project
	// are. A future second consumer of a theater-aware recall path hitting
	// this cost for real is the trigger to thread it through properly.
	configs, err := registry.Load()
	if err != nil {
		return degradeTheater(res, fmt.Sprintf("theater scope requested but the registry could not be read (%v); fell back to fleet", err)), nil
	}
	var theaters []string
	for _, c := range configs {
		if strings.EqualFold(c.Name, res.Project) {
			theaters = registry.TheaterOfProject(c)
			break
		}
	}
	if len(theaters) == 0 {
		return degradeTheater(res, fmt.Sprintf("%s belongs to no theater; fell back to fleet", res.Project)), nil
	}
	allowed := map[string]bool{}
	for _, t := range theaters {
		ps, err := registry.ProjectsInTheater(t)
		if err != nil {
			continue
		}
		for _, p := range ps {
			allowed[strings.ToLower(p)] = true
		}
	}
	res.Theaters = theaters
	res.allowedProjects = allowed
	res.Reason = fmt.Sprintf("%s (%s belongs to theater(s) %s, %d project(s))", res.Reason, res.Project, strings.Join(theaters, ", "), len(allowed))
	return res, nil
}

// degradeTheater falls a ScopeTheater resolution back to fleet, disclosing
// why -- the theater-specific analog of degradeScopeWithoutCaller (which
// cannot express the "caller project known but in no theater" or "unknown
// named theater" cases theater scope has, beyond the shared "no caller
// project at all" one).
func degradeTheater(res recallScopeResolution, reason string) recallScopeResolution {
	res.Scope = memory.ScopeFleet
	res.Theaters = nil
	res.allowedProjects = nil
	res.Reason = reason
	return res
}

// lowerSet builds a lowercased-name membership set from a project-name
// slice, the convention excluded/allowedProjects already share.
func lowerSet(names []string) map[string]bool {
	if len(names) == 0 {
		return nil
	}
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[strings.ToLower(n)] = true
	}
	return out
}

// excludedSharingProjects returns the lowercased names of every registered
// project that has opted OUT of being recalled by other projects
// ([memory] share = false, or an unset share on a privacy-sensitive
// classification -- registry.MemorySharedOrDefault). Best-effort: a registry
// load failure yields no exclusions rather than blocking recall (the same
// "never block the local-disk-hot path on a registry read" discipline the
// snapshot/mcp allowlist helpers already follow).
func excludedSharingProjects() map[string]bool {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	return excludedSharingProjectsFrom(configs)
}

// excludedSharingProjectsFrom is excludedSharingProjects' pure core over an
// already-loaded config list, so a caller that also needs
// projectForCwdNameIn (recallCallerContext below) pays for registry.Load()
// exactly once.
func excludedSharingProjectsFrom(configs []registry.ProjectConfig) map[string]bool {
	if len(configs) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, c := range configs {
		if !registry.MemorySharedOrDefault(c) {
			out[strings.ToLower(c.Name)] = true
		}
	}
	return out
}

// recallCallerContext is the caller project + the fleet's share opt-outs,
// resolved from ONE registry.Load() -- the join point `commandem recall`
// uses instead of calling projectForCwdName() and excludedSharingProjects()
// separately (each of which used to do its own full registry parse; on a
// real 167-project registry that second parse measurably added to recall's
// wall time, see projectForCwdNameIn's doc comment).
type recallCallerContext struct {
	Project  string
	Excluded map[string]bool
}

func resolveRecallCallerContext() recallCallerContext {
	cwd, _ := os.Getwd()
	configs, err := registry.Load()
	if err != nil {
		return recallCallerContext{}
	}
	ctx := recallCallerContext{Excluded: excludedSharingProjectsFrom(configs)}
	if cwd != "" {
		ctx.Project = projectForCwdNameIn(cwd, configs)
	}
	return ctx
}
