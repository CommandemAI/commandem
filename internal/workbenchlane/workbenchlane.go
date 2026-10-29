// Package workbenchlane holds the pure, dependency-free "is this a
// workbench lane, not a real project" detection primitive -- extracted
// 2026-10-29 from internal/workbench's base.go/workbench.go.
//
// Trigger: the pre-demo audit found `op plan --theater` and `recall
// --scope theater:<name>` counting a theater's agent-workbench copies
// (e.g. "tester-project-codex-card-baselines") as separate theater members,
// while `roadmap --json`'s theater_progress correctly excludes them --
// three surfaces disagreeing on the same registry state. roadmap already
// excludes lanes via internal/roadmap's Options.IncludeWorkbenches, which
// is backed by workbench.IsLaneProject; op (internal/registry/theater.go's
// ProjectsInTheater/KnownTheaters/TheaterOfProject, and the op candidate
// source in cmd/commandem/opsource.go) and recall (which reads
// registry.ProjectsInTheater directly) were not going through that same
// check at all.
//
// Mechanism: internal/registry cannot import internal/workbench to reuse
// workbench.IsLaneProject directly -- internal/workbench's guard.go already
// imports internal/registry, so the reverse import would be a package
// cycle. The detection logic itself (IsTagged/BaseOf/NormalizeProject/
// IsLaneProject) has never needed registry; only guard.go's unrelated
// cross-worktree-write guard does. So this package extracts exactly the
// registry-independent primitive into a leaf both internal/registry and
// internal/workbench can import without a cycle -- the same "extract when
// a second consumer appears" doctrine this repo already applied for
// internal/health/internal/snapshot and, most recently, for
// internal/registry/theater.go itself (see that file's own header
// comment). internal/workbench re-exports every symbol here unchanged
// (type aliases + thin wrapper funcs), so no existing external call site
// (snapshot.go, roadmap.go, the cmd/commandem verb files, ...) needed to
// change.
package workbenchlane

import (
	"path/filepath"
	"strings"
)

// Tag marks a registered workbench project so surfaces can tell it from a
// real project. One source of truth for the string (internal/workbench.Tag
// is defined as this constant).
const Tag = "agent-worktree"

// DirName is the parent directory (a sibling of the repo) that holds agent
// worktrees -- DirFor's own layout (internal/workbench.DirName is this
// constant).
const DirName = "worktrees"

// Tagged is the minimal shape BaseOf/NormalizeProject need from a registered
// project: its name and tags.
type Tagged struct {
	Name string
	Tags []string
}

// IsTagged reports whether tags carries the workbench marker (Tag).
func IsTagged(tags []string) bool {
	for _, t := range tags {
		if t == Tag {
			return true
		}
	}
	return false
}

// isLaneDirPath reports whether dir's PARENT directory is named DirName
// ("worktrees"), matching DirFor's layout exactly: a sibling of the base
// repo, never a subdirectory of it.
func isLaneDirPath(dir string) bool {
	if dir == "" {
		return false
	}
	return filepath.Base(filepath.Dir(filepath.Clean(dir))) == DirName
}

// IsLaneProject reports whether a registered project is an agent-workbench
// lane, for callers (status/stream/projects/web, and now the theater
// primitives) that default-exclude lanes from their listings.
//
// The primary signal is Tag, stamped at registration by `commandem
// workbench new`. The second is a structural migration fallback: a
// working_dir living directly inside a `worktrees/` sibling directory --
// DirFor's own layout -- recognizes a lane whose tag is missing (a
// hand-edited registry toml, or a registration that predates the tag)
// without a git call or a registry rewrite. Pure (string/path only), so
// every caller agrees on the same answer.
func IsLaneProject(tags []string, workingDir string) bool {
	if IsTagged(tags) {
		return true
	}
	return isLaneDirPath(workingDir)
}

// BaseOf returns the base project name a workbench project belongs under:
// the LONGEST entry in baseNames that is a strict dash-prefix of name (i.e.
// name == base+"-"+agent). Returns "" when name is not itself tagged as a
// workbench, or no entry in baseNames matches.
func BaseOf(name string, tags []string, baseNames []string) string {
	if !IsTagged(tags) {
		return ""
	}
	best := ""
	for _, b := range baseNames {
		if b == "" || b == name {
			continue
		}
		if strings.HasPrefix(name, b+"-") && len(b) > len(best) {
			best = b
		}
	}
	return best
}

// NormalizeProject resolves name to its base project among all (the full
// registered project list), via BaseOf. A non-workbench project, or a
// workbench whose base is not registered (an orphan), normalizes to
// itself. Only a NON-workbench project may serve as a candidate base.
func NormalizeProject(name string, all []Tagged) string {
	var tags []string
	baseNames := make([]string, 0, len(all))
	for _, p := range all {
		if p.Name == name {
			tags = p.Tags
			continue
		}
		if IsTagged(p.Tags) {
			continue // a workbench is never another workbench's base
		}
		baseNames = append(baseNames, p.Name)
	}
	if base := BaseOf(name, tags, baseNames); base != "" {
		return base
	}
	return name
}
