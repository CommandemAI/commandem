package main

// Shared workbench-to-base normalization for agent-message routing (tell,
// announce). A `commandem workbench new <agent> <project>` is registered as
// its OWN project (its own agent-lock key, the whole point -- see
// internal/workbench's doc comment), but conversationally it is the SAME
// project: an agent working inside a workbench is still working ON the base
// project, not on a separate one. Diagnosed from real fleet evidence
// (board.jsonl): 1725/1992 messages (86.6%) carried a workbench's own
// project name as `from` -- e.g. "Commandem-codex-hang-audit -> Commandem"
// -- because the ambient cwd-inference path (projectForCwdName) resolves
// to whichever project is literally registered at the cwd, with no
// awareness that a workbench project is a lane of a base one. This mirrors
// the same fold-in rule already applied for the sidebar (SidebarTree.swift)
// and attention (snapshot.mergeWorkbenchState): the base project is the
// addressable identity; the workbench is implementation detail.

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// normalizeWorkbenchSender resolves an AMBIENT (cwd-inferred) sender project
// name to its base project, returning the base to use as the functional
// identity and, when name was itself a workbench whose base is registered,
// the workbench's own name for display (e.g. "<base> (workbench <name>)").
// workbenchName is "" when name is not a workbench, or its base is not
// registered (an orphan workbench stays its own identity, never silently
// folded into the wrong project or dropped).
//
// This is for AMBIENT inference ONLY -- an explicit --from/--to the caller
// typed is honored verbatim (the "only when explicitly asked" exception);
// callers must not run this over an explicit flag value.
func normalizeWorkbenchSender(name string) (base, workbenchName string) {
	if strings.TrimSpace(name) == "" {
		return name, ""
	}
	configs, err := registry.Load()
	if err != nil {
		return name, ""
	}
	all := make([]workbench.Tagged, len(configs))
	for i, c := range configs {
		all[i] = workbench.Tagged{Name: c.Name, Tags: c.Tags}
	}
	normalized := workbench.NormalizeProject(name, all)
	if normalized == name {
		return name, ""
	}
	return normalized, name
}
