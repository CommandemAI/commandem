package brief

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// IsAgentWorkbenchConfig reports whether c is a synthetic workbench
// registry entry (`commandem workbench new`). Exported so both the brief
// verb's fleet sweep (cmd/commandem/brief.go's isAgentWorkbenchConfig,
// which now delegates here) and the directive-sync out-of-date check below
// apply the IDENTICAL skip -- a workbench inherits its instruction files
// from trunk at creation/land time, so treating it as an independently
// out-of-date project would dirty an isolated worktree and could never be
// "synced" without breaking workbench isolation.
func IsAgentWorkbenchConfig(c registry.ProjectConfig) bool {
	for _, tag := range c.Tags {
		if tag == workbench.Tag {
			return true
		}
	}
	return false
}

// SyncStatus is one project's managed-block freshness relative to the
// current directives source.
type SyncStatus struct {
	Project string
	// OutOfDate is true when at least one target file would change under
	// `commandem brief --apply` (ActionCreate/ActionAppend/ActionUpdate).
	OutOfDate bool
	// Conflicted is true when at least one target file has hand-edited
	// markers brief cannot surgically fix (ActionSkip) -- brief --apply
	// would print "skip" and error for that file; an unattended "auto"
	// directive-sync must never attempt to touch it either.
	Conflicted bool
}

// OutOfDateProjects reports, for every NON-workbench project in configs
// whose working dir exists, whether its managed CLAUDE.md/AGENTS.md/
// GEMINI.md block would change under `commandem brief --apply` with
// directives as the current source -- i.e. whether the project is stale
// relative to a directives/modules change the owner just made.
// Composition and diffing go through the EXACT SAME ComposeForProject +
// Merge primitives `commandem brief` itself uses (never a second diff
// algorithm), so this can never disagree with what --apply would actually
// do, and a project this reports clean stays clean on a repeat call with
// unchanged inputs (see TestOutOfDateProjectsCleanAfterApply -- the
// stability property the "brief keeps reporting changed right after an
// apply" instability violated upstream in post-commit memory capture, not
// here; see isBriefOnlyCommit in cmd/commandem/hooks.go).
//
// groupDirectives resolves a project's group-specific directives text (may
// be nil to mean "no project has group directives"), mirroring
// cmd/commandem/brief.go's gmap + LoadGroupDirectives flow without this
// package needing to know how group membership is stored.
func OutOfDateProjects(configs []registry.ProjectConfig, directives string, mirrors bool,
	groupDirectives func(project string) (groupName, groupText string)) ([]SyncStatus, error) {
	var out []SyncStatus
	for _, c := range configs {
		if IsAgentWorkbenchConfig(c) {
			continue
		}
		fi, err := os.Stat(c.WorkingDir)
		if err != nil || !fi.IsDir() {
			continue
		}
		var group string
		if groupDirectives != nil {
			name, _ := groupDirectives(c.Name)
			group = name
		}
		composed := ComposeForProject(c.Name, c.WorkingDir, group, directives)
		status := SyncStatus{Project: c.Name}
		for _, name := range Targets(c.WorkingDir, mirrors) {
			path := filepath.Join(c.WorkingDir, name)
			existing := ""
			if b, e := os.ReadFile(path); e == nil {
				existing = string(b)
			} else if !os.IsNotExist(e) {
				continue // unreadable target: neither stale nor conflicted, just unknown
			}
			_, action := Merge(existing, RenderBlock(composed))
			switch action {
			case ActionSkip:
				status.Conflicted = true
			case ActionCreate, ActionAppend, ActionUpdate:
				status.OutOfDate = true
			}
		}
		if status.OutOfDate || status.Conflicted {
			out = append(out, status)
		}
	}
	return out, nil
}

// ApplyProject writes project's composed managed block into every target
// file that needs it (ActionCreate/ActionAppend/ActionUpdate), silently
// skipping ActionSkip (hand-edited conflict) and ActionInSync (nothing to
// do) -- a caller that needs to know about a conflict should consult
// OutOfDateProjects first (its Conflicted field). Returns how many files it
// wrote. This is the same per-target write cmdBrief's briefSyncOne performs
// (AtomicWrite into the project's own CLAUDE.md/AGENTS.md/GEMINI.md), kept
// here so an unattended caller (the directive-sync "auto" mode) can apply
// without the CLI's printed status lines.
func ApplyProject(c registry.ProjectConfig, directives, group string, mirrors bool) (written int, err error) {
	composed := ComposeForProject(c.Name, c.WorkingDir, group, directives)
	for _, name := range Targets(c.WorkingDir, mirrors) {
		path := filepath.Join(c.WorkingDir, name)
		existing := ""
		if b, e := os.ReadFile(path); e == nil {
			existing = string(b)
		} else if !os.IsNotExist(e) {
			return written, fmt.Errorf("read %s: %w", path, e)
		}
		next, action := Merge(existing, RenderBlock(composed))
		if action != ActionCreate && action != ActionAppend && action != ActionUpdate {
			continue
		}
		if err := AtomicWrite(path, []byte(next)); err != nil {
			return written, fmt.Errorf("write %s: %w", path, err)
		}
		written++
	}
	return written, nil
}

// ContentHash returns a stable sha256 of everything that can change a
// project's composed managed block from the SOURCE side: the directives
// text and the enabled module config (a module toggle changes Compose's
// rendered modules section even when directives.md itself is untouched).
// It is the episode key a directive-sync notification/auto-apply decision
// dedupes on -- the SAME hash means the SAME directive state, so a
// repeated check must not re-notify or re-apply for a state already
// handled. Per-project memory lessons are DELIBERATELY excluded: they are
// not "the directives source" (they are project-owned history that
// legitimately rotates on its own cadence; see renderLessons), and folding
// them in here would make this hash churn on its own, re-triggering a
// notification/auto-apply for no directive change at all -- the same class
// of self-referential instability isBriefOnlyCommit fixes on the memory
// side.
func ContentHash(directives string, modules ModuleConfig) string {
	h := sha256.New()
	h.Write([]byte(directives))
	h.Write([]byte{0})
	h.Write([]byte(modules.Render()))
	return hex.EncodeToString(h.Sum(nil))
}
