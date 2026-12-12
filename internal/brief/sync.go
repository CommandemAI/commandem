package brief

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/gitguard"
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
	// OutOfDate is true for directive/module drift. Rotating history alone
	// never requests an automatic write; Health reports its freshness separately.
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
// The source projection uses the same composer and Merge as explicit brief,
// preserving the target's existing generated lessons. Explicit brief can also
// refresh history; that intentional difference is not directive drift.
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
		composed := ComposeForProjectWithoutLessons(c.Name, c.WorkingDir, group, directives)
		fullComposed := ComposeForProject(c.Name, c.WorkingDir, group, directives)
		status := SyncStatus{Project: c.Name}
		for _, name := range Targets(c.WorkingDir, mirrors) {
			path := filepath.Join(c.WorkingDir, name)
			existing := ""
			if b, e := os.ReadFile(path); e == nil {
				existing = string(b)
			} else if !os.IsNotExist(e) {
				continue // unreadable target: neither stale nor conflicted, just unknown
			}
			action, _ := GuidanceFreshness(existing, composed, fullComposed)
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

// ApplyProject is the unattended directive-sync writer. It uses the same
// project-wide preflight/receipt boundary as CLI and Health, preserving existing
// lessons rather than selecting new memory. Any dirty tracked guidance target
// prevents all planned writes. The count reports actual replacements if a later
// I/O error occurs; three separate renames are not a filesystem transaction.
func ApplyProject(c registry.ProjectConfig, directives, group string, mirrors bool) (written int, err error) {
	composed := ComposeForProjectWithoutLessons(c.Name, c.WorkingDir, group, directives)
	plan, err := PlanGuidance(c.WorkingDir, composed, mirrors, false)
	if err != nil {
		return 0, err
	}
	written, err = plan.Apply(WriteOrigin{Writer: "directive_sync_auto", Trigger: "notify_tick"})
	var refusal *GuidanceWriteError
	if written == 0 && errors.As(err, &refusal) && refusal.Reason == "marker_conflict" {
		// Retain the direct wrapper's established no-write/no-error contract for
		// malformed markers. The watcher already discloses conflicted status.
		return 0, nil
	}
	return written, err
}

// autoBriefSkip fails closed for publishable or unverified checkouts.
// A remote URL identifies a destination but cannot prove its visibility.
func autoBriefSkip(root string) string {
	if os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
		return "agent_or_plugin"
	}
	gitDir, commonDir, err := gitguard.ResolveGitDirs(root)
	if err != nil {
		return "unverified_checkout"
	}
	if filepath.Clean(gitDir) != filepath.Clean(commonDir) {
		return "linked_worktree"
	}
	var manifest struct {
		Brief string `toml:"brief"`
	}
	if _, err := toml.DecodeFile(filepath.Join(root, registry.ManifestName), &manifest); err != nil && !os.IsNotExist(err) {
		return "unverified_manifest"
	}
	if strings.EqualFold(strings.TrimSpace(manifest.Brief), "off") {
		return "brief_off"
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return "unverified_checkout"
	}
	remotes, code, err := guidanceGitRead(git, root, "remote")
	if err != nil || code != 0 || len(strings.TrimSpace(string(remotes))) != 0 {
		return "public_or_unverified_remote"
	}
	return ""
}

// ApplyStaleProject refreshes only existing, clean, tracked managed blocks.
// It preserves the explicit brief writer's project preflight and receipts.
func ApplyStaleProject(c registry.ProjectConfig, directives, group string) (Drift, int, error) {
	if reason := autoBriefSkip(c.WorkingDir); reason != "" {
		return Drift{State: "skipped", Reason: reason}, 0, nil
	}
	composed := ComposeForProjectWithoutLessons(c.Name, c.WorkingDir, group, directives)
	drift := ClassifyDrift(c.WorkingDir, composed, ComposeForProject(c.Name, c.WorkingDir, group, directives))
	if drift.State != DriftStale {
		return drift, 0, nil
	}
	plan, err := PlanGuidance(c.WorkingDir, composed, false, false)
	if err != nil {
		return drift, 0, err
	}
	for _, target := range plan.Targets {
		switch target.Action {
		case ActionCreate, ActionAppend, ActionSkip:
			return drift, 0, guidanceFailure("preimage_changed", target.Name)
		}
	}
	plan.requireTracked = true
	written, err := plan.Apply(WriteOrigin{Writer: "directive_sync_auto", Trigger: "notify_tick"})
	return drift, written, err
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
