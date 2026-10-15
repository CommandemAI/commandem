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
	Scope   memory.Scope `json:"scope"`
	Project string       `json:"project,omitempty"` // the caller project scoped against, if any
	Reason  string       `json:"reason"`
}

// resolveRecallScope implements precedence layers 1 and 3 above (layer 2,
// the MCP agent-definition clamp, lives in mcp.go/mcp_allowlist.go and is
// not routed through this function). explicit is the `--scope` flag value
// ("" = not given); callerProject is the caller's own project, usually
// resolved from cwd via projectForCwdName (empty when none could be
// determined). prefs is injected so this stays a pure, unit-testable
// function rather than reaching for disk itself.
//
// An explicit scope that fails to parse is a real error (a typo in a value
// the user just typed should be loud, not silently reinterpreted); an
// invalid PREFERENCE value (e.g. a hand-edited settings.toml) instead
// degrades to fleet with a visible reason, since recall must never hard-fail
// over a stale config value nobody is actively looking at. Either way, a
// project/project+general scope with no determinable caller project
// degrades to fleet rather than silently returning nothing -- never a
// silent narrow, always a disclosed fallback.
func resolveRecallScope(explicit, callerProject string, prefs support.Preferences) (recallScopeResolution, error) {
	if strings.TrimSpace(explicit) != "" {
		scope, err := memory.ParseScope(explicit)
		if err != nil {
			return recallScopeResolution{}, err
		}
		res := recallScopeResolution{Scope: scope, Project: callerProject, Reason: fmt.Sprintf("--scope=%s", scope)}
		return degradeScopeWithoutCaller(res), nil
	}

	raw := strings.TrimSpace(prefs.RecallScope)
	if raw == "" {
		res := recallScopeResolution{Scope: memory.ScopeFleet, Project: callerProject,
			Reason: "recall_scope preference unset; built-in default is fleet"}
		return degradeScopeWithoutCaller(res), nil
	}
	scope, err := memory.ParseScope(raw)
	if err != nil {
		return recallScopeResolution{Scope: memory.ScopeFleet, Project: callerProject,
			Reason: fmt.Sprintf("recall_scope preference %q is invalid; fell back to fleet", raw)}, nil
	}
	res := recallScopeResolution{Scope: scope, Project: callerProject, Reason: fmt.Sprintf("recall_scope preference = %s", scope)}
	return degradeScopeWithoutCaller(res), nil
}

// degradeScopeWithoutCaller falls a project/project+general scope back to
// fleet when no caller project is known, disclosing why.
func degradeScopeWithoutCaller(res recallScopeResolution) recallScopeResolution {
	if res.Scope != memory.ScopeFleet && strings.TrimSpace(res.Project) == "" {
		res.Reason = fmt.Sprintf("%s scope requested but no project could be determined from the current directory; fell back to fleet", res.Scope)
		res.Scope = memory.ScopeFleet
	}
	return res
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
