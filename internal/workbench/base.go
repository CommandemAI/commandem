package workbench

import "github.com/CommandemAI/commandem/internal/workbenchlane"

// This file re-exports internal/workbenchlane's pure lane-detection
// primitive under the workbench package's existing names, so every
// pre-existing external call site (snapshot.go, roadmap.go, the
// cmd/commandem verb files, ...) keeps compiling unchanged. The actual
// logic lives in internal/workbenchlane now, extracted 2026-10-29 so
// internal/registry (which internal/workbench's guard.go already imports,
// so the reverse import would cycle) can reuse the exact same detection --
// see workbenchlane's package doc comment for the full trigger/mechanism.

// Tagged is the minimal shape BaseOf/NormalizeProject need from a registered
// project: its name and tags.
type Tagged = workbenchlane.Tagged

// IsTagged reports whether tags carries the workbench marker (Tag,
// "agent-worktree").
func IsTagged(tags []string) bool { return workbenchlane.IsTagged(tags) }

// BaseOf returns the base project name a workbench project belongs under:
// the LONGEST entry in baseNames that is a strict dash-prefix of name (i.e.
// name == base+"-"+agent). Returns "" when name is not itself tagged as a
// workbench, or no entry in baseNames matches.
//
// This is the one Go-side source of the "longest registered name that is a
// strict dash-prefix wins" rule -- the same rule snapshot.mergeWorkbenchState
// hand-applies for attention folding and SidebarTree.swift hand-applies for
// sidebar nesting (so `a-b-codex` nests under `a-b` when both `a` and `a-b`
// are registered). baseNames should ordinarily be every OTHER registered
// project's name (workbench or not); a workbench can never be its own base,
// so a baseNames entry equal to name is ignored even if present.
func BaseOf(name string, tags []string, baseNames []string) string {
	return workbenchlane.BaseOf(name, tags, baseNames)
}

// NormalizeProject resolves name to its base project among all (the full
// registered project list), via BaseOf. A non-workbench project, or a
// workbench whose base is not registered (an orphan -- never silently
// dropped, per the SidebarTree doctrine), normalizes to itself. Only a
// NON-workbench project may serve as a candidate base -- the same rule
// snapshot.mergeWorkbenchState and SidebarTree.swift's parent(of:) already
// apply -- so with both "Base-codex" and "Base-codex-sub" registered,
// "Base-codex-sub" never normalizes to the workbench "Base-codex" (the
// longest dash-prefix match) instead of the real base "Base".
func NormalizeProject(name string, all []Tagged) string {
	return workbenchlane.NormalizeProject(name, all)
}

// IsLaneProject reports whether a registered project is an agent-workbench
// lane, for callers (status/stream/projects/web) that default-exclude
// lanes from their listings (Mission 800, 2026-10-14: 191 of 264 registered
// projects were lanes on the owner's real registry -- see
// internal/snapshot's fan-out exclusion).
//
// The primary signal is Tag, stamped at registration by `commandem
// workbench new` (cmd/commandem/workbench.go). The second is a structural
// migration fallback: a working_dir living directly inside a `worktrees/`
// sibling directory -- DirFor's own layout -- recognizes a lane whose tag
// is missing (a hand-edited registry toml, or a registration that predates
// the tag) without a git call or a registry rewrite. Pure (string/path
// only), so default-exclusion and any doctor backfill agree on the same
// answer.
func IsLaneProject(tags []string, workingDir string) bool {
	return workbenchlane.IsLaneProject(tags, workingDir)
}
